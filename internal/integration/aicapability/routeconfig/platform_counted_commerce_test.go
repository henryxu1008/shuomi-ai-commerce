package routeconfiguration

import (
	"context"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
	"time"
)

type platformActionCatalog struct {
	*SharedCatalog
	receipt, live d.CommerceActionConfiguration
}

func (c *platformActionCatalog) ModelOperations(org string) []ai.Operation {
	if org != "org" {
		return nil
	}
	return []ai.Operation{ai.OperationCommerceGoalDecision}
}
func (c *platformActionCatalog) QualifyCommerceDecision(_ context.Context, _ string, q d.ModelQualification) (d.ModelQualification, error) {
	e := c.receipt
	q.CommerceConfiguration = &e
	return q, nil
}
func (c *platformActionCatalog) CommerceExecutionDocumentsCurrent(d.CommerceActionConfiguration) (d.CommerceActionConfiguration, string, bool) {
	return c.live, "", true
}
func TestPlatformCountedCommerceRequiresCurrentOpenBaseAndReceipt(t *testing.T) {
	ctx := t.Context()
	c, store := setupTitleCatalog(t)
	conn := store.accounts[cred.PlatformOwner].reg.ConnectionID
	model := store.heads[d.PlatformRegisteredTextScope(conn)].Payload.PlatformChannel.TextModels[0]
	ref := model.Reference(conn)
	q, err := c.QualifyExplicitText(ctx, "org", ref)
	require.NoError(t, err)
	require.True(t, q.Ready, q.Reason)
	plan := q.TextProfiles[string(ai.OperationAIWorkbenchChatPlan)]
	now, sha := time.Now(), strings.Repeat("a", 64)
	e := d.CommerceActionConfiguration{ConnectionID: conn, CredentialReference: plan.CredentialVersion, CredentialRevision: 1, RegistrationRevision: 1, Model: model.Model, ModelVersion: ref.Version, SchemaVersion: ai.CommerceDecisionSchemaV2,
		ReceiptProof: ai.ScopedCommandID("ability-", "fixture", cred.PlatformOwner, conn, "proof"), PriceMaxInput: 272000, InputMicros: q.Price.Rates.InputText, OutputMicros: q.Price.Rates.OutputText, CachedMicros: q.Price.Rates.CachedInputText,
		Capacity: ai.CommerceModelCapacity{Version: ai.CommerceModelCapacityVersion, PublicModel: model.Model, Snapshot: model.Model, ContextTokens: 128000, InputTokens: 96000, OutputTokens: 8192, ModelCardSHA: sha, PriceDocumentSHA: sha, SourceSHA: sha, ObservedAt: now.Add(-time.Minute).Unix(), ValidUntil: now.Add(time.Hour).Unix()}}
	require.True(t, e.Valid(now))
	catalog := &platformActionCatalog{c, e, e}
	s := &d.SharedModelService{Catalog: catalog, Repository: store}
	scope := d.Scope{OrganizationID: "org", Capability: d.SharedModelCapability}
	choice := *store.heads[scope].Payload.SharedModels
	choice.Text = ref
	store.put(scope, d.Payload{SharedModels: &choice})
	view, err := s.ModelPurposes(ctx, "org", string(ai.OperationCommerceGoalDecision))
	require.NoError(t, err)
	require.Len(t, view.Rows, 1)
	require.False(t, view.Rows[0].Specified)
	require.NotNil(t, view.Rows[0].Default)
	require.Equal(t, view.Rows[0].Default, view.Rows[0].Current)
	require.True(t, view.Rows[0].Current.Ready)
	inherited, digest, err := s.CommerceDecisionRoute(ctx, "org")
	require.NoError(t, err)
	require.Equal(t, plan.PlatformTextLimits, inherited.Text.PlatformTextLimits)
	require.Equal(t, q.Price, inherited.Text.OfficialTariff)
	catalog.receipt.CredentialReference = "other"
	_, _, err = s.CommerceDecisionRoute(ctx, "org")
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	selected, err := s.CommerceDecisionSelection(ctx, "org")
	require.NoError(t, err)
	require.False(t, selected, "a mismatched receipt must not enable operations")
	catalog.receipt = e
	choice.ModelPurposes = map[string]d.PurposeSelection{string(ai.OperationCommerceGoalDecision): {Reference: ref, Model: model.Model}}
	store.put(scope, d.Payload{SharedModels: &choice})
	view, err = s.ModelPurposes(ctx, "org", string(ai.OperationCommerceGoalDecision))
	require.NoError(t, err)
	require.NotNil(t, view.Rows[0].Current)
	require.True(t, view.Rows[0].Current.Ready, view.Rows[0].Current.Reason)
	require.NotNil(t, view.Rows[0].Default)
	require.True(t, view.Rows[0].Specified)
	require.Equal(t, ref, view.Rows[0].Default.Reference)
	route, rev, err := s.CommerceDecisionRoute(ctx, "org")
	require.NoError(t, err, route.Reason)
	require.NotEmpty(t, rev)
	require.Equal(t, digest, rev)
	require.Equal(t, inherited.Text, route.Text)
	require.Equal(t, cred.PlatformOwner, route.CredentialOwner)
	require.True(t, route.Text.CountedCommerceAction())
	require.True(t, route.Text.PlatformOpenAIText())
	require.Equal(t, plan.PlatformTextLimits, route.Text.PlatformTextLimits)
	require.Equal(t, q.Price, route.Text.OfficialTariff)
	policy, err := (SharedTextReader{Service: s}).ReadPolicy(ctx, governed.RouteKey{OrganizationID: "org", Operation: ai.OperationCommerceGoalDecision})
	require.NoError(t, err)
	require.Equal(t, rev, policy.Profile.RoutingPolicyVersion)
	require.Equal(t, "org", policy.PlatformTextOrganization)
	require.Equal(t, cred.PlatformOwner, policy.CredentialOwner)
	for _, change := range []func(*d.CommerceActionConfiguration){
		func(a *d.CommerceActionConfiguration) { a.InputMicros++ },
		func(a *d.CommerceActionConfiguration) { a.Capacity.Snapshot = "another-model" },
		func(a *d.CommerceActionConfiguration) { a.Capacity.ValidUntil = now.Add(-time.Second).Unix() },
	} {
		catalog.live = e
		change(&catalog.live)
		_, _, err = s.CommerceDecisionRoute(ctx, "org")
		require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	}
	catalog.live = e
	catalog.receipt.CredentialReference = "other"
	_, _, err = s.CommerceDecisionRoute(ctx, "org")
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	catalog.receipt = e
	store.heads[d.PlatformRegisteredTextScope(conn)].Payload.PlatformChannel.TextModels[0].Organizations = nil
	_, _, err = s.CommerceDecisionRoute(ctx, "org")
	require.Error(t, err)
}
