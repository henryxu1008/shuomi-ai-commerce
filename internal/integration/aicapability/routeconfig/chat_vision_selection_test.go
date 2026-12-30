package routeconfiguration

import (
	"context"
	"strings"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
	"github.com/stretchr/testify/require"
)

func TestChatVisionQualificationBindsScopeAndPayer(t *testing.T) {
	now := time.Now()
	fx := []d.PublishedFXRate{{Currency: "USD", CNYMicrosPerCurrencyUnit: 7000000, Version: "v1", EffectiveFrom: now.Add(-time.Hour), EffectiveUntil: now.Add(time.Hour)}}
	anchor := Definition{Scope: d.Scope{OrganizationID: "org", Capability: string(ai.OperationAIWorkbenchChatPlan)}, Text: &governed.RoutePolicy{Profile: ai.ModelProfile{MaximumPromptTokens: 16384, MaximumCompletionTokens: 4096, DeadlineBound: time.Minute, Currency: "USD"}}, MaximumCostMicros: 50000, MaximumMicropoints: 30000000}
	a := admittedAbility{Owner: cred.PlatformOwner, Proof: "test-proof", Version: "rev", Rate: testrates.Observation{Price: testrates.Price{Provider: "openai", Model: "future", Snapshot: "future-date", Input: 750000, Output: 4500000, Cached: 75000}, EnterpriseMaxInput: 8000}, Target: textTestTarget{ability: "vision", model: "future", meta: cred.Metadata{Provider: "openai", Channel: cred.OfficialOpenAIChannel, Region: "global", BaseURL: cred.OfficialOpenAIBaseURL, OrganizationID: cred.PlatformOwner, ConnectionID: ai.ScopedCommandID("uc-", "managed", "org", "a", "c"), Reference: "channel-credential-v1:test", EndpointDigest: governed.EndpointIdentityDigest(cred.OfficialOpenAIBaseURL)}}}
	a.Target.meta.Enabled, a.Target.meta.KeyPresent, a.Target.meta.Revision, a.Target.meta.Account = true, true, 1, "default"
	a.Target.meta = a.Target.meta.WithIdentity()
	noSeparateLimit := anchor
	noSeparateLimit.MaximumMicropoints = 0
	require.True(t, a.chatVision("org", noSeparateLimit, fx, now).Ready)
	noSeparateLimit.MaximumCostMicros = 0
	require.False(t, a.chatVision("org", noSeparateLimit, fx, now).Ready)
	q := a.chatVision("org", anchor, fx, now)
	require.True(t, q.Ready, q.Reason)
	require.Equal(t, int64(8000), q.Text.MaximumPromptTokens)
	require.Equal(t, anchor.MaximumMicropoints, q.TextPurposeSpendLimits[string(ai.OperationAIWorkbenchChatImages)].MaximumMicropoints)
	require.True(t, governed.ValidRouteProfile(*q.Text, ai.OperationAIWorkbenchChatImages))
	require.False(t, governed.ValidRouteProfile(*q.Text, ai.OperationOwnProductIntake))
	require.False(t, a.chatVision("other", anchor, fx, now).Ready)
	require.False(t, a.chatVision("org", anchor, nil, now).Ready)
	verifyVisionSelection(t, q, a.Target.meta)
	tooSmall := a
	tooSmall.Rate.EnterpriseMaxInput = 4096
	require.False(t, tooSmall.chatVision("org", anchor, fx, now).Ready)
	tooSmall = a
	tooSmall.Rate.Input = 10000000
	require.False(t, tooSmall.chatVision("org", anchor, fx, now).Ready)
	for _, op := range []ai.Operation{ai.OperationProductImageAnalysis, ai.OperationOwnProductIntake} {
		product := anchor
		product.Scope.Capability = string(op)
		product.Text = &governed.RoutePolicy{Profile: anchor.Text.Profile}
		shape := &product.Text.Profile
		shape.Currency = "CNY"
		shape.MaximumInputBytes = 1 << 20
		shape.MaximumOutputBytes = 1 << 16
		shape.PromptVersion, shape.OutputSchemaVersion = ai.ImageAnalysisPrompt, ai.ImageAnalysisResult
		if op == ai.OperationOwnProductIntake {
			shape.PromptVersion, shape.OutputSchemaVersion = ai.OwnIntakeImagePrompt, ai.OwnIntakeImageResult
		}
		product.MaximumCostMicros = 300000
		selection := a.productVision("org", product, fx, now)
		require.True(t, selection.Ready, selection.Reason)
		require.Equal(t, q.Reference, selection.Reference)
		require.True(t, governed.ValidRouteProfile(*selection.Text, op))
		require.False(t, governed.ValidRouteProfile(*selection.Text, ai.OperationAIWorkbenchChatImages))
		combined := a.visionChoice("org", []Definition{anchor, product}, fx, now)
		require.Len(t, combined.TextProfiles, 2)
		verifyVisionPurposeProjection(t, combined, op)
		product.MaximumMicropoints = 0
		automatic := a.productVision("org", product, fx, now)
		require.True(t, automatic.Ready, automatic.Reason)
		require.Positive(t, automatic.TextPurposeSpendLimits[string(op)].MaximumMicropoints)
		require.LessOrEqual(t, automatic.TextPurposeSpendLimits[string(op)].MaximumMicropoints, int64(ai.ProductVisionMaxMicropoints))
		product.MaximumMicropoints = -1
		require.False(t, a.productVision("org", product, fx, now).Ready)
		product.MaximumMicropoints = 1
		require.False(t, a.productVision("org", product, fx, now).Ready)
	}
	a.Owner, a.Target.meta.OrganizationID = "org", "org"
	a.Target.meta = a.Target.meta.WithIdentity()
	owned := a.chatVision("org", anchor, fx, now)
	require.True(t, owned.Ready, owned.Reason)
	require.NotEqual(t, q.Reference, owned.Reference)
	require.Equal(t, ai.ModelUsageOnly, owned.Text.BillingMode)
	require.Zero(t, owned.Price)
	require.Zero(t, owned.TextPurposeSpendLimits)
	verifyVisionSelection(t, owned, a.Target.meta)
	verifyOwnedProductVision(t, a, anchor, fx, now)
	// Maximum context is not a mandatory minimum spend. An expensive
	// account can serve a small photo when the whole envelope fits.
	costly := a
	costly.Rate.Input, costly.Rate.Output, costly.Rate.EnterpriseMaxInput = 10000000, 50000000, 16384
	fitted := costly.chatVision("org", anchor, fx, now)
	require.False(t, fitted.Ready, "insufficient budget for a complete, small image question")
	usable := anchor
	usable.MaximumCostMicros = 61440
	require.False(t, costly.chatVision("org", usable, fx, now).Ready, "independent points limit still applies")
	usable.MaximumMicropoints = 0 // amount-only Chat policy, as on deployments without a separate purpose cap
	fitted = costly.chatVision("org", usable, fx, now)
	require.True(t, fitted.Ready)
	verifyFitsRealQuestion(t, *fitted.Text)
	require.Equal(t, ai.SharedChatVisionMinimumPrompt, fitted.Text.MaximumPromptTokens)
	require.LessOrEqual(t, fitted.Text.MaximumPromptTokens*10+fitted.Text.MaximumCompletionTokens*50, usable.MaximumCostMicros)
	tight := anchor
	tight.MaximumCostMicros = 30000
	require.False(t, costly.chatVision("org", tight, fx, now).Ready)
	for _, owner := range []string{cred.PlatformOwner, "org"} {
		a.Owner = owner
		a.Rate.Price = testrates.Price{Provider: "bailian", Model: "future", Input: 750000, Output: 4500000}
		m := &a.Target.meta
		m.OrganizationID, m.Provider, m.Channel, m.Region, m.BaseURL = owner, "bailian", cred.EnterpriseBailianCatalog, "cn-beijing", cred.EnterpriseBailianCatalogBase("llm-fixture")
		if owner == cred.PlatformOwner {
			m.Channel, m.BaseURL = providerpreset.PlatformBailianTextSetup, cred.EnterpriseBailianInferenceBase(m.BaseURL)
		}
		*m = m.WithIdentity()
		ba := a.chatVision("org", anchor, fx, now)
		require.True(t, ba.Ready, ba.Reason)
		verifyVisionSelection(t, ba, *m)
		if owner == "org" {
			verifyOwnedProductVision(t, a, anchor, fx, now)
		}
	}
	a.Target.ability = "editing"
	require.False(t, a.chatVision("org", anchor, fx, now).Ready)
}

