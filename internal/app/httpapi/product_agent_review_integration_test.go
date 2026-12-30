package httpapi

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
)

func openAgentReview(t *testing.T, f *titleFixture) (*review.Service, context.Context) {
	t.Helper()
	auth, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	auth.SetRolePolicyReader(acquisitionCurrentPolicies{})
	resolver := workbenchcontext.NewResolver(acquisitionCurrentGrants{f.grants}, "project", "v1", nil)
	core, err := buildProductReviewCore(f.db, resolver, auth)
	require.NoError(t, err)
	service, err := review.NewCandidateService(core.reader, core.sourceReader, core.store, auth)
	require.NoError(t, err)
	ctx, err := candidateReviewFixtureContext(t.Context(), titleVerifier{}, resolver, "operator", "B")
	require.NoError(t, err)
	return service, ctx
}

func agentReviewFixture(t *testing.T) (*titleFixture, *review.Service, context.Context, review.CandidateInput) {
	t.Helper()
	f := newTitleFixture(t)
	service, ctx := openAgentReview(t, f)
	in := review.CandidateInput{
		Base: review.CreateInput{ProductKey: "product", BaseVersion: 1}, PublicationID: f.base.PublicationID, PolicyVersion: "title-review-v1",
		Candidate: reviewproposal.Candidate{Changes: []reviewproposal.FieldChange{{Field: "title", Value: "Agent suggested title", EvidenceIDs: []string{"evidence1"}}}},
	}
	return f, service, ctx, in
}

func TestProductAgentReviewPreservesOpaqueContextThroughReloadAndHumanEdit(t *testing.T) {
	f, service, ctx, input := agentReviewFixture(t)
	raw, _ := json.Marshal(input)
	var wire map[string]any
	require.NoError(t, json.Unmarshal(raw, &wire))
	bundle := "11111111-1111-4111-8111-111111111111"
	citation := "22222222-2222-4222-8222-222222222222"
	wire["ContextProvenance"] = map[string]any{"Kind": "knowledge", "BundleID": bundle, "BundleDigest": strings.Repeat("a", 64), "CitationIDs": []string{citation}, "OriginAgentRunID": "33333333-3333-4333-8333-333333333333"}
	raw, _ = json.Marshal(wire)
	require.NoError(t, json.Unmarshal(raw, &input))
	view, err := service.CreateFromCandidate(ctx, "agent:context", input)
	require.NoError(t, err)
	encoded, _ := json.Marshal(view)
	require.Contains(t, string(encoded), bundle, "Review discarded the immutable context provenance")
	require.Contains(t, string(encoded), citation)
	restarted, ctx := openAgentReview(t, f)
	restored, err := restarted.Get(ctx, view.ID)
	require.NoError(t, err)
	require.Equal(t, view, restored)
	edited, err := restarted.Decide(ctx, "edit:context", view.ID, review.DecisionInput{Action: "edit", ExpectedRevision: view.Revision, Title: "Human edited title"})
	require.NoError(t, err)
	encoded, _ = json.Marshal(edited)
	require.Contains(t, string(encoded), bundle)
	require.Equal(t, "Agent suggested title", edited.OriginalTitle)
	wire["ContextProvenance"].(map[string]any)["BundleDigest"] = strings.Repeat("b", 64)
	raw, _ = json.Marshal(wire)
	require.NoError(t, json.Unmarshal(raw, &input))
	_, err = restarted.CreateFromCandidate(ctx, "agent:context", input)
	require.ErrorIs(t, err, review.ErrConflict)
}

func TestProductAgentReviewIntakeReusesPendingAndIdempotencyWithoutModel(t *testing.T) {
	f, service, ctx, in := agentReviewFixture(t)
	v, err := service.CreateFromCandidate(ctx, "agent-run:step:4", in)
	require.NoError(t, err)
	require.Equal(t, "pending", v.State)
	require.Equal(t, "Agent suggested title", v.Title)
	replayed, err := service.CreateFromCandidate(ctx, "agent-run:step:4", in)
	require.NoError(t, err)
	require.Equal(t, v, replayed)
	in.Candidate.Changes[0].Value = "Changed candidate"
	_, err = service.CreateFromCandidate(ctx, "agent-run:step:4", in)
	require.ErrorIs(t, err, review.ErrConflict)
	base, err := f.reader.GetCurrentSnapshot(ctx, catalog.SnapshotIdentity{TenantID: "B", ProductKey: "product"})
	require.NoError(t, err)
	require.Equal(t, uint64(1), base.Version, "intake must not Apply")
	var proposals, operations int64
	require.NoError(t, f.db.Table("product_title_proposals").Count(&proposals).Error)
	require.NoError(t, f.db.Table("product_title_operations").Count(&operations).Error)
	require.EqualValues(t, 1, proposals)
	require.EqualValues(t, 1, operations)
}

func TestProductAgentReviewIntakeRevalidatesExactBindingAndEvidence(t *testing.T) {
	for _, name := range []string{"evidence", "field", "publication", "policy", "cross organization"} {
		t.Run(name, func(t *testing.T) {
			f, service, ctx, in := agentReviewFixture(t)
			// A permission failure must not satisfy the invalid candidate cases.
			_, err := service.ValidateCandidate(ctx, in)
			require.NoError(t, err)
			switch name {
			case "evidence":
				in.Candidate.Changes[0].EvidenceIDs = []string{"another-source"}
			case "field":
				in.Candidate.Changes[0].Field = "description"
			case "publication":
				in.PublicationID = "different-publication"
			case "policy":
				in.PolicyVersion = "other-policy"
			case "cross organization":
				in.Base.ProductKey = "product-a"
			}
			_, err = service.CreateFromCandidate(ctx, name, in)
			require.Error(t, err)
			var count int64
			require.NoError(t, f.db.Table("product_title_proposals").Count(&count).Error)
			require.Zero(t, count)
			var operations int64
			require.NoError(t, f.db.Table("product_title_operations").Count(&operations).Error)
			require.Zero(t, operations)
		})
	}
}

func TestProductAgentValidationUsesSameReviewRulesWithoutSaving(t *testing.T) {
	f, service, ctx, in := agentReviewFixture(t)
	proposal, err := service.ValidateCandidate(ctx, in)
	require.NoError(t, err)
	require.True(t, proposal.Validation.Valid)
	in.Candidate.Changes[0].EvidenceIDs = []string{"invented"}
	_, err = service.ValidateCandidate(ctx, in)
	require.Error(t, err)
	var count int64
	require.NoError(t, f.db.Table("product_title_proposals").Count(&count).Error)
	require.Zero(t, count)
	var operations int64
	require.NoError(t, f.db.Table("product_title_operations").Count(&operations).Error)
	require.Zero(t, operations)
}
