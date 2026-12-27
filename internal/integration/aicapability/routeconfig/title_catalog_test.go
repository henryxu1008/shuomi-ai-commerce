package routeconfiguration

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/stretchr/testify/require"
)

// Only persistence and credential metadata are synthetic. The selection and
// execution read the same managed and platform catalogs.
type titleCatalogStore struct {
	*bailianVerificationFixture
	accounts scopedDirectoryStore
	owned    d.ManagedBinding
}

func (s *titleCatalogStore) Registrations(_ context.Context, org string) ([]cred.Registration, error) {
	return []cred.Registration{s.accounts[org].reg}, nil
}
func (s *titleCatalogStore) Registration(ctx context.Context, org, conn string) (cred.Registration, error) {
	return s.accounts.Registration(ctx, org, conn)
}
func (s *titleCatalogStore) Credential(ctx context.Context, org, conn string) (d.Credential, error) {
	m, err := s.accounts.Metadata(ctx, org, conn)
	return d.Credential{OrganizationID: org, ConnectionID: conn, Provider: m.Provider, Channel: m.Channel, Region: m.Region, EndpointDigest: m.EndpointDigest, Enabled: m.Enabled, KeyPresent: m.KeyPresent, Reference: m.Reference}, err
}
func (s *titleCatalogStore) ManagedBindings(context.Context, string) ([]d.ManagedBinding, error) {
	return []d.ManagedBinding{s.owned}, nil
}
func (s *titleCatalogStore) ManagedBinding(_ context.Context, org, id string) (d.ManagedBinding, error) {
	if org != s.owned.OrganizationID || id != s.owned.BindingID {
		return d.ManagedBinding{}, d.ErrNotFound
	}
	return s.owned, nil
}
func (s *titleCatalogStore) LockPlatformSelection(_ context.Context, id string) error {
	if id != s.accounts[cred.PlatformOwner].reg.ConnectionID {
		return d.ErrNotFound
	}
	return nil
}
func (s *titleCatalogStore) LockManagedSelection(ctx context.Context, org, id string) error {
	_, err := s.ManagedBinding(ctx, org, id)
	return err
}
func (s *titleCatalogStore) put(scope d.Scope, p d.Payload) d.Revision {
	r := d.Revision{ID: uuid.NewString(), Scope: scope, SchemaVersion: 1, Payload: p}
	s.heads[scope] = r
	return r
}
func (s *titleCatalogStore) Publish(_ context.Context, cmd d.Command, build func(d.CredentialReader, string) (d.Payload, error)) (d.Revision, error) {
	p, e := build(s, uuid.NewString())
	if e != nil {
		return d.Revision{}, e
	}
	return s.put(cmd.Scope, p), nil
}