type visionSelectionFixture struct {
	*SharedCatalog
	current []d.ModelQualification
}

func (f *visionSelectionFixture) ModelOperations(org string) []ai.Operation {
	if org == "org" {
		return []ai.Operation{ai.OperationAIWorkbenchChatImages, ai.OperationOwnProductIntake}
	}
	return nil
}
func (f *visionSelectionFixture) Options(context.Context, string) ([]d.ModelOption, error) {
	return nil, nil
}
func (f *visionSelectionFixture) VisionChoices(_ context.Context, org, _ string, _ bool) ([]d.ModelQualification, error) {
	if org != "org" {
		return nil, nil
	}
	return f.current, nil
}
func (s *titleCatalogStore) LockRegisteredChatCredential(ctx context.Context, org, conn string) (cred.Registration, cred.Metadata, error) {
	m, e := s.accounts.Metadata(ctx, org, conn)
	if e != nil {
		return cred.Registration{}, cred.Metadata{}, e
	}
	return s.accounts[org].reg, m, nil
}

type visionSecrets struct{ scopedDirectoryStore }

func (f visionSecrets) ResolveOwnedText(ctx context.Context, m cred.Metadata) (cred.Secret, error) {
	return f.Resolve(ctx, m.OrganizationID, m.ConnectionID, m.Reference)
}
func (f visionSecrets) ResolvePlatformBailianText(ctx context.Context, conn, ref string) (cred.Secret, error) {
	return f.Resolve(ctx, cred.PlatformOwner, conn, ref)
}
func verifyVisionSelection(t *testing.T, q d.ModelQualification, m cred.Metadata) {
	t.Helper()
	ctx := t.Context()
	acct := &scopedDirectoryAccount{meta: m, reg: cred.Registration{OrganizationID: m.OrganizationID, ConnectionID: m.ConnectionID, Name: "account", Template: cred.OfficialMiniTemplate, Revision: 1}, key: "synthetic-only"}
	if m.Provider == "bailian" {
		acct.reg.Template = m.Channel
	}
	s := &titleCatalogStore{bailianVerificationFixture: &bailianVerificationFixture{heads: map[d.Scope]d.Revision{}}, accounts: scopedDirectoryStore{m.OrganizationID: acct}}
	c := &visionSelectionFixture{SharedCatalog: &SharedCatalog{}, current: []d.ModelQualification{q}}
	svc := &d.SharedModelService{Catalog: c, Repository: s}
	input := ai.TextInputIdentity{OrganizationID: "org", Operation: ai.OperationAIWorkbenchChatImages}
	resolver, e := governed.NewManagedOrganizationRouteResolver(visionSecrets{s.accounts}, SharedTextReader{Service: svc})
	require.NoError(t, e)
	resolver = resolver.WithPlainReplyMetadata(s.accounts)
	_, e = resolver.Resolve(ctx, input)
	require.Error(t, e)
	v, e := svc.ModelPurposes(ctx, "org", string(input.Operation))
	require.NoError(t, e)
	require.Len(t, v.Options, 1)
	cmd := d.ModelPurposeInput{ExpectedRevision: v.Revision, Reference: &v.Options[0].Reference, Quote: v.Options[0].Quote, Purpose: string(input.Operation)}
	allow := func(context.Context) error { return nil }
	bad := cmd
	bad.Purpose = string(ai.OperationOwnProductIntake)
	_, e = svc.ChooseModelPurpose(ctx, "org", "actor", "swap", bad, allow)
	require.Error(t, e)
	_, e = svc.ChooseModelPurpose(ctx, "org", "actor", "choose", cmd, allow)
	require.NoError(t, e)
	route, e := resolver.Resolve(ctx, input)
	require.NoError(t, e)
	require.Equal(t, q.CredentialOwner, route.CredentialOwner)
	require.Equal(t, q.Model, route.Profile.ModelID)
	require.Equal(t, q.Price, route.Profile.OfficialTariff)
	if m.Channel == cred.EnterpriseBailianCatalog {
		require.Equal(t, cred.EnterpriseBailianInferenceBase(m.BaseURL), route.Endpoint)
	} else {
		require.Equal(t, m.BaseURL, route.Endpoint)
	}
	c.current = nil
	_, e = resolver.Resolve(ctx, input)
	require.Error(t, e)
	require.Equal(t, int32(1), acct.reads.Load())
	verifyVisionDefault(t, s, c, q)

}

