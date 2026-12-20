//go:build integration

package routeconfiguration

import (
	"context"
	"github.com/google/uuid"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
	"github.com/stretchr/testify/require"
	"net/http"
	"testing"
	"time"
)

type mediaAccounts struct{ *ownedTestSecrets }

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
func TestAbilityAccountRoundTripPostgres(t *testing.T) {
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
		account := &scopedDirectoryAccount{reg: cred.Registration{OrganizationID: owner, ConnectionID: conn, Template: template, Name: "fixture", Revision: 1}, meta: m, key: "provider-test"}
		f := &mediaAccounts{&ownedTestSecrets{scopedDirectoryStore: scopedDirectoryStore{owner: account}}}
		ledger.SetUsageSettler(f)
		rev := d.Revision{ID: "model-v1", SchemaVersion: 1}
		if owned {
			rev.Scope = d.OwnedTextDraftScope(owner, conn, template)
			rev.Payload.EnterpriseBailianCatalogDrafts = &d.EnterpriseBailianCatalogDraftRecord{Drafts: d.EnterpriseBailianModelDrafts{ConnectionID: conn, Models: []d.EnterpriseBailianModelDraft{{Model: model, Version: rev.ID, CredentialRevision: 1}}}, LastMemberID: "member"}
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
		cfg := TextTestConfig{OwnedText: true, UnifiedText: true, EnterpriseRates: true, BailianEnterpriseText: true, OpenAIEnterpriseText: true, Version: "fixture", From: time.Now().Add(-time.Hour), Until: time.Now().Add(time.Hour), Source: testrates.SourceVersion, Operator: PlatformOpenAITextProbeOperator{"ops", project, "platform-user", "platform-member"}, Accounts: []TextTestAccount{{conn, "bailian", 1}}}
		op := cfg.Operator
		if owned {
			op = PlatformOpenAITextProbeOperator{org, project, "actor", "member"}
		}
		docs := unifiedDirectoryRoundTrip(func(r *http.Request) (*http.Response, error) {
			require.Empty(t, r.Header.Get("Authorization"))
			return ownedTestResponse("text/markdown", sheet), nil
		})
		calls := 0
		provider := unifiedDirectoryRoundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			require.Equal(t, "Bearer provider-test", r.Header.Get("Authorization"))
			require.Equal(t, "llm-fixture.cn-beijing.maas.aliyuncs.com", r.URL.Host)
			return ownedTestResponse("application/json", `{"output":{"choices":[{"finish_reason":"stop","message":{"role":"assistant","content":[{"image":"https://dashscope-result-sh.oss-cn-shanghai.aliyuncs.com/a.png"}]}}]},"usage":{"image_count":1,"width":1024,"height":1024},"request_id":"fixture"}`), nil
		})
		s.TextTests, e = NewTextTests(cfg, ledger, f, provider, docs)
		require.NoError(t, e)
		allow := func(context.Context) bool { return true }
		key := uuid.NewString()
		test := func(kind string, in *FixedMiniInput) (TextTestView, error) {
			return s.TestAccountAbility(ctx, op, conn, model, key, kind, false, in, allow, owned)
		}
		v, e := test("editing", nil)
		require.NoError(t, e)
		require.NotNil(t, v.Offer, "%+v", v)
		in := &FixedMiniInput{PlatformOpenAITextProbeInput: PlatformOpenAITextProbeInput{Model: model, ModelVersion: v.ModelVersion, CredentialRevision: 1, OfferID: v.Offer.ID}, QuoteToken: v.Offer.QuoteToken}
		require.Zero(t, calls)
		for i := 0; i < 2; i++ {
			v, e = test("editing", in)
			require.NoError(t, e)
			require.Equal(t, "verified", v.Status, "%+v", v)
			require.EqualValues(t, 320000, v.CostMicros)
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
		change := AbilityChange{ExpectedRevision: d.NoRevision, ExpectedCredentialRevision: 1, ExpectedModelVersion: rev.ID, ExpectedProof: view.Abilities[1].Proof, Model: model, Ability: "editing", Organizations: []string{org}}
		if !owned {
			rows, e := s.Catalog.ReadAbilityImages(ctx, org)
			require.NoError(t, e)
			require.Empty(t, rows)
			s.AbilityMaximumMicropoints = 0
			require.ErrorIs(t, s.PublishAbility(ctx, op, conn, uuid.NewString(), change, allow), d.ErrNeedsConfiguration)
			s.AbilityMaximumMicropoints = 70_000_000
			wrong := change
			wrong.Ability = "generation"
			require.Error(t, s.PublishAbility(ctx, op, conn, uuid.NewString(), wrong, allow))
			require.NoError(t, s.PublishAbility(ctx, op, conn, uuid.NewString(), change, allow))
		}
		rows, e := s.Catalog.ReadAbilityImages(ctx, org)
		require.NoError(t, e)
		require.Len(t, rows, 1)
		require.Equal(t, "editing", rows[0].Ability)
		other, e := s.Catalog.ReadAbilityImages(ctx, "another")
		require.NoError(t, e)
		require.Empty(t, other)
		if owned {
			require.Zero(t, rows[0].Profile.Points)
		} else {
			require.EqualValues(t, 32_000_000, rows[0].Profile.Points)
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
		require.Zero(t, f.charged.Load())
	}
}
