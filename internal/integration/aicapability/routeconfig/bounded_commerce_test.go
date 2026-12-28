package routeconfiguration

import (
	"crypto/sha256"
	"strings"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
	"github.com/stretchr/testify/require"
)

func TestBoundedCommerceQuoteSeparatesOwnersAndKeepsNativeCeiling(t *testing.T) {
	op := PlatformOpenAITextProbeOperator{"ops", "project", "operator", "member"}
	now := time.Now().UTC()
	p := &TextTests{ownedCommerceProject: op.Project, cfg: TextTestConfig{OwnedText: true, UnifiedText: true, EnterpriseRates: true, BailianEnterpriseText: true, Version: "test", Operator: op, From: now.Add(-time.Hour), Until: now.Add(time.Hour)}}
	for _, template := range append(providerpreset.Templates(), providerpreset.PlatformBailianTextSetup, providerpreset.PlatformGRSaiTextSetup) {
		t.Run(template, func(t *testing.T) {
			desc, preset := providerpreset.PlatformTextProfile(template)
			if template != providerpreset.PlatformBailianTextSetup && (!preset || !desc.SupportsBoundedCommerce()) {
				require.Empty(t, boundedCommerceProvider(template))
				return
			}
			m := credential.Metadata{OrganizationID: credential.PlatformOwner, ConnectionID: ai.ScopedCommandID("uc-", "owner", "ops", "actor", template), Account: "default", Provider: desc.BillingService, Channel: template, Region: desc.Region, BaseURL: desc.BaseURL(), Revision: 1, KeyPresent: true, Enabled: true}
			target := textTestTarget{source: "registered-text", model: "future-text", version: "reg", registration: 1, preset: preset, registeredScope: preset, ability: ai.CommerceActionTestAbilityV2}
			currency := desc.Currency
			if desc.Broker {
				target.model = "publisher/future-text"
			}
			if !preset {
				currency = "CNY"
				m.Provider, m.Region, m.BaseURL = "bailian", credential.BailianResponsesRegion, credential.EnterpriseBailianInferenceBase(credential.EnterpriseBailianCatalogBase("llm-fixture"))
				target.source = template
			}
			target.meta = m.WithIdentity()
			rate := testrates.Observation{Price: testrates.Price{Provider: m.Provider, Model: target.model, Input: 2000000, Output: 10000000}, EnterpriseMaxInput: 32768, Document: sha256.Sum256([]byte("synthetic")), Until: now.Add(time.Minute)}
			platform, why := p.quoteFor(target, "key", rate, op, false)
			require.Empty(t, why)
			require.Equal(t, currency, platform.currency)
			require.EqualValues(t, 6656, platform.worst)
			require.EqualValues(t, 2048, platform.input)
			require.EqualValues(t, 256, platform.output)
			company := target
			company.meta.OrganizationID = "acme"
			if !preset {
				company.meta.Channel = credential.EnterpriseBailianCatalog
				company.meta.BaseURL = credential.EnterpriseBailianCatalogBase("llm-fixture")
			}
			company.meta = company.meta.WithIdentity()
			company.source, company.registeredScope = company.meta.Channel, false
			other := op
			other.Organization = "acme"
			owned, why := p.quoteFor(company, "key", rate, other, true)
			require.Empty(t, why)
			if preset {
				require.Equal(t, platform.wire.Digest(), owned.wire.Digest())
			} else {
				// The same inference endpoint uses distinct registration templates.
				require.NotEqual(t, platform.wire.Digest(), owned.wire.Digest())
			}
			require.NotEqual(t, platform.id, owned.id)
			e := ownedTestEvidence(company, rate)
			require.True(t, e.CommerceCapacity.CurrentAt(now))
			require.Equal(t, target.model, e.Snapshot)
			require.Equal(t, ownedInferenceSHA(company.meta), e.InferenceSHA)
			_, why = p.quoteFor(company, "key", rate, op, false)
			require.NotEmpty(t, why)
			company.ability = ai.CommerceActionTestAbility
			_, why = p.quoteFor(company, "key", rate, other, true)
			require.NotEmpty(t, why)
			rate.Output = 300000000
			_, why = p.quoteFor(target, "key", rate, op, false)
			require.Equal(t, "over-limit", why)
			rate.Output, rate.EnterpriseMaxInput = 2000000, 2047
			_, why = p.quoteFor(target, "key", rate, op, false)
			require.NotEmpty(t, why)
		})
	}
}