func setupTitleCatalog(t *testing.T, additional ...d.PlatformTextModel) (*SharedCatalog, *titleCatalogStore) {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Second)
	const org = "org"
	var defs []Definition
	for _, spec := range []struct {
		op             ai.Operation
		prompt, schema string
	}{
		{ai.OperationAIWorkbenchChatPlan, "ai-workbench-chat-plan-v4", "ai-workbench-plan-decision-v1"},
		{ai.OperationProductContentDecision, "product-content-agent-v1", "product-content-action-v1"},
		{ai.OperationProductSelectionDecision, "product-selection-prompt-v1", "product-selection-action-v1"},
		{ai.OperationProductResearchDecision, "market-research-prompt-v1", "market-research-action-v1"},
	} {
		p := ai.ModelProfile{ClientName: "anchor-" + string(spec.op), ProviderID: "openai", ModelID: ai.SingleImageMiniModel, AdapterKind: "openai-compatible", AdapterPolicyVersion: ai.OpenAIMiniTextPolicy, UsageMappingVersion: "openai-text-v1", RoutingPolicyVersion: "route",
			PromptVersion: spec.prompt, OutputSchemaVersion: spec.schema, MaximumPromptTokens: 16384, MaximumCompletionTokens: 4096, MaximumInputBytes: 65536, MaximumOutputBytes: 16384, DeadlineBound: 30 * time.Second}
		if spec.op == ai.OperationProductResearchDecision || spec.op == ai.OperationProductSelectionDecision {
			p.BillingMode, p.AdapterPolicyVersion = ai.ModelUsageOnly, governed.OwnedDecisionPolicy
		} else {
			p.Currency, p.CostPricingVersion, p.InputMicrosPerMillion, p.OutputMicrosPerMillion = "USD", "mini", 750000, 4500000
		}
		defs = append(defs, Definition{Scope: d.Scope{OrganizationID: org, Capability: string(spec.op)}, Text: &governed.RoutePolicy{Profile: p, AdmittedEndpointIdentityDigest: governed.EndpointIdentityDigest(cred.OfficialOpenAIBaseURL)}, MaximumCostMicros: 61440})
	}
	anchors, err := NewCatalog(defs)
	require.NoError(t, err)
	accounts := scopedDirectoryStore{}
	for _, owner := range []string{org, cred.PlatformOwner} {
		id := ai.ScopedCommandID("uc-", "title-account", owner, "actor", "fixture")
		accounts[owner] = &scopedDirectoryAccount{reg: cred.Registration{OrganizationID: owner, ConnectionID: id, Name: owner, Template: cred.OfficialMiniTemplate, Revision: 1}, meta: (cred.Metadata{OrganizationID: owner, ConnectionID: id, Provider: "openai", Channel: cred.OfficialOpenAIChannel, BaseURL: cred.OfficialOpenAIBaseURL, Region: "global", Account: "default", Enabled: true, KeyPresent: true, Revision: 1}).WithIdentity()}
	}
	owned := d.ManagedBinding{OrganizationID: org, ConnectionID: accounts[org].reg.ConnectionID, Template: cred.OfficialMiniTemplate, BindingID: ai.ScopedCommandID("um-", "title-model", org, "actor", "fixture"), Enabled: true}
	store := &titleCatalogStore{bailianVerificationFixture: &bailianVerificationFixture{heads: map[d.Scope]d.Revision{}}, accounts: accounts, owned: owned}
	conn := accounts[cred.PlatformOwner].reg.ConnectionID
	fixed := d.PlatformChannel{ConnectionID: conn, PriceID: "mini", Organizations: []string{org}}
	extra := d.PlatformTextModel{PlatformTextModelInput: d.PlatformTextModelInput{Model: "future-model", PriceID: "extra", Organizations: []string{org}}, Version: "extra-v1", PublicationVersion: "pub-v1"}
	store.put(d.PlatformChannelScope(conn), d.Payload{PlatformChannel: &fixed})
	store.put(d.PlatformRegisteredTextScope(conn), d.Payload{PlatformChannel: &d.PlatformChannel{ConnectionID: conn, TextModels: append([]d.PlatformTextModel{extra}, additional...)}, PlatformRegisteredTextCredentialRevision: 1})
	input := d.PlatformPricesInput{FX: []d.PublishedFXRate{{Currency: "USD", CNYMicrosPerCurrencyUnit: 6706000, SourceURL: "https://www.chinamoney.com.cn/", RateDate: now.Format("2006-01-02"), VerifiedAt: now, EffectiveFrom: now.Add(-time.Minute), EffectiveUntil: now.Add(time.Hour)}}}
	models := map[string]string{"mini": ai.SingleImageMiniModel, "extra": extra.Model}
	for _, m := range additional {
		models[m.PriceID] = m.Model
	}
	for id, model := range models {
		input.Prices = append(input.Prices, d.PublishedModelPrice{ID: id, PlatformConnectionID: conn, Provider: "openai", Model: model, Channel: cred.OfficialOpenAIChannel, Region: "global", ServiceType: "standard-sync", Currency: "USD", UsageVersion: "openai-text-v1", Rates: ai.OfficialModelRates{InputText: 750000, CachedInputText: 75000, OutputText: 4500000}, SourceURL: "https://developers.openai.com/api/docs/pricing", VerifiedAt: now, EffectiveFrom: now.Add(-time.Minute), EffectiveUntil: now.Add(time.Hour)})
	}
	prices, err := d.FreezePlatformPrices(input, "published", nil, now)
	require.NoError(t, err)
	for _, line := range prices.Prices {
		if line.ID != "mini" {
			var version string
			for _, m := range append([]d.PlatformTextModel{extra}, additional...) {
				if m.PriceID == line.ID {
					version = m.Version
				}
			}
			prices.Automatic = append(prices.Automatic, d.AutomaticTextPrice{ConnectionID: conn, Model: line.Model, ModelVersion: version, CredentialRevision: 1, SourceDigest: strings.Repeat("a", 64), MaxInput: 272000, PriceID: line.ID, PriceVersion: line.Version, OpenAIProtocol: ai.PlatformOpenAITextPolicy})
		}
	}
	require.NoError(t, prices.Validate(now))
	store.put(d.PlatformPricesScope(), d.Payload{PlatformPrices: &prices})
	store.put(d.Scope{OrganizationID: org, Capability: d.SharedModelCapability}, d.Payload{SharedModels: &d.SharedModelSelection{SchemaVersion: 2, UnitVersion: ai.AIPointMicrounitV1, Text: owned.Reference()}})
	c := &SharedCatalog{ExplicitTitleOrganizations: []string{org}, TitleCurrency: "USD", TitleMaximumTokens: 40960, TitleMaximumCostMicros: 61440,
		Catalog: anchors, Credentials: store, Managed: &ManagedDefinitions{Catalog: anchors, Bindings: store, Metadata: accounts, Registrations: store},
		PurposeEnabled: func(o string, _ ai.Operation) bool { return o == org }, Prices: &d.PlatformPricesService{Repository: store}, Now: func() time.Time { return now }}
	c.Platform = &PlatformChannels{Catalog: c, Reader: store, FixedMiniPurposes: &FixedMiniPurposes{org, conn, 1, "mini"}, TextTests: &TextTests{cfg: TextTestConfig{OpenAIEnterpriseText: true, EnterpriseRates: true, Accounts: []TextTestAccount{{conn, "openai", 1}}, From: now.Add(-time.Hour), Until: now.Add(24 * time.Hour)}}}
	return c, store
}

