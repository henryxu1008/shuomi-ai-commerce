//go:build integration

package routeconfiguration

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
	"github.com/stretchr/testify/require"
)

type presetImageSecrets struct{ *mediaAccounts }

func (f *presetImageSecrets) ResolvePlatformPresetText(ctx context.Context, conn, ref string) (cred.Secret, error) {
	return f.scopedDirectoryStore.Resolve(ctx, cred.PlatformOwner, conn, ref)
}

const googleImageOfferSheet = `
# Gemini Developer API pricing

## New image {#new-image}

*[` + "\x60new-image\x60" + `](/docs/models/new-image)*

Standard

<table>
<tr><th>Feature</th><th>Free Tier</th><th>Paid Tier, per 1M tokens in USD</th></tr>
<tr><th>Input price</th><td>Not available</td><td>$0.50 (text/image)</td></tr>
<tr><th>Output price</th><td>Not available</td><td>$3 (text and thinking)
$60.00 (images)
Equivalent to $0.067 per 1K image.</td></tr>
</table>

Batch

<table><tr><td>$0.15 (text/image)</td></tr></table>

* Image output is priced at $60 per 1,000,000 tokens.
Output images at 1K (1024x1024px) consume 1,120 tokens and are equivalent to $0.067 per image.
`

// Each owner has its own fake credential and transports. Only the invocation
// ledger is real (disposable PostgreSQL), including replay and proof lookup.
func TestPresetImageAccountRoundTripPostgres(t *testing.T) {
	testGeminiAccount(t, false)
}
func TestPresetVisionAccountRoundTripPostgres(t *testing.T) {
	testGeminiAccount(t, true)
}
func testGeminiAccount(t *testing.T, vision bool) {
	db, ledger := ownedTestLedger(t)
	const org, project, model, template = "enterprise", "model-test", "new-image", "google-gemini-content-v1"
	profile, ok := providerpreset.PlatformTextProfile(template)
	require.True(t, ok)
	var out bytes.Buffer
	require.NoError(t, png.Encode(&out, image.NewGray(image.Rect(0, 0, 1024, 1024))))
	reply := `{"modelVersion":"new-image","responseId":"r123","candidates":[{"content":{"role":"model","parts":[{"inlineData":{"mimeType":"image/png","data":"` + base64.StdEncoding.EncodeToString(out.Bytes()) + `"}}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":100,"promptTokensDetails":[{"modality":"IMAGE","tokenCount":98},{"modality":"TEXT","tokenCount":2}],"candidatesTokenCount":1120,"candidatesTokensDetails":[{"modality":"IMAGE","tokenCount":1120}],"thoughtsTokenCount":31,"totalTokenCount":1251,"serviceTier":"standard"}}`
	sheet := googleImageOfferSheet
	if vision {
		sheet = `
# Gemini Developer API pricing
## New model
*[` + "\x60new-image\x60" + `](/docs/models/new-image)*
Standard

<table>
<tr><th>Feature</th><th>Free Tier</th><th>Paid Tier, per 1M tokens in USD</th></tr>
<tr><td>Input price</td><td>-</td><td>$3 (text / image / video)</td></tr>
<tr><td>Output price (including thinking tokens)</td><td>-</td><td>$7</td></tr>
<tr><td>Context caching price</td><td>-</td><td>$0.1</td></tr>
</table>
`
		reply = `{"modelVersion":"new-image","responseId":"r123","candidates":[{"content":{"role":"model","parts":[{"text":"RED"}]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":300,"candidatesTokenCount":2,"thoughtsTokenCount":3,"totalTokenCount":305}}`
	}
	for _, owner := range []string{cred.PlatformOwner, org} {
		t.Run(owner, func(t *testing.T) {
			ctx := t.Context()
			owned := owner == org
			conn := ai.ScopedCommandID("uc-", "preset-image-test", owner, "actor", "one")
			m := cred.Metadata{OrganizationID: owner, ConnectionID: conn, Account: "default", Provider: "google", Channel: template, Region: profile.Region, BaseURL: profile.BaseURL(), Enabled: true, KeyPresent: true, Revision: 1}.WithIdentity()
			account := &scopedDirectoryAccount{reg: cred.Registration{OrganizationID: owner, ConnectionID: conn, Template: template, Name: "fixture", Revision: 1}, meta: m, key: "synthetic-" + owner}
			f := &presetImageSecrets{&mediaAccounts{&ownedTestSecrets{scopedDirectoryStore: scopedDirectoryStore{owner: account}}}}
			ledger.SetUsageSettler(f)
			rev := d.Revision{ID: "model-v1", SchemaVersion: 1}
			if owned {
				rev.Scope = d.OwnedTextDraftScope(owner, conn, template)
				rev.Payload.EnterpriseBailianCatalogDrafts = &d.EnterpriseBailianCatalogDraftRecord{Drafts: d.EnterpriseBailianModelDrafts{ConnectionID: conn, Models: []d.EnterpriseBailianModelDraft{{Model: model, Version: rev.ID, CredentialRevision: 1}}}, LastMemberID: "member"}
			} else {
				rev.Scope = d.PlatformRegisteredTextScope(conn)
				rev.Payload.PlatformRegisteredTextCredentialRevision = 1
				rev.Payload.PlatformChannel = &d.PlatformChannel{ConnectionID: conn, TextModels: []d.PlatformTextModel{{PlatformTextModelInput: d.PlatformTextModelInput{Model: model}, Version: rev.ID, PublicationVersion: "published"}}}
			}
			repo := &mediaVersions{&bailianVerificationFixture{heads: map[d.Scope]d.Revision{rev.Scope: rev}}, f.mediaAccounts}
			manager, e := cred.NewManagement(f, nil, nil)
			require.NoError(t, e)
			manager, e = manager.WithRegistrations(f, f).WithPresetRegistrationScopes(true, []cred.PresetRegistrationScope{{OrganizationID: owner, Template: template}})
			require.NoError(t, e)
			s := &PlatformChannels{ProjectID: project, MaintainerOrganization: "ops", FixedMiniPurposes: &FixedMiniPurposes{org, conn, 1, "mini"}, AbilityMaximumMicropoints: 70_000_000, Management: manager, Reader: repo, Writer: repo, Catalog: &SharedCatalog{Managed: &ManagedDefinitions{Metadata: f, Registrations: f}}}
			s.Catalog.Platform = s
			s.OpenAIImageStop = ledger.OpenAIImageTestStopped
			now := time.Now().UTC()
			input := d.PlatformPricesInput{FX: []d.PublishedFXRate{{Currency: "USD", CNYMicrosPerCurrencyUnit: 7_000_000, SourceURL: "https://www.chinamoney.com.cn/", RateDate: now.Format("2006-01-02"), VerifiedAt: now, EffectiveFrom: now.Add(-time.Minute), EffectiveUntil: now.Add(time.Hour)}}}
			prices, e := d.FreezePlatformPrices(input, "fx-version", nil, now)
			require.NoError(t, e)
			repo.heads[d.PlatformPricesScope()] = d.Revision{ID: "fx-version", Scope: d.PlatformPricesScope(), SchemaVersion: 1, Payload: d.Payload{PlatformPrices: &prices}}
			s.Catalog.Prices = &d.PlatformPricesService{Repository: repo}
			cfg := TextTestConfig{OwnedText: true, UnifiedText: true, EnterpriseRates: true, OpenAIEnterpriseText: true, BailianEnterpriseText: true, Version: "fixture", From: now.Add(-time.Hour), Until: now.Add(time.Hour), Source: testrates.SourceVersion, Operator: PlatformOpenAITextProbeOperator{"ops", project, "platform-user", "platform-member"}, Accounts: []TextTestAccount{{conn, "google", 1}}}
			op := cfg.Operator
			if owned {
				op = PlatformOpenAITextProbeOperator{org, project, "actor", "member"}
			}
			docs := unifiedDirectoryRoundTrip(func(r *http.Request) (*http.Response, error) {
				require.Equal(t, providerpreset.OfficialTextPriceURL("google"), r.URL.String())
				require.Empty(t, r.Header.Get("Authorization"))
				require.Empty(t, r.Header.Get("X-Goog-Api-Key"))
				return ownedTestResponse("text/markdown", sheet), nil
			})
			calls := 0
			tr := unifiedDirectoryRoundTrip(func(r *http.Request) (*http.Response, error) {
				calls++
				require.Equal(t, http.MethodPost, r.Method)
				require.Equal(t, account.key, r.Header.Get("X-Goog-Api-Key"))
				require.Equal(t, profile.BaseURL()+"/v1beta/models/new-image:generateContent", r.URL.String())
				return ownedTestResponse("application/json", reply), nil
			})
			s.TextTests, e = NewTextTests(cfg, ledger, f, tr, docs)
			require.NoError(t, e)
			s.TextTests.presetTransport = tr
			s.TextTests.ownedPresetTransport = tr
			allow := func(context.Context) bool { return true }
			key := uuid.NewString()
			test := func(kind string, in *FixedMiniInput) (TextTestView, error) {
				return s.TestAccountAbility(ctx, op, conn, model, key, kind, false, in, allow, owned)
			}
			if vision {
				s.DirectoryHint = func(string, int64, string) DirectoryHint { return DirectoryHint{Generation: true} }
				before, e := s.AccountAbilities(ctx, op, conn, model, owned, allow)
				require.NoError(t, e)
				var seesVision bool
				for _, ability := range before.Abilities {
					if ability.Ability == "vision" && ability.Reason == "" {
						seesVision = true
					}
				}
				require.True(t, seesVision, "stale image-only category must not suppress an exact vision price")
				s.DirectoryHint = nil
				v, e := test("vision", nil)
				require.NoError(t, e)
				require.NotNil(t, v.Offer, "%+v", v)
				require.Zero(t, calls)
				in := &FixedMiniInput{PlatformOpenAITextProbeInput: PlatformOpenAITextProbeInput{Model: model, ModelVersion: v.ModelVersion, CredentialRevision: 1, OfferID: v.Offer.ID}, QuoteToken: v.Offer.QuoteToken}
				for range 2 {
					v, e = test("vision", in)
					require.NoError(t, e)
					require.Equal(t, "verified", v.Status, "%+v", v)
					require.EqualValues(t, 935, v.CostMicros)
				}
				require.Equal(t, 1, calls)
				if !owned {
					rows, e := s.List(ctx)
					require.NoError(t, e)
					require.Len(t, rows, 1)
					models := platformCategoryModels(rows[0])
					require.Len(t, models, 1)
					require.True(t, models[0].target.preset)
				}
				view, e := s.AccountAbilities(ctx, op, conn, model, owned, allow)
				require.NoError(t, e)
				require.Len(t, view.Abilities, 1, "%+v", view)
				a := view.Abilities[0]
				require.Equal(t, "vision", a.Ability)
				require.True(t, a.Verified, "%+v", a)
				if !owned {
					c := AbilityChange{ExpectedRevision: d.NoRevision, ExpectedCredentialRevision: 1, ExpectedModelVersion: rev.ID, ExpectedProof: a.Proof, Model: model, Ability: "vision", Organizations: []string{org}}
					require.NoError(t, s.PublishAbility(ctx, op, conn, uuid.NewString(), c, allow))
				}
				s.TextTests.rates = testrates.New(docs)
				status, e := s.RecoverAbilityPrice(ctx, op, conn, model, "vision", rev.ID, 1, owned, allow)
				require.NoError(t, e)
				require.Equal(t, "current", status)
				key = uuid.NewString()
				again, e := test("vision", nil)
				require.NoError(t, e)
				require.Nil(t, again.Offer)
				require.Equal(t, "already-verified", again.Reason)
				require.Equal(t, 1, calls)
				return
			}
			v, e := test("editing", nil)
			require.NoError(t, e)
			require.NotNil(t, v.Offer, "%+v", v)
			in := &FixedMiniInput{PlatformOpenAITextProbeInput: PlatformOpenAITextProbeInput{Model: model, ModelVersion: v.ModelVersion, CredentialRevision: 1, OfferID: v.Offer.ID}, QuoteToken: v.Offer.QuoteToken}
			require.Zero(t, calls)
			for range 2 {
				v, e = test("editing", in)
				require.NoError(t, e)
				require.Equal(t, "verified", v.Status, "%+v", v)
				require.EqualValues(t, 67_343, v.CostMicros)
				require.EqualValues(t, 1, v.Images)
			}
			require.Equal(t, 1, calls)
			_, e = test("generation", in)
			require.ErrorIs(t, e, d.ErrConflict)
			view, e := s.AccountAbilities(ctx, op, conn, model, owned, allow)
			require.NoError(t, e)
			require.False(t, view.Text)
			require.Len(t, view.Abilities, 2)
			require.False(t, view.Abilities[0].Verified)
			require.True(t, view.Abilities[1].Verified)
			require.NotNil(t, view.Abilities[1].PresetPrice)
			change := AbilityChange{ExpectedRevision: d.NoRevision, ExpectedCredentialRevision: 1, ExpectedModelVersion: rev.ID, ExpectedProof: view.Abilities[1].Proof, Model: model, Ability: "editing", Organizations: []string{org}}
			if !owned {
				rows, e := s.Catalog.ReadAbilityImages(ctx, org)
				require.NoError(t, e)
				require.Empty(t, rows)
				wrong := change
				wrong.Ability = "generation"
				require.Error(t, s.PublishAbility(ctx, op, conn, uuid.NewString(), wrong, allow))
				require.NoError(t, s.PublishAbility(ctx, op, conn, uuid.NewString(), change, allow))
			}
			checkMediaPriceRecovery(t, db, s, op, account, change, docs)
			require.Equal(t, 1, calls)
			rows, e := s.Catalog.ReadAbilityImages(ctx, org)
			require.NoError(t, e)
			require.Len(t, rows, 1)
			row := rows[0]
			require.Equal(t, "editing", row.Ability)
			require.Equal(t, owner, row.CredentialOwner)
			require.Equal(t, d.PresetImageProtocol, row.Profile.Protocol)
			other, e := s.Catalog.ReadAbilityImages(ctx, "another")
			require.NoError(t, e)
			require.Empty(t, other)
			dispatch, e := s.Catalog.ReadImageDispatch(ctx, org, row.BindingID)
			require.NoError(t, e)
			require.Equal(t, row, dispatch)
			_, e = s.Catalog.ReadImageDispatch(ctx, "another", row.BindingID)
			require.Error(t, e)
			s.OpenAIImageStop = func(context.Context, string, string) (bool, error) { return true, nil }
			_, e = s.Catalog.ReadImageDispatch(ctx, org, row.BindingID)
			require.Error(t, e)
			blocked, e := s.AccountAbilities(ctx, op, conn, model, owned, allow)
			require.NoError(t, e)
			require.Equal(t, "image-spend-stopped", blocked.Abilities[1].Reason)
			s.OpenAIImageStop = ledger.OpenAIImageTestStopped
			if owned {
				require.Zero(t, row.Profile.Points)
			} else {
				require.EqualValues(t, 70_000_000, row.Profile.Points)
				change.ExpectedRevision = repo.heads[d.ModelAbilityScope(conn)].ID
				change.Organizations = []string{}
				require.NoError(t, s.PublishAbility(ctx, op, conn, uuid.NewString(), change, allow))
				_, e = s.Catalog.ReadImageDispatch(ctx, org, row.BindingID)
				require.Error(t, e)
			}
			account.meta.Revision++
			account.meta = account.meta.WithIdentity()
			rows, e = s.Catalog.ReadAbilityImages(ctx, org)
			require.NoError(t, e)
			require.Empty(t, rows)
			require.Equal(t, 1, calls)
			require.Zero(t, f.charged.Load())
		})
	}

	// This registration has its own origin and permission. Its public page
	// includes text candidates, which cannot be offered to this image-only owner.
	t.Run("grsai-global-photos", func(t *testing.T) {
		ctx := t.Context()
		const target = "nano-banana-8"
		conn := ai.ScopedCommandID("uc-", "preset-image-test", org, "actor", "global")
		m := cred.Metadata{OrganizationID: org, ConnectionID: conn, Account: "default", Provider: "grsai", Channel: cred.GRSaiImageChannel, Region: "global", BaseURL: ai.GRSaiProductImageBaseURL, Enabled: true, KeyPresent: true, Revision: 1}.WithIdentity()
		account := &scopedDirectoryAccount{reg: cred.Registration{OrganizationID: org, ConnectionID: conn, Template: cred.GRSaiImageTemplate, Name: "image", Revision: 1}, meta: m}
		f := &mediaAccounts{&ownedTestSecrets{scopedDirectoryStore: scopedDirectoryStore{org: account}}}
		scope := d.OwnedTextDraftScope(org, conn, cred.GRSaiImageTemplate)
		rev := d.Revision{ID: "image-v1", Scope: scope, SchemaVersion: 1}
		rev.Payload.EnterpriseBailianCatalogDrafts = &d.EnterpriseBailianCatalogDraftRecord{Drafts: d.EnterpriseBailianModelDrafts{ConnectionID: conn, Models: []d.EnterpriseBailianModelDraft{{Model: target, Version: rev.ID, CredentialRevision: 1}}}, LastMemberID: "member"}
		repo := &mediaVersions{&bailianVerificationFixture{heads: map[d.Scope]d.Revision{scope: rev}}, f}
		manager, e := cred.NewManagement(f, nil, nil)
		require.NoError(t, e)
		s := &PlatformChannels{ProjectID: project, FixedMiniPurposes: &FixedMiniPurposes{org, conn, 1, "mini"}, Management: manager.WithRegistrations(f, f), Reader: repo, Writer: repo, Catalog: &SharedCatalog{Managed: &ManagedDefinitions{Metadata: f, Registrations: f}}, OwnedGRSaiImageRegistration: true, OpenAIImageStop: ledger.OpenAIImageTestStopped}
		s.Catalog.Platform = s
		op := PlatformOpenAITextProbeOperator{org, project, "actor", "member"}
		cfg := TextTestConfig{OwnedText: true, UnifiedText: true, EnterpriseRates: true, OpenAIEnterpriseText: true, BailianEnterpriseText: true, Version: "fixture", From: time.Now().Add(-time.Hour), Until: time.Now().Add(time.Hour), Source: testrates.SourceVersion, Operator: PlatformOpenAITextProbeOperator{"ops", project, "platform-user", "platform-member"}, Accounts: []TextTestAccount{{conn, "grsai", 1}}, ModelPins: map[string]string{"grsaiapi.com": "198.18.0.4"}}
		page, e := json.Marshal(`7:["$",{"models":[{"type":"text","name":"new-text","closeModel":false,"maintenance":"","costType":1},{"cacheCost":0,"closeModel":false,"cost":1400,"costType":0,"errorReturn":true,"inputTokens":0,"maintenance":"","name":"nano-banana-8","outputTokens":0,"type":"image","violationReturn":true}]}]`)
		require.NoError(t, e)
		docs := unifiedDirectoryRoundTrip(func(r *http.Request) (*http.Response, error) {
			require.Equal(t, providerpreset.OfficialTextPriceURL("grsai"), r.URL.String())
			require.Empty(t, r.Header.Get("Authorization"))
			return ownedTestResponse("text/html", "<script>self.__next_f.push([1,"+string(page)+"])</script>"), nil
		})
		tr := unifiedDirectoryRoundTrip(func(*http.Request) (*http.Response, error) { panic("unexpected model request") })
		s.TextTests, e = NewTextTests(cfg, ledger, f, tr, docs)
		require.NoError(t, e)
		s.TextTests.presetTransport = tr
		s.TextTests.ownedPresetTransport = tr
		allow := func(context.Context) bool { return true }
		rows, e := s.OwnedTextDirectory(ctx, op, conn, 1, 0, allow)
		require.NoError(t, e)
		require.True(t, rows.Public, "%+v", rows)
		require.Len(t, rows.Models, 1)
		row := rows.Models[0]
		require.Equal(t, target, row.Model)
		require.Nil(t, row.Rate)
		require.ElementsMatch(t, []string{"generation", "editing"}, row.Abilities)
		require.Len(t, row.ImagePrices, 2)
		for _, price := range row.ImagePrices {
			require.Equal(t, "CNY", price.Currency)
			require.EqualValues(t, 70_000, price.ImageMicros)
			v, e := s.TestAccountAbility(ctx, op, conn, target, uuid.NewString(), price.Ability, false, nil, allow, true)
			require.NoError(t, e)
			require.NotNil(t, v.Offer, "%+v", v)
		}
		v, e := s.OwnedTextTest(ctx, op, conn, target, uuid.NewString(), false, nil, allow)
		require.NoError(t, e)
		require.Nil(t, v.Offer)
		s.TextTests.cfg.ModelPins = nil
		_, e = s.TestAccountAbility(ctx, op, conn, target, uuid.NewString(), "editing", false, nil, allow, true)
		require.ErrorIs(t, e, d.ErrNeedsConfiguration)
		require.Zero(t, account.reads.Load())
	})
}