func verifyVisionDefault(t *testing.T, s *titleCatalogStore, c *visionSelectionFixture, q d.ModelQualification) {
	ctx := t.Context()
	s.heads = map[d.Scope]d.Revision{}
	svc := &d.SharedModelService{Catalog: c, Repository: s, PurposeSelectionOnly: true}
	cmd := d.SharedModelInput{ExpectedRevision: d.NoRevision, Selection: d.SharedModelSelection{SchemaVersion: 2, UnitVersion: ai.AIPointMicrounitV1, Multimodal: q.Reference}}
	c.current = []d.ModelQualification{q}
	options, e := svc.Options(ctx, "org")
	require.NoError(t, e)
	require.Len(t, options, 1)
	require.NotEmpty(t, options[0].Quote)
	require.Equal(t, q.Source, options[0].Source)
	cmd.VisionQuote = options[0].Quote
	staleQuote := cmd
	staleQuote.VisionQuote = "wrong"
	_, e = svc.Publish(ctx, "org", "actor", "wrong", staleQuote)
	require.ErrorIs(t, e, d.ErrConflict)
	require.Empty(t, s.heads)
	preview, e := svc.Preview(ctx, "org", cmd.Selection)
	require.NoError(t, e)
	require.Len(t, preview.Models, 1)
	require.True(t, preview.Models[0].Ready)
	stale := q
	stale.Ready = false
	stale.Reason = "COST_BOUND_MISSING"
	c.current = []d.ModelQualification{stale}
	_, e = svc.Publish(ctx, "org", "actor", "stale", cmd)
	require.ErrorIs(t, e, d.ErrConflict)
	require.Empty(t, s.heads)
	c.current = []d.ModelQualification{q}
	_, e = svc.Publish(ctx, "org", "actor", "save", cmd)
	require.NoError(t, e)
	actual, _, e := svc.ReadModelPurpose(ctx, "org", ai.OperationAIWorkbenchChatImages, "")
	require.NoError(t, e)
	require.Equal(t, q.Reference, actual.Reference)
	_, _, e = svc.ReadModelPurpose(ctx, "org", ai.OperationOwnProductIntake, "")
	require.Error(t, e)
	c.current = nil
	_, _, e = svc.ReadModelPurpose(ctx, "org", ai.OperationAIWorkbenchChatImages, "")
	require.Error(t, e)
}

