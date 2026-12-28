//go:build integration

package routeconfiguration

import (
	"bytes"
	"context"
	"encoding/base64"
	"github.com/google/uuid"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
	"github.com/stretchr/testify/require"
	"image"
	"image/png"
	"net/http"
	"strings"
	"testing"
	"time"
)

type mediaAccounts struct{ *ownedTestSecrets }

func (a *mediaAccounts) Resolve(ctx context.Context, org, id, reference string) (cred.Secret, error) {
	if org != cred.PlatformOwner {
		return cred.Secret{}, cred.ErrChanged
	}
	return a.scopedDirectoryStore.Resolve(ctx, org, id, reference)
}
func (a *mediaAccounts) Registrations(ctx context.Context, owner string) ([]cred.Registration, error) {
	if row := a.scopedDirectoryStore[owner]; row != nil {
		return []cred.Registration{row.reg}, nil
	}
	return nil, nil
}
func (a *mediaAccounts) ResolvePlatformBailianTest(ctx context.Context, m cred.Metadata) (cred.Secret, error) {
	return a.scopedDirectoryStore.Resolve(ctx, cred.PlatformOwner, m.ConnectionID, m.Reference)
}

type mediaVersions struct {
	*bailianVerificationFixture
	accounts *mediaAccounts
}

func (v *mediaVersions) LockPlatformSettingsOrigin(ctx context.Context, conn string) (cred.Registration, cred.Metadata, error) {
	r := v.accounts.scopedDirectoryStore[cred.PlatformOwner]
	return r.reg, r.meta, nil
}
func (v *mediaVersions) Publish(ctx context.Context, cmd d.Command, build func(d.CredentialReader, string) (d.Payload, error)) (d.Revision, error) {
	if e := cmd.AuthorizeWrite(ctx); e != nil {
		return d.Revision{}, e
	}
	id := uuid.NewString()
	p, e := build(v, id)
	if e != nil {
		return d.Revision{}, e
	}
	row := d.Revision{ID: id, Scope: cmd.Scope, SchemaVersion: 1, Payload: p, Key: cmd.Key, ActorID: cmd.ActorID}
	v.heads[cmd.Scope] = row
	return row, nil
}

