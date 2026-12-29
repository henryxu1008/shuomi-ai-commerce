//go:build integration

package routeconfiguration

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"github.com/google/uuid"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"image"
	"image/png"
	"net/http"
	"slices"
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

func (v *mediaVersions) Revision(ctx context.Context, scope d.Scope, id string) (d.Revision, error) {
	row, err := v.Current(ctx, scope)
	if err != nil || row.ID != id {
		return d.Revision{}, d.ErrNotFound
	}
	return row, nil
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
func TestVisionPriceRecoveryPostgres(t *testing.T) {
	roundTripAbility(t, "openai", "vision", "editing", 0)
}
func testImageAbility(t *testing.T, kind, otherKind string, pos int) {
	for _, provider := range []string{"openai", "bailian"} {
		t.Run(provider, func(t *testing.T) { roundTripAbility(t, provider, kind, otherKind, pos) })
	}
}
func roundTripAbility(t *testing.T, provider, kind, otherKind string, pos int) {
	ctx := t.Context()
	db, ledger := ownedTestLedger(t)
	const org, project = "enterprise", "model-test"
	model := "future-output"
	if kind == "vision" {
		model = "future-text"
	}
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
			if kind == "vision" {
				return visionDocuments(t, "future-text-2026-01-01").RoundTrip(r)
			}
			if provider == "openai" {
				return ownedTestResponse("text/markdown", mockImagePriceSheet(t, r.URL.Path)), nil
			}
			return ownedTestResponse("text/markdown", sheet), nil
		})
		calls, counts := 0, 0
		transport := unifiedDirectoryRoundTrip(func(r *http.Request) (*http.Response, error) {
			require.Equal(t, "Bearer provider-test", r.Header.Get("Authorization"))
			if kind == "vision" && r.URL.Path == "/v1/responses/input_tokens" {
				counts++
				return ownedTestResponse("application/json", `{"object":"response.input_tokens","input_tokens":500}`), nil
			}
			calls++
			if kind == "vision" {
				require.Equal(t, "/v1/responses", r.URL.Path)
				return ownedTestResponse("application/json", `{"id":"resp_fake","object":"response","model":"future-text-2026-01-01","service_tier":"default","status":"completed","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"RED"}]}],"usage":{"input_tokens":500,"output_tokens":2,"total_tokens":502}}`), nil
			}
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
			if kind == "vision" {
				require.EqualValues(t, 384, v.CostMicros)
				continue
			}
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
		if kind == "vision" {
			view, err := s.AccountAbilities(ctx, op, conn, model, owned, allow)
			require.NoError(t, err)
			require.Len(t, view.Abilities, 1)
			require.True(t, view.Abilities[0].Verified)
			verifyGrantedVisionDefault(t, s, repo, op, account, AbilityChange{Model: model, Ability: kind, ExpectedProof: view.Abilities[0].Proof, ExpectedModelVersion: rev.ID, ExpectedCredentialRevision: 1})
			// A stale directory suggesting only images cannot erase a settled vision receipt.
			s.DirectoryHint = func(string, int64, string) DirectoryHint { return DirectoryHint{Generation: true} }
			checkMediaPriceRecovery(t, db, s, op, account, AbilityChange{Model: model, Ability: kind, ExpectedProof: view.Abilities[0].Proof, ExpectedModelVersion: rev.ID, ExpectedCredentialRevision: 1, Organizations: []string{}}, docs)
			require.Equal(t, 1, calls)
			require.Equal(t, 1, counts)
			continue
		}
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
		checkMediaPriceRecovery(t, db, s, op, account, change, docs)
		require.Equal(t, 1, calls)
		rows, e := s.Catalog.ReadAbilityImages(ctx, org)
		require.NoError(t, e)
		require.Len(t, rows, 1)
		require.Equal(t, kind, rows[0].Ability)
		s.Catalog.ManualImageOrganization = org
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
			v := purpose(d.ManualProductImagePurpose)
			require.Len(t, v.Options, 1)
			require.Nil(t, v.Rows[0].Current)
			opt := v.Options[0]
			require.Equal(t, rows[0].BindingID, opt.Reference.ID)
			require.Equal(t, rows[0].RevisionID, opt.Reference.Version)
			require.Equal(t, owned, opt.Source == "enterprise")
			require.Equal(t, !owned, opt.Price != nil)
			save := d.ModelPurposeInput{ExpectedRevision: v.Revision, Purpose: d.ManualProductImagePurpose, Reference: &opt.Reference, Quote: "stale"}
			authorize := func(context.Context) error { return nil }
			_, e = service.ChooseModelPurpose(ctx, org, "actor", uuid.NewString(), save, authorize)
			require.ErrorIs(t, e, d.ErrConflict)
			save.Quote = opt.Quote
			_, e = service.ChooseModelPurpose(ctx, org, "actor", uuid.NewString(), save, authorize)
			require.NoError(t, e)
			preferred, e := service.ManualProductImagePreference(ctx, org)
			require.NoError(t, e)
			require.Equal(t, opt.Reference, preferred)
			current := purpose(d.ManualProductImagePurpose)
			require.True(t, current.Rows[0].Current.Ready)
			require.Empty(t, current.Rows[0].Current.Quote)
			require.Equal(t, 1, calls)
		} else {
			require.Empty(t, purpose(d.ManualProductImagePurpose).Options)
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
			// Withdrawal is local even while the active rate is missing.
			rates := s.TextTests.rates
			s.TextTests.rates = testrates.New(unifiedDirectoryRoundTrip(func(*http.Request) (*http.Response, error) {
				t.Fatal("withdrawal must not read public prices")
				return nil, nil
			}))
			change.ExpectedProof = ""
			change.Organizations = []string{}
			require.NoError(t, s.PublishAbility(ctx, op, conn, uuid.NewString(), change, allow))
			s.TextTests.rates = rates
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
		} else {
			invalid := purpose(d.ManualProductImagePurpose)
			require.Empty(t, invalid.Options)
			require.True(t, invalid.Rows[0].Specified)
			require.False(t, invalid.Rows[0].Current.Ready)
			_, e = service.ManualProductImagePreference(ctx, org)
			require.ErrorIs(t, e, d.ErrNeedsConfiguration)
		}
		require.Zero(t, f.charged.Load())
	}
}

