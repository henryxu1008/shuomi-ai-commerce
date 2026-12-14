package preparation

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
)

type stoppedPlanTestRepository struct {
	UploadPlanRepository
	plan      UploadPlan
	items     []UploadPlanItem
	pageAfter string
}

func (r stoppedPlanTestRepository) ReadUploadPlan(context.Context, Scope, string) (UploadPlan, error) {
	return r.plan, nil
}

func (r stoppedPlanTestRepository) ListUploadPlanItems(context.Context, Scope, string, Query) (collection.Page[UploadPlanItem], error) {
	return collection.Page[UploadPlanItem]{Items: r.items, Total: int64(len(r.items)), NextCursor: r.pageAfter}, nil
}

func TestStoppedShopifyPlanRequiresExactUnsubmittedMember(t *testing.T) {
	scope := Scope{OrganizationID: "org", ActorID: "actor", MemberID: "member"}
	auth := &operationAuth{scope: scope}
	source, store, prep := uuid.NewString(), uuid.NewString(), uuid.NewString()
	plan := UploadPlan{ID: uuid.NewString(), Owner: scope, Revision: 2, Count: 1, Cancelled: true,
		Input: UploadPlanInput{PreparationID: prep, StoreID: store, SourceIDs: []string{source}, ExpectedRevision: 1, Rule: "standard", PublicationMode: "platform_draft"}}
	in := StoppedShopifyPlanInput{PlanID: plan.ID, PreparationID: prep, SourceID: source, StoreID: store, SourceVersion: 1, Revision: 2}
	for _, name := range []string{"safe", "live", "bound", "wrong-revision", "wrong-source", "extra-item", "wrong-member"} {
		t.Run(name, func(t *testing.T) {
			repo := stoppedPlanTestRepository{plan: plan, items: []UploadPlanItem{{SourceID: source, SourceVersion: 1}}}
			request := in
			switch name {
			case "live":
				repo.plan.Cancelled = false
			case "bound":
				repo.items[0].UploadOperationID = uuid.NewString()
			case "wrong-revision":
				request.Revision = 1
			case "wrong-source":
				request.SourceID = uuid.NewString()
			case "extra-item":
				repo.items = append(repo.items, UploadPlanItem{SourceID: uuid.NewString(), SourceVersion: 1})
			case "wrong-member":
				repo.plan.Owner.MemberID = "other"
			}
			service, err := NewUploadPlanService(auth, repo, &planInputsTest{})
			require.NoError(t, err)
			fingerprint, err := service.ReadStoppedShopifyPlan(planRequestContext(scope), request)
			if name == "safe" {
				require.NoError(t, err)
				require.Equal(t, collection.Digest(plan.Input), fingerprint)
			} else {
				require.ErrorIs(t, err, ErrConflict)
				require.Empty(t, fingerprint)
			}
		})
	}
}