func TestVisionDefaultUsesOriginalChatCeilings(t *testing.T) {
	c, _ := setupTitleCatalog(t)
	c.Platform.TextTests.cfg.UnifiedText = true
	const org = "org"
	anchor, ok := c.chatVisionAnchor(org)
	require.True(t, ok)
	require.Zero(t, anchor.MaximumMicropoints)
	require.Positive(t, anchor.MaximumCostMicros)
	require.Contains(t, c.ModelOperations(org), ai.OperationAIWorkbenchChatImages)
	c.PurposeEnabled = func(_ string, op ai.Operation) bool { return op != ai.OperationAIWorkbenchChatImages }
	require.NotContains(t, c.ModelOperations(org), ai.OperationAIWorkbenchChatImages)
	require.NotContains(t, c.ModelOperations("different"), ai.OperationAIWorkbenchChatImages)
}

func TestVisionDefaultProviderMatrix(t *testing.T) {
	now := time.Now()
	fx := []d.PublishedFXRate{{Currency: "USD", CNYMicrosPerCurrencyUnit: 7000000, Version: "v1", EffectiveFrom: now.Add(-time.Hour), EffectiveUntil: now.Add(time.Hour)}}
	anchor := Definition{Scope: d.Scope{OrganizationID: "org", Capability: string(ai.OperationAIWorkbenchChatPlan)}, Text: &governed.RoutePolicy{Profile: ai.ModelProfile{MaximumPromptTokens: 8000, MaximumCompletionTokens: 4096, DeadlineBound: time.Minute, Currency: "USD"}}, MaximumCostMicros: 50000}
	for _, channel := range []string{"google-gemini-content-v1", "anthropic-official-messages-v1", "ark-beijing-chat-v1", "moonshot-cn-chat-v1", "zhipu-cn-chat-v1", "minimax-cn-chat-v1", "openrouter-chat-v1", "deepseek-official-chat-v1"} {
		t.Run(channel, func(t *testing.T) {
			desc, ok := providerpreset.PlatformTextProfile(channel)
			require.True(t, ok)
			for _, owner := range []string{cred.PlatformOwner, "org"} {
				model := "future-model"
				if desc.BillingService == "openrouter" {
					model = "anthropic/claude-fixture"
				}
				m := cred.Metadata{Provider: desc.BillingService, Channel: channel, Region: desc.Region, BaseURL: desc.BaseURL(), OrganizationID: owner, ConnectionID: ai.ScopedCommandID("uc-", "managed", owner, channel, "account"), Enabled: true, KeyPresent: true, Revision: 1, Account: "default"}
				m = m.WithIdentity()
				a := admittedAbility{Owner: owner, Proof: "test-proof", Version: "rev", Rate: testrates.Observation{Price: testrates.Price{Provider: m.Provider, Model: model, Input: 750000, Output: 4500000}, EnterpriseMaxInput: 8000, VisionInput: true}, Target: textTestTarget{ability: "vision", model: model, meta: m, preset: true, source: channel, version: "source-version"}}
				q := a.chatVision("org", anchor, fx, now)
				require.True(t, q.Ready, q.Reason)
				require.True(t, q.Text.SharedChatVision())
				require.False(t, governed.ValidRouteProfile(*q.Text, ai.OperationOwnProductIntake))
				if owner == "org" {
					require.Equal(t, "source-version", q.DefaultOption().SourceVersion)
					require.Zero(t, q.Price)
					require.Equal(t, ai.ModelUsageOnly, q.Text.BillingMode)
					verifyOwnedProductVision(t, a, anchor, fx, now)
				} else {
					require.Equal(t, desc.Currency, q.Price.Currency)
					require.Equal(t, ai.ModelPlatformPoints, q.Text.BillingMode)
				}
				a.Target.meta.BaseURL = "https://example.invalid"
				require.False(t, a.chatVision("org", anchor, fx, now).Ready)
			}
		})
	}
}