func TestTitleCatalogSelectionAndLivePolicy(t *testing.T) {
	c, store := setupTitleCatalog(t)
	ctx, now := t.Context(), c.now()
	const org = "org"
	const title = d.ProductTitlePurpose
	accounts, owned := store.accounts, store.owned
	conn := accounts[cred.PlatformOwner].reg.ConnectionID
	fixed := store.heads[d.PlatformChannelScope(conn)].Payload.PlatformChannel
	extra := store.heads[d.PlatformRegisteredTextScope(conn)].Payload.PlatformChannel.TextModels[0]
	prices := store.heads[d.PlatformPricesScope()].Payload.PlatformPrices
	svc := &d.SharedModelService{Catalog: c, Repository: store}
	reader := SharedTextReader{Service: svc}
	read := func() governed.RoutePolicy {
		t.Helper()
		p, e := reader.ReadPolicy(ctx, governed.RouteKey{OrganizationID: org, Operation: ai.OperationProductAgentDecision})
		require.NoError(t, e)
		return p
	}
	content := func(purpose string) governed.RoutePolicy {
		t.Helper()
		p, e := reader.ReadPolicy(ctx, governed.RouteKey{OrganizationID: org, Operation: ai.OperationProductContentDecision, ModelPurpose: purpose})
		require.NoError(t, e)
		return p
	}
	proof, ok := c.Platform.enterpriseTextPurposes(ctx, org, conn, extra)
	require.True(t, ok)
	require.Equal(t, extra.Model, proof.Model)
	require.True(t, proof.PlainChatReady)
	require.Equal(t, []ai.Operation{ai.OperationAIWorkbenchChatPlan, ai.OperationProductContentDecision}, proof.Purposes)
	_, ok = c.Platform.enterpriseTextPurposes(ctx, "other", conn, extra)
	require.False(t, ok)
	unverified := extra
	unverified.Model = "another-model"
	_, ok = c.Platform.enterpriseTextPurposes(ctx, org, conn, unverified)
	require.False(t, ok)
	original := read()
	originalCopy, combined := content(ai.ContentTitle), content(ai.ContentCombined)
	require.Equal(t, owned.BindingID, originalCopy.Profile.ClientName)
	require.Equal(t, owned.BindingID, combined.Profile.ClientName)
	require.Equal(t, ai.ModelUsageOnly, original.Profile.BillingMode)
	require.True(t, original.Profile.IsSharedProductTitle())
	allow := func(context.Context) error { return nil }
	for _, ref := range []d.ModelBindingReference{owned.Reference(), fixed.Reference(), extra.Reference(conn)} {
		v, e := svc.ModelPurposes(ctx, org, title)
		require.NoError(t, e)
		require.Len(t, v.Options, 3)
		var quote string
		for _, opt := range v.Options {
			if opt.Reference == ref {
				quote = opt.Quote
			}
		}
		require.NotEmpty(t, quote)
		c.TitleMaximumTokens--
		_, e = svc.ChooseModelPurpose(ctx, org, "actor", uuid.NewString(), d.ModelPurposeInput{ExpectedRevision: v.Revision, Purpose: title, Reference: &ref, Quote: quote}, allow)
		require.ErrorIs(t, e, d.ErrConflict)
		c.TitleMaximumTokens++
		rev, e := svc.ChooseModelPurpose(ctx, org, "actor", uuid.NewString(), d.ModelPurposeInput{ExpectedRevision: v.Revision, Purpose: title, Reference: &ref, Quote: quote}, allow)
		require.NoError(t, e)
		p := read()
		require.Equal(t, ref.ID, p.Profile.ClientName)
		require.True(t, p.Profile.IsSharedProductTitle())
		copyTitle := content(ai.ContentTitle)
		require.Equal(t, ref.ID, copyTitle.Profile.ClientName)
		require.Equal(t, p.Profile.ConnectionID, copyTitle.Profile.ConnectionID)
		require.Equal(t, p.Profile.ModelID, copyTitle.Profile.ModelID)
		require.Equal(t, p.Profile.BillingMode, copyTitle.Profile.BillingMode)
		require.Equal(t, p.CredentialOwner, copyTitle.CredentialOwner)
		require.True(t, governed.ValidRouteProfile(copyTitle.Profile, ai.OperationProductContentDecision))
		require.NotEqual(t, p.Profile.PromptVersion, copyTitle.Profile.PromptVersion)
		require.NotEqual(t, p.Profile.OutputSchemaVersion, copyTitle.Profile.OutputSchemaVersion)
		require.Equal(t, combined, content(ai.ContentCombined))
		require.Equal(t, owned.Reference(), rev.Payload.SharedModels.Text)
		require.Len(t, rev.Payload.SharedModels.ModelPurposes, 1)
		require.Equal(t, ref, rev.Payload.SharedModels.ModelPurposes[title].Reference)
		// Losing the processing budget blocks just that consumer. The editor
		// cannot offer this as a ready pair or silently reset the choice.
		budget := c.TitleMaximumTokens
		c.TitleMaximumTokens = 1
		require.Empty(t, read().Profile.ClientName)
		require.Equal(t, copyTitle, content(ai.ContentTitle))
		unavailable, err := svc.ModelPurposes(ctx, org, title)
		require.NoError(t, err)
		require.Empty(t, unavailable.Options)
		require.Len(t, unavailable.Rows, 1)
		require.True(t, unavailable.Rows[0].Specified)
		require.NotNil(t, unavailable.Rows[0].Current)
		require.False(t, unavailable.Rows[0].Current.Ready)
		c.TitleMaximumTokens = budget
		if ref == owned.Reference() {
			require.Equal(t, original, p)
			enabled := c.PurposeEnabled
			c.PurposeEnabled = func(o string, op ai.Operation) bool {
				return enabled(o, op) && op != ai.OperationProductContentDecision
			}
			_, _, err = svc.ReadModelPurpose(ctx, org, ai.OperationProductContentDecision, ai.ContentTitle)
			require.ErrorIs(t, err, d.ErrNeedsConfiguration, "a saved title choice cannot enable a closed content consumer")
			_, err = d.ReadEnterprisePurposeChoice(ctx, store, c, org, ai.ContentTitle)
			require.ErrorIs(t, err, d.ErrNeedsConfiguration)
			c.PurposeEnabled = func(o string, op ai.Operation) bool {
				return enabled(o, op) && op != ai.OperationProductAgentDecision
			}
			require.Empty(t, read().Profile.ClientName)
			require.Equal(t, copyTitle, content(ai.ContentTitle))
			remaining, err := d.ReadEnterprisePurposeChoice(ctx, store, c, org, ai.ContentTitle)
			require.NoError(t, err)
			require.Equal(t, ref, remaining)
			c.PurposeEnabled = enabled
			m := accounts[org].meta
			accounts[org].meta.Revision++
			accounts[org].meta = accounts[org].meta.WithIdentity()
			require.NotEqual(t, p.Profile.RoutingPolicyVersion, read().Profile.RoutingPolicyVersion)
			accounts[org].meta = m
		} else {
			require.Equal(t, ai.ModelPlatformPoints, p.Profile.BillingMode)
			require.Equal(t, cred.PlatformOwner, p.CredentialOwner)
			_, e = c.QualifyTitle(ctx, "other-org", ref, true)
			require.ErrorIs(t, e, d.ErrNeedsConfiguration)
			global, e := c.QualifyModel(ctx, org, d.ModelCategoryText, ref)
			require.NoError(t, e)
			require.False(t, global.Ready)
			if ref == fixed.Reference() {
				fixed.Organizations = nil
				require.Empty(t, read().Profile.ClientName)
				fixed.Organizations = []string{org}
			} else {
				require.Equal(t, org, p.PlatformTextOrganization)
				prices.Automatic[0].CredentialRevision++
				require.Empty(t, read().Profile.ClientName)
				prices.Automatic[0].CredentialRevision--
			}
			accounts[cred.PlatformOwner].meta.Enabled = false
			require.Empty(t, read().Profile.ClientName)
			accounts[cred.PlatformOwner].meta.Enabled = true
			c.Now = func() time.Time { return now.Add(2 * time.Hour) }
			require.Empty(t, read().Profile.ClientName)
			c.Now = func() time.Time { return now }
		}
		_, e = svc.ChooseModelPurpose(ctx, org, "actor", uuid.NewString(), d.ModelPurposeInput{ExpectedRevision: rev.ID, Purpose: title, Clear: true}, allow)
		require.NoError(t, e)
		require.Equal(t, original, read())
		require.Equal(t, originalCopy, content(ai.ContentTitle))
		require.Equal(t, combined, content(ai.ContentCombined))
	}
	require.Zero(t, accounts[org].reads.Load())
	require.Zero(t, accounts[cred.PlatformOwner].reads.Load())
}
