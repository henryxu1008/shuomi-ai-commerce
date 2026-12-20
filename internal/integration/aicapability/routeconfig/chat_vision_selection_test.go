package routeconfiguration

import (
	"context"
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
	q := a.chatVision("org", anchor, fx, now)
	require.True(t, q.Ready, q.Reason)
	require.Equal(t, int64(8000), q.Text.MaximumPromptTokens)
	require.Equal(t, anchor.MaximumMicropoints, q.TextPurposeSpendLimits[string(ai.OperationAIWorkbenchChatImages)].MaximumMicropoints)
	require.True(t, governed.ValidRouteProfile(*q.Text, ai.OperationAIWorkbenchChatImages))
	require.False(t, governed.ValidRouteProfile(*q.Text, ai.OperationOwnProductIntake))
	require.False(t, a.chatVision("other", anchor, fx, now).Ready)
	require.False(t, a.chatVision("org", anchor, nil, now).Ready)
	verifyVisionSelection(t, q, a.Target.meta)
	a.Owner, a.Target.meta.OrganizationID = "org", "org"
	a.Target.meta = a.Target.meta.WithIdentity()
	owned := a.chatVision("org", anchor, fx, now)
	require.True(t, owned.Ready, owned.Reason)
	require.NotEqual(t, q.Reference, owned.Reference)
	require.Equal(t, ai.ModelUsageOnly, owned.Text.BillingMode)
	require.Zero(t, owned.Price)
	require.Zero(t, owned.TextPurposeSpendLimits)
	verifyVisionSelection(t, owned, a.Target.meta)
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
func (f *visionSelectionFixture) ChatVisionChoices(_ context.Context, org string) ([]d.ModelQualification, error) {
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
}