func verifyOwnedProductVision(t *testing.T, a admittedAbility, chat Definition, fx []d.PublishedFXRate, now time.Time) {
	t.Helper()
	org := "org"
	var products []Definition
	for _, op := range []ai.Operation{ai.OperationProductImageAnalysis, ai.OperationOwnProductIntake} {
		p := chat.Text.Profile
		p.Currency, p.MaximumInputBytes, p.MaximumOutputBytes = "CNY", 1<<20, 1<<16
		p.PromptVersion, p.OutputSchemaVersion = ai.ImageAnalysisPrompt, ai.ImageAnalysisResult
		if op == ai.OperationOwnProductIntake {
			p.PromptVersion, p.OutputSchemaVersion = ai.OwnIntakeImagePrompt, ai.OwnIntakeImageResult
		}
		product := Definition{Scope: d.Scope{OrganizationID: org, Capability: string(op)}, Text: &governed.RoutePolicy{Profile: p}, MaximumCostMicros: 300000, MaximumMicropoints: 30000000}
		products = append(products, product)
		q := a.productVision(org, product, fx, now)
		require.True(t, q.Ready, q.Reason)
		require.Equal(t, ai.ModelUsageOnly, q.Text.BillingMode)
		require.Zero(t, q.Price)
		require.Zero(t, q.TextPurposeSpendLimits)
		require.Zero(t, q.CredentialOwner)
		require.True(t, q.Text.OwnedProductVisionWithin(p.Currency, product.MaximumCostMicros))
		require.Positive(t, q.Text.DirectVisionMaxCostMicros)
		if a.Target.meta.Provider == "openai" {
			require.False(t, a.productVision(org, product, nil, now).Ready)
			// The FX owner may publish a new version with the same value.
			// Confirmation and final dispatch must still see the new quote.
			newFX := append([]d.PublishedFXRate(nil), fx...)
			newFX[0].Version = "v2"
			refreshed := a.productVision(org, product, newFX, now)
			require.True(t, refreshed.Ready)
			require.Equal(t, q.Reference, refreshed.Reference)
			require.Equal(t, q.Text.DirectVisionMaxCostMicros, refreshed.Text.DirectVisionMaxCostMicros)
			require.NotEqual(t, q.ProfileVersion, refreshed.ProfileVersion)
			require.NotEqual(t, q.DefaultOption().Quote, refreshed.DefaultOption().Quote)
		}
		require.True(t, governed.ValidRouteProfile(*q.Text, op))
		require.False(t, governed.ValidRouteProfile(*q.Text, ai.OperationAIWorkbenchChatImages))
		require.False(t, a.productVision("wrong", product, fx, now).Ready)
		expired := a
		expired.Rate.Until = now
		require.False(t, expired.productVision(org, product, fx, now).Ready)
		tight := product
		tight.MaximumCostMicros = 1
		require.False(t, a.productVision(org, tight, fx, now).Ready)
		tight = product
		tight.MaximumMicropoints = 1
		require.False(t, a.productVision(org, tight, fx, now).Ready)
		if op == ai.OperationOwnProductIntake {
			tight.MaximumMicropoints = 30000001
			require.False(t, a.productVision(org, tight, fx, now).Ready)
		}
	}
	combined := a.visionChoice(org, append([]Definition{chat}, products...), fx, now)
	require.Len(t, combined.TextProfiles, 3)
	require.Zero(t, combined.TextPurposeSpendLimits)
	verifyVisionPurposeProjection(t, combined, ai.OperationProductImageAnalysis)
	verifyVisionPurposeProjection(t, combined, ai.OperationOwnProductIntake)

	// A tenant with only product consumers must be able to publish the
	// very same proof, without opening Chat or using any platform tariff.
	q := a.visionChoice(org, products, fx, now)
	require.Len(t, q.TextProfiles, 2)
	require.Equal(t, combined.Reference, q.Reference)
	m := a.Target.meta
	template := m.Channel
	if m.Provider == "openai" {
		template = cred.OfficialMiniTemplate
	}
	acct := &scopedDirectoryAccount{meta: m, reg: cred.Registration{OrganizationID: org, ConnectionID: m.ConnectionID, Name: "account", Template: template, Revision: 1}, key: "synthetic-only"}
	st := &titleCatalogStore{bailianVerificationFixture: &bailianVerificationFixture{heads: map[d.Scope]d.Revision{}}, accounts: scopedDirectoryStore{org: acct}}
	catalog := &visionSelectionFixture{SharedCatalog: &SharedCatalog{}, current: []d.ModelQualification{q}}
	svc := &d.SharedModelService{Catalog: catalog, Repository: st, PurposeSelectionOnly: true}
	opts, err := svc.Options(t.Context(), org)
	require.NoError(t, err)
	require.Len(t, opts, 1)
	cmd := d.SharedModelInput{ExpectedRevision: d.NoRevision, Selection: d.SharedModelSelection{SchemaVersion: 2, UnitVersion: ai.AIPointMicrounitV1, Multimodal: q.Reference}, VisionQuote: opts[0].Quote}
	_, err = svc.Publish(t.Context(), org, "actor", "save", cmd)
	require.NoError(t, err)
	resolver, err := governed.NewManagedOrganizationRouteResolver(visionSecrets{st.accounts}, SharedTextReader{Service: svc})
	require.NoError(t, err)
	resolver = resolver.WithPlainReplyMetadata(st.accounts)
	in := ai.TextInputIdentity{OrganizationID: org, Operation: ai.OperationAIWorkbenchChatImages}
	_, err = resolver.Resolve(t.Context(), in)
	require.Error(t, err)
	for _, op := range []ai.Operation{ai.OperationProductImageAnalysis, ai.OperationOwnProductIntake} {
		in.Operation = op
		route, err := resolver.Resolve(t.Context(), in)
		require.NoError(t, err)
		require.Equal(t, op, ai.VisionPurpose(route.Profile.PromptVersion, route.Profile.OutputSchemaVersion))
		require.Equal(t, ai.ModelUsageOnly, route.Profile.BillingMode)
		require.Zero(t, route.TextPurposeSpendLimits)
		require.Zero(t, route.CredentialOwner)
		if m.Provider == "bailian" {
			require.Equal(t, cred.EnterpriseBailianInferenceBase(m.BaseURL), route.Endpoint)
		}
	}
	catalog.current = nil
	_, err = resolver.Resolve(t.Context(), in)
	require.Error(t, err)
	require.Equal(t, int32(2), acct.reads.Load())
}

