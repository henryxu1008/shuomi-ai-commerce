package listingapp

import (
	"context"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"github.com/stretchr/testify/require"
	"testing"
)

type stageFactsFixture struct {
	preparation.StageFactsReader
	item preparation.OperationItem
}

func (f stageFactsFixture) LatestOptimization(context.Context, collection.Scope, string, string) (preparation.OperationItem, error) {
	return f.item, nil
}

type stageReviewFixture struct {
	value review.Record
	err   error
}

func (f stageReviewFixture) Read(context.Context, review.Scope, string) (review.Record, error) {
	return f.value, f.err
}
func TestSelectedOptimizationMustBeReviewedAndReboundBeforeUpload(t *testing.T) {
	for _, state := range []string{"pending", "accepted", "applied", "rejected"} {
		t.Run(state, func(t *testing.T) {
			s, scope, records, merchant, _, _, _ := uploadFixture(t)
			saved := records.saved
			id := uuid.NewString()
			projection := ReviewProjection{Facts: stageFactsFixture{item: preparation.OperationItem{SourceID: saved.Source.ID, RecordID: saved.ID, RecordRevision: saved.Revision, Status: preparation.ItemReview, ResultReference: id}}, Reviews: stageReviewFixture{value: review.Record{ID: id, Org: scope.OrganizationID, Owner: scope.ActorID, State: state, Input: review.CreateInput{ProductKey: saved.Source.Source.ProductKey, BaseVersion: saved.EffectiveVersion}}}}
			s.dependencies.ReviewGate = projection.RequireUploadReady
			_, err := s.Upload(context.Background(), scope, uuid.NewString(), saved.ID)
			if state == "rejected" {
				require.NoError(t, err)
				require.Equal(t, 1, merchant.publishes)
			} else {
				require.ErrorIs(t, err, record.ErrNotReady)
				require.Zero(t, merchant.transforms)
				require.Zero(t, merchant.publishes)
			}
		})
	}
}

func (f stageReviewFixture) ReadMany(context.Context, review.Scope, []string) (map[string]review.Record, error) {
	return map[string]review.Record{f.value.ID: f.value}, f.err
}

func TestWaitingNavigationIncludesReadyFactsWithoutChangingTheirStage(t *testing.T) {
	require.Equal(t, []string{"waiting", "ready"}, (preparation.StageQuery{Stage: "waiting"}).Stages())
}

func TestUploadPlanStageScopeKeepsOnlyItsFixedSelection(t *testing.T) {
	p := preparation.UploadPlan{Count: 1, Input: preparation.UploadPlanInput{PreparationID: "prep", StoreID: "store", SourceIDs: []string{"selected"}}}
	include, err := uploadPlanStageSelection(p, "prep", "store")
	require.NoError(t, err)
	require.Contains(t, include, "selected")
	require.NotContains(t, include, "other")
	_, err = uploadPlanStageSelection(p, "prep", "wrong")
	require.ErrorIs(t, err, record.ErrConflict)
	p.Input.SourceIDs = nil
	include, err = uploadPlanStageSelection(p, "prep", "store")
	require.NoError(t, err)
	require.Empty(t, include)
}