func TestPlatformBailianCommerceInheritsDraftPriceAndOriginalChatLimits(t *testing.T) {
	c, store := setupTitleCatalog(t)
	const org = "org"
	now := c.now()
	account := store.accounts[credential.PlatformOwner]
	m := account.meta
	m.Provider, m.Channel, m.Region = "bailian", providerpreset.PlatformBailianTextSetup, credential.BailianResponsesRegion
	m.BaseURL = credential.EnterpriseBailianInferenceBase(credential.EnterpriseBailianCatalogBase("llm-fixture"))
	m = m.WithIdentity()
	account.meta, account.reg.Template = m, m.Channel
	conn := m.ConnectionID
	cfg := &c.Platform.TextTests.cfg
	cfg.UnifiedText, cfg.BailianEnterpriseText = true, true
	delete(store.heads, d.PlatformRegisteredTextScope(conn))
	model := d.PlatformTextModel{PlatformTextModelInput: d.PlatformTextModelInput{Model: "future-model", PriceID: "new-price", Organizations: []string{org}}, Version: "link", PublicationVersion: "grant"}
	store.put(d.PlatformChannelScope(conn), d.Payload{PlatformChannel: &d.PlatformChannel{ConnectionID: conn, TextModels: []d.PlatformTextModel{model}}})
	draft := &d.PlatformBailianChatDrafts{ConnectionID: conn, Models: []d.PlatformBailianChatDraft{{Model: model.Model, CredentialRevision: 1}}}
	draft.Models[0].Version = store.put(d.PlatformBailianChatDraftScope(conn), d.Payload{PlatformBailianChatDrafts: draft}).ID
	fx := store.heads[d.PlatformPricesScope()].Payload.PlatformPrices.FX[0]
	fx.Version = ""
	rates := ai.OfficialModelRates{InputText: 750000, OutputText: 4500000}
	price := d.PublishedModelPrice{ID: model.PriceID, PlatformConnectionID: conn, Provider: "qwen", Model: model.Model, Channel: m.Channel, Region: m.Region, ServiceType: "standard-sync", Currency: "CNY", UsageVersion: ai.ReferenceTextTotalsV1, Rates: rates, SourceURL: "https://help.aliyun.com/zh/model-studio/model-pricing.md", VerifiedAt: now, EffectiveFrom: now.Add(-time.Minute), EffectiveUntil: now.Add(time.Hour)}
	prices, err := d.FreezePlatformPrices(d.PlatformPricesInput{FX: []d.PublishedFXRate{fx}, Prices: []d.PublishedModelPrice{price}}, "published", nil, now)
	require.NoError(t, err)
	sha := strings.Repeat("a", 64)
	prices.Automatic = []d.AutomaticTextPrice{{ConnectionID: conn, Model: model.Model, ModelVersion: draft.Models[0].Version, CredentialRevision: 1, SourceDigest: sha, MaxInput: 65536, PriceID: model.PriceID, PriceVersion: prices.Prices[0].Version}}
	require.NoError(t, prices.Validate(now))
	store.put(d.PlatformPricesScope(), d.Payload{PlatformPrices: &prices})
	q, err := c.QualifyExplicitText(t.Context(), org, model.Reference(conn))
	require.NoError(t, err)
	require.True(t, q.Ready, q.Reason)
	require.Equal(t, prices.FX[0].Version, q.CommerceFXVersion)
	require.Equal(t, fx.CNYMicrosPerCurrencyUnit, q.CommerceFXMicros)
	require.NotEqual(t, q.Reference.Version, q.BoundEvidenceVersion)
	require.Equal(t, draft.Models[0].Version, q.BoundEvidenceVersion)
	require.True(t, q.TextProfiles[string(ai.OperationAIWorkbenchChatPlan)].PlatformBailianText())
	e := d.CommerceActionConfiguration{ConnectionID: conn, CredentialReference: m.Reference, CredentialRevision: 1, RegistrationRevision: 1, Model: model.Model, ModelVersion: draft.Models[0].Version, SchemaVersion: ai.CommerceDecisionSchemaV2, ReceiptProof: ai.ScopedCommandID("ability-", "fixture", credential.PlatformOwner, conn, "proof"), PriceMaxInput: 65536, InputMicros: rates.InputText, OutputMicros: rates.OutputText, Capacity: ai.NewBoundedCommerceCapacity(m.Provider, m.Channel, model.Model, m.EndpointDigest, m.EndpointDigest, "CNY", sha, 65536, now)}
	catalog := &platformActionCatalog{c, e, e}
	service := &d.SharedModelService{Catalog: catalog, Repository: store}
	scope := d.Scope{OrganizationID: org, Capability: d.SharedModelCapability}
	choice := *store.heads[scope].Payload.SharedModels
	choice.ModelPurposes = map[string]d.PurposeSelection{string(ai.OperationCommerceGoalDecision): {Reference: model.Reference(conn), Model: model.Model}}
	store.put(scope, d.Payload{SharedModels: &choice})
	route, _, err := service.CommerceDecisionRoute(t.Context(), org)
	require.NoError(t, err, route.Reason)
	require.True(t, route.Text.BoundedCommerceAction())
	require.Equal(t, q.CommerceFXMicros, route.Text.CommerceFXMicros)
	require.Equal(t, q.CommerceFXVersion, route.Text.CommerceFXVersion)
	require.Equal(t, q.TextPurposeSpendLimits[string(ai.OperationAIWorkbenchChatPlan)], route.Text.PlatformTextLimits)
	require.Equal(t, q.Price, route.Text.OfficialTariff)
	policy, err := (SharedTextReader{Service: service}).ReadPolicy(t.Context(), governed.RouteKey{OrganizationID: org, Operation: ai.OperationCommerceGoalDecision})
	require.NoError(t, err)
	require.Equal(t, credential.PlatformOwner, policy.CredentialOwner)
	require.Equal(t, org, policy.PlatformTextOrganization)
	require.Equal(t, route.Text.PlatformTextLimits, policy.TextPurposeSpendLimits)
	require.True(t, governed.ValidRouteProfile(policy.Profile, ai.OperationCommerceGoalDecision))
	catalog.receipt.ModelVersion, catalog.live.ModelVersion = model.Version, model.Version
	_, _, err = service.CommerceDecisionRoute(t.Context(), org)
	require.ErrorIs(t, err, d.ErrNeedsConfiguration, "price publication must not impersonate a draft")
}