// The same saved reference must resolve to the business-specific protocol
// and limits, never the Chat schema from the first eligible anchor.
func verifyVisionPurposeProjection(t *testing.T, q d.ModelQualification, op ai.Operation) {
	t.Helper()
	ctx := t.Context()
	scope := d.Scope{OrganizationID: "org", Capability: d.SharedModelCapability}
	st := &titleCatalogStore{bailianVerificationFixture: &bailianVerificationFixture{heads: map[d.Scope]d.Revision{}}}
	st.put(scope, d.Payload{SharedModels: &d.SharedModelSelection{SchemaVersion: 2, UnitVersion: ai.AIPointMicrounitV1, Multimodal: q.Reference}})
	c := &visionSelectionFixture{SharedCatalog: &SharedCatalog{}, current: []d.ModelQualification{q}}
	svc := &d.SharedModelService{Repository: st, Catalog: c, PurposeSelectionOnly: true}
	reader := SharedTextReader{Service: svc}
	var last string
	for _, purpose := range []ai.Operation{ai.OperationAIWorkbenchChatImages, op} {
		policy, err := reader.ReadPolicy(ctx, governed.RouteKey{OrganizationID: "org", Operation: purpose})
		require.NoError(t, err)
		require.Equal(t, purpose, ai.VisionPurpose(policy.Profile.PromptVersion, policy.Profile.OutputSchemaVersion))
		require.Equal(t, q.TextPurposeSpendLimits[string(purpose)], policy.TextPurposeSpendLimits)
		require.NotEqual(t, last, policy.Profile.RoutingPolicyVersion)
		last = policy.Profile.RoutingPolicyVersion
	}
}

