//go:build integration

package routeconfiguration

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
	"github.com/stretchr/testify/require"
)

// Exclude static bindings from this fixture. Qualification, priced evidence,
// enterprise visibility and purpose resolution use the real catalog.
type visionOnlyDefaults struct{ *SharedCatalog }

func (v visionOnlyDefaults) Options(context.Context, string) ([]d.ModelOption, error) {
	return nil, nil
}

func verifyGrantedVisionDefault(t *testing.T, s *PlatformChannels, repo *mediaVersions, op PlatformOpenAITextProbeOperator, account *scopedDirectoryAccount, change AbilityChange) {
	t.Helper()
	const org = "enterprise"
	ctx := t.Context()
	conn := account.meta.ConnectionID
	allow := func(context.Context) bool { return true }
	installed, _ := setupTitleCatalog(t)
	anchor := installed.Catalog.definitions[d.Scope{OrganizationID: "org", Capability: string(ai.OperationAIWorkbenchChatPlan)}]
	require.Len(t, anchor, 1)
	var def Definition
	for _, a := range anchor {
		def = a
	}
	def.Scope.OrganizationID = org
	c := *s.Catalog
	var e error
	c.Catalog, e = NewCatalog([]Definition{def})
	require.NoError(t, e)
	c.PurposeEnabled = func(owner string, op ai.Operation) bool {
		return owner == org && (op == ai.OperationAIWorkbenchChatPlan || op == ai.OperationAIWorkbenchChatImages)
	}
	require.Len(t, c.visionAnchors(org), 1)
	st := &titleCatalogStore{bailianVerificationFixture: &bailianVerificationFixture{heads: map[d.Scope]d.Revision{}}, accounts: repo.accounts.scopedDirectoryStore}
	svc := &d.SharedModelService{Repository: st, Catalog: visionOnlyDefaults{&c}, PurposeSelectionOnly: true}
	if account.meta.OrganizationID == cred.PlatformOwner {
		rows, e := svc.Options(ctx, org)
		require.NoError(t, e)
		require.Empty(t, rows)
		change.ExpectedRevision = d.NoRevision
		change.Organizations = []string{org}
		require.NoError(t, s.PublishAbility(ctx, op, conn, uuid.NewString(), change, allow))
	}
	rows, e := svc.Options(ctx, org)
	require.NoError(t, e)
	require.Len(t, rows, 1)
	require.Equal(t, change.Model, rows[0].Model)
	require.NotEmpty(t, rows[0].Quote)
	cmd := d.SharedModelInput{ExpectedRevision: d.NoRevision, Selection: d.SharedModelSelection{SchemaVersion: 2, UnitVersion: ai.AIPointMicrounitV1, Multimodal: rows[0].Reference}, VisionQuote: rows[0].Quote}
	_, e = svc.Publish(ctx, org, "actor", uuid.NewString(), cmd)
	require.NoError(t, e)
	// Simulate a cold price cache. A business read may recover anonymous
	// prices, but a publication under lock must not contact any provider.
	original := s.TextTests.rates
	defer func() { s.TextTests.rates = original }()
	hits := 0
	s.TextTests.rates = testrates.New(unifiedDirectoryRoundTrip(func(r *http.Request) (*http.Response, error) {
		hits++
		require.Equal(t, http.MethodGet, r.Method)
		require.Empty(t, r.Header.Get("Authorization"))
		return visionDocuments(t, "future-text-2026-01-01").RoundTrip(r)
	}))
	st.heads = map[d.Scope]d.Revision{}
	_, e = svc.Publish(ctx, org, "actor", uuid.NewString(), cmd)
	require.Error(t, e)
	require.Zero(t, hits)
	cached, e := svc.Options(ctx, org)
	require.NoError(t, e)
	require.Equal(t, rows, cached)
	require.Positive(t, hits)
	_, e = svc.Publish(ctx, org, "actor", uuid.NewString(), cmd)
	require.NoError(t, e)
	s.TextTests.rates = testrates.New(visionDocuments(t, "future-text-2026-01-01"))
	_, stored, e := svc.Current(ctx, org)
	require.NoError(t, e)
	require.Len(t, stored.Models, 1)
	require.True(t, stored.Models[0].Ready, "cold enterprise overview must qualify the saved default")
	s.TextTests.rates = testrates.New(visionDocuments(t, "future-text-2026-01-01"))
	purposes, e := svc.ModelPurposes(ctx, org, string(ai.OperationAIWorkbenchChatImages))
	require.NoError(t, e)
	require.Len(t, purposes.Rows, 1)
	require.NotNil(t, purposes.Rows[0].Default)
	require.True(t, purposes.Rows[0].Default.Ready, "a cold purpose read must agree with its options")
	s.TextTests.rates = testrates.New(visionDocuments(t, "future-text-2026-01-01"))
	actual, _, e := svc.ReadModelPurpose(ctx, org, ai.OperationAIWorkbenchChatImages, "")
	require.NoError(t, e)
	require.Equal(t, rows[0].Reference, actual.Reference)
	// The trial must reuse the saved default and its existing proof without
	// authorizing a separate selector or manufacturing product model rows.
	c.ProductVisionOrganization, c.ProductVisionLimits = org, productTrialLimits()
	previouslyEnabled := c.PurposeEnabled
	c.PurposeEnabled = func(owner string, op ai.Operation) bool {
		return previouslyEnabled(owner, op) || owner == org && (op == ai.OperationProductImageAnalysis || op == ai.OperationOwnProductIntake)
	}
	for _, productOp := range []ai.Operation{ai.OperationProductImageAnalysis, ai.OperationOwnProductIntake} {
		q, _, err := svc.ReadModelPurpose(ctx, org, productOp, "")
		require.NoError(t, err)
		require.Equal(t, rows[0].Reference, q.Reference)
		require.Equal(t, rows[0].BillingMode, q.Text.BillingMode)
		require.Equal(t, productOp, ai.VisionPurpose(q.Text.PromptVersion, q.Text.OutputSchemaVersion))
		require.NotContains(t, svc.EnabledPurposes(org), string(productOp))
	}
	other, e := svc.Options(ctx, "other")
	require.NoError(t, e)
	require.Empty(t, other)
	if account.meta.OrganizationID == cred.PlatformOwner {
		require.Equal(t, ai.ModelPlatformPoints, rows[0].BillingMode)
		change.ExpectedRevision = repo.heads[d.ModelAbilityScope(conn)].ID
		change.Organizations = []string{}
		change.ExpectedProof = ""
		require.NoError(t, s.PublishAbility(ctx, op, conn, uuid.NewString(), change, allow))
		_, _, e = svc.ReadModelPurpose(ctx, org, ai.OperationAIWorkbenchChatImages, "")
		require.Error(t, e)
		_, _, e = svc.ReadModelPurpose(ctx, org, ai.OperationProductImageAnalysis, "")
		require.Error(t, e)
		delete(repo.heads, d.ModelAbilityScope(conn))
	} else {
		require.Equal(t, ai.ModelUsageOnly, rows[0].BillingMode)
		require.Equal(t, change.ExpectedModelVersion, rows[0].SourceVersion)
	}
}