func TestBoundedCommerceReplyAndRateMatchExactRegistration(t *testing.T) {
	now := time.Now().UTC()
	m := credential.Metadata{OrganizationID: "org-a", ConnectionID: ai.ScopedCommandID("uc-", "test", "org-a", "conn", "future"), Account: "default", Provider: "bailian", Channel: credential.EnterpriseBailianCatalog, Region: credential.BailianResponsesRegion, BaseURL: credential.EnterpriseBailianCatalogBase("llm-fixture"), Enabled: true, KeyPresent: true, Revision: 1}.WithIdentity()
	target := textTestTarget{meta: m, registration: 2, model: "future-model", version: "registered-v1", source: m.Channel}
	rate := testrates.Observation{Price: testrates.Price{Provider: m.Provider, Model: target.model, Input: 100000, Output: 200000}, EnterpriseMaxInput: 32768, Document: sha256.Sum256([]byte("synthetic")), Until: now.Add(-48 * time.Hour)}
	proof := ai.ScopedCommandID("ability-", "fixture", m.OrganizationID, m.ConnectionID, "proof")
	capacity := boundedCommerceTerms(m.Provider, m.Channel, target.model, m.EndpointDigest, ownedInferenceSHA(m), "CNY", rate)
	require.True(t, capacity.Bounded())
	require.False(t, capacity.CurrentAt(now))
	e := d.CommerceActionConfiguration{SchemaVersion: ai.CommerceDecisionSchemaV2, CredentialReference: m.Reference, ConnectionID: m.ConnectionID, CredentialRevision: m.Revision, RegistrationRevision: target.registration, Model: target.model, ModelVersion: target.version, PriceMaxInput: rate.EnterpriseMaxInput, InputMicros: rate.Input, OutputMicros: rate.Output, ReceiptProof: proof, Capacity: capacity}
	q := d.ModelQualification{Ready: true, OrganizationID: m.OrganizationID, Category: d.ModelCategoryText, Channel: m.Channel, Source: "enterprise", Model: target.model, ProfileVersion: target.version, BoundEvidenceVersion: proof, CommerceConfiguration: &e, Reference: d.CommerceActionReference(m.OrganizationID, m.ConnectionID, target.model, target.version, m.Reference, target.model)}
	profile, ok := ownedReplyProfile(t.Context(), target, q)
	require.True(t, ok)
	require.Equal(t, ai.ReferenceTextTotalsV1, profile.UsageMappingVersion)
	require.Equal(t, m.EndpointDigest, profile.EndpointIdentityDigest)
	require.Equal(t, target.model, profile.ModelID)
	require.Error(t, profile.Validate(), "a reply identity cannot run a model")
	for _, mutate := range []func(*d.CommerceActionConfiguration){
		func(a *d.CommerceActionConfiguration) { a.Capacity.InferenceDigest = ownedSourceDigest(rate) },
		func(a *d.CommerceActionConfiguration) { a.Capacity.EndpointDigest = ownedSourceDigest(rate) },
		func(a *d.CommerceActionConfiguration) { a.RegistrationRevision++ },
		func(a *d.CommerceActionConfiguration) { a.CredentialRevision++ },
		func(a *d.CommerceActionConfiguration) { a.ModelVersion += "2" },
	} {
		bad := e
		mutate(&bad)
		q.CommerceConfiguration = &bad
		_, ok = ownedReplyProfile(t.Context(), target, q)
		require.False(t, ok)
	}
	_, ok = projectCommerceFacts(e, rate, now)
	require.False(t, ok)
	rate.Until, rate.ValidBefore = now.Add(time.Minute), now.Add(5*time.Minute)
	rate.Input, rate.Cached = 120000, 30000
	live, ok := projectCommerceFacts(e, rate, now)
	require.True(t, ok)
	require.Equal(t, e.ReceiptProof, live.ReceiptProof)
	require.Equal(t, rate.Input, live.InputMicros)
	require.Zero(t, live.CachedMicros)
	require.Equal(t, rate.ValidBefore.Unix(), live.Capacity.ValidUntil)
	rate.Provider = "deepseek"
	_, ok = projectCommerceFacts(e, rate, now)
	require.False(t, ok, "same-named model in another provider book")
}