func TestSharedVisionUsesProbeTransportWithoutChangingTextGrant(t *testing.T) {
	var channels *PlatformChannels
	require.Nil(t, channels.PresetVisionTransport())
	channels = &PlatformChannels{}
	require.Nil(t, channels.PresetVisionTransport())
	tr := governed.NewRegisteredChannelTransport()
	p, e := newTextTests(TextTestConfig{UnifiedText: true}, nil, nil, tr, nil)
	require.NoError(t, e)
	channels.TextTests = p
	require.Nil(t, channels.PresetTextTransport())
	require.Same(t, tr, channels.PresetVisionTransport())
	require.Nil(t, channels.OwnedPresetTransport())
	p.cfg.UnifiedText = false
	require.Nil(t, channels.PresetVisionTransport())
}

func verifyFitsRealQuestion(t *testing.T, p ai.ModelProfile) {
	t.Helper()
	id := strings.Repeat("x", 128)
	q, e := ai.QuoteText(ai.TextInputIdentity{
		OrganizationID: id, ActorID: id, MemberID: id, Profile: p,
		Operation: ai.OperationAIWorkbenchChatImages, System: ai.ChatImageQuestionSystem, Prompt: "这张图片里有什么？",
		Images:     []ai.SingleImageInput{{SelectionDigest: strings.Repeat("a", 64), ContentSHA256: strings.Repeat("b", 64), MediaType: "image/jpeg", Width: 256, Height: 256, ByteLength: 8192}},
		Budget:     ai.TextBudgetRequest{AllocationVersion: ai.ChatImageAllocationV1, TokensRemaining: 12000, ModelCallsRemaining: 1},
		TaskBudget: ai.TextTaskBudget{Tokens: 12000, ModelCalls: 1},
	})
	require.NoError(t, e)
	require.Positive(t, q.EffectiveBudget.OutputTokens)
	require.LessOrEqual(t, q.EffectiveBudget.ContextInputTokens, p.MaximumPromptTokens)
}