func checkMediaPriceRecovery(t *testing.T, db *gorm.DB, s *PlatformChannels, op PlatformOpenAITextProbeOperator, account *scopedDirectoryAccount, change AbilityChange, docs http.RoundTripper) {
	t.Helper()
	ctx := t.Context()
	owned := account.meta.OrganizationID != cred.PlatformOwner
	conn, model, kind := account.meta.ConnectionID, change.Model, change.Ability
	allow := func(context.Context) bool { return true }
	ledger := func() string {
		var rows string
		require.NoError(t, db.Raw("SELECT jsonb_agg(i ORDER BY invocation_id)::text FROM ai_invocations i").Scan(&rows).Error)
		return rows
	}
	before, keys := ledger(), account.reads.Load()
	target, err := s.abilityTarget(ctx, op.Organization, conn, model, "", owned)
	require.NoError(t, err)
	list := func() []PendingAbilityPrice {
		if !owned {
			rows, err := s.List(ctx)
			require.NoError(t, err)
			require.Len(t, rows, 1)
			s.ProjectPendingAbilityPrices(ctx, op, rows)
			return rows[0].PendingAbilityPrices
		}
		connections, err := s.Management.RegisteredConnections(ctx, op.Organization)
		require.NoError(t, err)
		providers, err := s.OwnedTextProviders(ctx, op.Organization, connections)
		require.NoError(t, err)
		return providers[conn].PendingAbilityPrices
	}
	recoverPrice := func(a, version string, rev int64) string {
		status, err := s.RecoverAbilityPrice(ctx, op, conn, model, a, version, rev, owned, allow)
		require.NoError(t, err)
		return status
	}
	requests := 0
	online, revokeOnRead, revoked := false, false, false
	public := unifiedDirectoryRoundTrip(func(r *http.Request) (*http.Response, error) {
		requests++
		require.Equal(t, http.MethodGet, r.Method)
		require.Empty(t, r.Header.Get("Authorization"))
		require.Empty(t, r.Header.Get("X-Goog-Api-Key"))
		if !online {
			return nil, errors.New("offline")
		}
		if revokeOnRead {
			revoked = true
		}
		return docs.RoundTrip(r)
	})
	s.TextTests.rates = testrates.New(public)
	require.Equal(t, []PendingAbilityPrice{{Model: model, ModelVersion: target.version, Abilities: []string{kind}}}, list())
	_, err = s.RecoverAbilityPrice(ctx, op, conn, model, kind, target.version, target.meta.Revision, owned, func(context.Context) bool { return false })
	require.ErrorIs(t, err, ErrModelQueryForbidden)
	require.Equal(t, "changed", recoverPrice(kind, "other", target.meta.Revision))
	require.Equal(t, "changed", recoverPrice(kind, target.version, target.meta.Revision+1))
	other := "generation"
	if kind == other {
		other = "editing"
	}
	require.Equal(t, "changed", recoverPrice(other, target.version, target.meta.Revision))
	require.Zero(t, requests)
	require.Equal(t, "pending", recoverPrice(kind, target.version, target.meta.Revision))
	require.Positive(t, requests)
	detail := func() AccountAbility {
		view, err := s.AccountAbilities(ctx, op, conn, model, owned, allow)
		require.NoError(t, err)
		pos := slices.IndexFunc(view.Abilities, func(a AccountAbility) bool { return a.Ability == kind })
		require.NotEqual(t, -1, pos, "%+v", view)
		for i, row := range view.Abilities {
			if i != pos {
				require.False(t, row.PricePending || row.Verified)
			}
		}
		return view.Abilities[pos]
	}
	pending := detail()
	require.True(t, pending.PricePending)
	require.Equal(t, "price-missing", pending.Reason)
	require.False(t, pending.Verified)
	require.Empty(t, pending.Proof)
	if !owned {
		require.Equal(t, change.Organizations, pending.Organizations)
	}
	unavailable, err := s.admittedAbilities(ctx, s.PresetEnterpriseOrganization(), kind)
	require.NoError(t, err)
	require.Empty(t, unavailable)
	online, revokeOnRead = true, true
	_, err = s.RecoverAbilityPrice(ctx, op, conn, model, kind, target.version, target.meta.Revision, owned, func(context.Context) bool {
		return !revoked
	})
	require.ErrorIs(t, err, ErrModelQueryForbidden)
	require.NotEmpty(t, list())
	revokeOnRead, revoked = false, false
	// Also drop the anonymous sheet shared across abilities to simulate a restart.
	s.TextTests.rates = testrates.New(public)
	requests = 0
	require.Equal(t, "current", recoverPrice(kind, target.version, target.meta.Revision))
	require.Equal(t, map[string]int{"openai": 2, "bailian": 1, "google": 1}[target.meta.Provider], requests)
	require.Empty(t, list())
	requests = 0
	require.Equal(t, "current", recoverPrice(kind, target.version, target.meta.Revision))
	require.Equal(t, "changed", recoverPrice(other, target.version, target.meta.Revision))
	require.Zero(t, requests)
	current := detail()
	require.True(t, current.Verified)
	require.False(t, current.PricePending)
	require.Equal(t, change.ExpectedProof, current.Proof)
	require.Equal(t, pending.Organizations, current.Organizations)
	check, err := s.TestAccountAbility(ctx, op, conn, model, uuid.NewString(), kind, false, nil, allow, owned)
	require.NoError(t, err)
	require.Equal(t, "already-verified", check.Reason)
	require.Nil(t, check.Offer)
	if kind == "vision" {
		// Keep the same protocol and prices but omit the tested alias mapping.
		// A missing mapping must not issue a fresh offer or authorize use.
		snapshot := ""
		cards := 0
		s.TextTests.rates = testrates.New(unifiedDirectoryRoundTrip(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path == "/api/docs/models/future-text.md" {
				cards++
			}
			return visionDocuments(t, snapshot).RoundTrip(r)
		}))
		missing := detail()
		r, ok := s.TextTests.rates.CurrentAbility("openai", model, kind, time.Now())
		require.True(t, ok)
		require.Empty(t, r.Snapshot)
		require.Empty(t, r.ConfirmedSnapshot)
		check, err := s.TestAccountAbility(ctx, op, conn, model, uuid.NewString(), kind, false, nil, allow, owned)
		require.NoError(t, err)
		require.Nil(t, check.Offer)
		require.Equal(t, "already-verified", check.Reason)
		require.True(t, missing.PricePending)
		require.Equal(t, "price-missing", missing.Reason)
		require.False(t, missing.Verified)
		require.Empty(t, missing.Proof)
		require.Zero(t, missing.Input)
		require.Zero(t, missing.Output)
		if !owned {
			grant := change
			grant.ExpectedRevision = d.NoRevision
			grant.Organizations = []string{s.PresetEnterpriseOrganization()}
			require.ErrorIs(t, s.PublishAbility(ctx, op, conn, uuid.NewString(), grant, allow), d.ErrConflict)
		}
		require.Equal(t, []PendingAbilityPrice{{Model: model, ModelVersion: target.version, Abilities: []string{kind}}}, list())
		unavailable, err = s.admittedAbilities(ctx, s.PresetEnterpriseOrganization(), kind)
		require.NoError(t, err)
		require.Empty(t, unavailable)
		require.Equal(t, 1, cards, "normal reads still use the cache")
		require.Equal(t, "pending", recoverPrice(kind, target.version, target.meta.Revision))
		snapshot = "future-text-2026-01-01"
		require.Equal(t, "current", recoverPrice(kind, target.version, target.meta.Revision))
		require.Equal(t, change.ExpectedProof, detail().Proof)
		require.Empty(t, list())
		require.Equal(t, 3, cards, "recovery can confirm an omitted alias without waiting for expiry")
		s.TextTests.rates = testrates.New(visionDocuments(t, "future-text-2026-01-02"))
		require.Equal(t, "changed", recoverPrice(kind, target.version, target.meta.Revision))
		changed := detail()
		require.False(t, changed.PricePending || changed.Verified)
		require.Empty(t, list())
		manual, err := s.TestAccountAbility(ctx, op, conn, model, uuid.NewString(), kind, false, nil, allow, owned)
		require.NoError(t, err)
		require.NotNil(t, manual.Offer)
	}
	require.Equal(t, keys, account.reads.Load())
	require.Equal(t, before, ledger())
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
