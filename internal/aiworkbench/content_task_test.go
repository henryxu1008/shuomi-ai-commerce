package aiworkbench

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestContentProjectionUsesWholeSelectedFieldSet(t *testing.T) {
	now := time.Now()
	task := BusinessTask{Kind: "product.content.localize", Scope: Scope{"org", "actor"}, OperationID: "item", ProductKey: "product", TargetPlatform: "product", ExecutionRequestKey: "key"}
	run := agent.Record{State: agent.State{Scope: agent.Scope{OrganizationID: "org", ActorID: "actor"}, Request: agent.Request{Key: "key", Binding: agent.Binding{ContextKind: "own_product", ContextID: "item", ProductKey: "product", TargetPlatform: "product"}, PolicyVersion: reviewproposal.ContentPolicyVersion, ContentSelection: reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true, SellingPoints: true}}, Phase: agent.HumanReviewRequired, Validation: &agent.Validation{Valid: true, PolicyVersion: reviewproposal.ContentPolicyVersion}, Candidate: reviewproposal.Candidate{Changes: []reviewproposal.FieldChange{{Field: "description", Value: "Description"}, {Field: "selling_points", Value: "Point"}}}}}
	got, err := ProjectTask(task, &run, "", now)
	require.NoError(t, err)
	require.True(t, got.CanReview, "valid multi-field content must reach the original Review")
	run.State.Candidate.Changes[1].Field = "title"
	got, err = ProjectTask(task, &run, "", now)
	require.NoError(t, err)
	require.False(t, got.CanReview, "same count with an unselected field is not reviewable")
}

func TestConfirmedSellingPointsCountStaysOutOfPublicSelection(t *testing.T) {
	frozen := reviewproposal.ContentSelection{TargetLanguage: "en-US", SellingPoints: true, SellingPointsCount: 2}
	proposal := ExecutionProposal{Kind: ContentTaskKind, ContextKind: "own_product",
		OperationID: "fa5a9456-c8cb-43bf-ad1c-57a3e9f5199a", CatalogVersion: "3", PublicationID: "pub", ContentSelection: frozen}
	require.True(t, frozen.Valid())
	got := proposal.Selection()
	require.True(t, got.Valid())
	require.Zero(t, got.Parameters.SellingPointsCount)
	got.Parameters.SellingPointsCount = 5
	require.False(t, got.Valid(), "public message input cannot freeze the plan's count")

	combined := frozen
	combined.Description = true
	require.True(t, combined.ReadyForDirectGeneration())
	invalid := combined
	invalid.SellingPoints = false
	require.False(t, invalid.Valid(), "a count requires the selling-points field to be selected")
	invalid = frozen
	invalid.SellingPointsCount = -1
	require.False(t, invalid.Valid())
}