// Only ai_invocations is a real (disposable) PostgreSQL database. Both
// credential owners and the provider transports are local test doubles.
func (v *mediaVersions) LockRegisteredChatCredential(_ context.Context, org, conn string) (cred.Registration, cred.Metadata, error) {
	r := v.accounts.scopedDirectoryStore[org]
	if r == nil || r.meta.ConnectionID != conn {
		return cred.Registration{}, cred.Metadata{}, d.ErrConflict
	}
	return r.reg, r.meta, nil
}
func TestAbilityAccountRoundTripPostgres(t *testing.T) {
	testImageAbility(t, "editing", "generation", 1)
}
func TestArtworkModelChoiceRoundTripPostgres(t *testing.T) {
	testImageAbility(t, "generation", "editing", 0)
}
func testImageAbility(t *testing.T, kind, otherKind string, pos int) {
	for _, provider := range []string{"openai", "bailian"} {
		t.Run(provider, func(t *testing.T) { roundTripAbility(t, provider, kind, otherKind, pos) })
	}
}
func roundTripAbility(t *testing.T, provider, kind, otherKind string, pos int) {
	ctx := t.Context()
	_, ledger := ownedTestLedger(t)
	const org, model, project = "enterprise", "future-output", "model-test"
	const sheet = `## 图像生成
### 千问图像生成与编辑
#### 千问图像生成与编辑2.0系列 <span id="qwen-image-2-0-series-pricing" />
qwen-image-2.0 系列按张计费，支持文生图与图生图/图像编辑，各地域单价如下。
<Tabs>
 <Tab title="华北2（北京）">
 <table><thead><tr><th>模型 ID（Model ID）</th><th>输出单价</th><th>免费额度</th></tr></thead>
 <tbody><tr><td>future-output</td><td><p>0.32元/张</p></td><td>2张</td></tr></tbody></table>
 </Tab>
</Tabs>`
	for _, owned := range []bool{false, true} {
		owner := cred.PlatformOwner
		if owned {
			owner = org
		}
		conn := ai.ScopedCommandID("uc-", "fixture", owner, "operator", "one")
		base := cred.EnterpriseBailianCatalogBase("llm-fixture")
		template := cred.EnterpriseBailianCatalog
		if !owned {
			template = providerpreset.PlatformBailianTextSetup
			base = cred.EnterpriseBailianInferenceBase(base)
		}
		m := cred.Metadata{OrganizationID: owner, ConnectionID: conn, Account: "default", Provider: "bailian", Channel: template, Region: "cn-beijing", BaseURL: base, Enabled: true, KeyPresent: true, Revision: 1}.WithIdentity()
		if provider == "openai" {
			template = cred.OfficialMiniTemplate
			m = cred.Metadata{OrganizationID: owner, ConnectionID: conn, Account: "default", Provider: provider, Channel: cred.OfficialOpenAIChannel, Region: "global", BaseURL: cred.OfficialOpenAIBaseURL, Enabled: true, KeyPresent: true, Revision: 1}.WithIdentity()
		}
		account := &scopedDirectoryAccount{reg: cred.Registration{OrganizationID: owner, ConnectionID: conn, Template: template, Name: "fixture", Revision: 1}, meta: m, key: "provider-test"}
		f := &mediaAccounts{&ownedTestSecrets{scopedDirectoryStore: scopedDirectoryStore{owner: account}}}
		ledger.SetUsageSettler(f)
		rev := d.Revision{ID: "model-v1", SchemaVersion: 1}
		if owned {
			rev.Scope = d.OwnedTextDraftScope(owner, conn, template)
			rev.Payload.EnterpriseBailianCatalogDrafts = &d.EnterpriseBailianCatalogDraftRecord{Drafts: d.EnterpriseBailianModelDrafts{ConnectionID: conn, Models: []d.EnterpriseBailianModelDraft{{Model: model, Version: rev.ID, CredentialRevision: 1}}}, LastMemberID: "member"}
		} else if provider == "openai" {
			rev.Scope = d.PlatformRegisteredTextScope(conn)
			rev.Payload.PlatformRegisteredTextCredentialRevision = 1
			rev.Payload.PlatformChannel = &d.PlatformChannel{ConnectionID: conn, TextModels: []d.PlatformTextModel{{PlatformTextModelInput: d.PlatformTextModelInput{Model: model}, Version: rev.ID, PublicationVersion: "published"}}}
		} else {
			rev.Scope = d.PlatformBailianChatDraftScope(conn)
			rev.Payload.PlatformBailianChatDrafts = &d.PlatformBailianChatDrafts{ConnectionID: conn, Models: []d.PlatformBailianChatDraft{{Model: model, Version: rev.ID, CredentialRevision: 1}}}
		}
		repo := &mediaVersions{&bailianVerificationFixture{heads: map[d.Scope]d.Revision{rev.Scope: rev}}, f}
		manager, e := cred.NewManagement(f, nil, nil)
		require.NoError(t, e)
		manager, e = manager.WithRegistrations(f, f).WithEnterpriseBailianCatalogOwner(true, org)
		require.NoError(t, e)
		s := &PlatformChannels{ProjectID: project, MaintainerOrganization: "ops", FixedMiniPurposes: &FixedMiniPurposes{org, conn, 1, "mini"}, AbilityMaximumMicropoints: 70_000_000, Management: manager, Reader: repo, Writer: repo, Catalog: &SharedCatalog{Managed: &ManagedDefinitions{Metadata: f, Registrations: f}}}
		s.Catalog.Platform = s
		s.OpenAIImageStop = ledger.OpenAIImageTestStopped
		now := time.Now().UTC()
		input := d.PlatformPricesInput{FX: []d.PublishedFXRate{{Currency: "USD", CNYMicrosPerCurrencyUnit: 7_000_000, SourceURL: "https://www.chinamoney.com.cn/", RateDate: now.Format("2006-01-02"), VerifiedAt: now, EffectiveFrom: now.Add(-time.Minute), EffectiveUntil: now.Add(time.Hour)}}}
		prices, err := d.FreezePlatformPrices(input, "fx-version", nil, now)
		require.NoError(t, err)
		repo.heads[d.PlatformPricesScope()] = d.Revision{ID: "fx-version", Scope: d.PlatformPricesScope(), SchemaVersion: 1, Payload: d.Payload{PlatformPrices: &prices}}
		s.Catalog.Prices = &d.PlatformPricesService{Repository: repo}
		cfg := TextTestConfig{OwnedText: true, UnifiedText: true, EnterpriseRates: true, BailianEnterpriseText: true, OpenAIEnterpriseText: true, Version: "fixture", From: time.Now().Add(-time.Hour), Until: time.Now().Add(time.Hour), Source: testrates.SourceVersion, Operator: PlatformOpenAITextProbeOperator{"ops", project, "platform-user", "platform-member"}, Accounts: []TextTestAccount{{conn, provider, 1}}}
		op := cfg.Operator
		if owned {
			op = PlatformOpenAITextProbeOperator{org, project, "actor", "member"}
		}
		docs := unifiedDirectoryRoundTrip(func(r *http.Request) (*http.Response, error) {
			require.Empty(t, r.Header.Get("Authorization"))
			if provider == "openai" {
				return ownedTestResponse("text/markdown", mockImagePriceSheet(t, r.URL.Path)), nil
			}
			return ownedTestResponse("text/markdown", sheet), nil
		})
		calls := 0
		transport := unifiedDirectoryRoundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			require.Equal(t, "Bearer provider-test", r.Header.Get("Authorization"))
			if provider == "openai" {
				require.Equal(t, map[string]string{"editing": "https://api.openai.com/v1/images/edits", "generation": "https://api.openai.com/v1/images/generations"}[kind], r.URL.String())
				var out bytes.Buffer
				require.NoError(t, png.Encode(&out, image.NewGray(image.Rect(0, 0, 1024, 1024))))
				resp := ownedTestResponse("application/json", `{"usage":{"input_tokens":30,"input_tokens_details":{"text_tokens":10,"image_tokens":20},"output_tokens":196,"total_tokens":226},"data":[{"b64_json":"`+base64.StdEncoding.EncodeToString(out.Bytes())+`"}]}`)
				resp.Header.Set("X-Request-ID", "req_test123")
				return resp, nil
			}
			require.Equal(t, "llm-fixture.cn-beijing.maas.aliyuncs.com", r.URL.Host)
			return ownedTestResponse("application/json", `{"output":{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":[{"image":"https://dashscope-result-sh.oss-cn-shanghai.aliyuncs.com/a.png"}]}}]},"usage":{"image_count":1,"width":1024,"height":1024},"request_id":"fixture"}`), nil
		})
		s.TextTests, e = NewTextTests(cfg, ledger, f, transport, docs)
		require.NoError(t, e)
		allow := func(context.Context) bool { return true }
		key := uuid.NewString()
		test := func(kind string, in *FixedMiniInput) (TextTestView, error) {
			return s.TestAccountAbility(ctx, op, conn, model, key, kind, false, in, allow, owned)
		}
		v, e := test(kind, nil)
		require.NoError(t, e)
		require.NotNil(t, v.Offer, "%+v", v)
		in := &FixedMiniInput{PlatformOpenAITextProbeInput: PlatformOpenAITextProbeInput{Model: model, ModelVersion: v.ModelVersion, CredentialRevision: 1, OfferID: v.Offer.ID}, QuoteToken: v.Offer.QuoteToken}
		require.Zero(t, calls)
		for i := 0; i < 2; i++ {
			v, e = test(kind, in)
			require.NoError(t, e)
			require.Equal(t, "verified", v.Status, "%+v", v)
			require.EqualValues(t, map[string]int64{"openai": 6090, "bailian": 320000}[provider], v.CostMicros)
			require.EqualValues(t, 1, v.Images)
		}
		require.Equal(t, 1, calls)
		_, e = test(otherKind, in)
		require.ErrorIs(t, e, d.ErrConflict)
		key = uuid.NewString()
		again, err := test(kind, nil)
		require.NoError(t, err)
		require.Equal(t, "already-verified", again.Reason)
		require.Nil(t, again.Offer)
		otherQuote, err := test(otherKind, nil)
		require.NoError(t, err)
		require.NotNil(t, otherQuote.Offer)
		require.Equal(t, 1, calls)
		view, e := s.AccountAbilities(ctx, op, conn, model, owned, allow)
		require.NoError(t, e)
		require.False(t, view.Text)
		require.Len(t, view.Abilities, 2)
		require.False(t, view.Abilities[1-pos].Verified)
		require.True(t, view.Abilities[pos].Verified)
		change := AbilityChange{ExpectedRevision: d.NoRevision, ExpectedCredentialRevision: 1, ExpectedModelVersion: rev.ID, ExpectedProof: view.Abilities[pos].Proof, Model: model, Ability: kind, Organizations: []string{org}}
		if !owned {
			rows, e := s.Catalog.ReadAbilityImages(ctx, org)
			require.NoError(t, e)
			require.Empty(t, rows)
			s.AbilityMaximumMicropoints = 0
			require.ErrorIs(t, s.PublishAbility(ctx, op, conn, uuid.NewString(), change, allow), d.ErrNeedsConfiguration)
			s.AbilityMaximumMicropoints = 70_000_000
			wrong := change
			wrong.Ability = otherKind
			require.Error(t, s.PublishAbility(ctx, op, conn, uuid.NewString(), wrong, allow))
			require.NoError(t, s.PublishAbility(ctx, op, conn, uuid.NewString(), change, allow))
		}
		rows, e := s.Catalog.ReadAbilityImages(ctx, org)
		require.NoError(t, e)
		require.Len(t, rows, 1)
		require.Equal(t, kind, rows[0].Ability)
		service := d.SharedModelService{Repository: repo, Catalog: s.Catalog, ArtworkOrganization: org}
		purpose := func(p string) d.ModelPurposeView {
			v, err := service.ModelPurposes(ctx, org, p)
			require.NoError(t, err)
			require.Len(t, v.Rows, 1)
			return v
		}
		viewModel := purpose("image.generation.default")
		if kind == "editing" {
			require.Empty(t, viewModel.Options)
			require.Nil(t, viewModel.Rows[0].Current)
		} else {
			require.Len(t, viewModel.Options, 1)
			require.Equal(t, owned, viewModel.Rows[0].Current != nil)
			_, err := service.ModelPurposes(ctx, "other", "pod.artwork.generate")
			require.ErrorIs(t, err, d.ErrNotFound)
			authorize := func(context.Context) error { return nil }
			save := func(p string, clear bool) {
				v := purpose(p)
				option := v.Options[0]
				input := d.ModelPurposeInput{ExpectedRevision: v.Revision, Purpose: p, Clear: clear}
				if !clear {
					input.Reference = &option.Reference
					input.Quote = "wrong"
					_, err := service.ChooseModelPurpose(ctx, org, "actor", uuid.NewString(), input, authorize)
					require.ErrorIs(t, err, d.ErrConflict)
					input.Quote = option.Quote
				}
				_, err := service.ChooseModelPurpose(ctx, org, "actor", uuid.NewString(), input, authorize)
				require.NoError(t, err)
			}
			save("image.generation.default", false)
			_, err = service.ModelPurposes(ctx, org, "pod.artwork.generate")
			require.ErrorIs(t, err, d.ErrNotFound)
			in := d.ModelPurposeInput{ExpectedRevision: purpose(d.GenerationDefault).Revision, Purpose: "pod.artwork.generate", Reference: &viewModel.Options[0].Reference, Quote: viewModel.Options[0].Quote}
			_, err = service.ChooseModelPurpose(ctx, org, "actor", uuid.NewString(), in, authorize)
			require.ErrorIs(t, err, d.ErrNotFound)
			require.True(t, purpose(d.GenerationDefault).Rows[0].Specified)
			save(d.GenerationDefault, true)
			require.False(t, purpose(d.GenerationDefault).Rows[0].Specified)
			save(d.GenerationDefault, false)
		}
		other, e := s.Catalog.ReadAbilityImages(ctx, "another")
		require.NoError(t, e)
		require.Empty(t, other)
		if provider == "openai" {
			require.NotNil(t, view.Abilities[pos].ImageTokens)
			require.Equal(t, d.OpenAIAbilityImageProtocol, rows[0].Profile.Protocol)
			dispatch, err := s.Catalog.ReadImageDispatch(ctx, org, rows[0].BindingID)
			require.NoError(t, err)
			require.Equal(t, rows[0], dispatch)
			_, err = s.Catalog.ReadImageDispatch(ctx, "another", rows[0].BindingID)
			require.Error(t, err)
			changed := *s
			changed.OpenAIImageStop = func(context.Context, string, string) (bool, error) { return true, nil }
			stopped, err := changed.admittedAbilities(ctx, org, kind)
			require.NoError(t, err)
			require.Empty(t, stopped)
			stoppedCatalog := *s.Catalog
			stoppedCatalog.Platform = &changed
			_, err = stoppedCatalog.ReadImageDispatch(ctx, org, rows[0].BindingID)
			require.Error(t, err)
			blocked, err := changed.AccountAbilities(ctx, op, conn, model, owned, allow)
			require.NoError(t, err)
			require.Equal(t, "image-spend-stopped", blocked.Abilities[pos].Reason)
		}
		if owned {
			require.Zero(t, rows[0].Profile.Points)
		} else {
			require.EqualValues(t, map[string]int64{"openai": 70000000, "bailian": 32000000}[provider], rows[0].Profile.Points)
			change.ExpectedRevision = repo.heads[d.ModelAbilityScope(conn)].ID
			change.Organizations = []string{}
			require.NoError(t, s.PublishAbility(ctx, op, conn, uuid.NewString(), change, allow))
		}
		if !owned {
			afterRevoke, err := s.Catalog.ReadAbilityImages(ctx, org)
			require.NoError(t, err)
			require.Empty(t, afterRevoke)
		}
		account.meta.Revision++
		account.meta = account.meta.WithIdentity()
		rows, e = s.Catalog.ReadAbilityImages(ctx, org)
		require.NoError(t, e)
		require.Empty(t, rows)
		require.Equal(t, 1, calls)
		if kind == "generation" {
			invalid := purpose(d.GenerationDefault)
			require.Empty(t, invalid.Options)
			require.True(t, invalid.Rows[0].Specified)
			require.False(t, invalid.Rows[0].Current.Ready)
		}
		require.Zero(t, f.charged.Load())
	}
}

func mockImagePriceSheet(t *testing.T, path string) string {
	t.Helper()
	if path == "/api/docs/pricing.md" {
		return `# Test

Prices per 1M tokens unless noted.

<a id="image-generation"></a>

Images

Speed

Standard

### Grouped Pricing Table data

| Model | Modality | Input | Output | Cached input |
|---|---|---|---|---|
| future-output | Text | $5 | - | $1.25 |
| future-output | Image | $8 | $30 | $2 |
`
	}
	require.Equal(t, "/api/docs/models/future-output.md", path)
	return strings.ReplaceAll(`# Test

Model ID: ~future-output~

## Model details

- Default snapshot: ~future-output~
- Input modalities: text, image
- Output modalities: image

## Endpoints

| Endpoint | Route | Support |
|---|---|---|
| Image generation | ~v1/images/generations~ | Supported |
| Image edit | ~v1/images/edits~ | Supported |
`, "~", "`")
}
