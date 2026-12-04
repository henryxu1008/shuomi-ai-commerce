package projectcenter

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

const testPlanDraft = "4ef31218-388c-4fd4-8bf5-7c0360cf0c46"
const testPlanConversation = "b80d7072-d838-4f50-b9e2-461307b56cfc"

func TestConfirmedPlanUsesStableKeyAndLiveDraftAuthorization(t *testing.T) {
	ctx := context.Background()
	scope := Scope{"org-a", "user-a"}
	repo := &planRepositorySpy{}
	service := Service{
		Store:     repo,
		Authorize: func(context.Context, Scope, bool) error { return nil },
		AuthorizePlanDraft: func(_ context.Context, got Scope, conversation, draft string, write bool) error {
			require.Equal(t, scope, got)
			require.Equal(t, testPlanConversation, conversation)
			require.Equal(t, testPlanDraft, draft)
			require.True(t, write)
			return nil
		},
	}
	creation := PlanCreation{
		DraftID: testPlanDraft, ConversationID: testPlanConversation,
		Plan: Plan{Version: 1, Stages: []PlanStage{{Title: "整理品牌", Description: "核对市场范围"}}},
	}
	_, err := service.CreateFromPlan(ctx, scope, Fields{Title: "杯子选品", Goal: "选择候选商品", Kind: "PRODUCT_RESEARCH"}, nil, creation)
	require.NoError(t, err)
	require.Equal(t, "create_from_plan", repo.command.Operation)
	require.Equal(t, creation, *repo.command.Plan)
	require.True(t, ValidID(repo.key))

	creation.Plan.Stages[0].Title = "改用其他阶段"
	_, err = service.CreateFromPlan(ctx, scope, Fields{Title: "杯子选品", Goal: "选择候选商品", Kind: "PRODUCT_RESEARCH"}, nil, creation)
	require.NoError(t, err)
	require.Equal(t, repo.firstKey, repo.key)
	previousCommits := repo.commits

	service.AuthorizePlanDraft = func(context.Context, Scope, string, string, bool) error { return ErrForbidden }
	_, err = service.CreateFromPlan(ctx, scope, Fields{Title: "杯子选品", Goal: "选择候选商品", Kind: "PRODUCT_RESEARCH"}, nil, creation)
	require.ErrorIs(t, err, ErrForbidden)
	require.Equal(t, previousCommits, repo.commits)
}

type planRepositorySpy struct {
	repositorySpy
	firstKey, key string
	command       Command
}

func (r *planRepositorySpy) Commit(ctx context.Context, scope Scope, key string, command Command, validation error) (Receipt, error) {
	if r.firstKey == "" {
		r.firstKey = key
	}
	r.key, r.command = key, command
	return r.repositorySpy.Commit(ctx, scope, key, command, validation)
}

func TestParsePlanDraftRejectsInventedCommandFieldsAndBoundsStages(t *testing.T) {
	good := `{"title":"美国市场杯子选品","goal":"整理证据","kind":"PRODUCT_RESEARCH","plan":{"version":1,"stages":[{"title":"整理品牌","description":"核对资料","outcome":"品牌清单"}],"unverified":["在售价"]}}`
	draft, err := ParsePlanDraft([]byte(good))
	require.NoError(t, err)
	require.Equal(t, "在售价", draft.Plan.Unverified[0])
	for _, bad := range []string{
		`{"title":"计划","goal":"选品","kind":"PRODUCT_RESEARCH","plan":{"version":1,"stages":[]}}`,
		`{"title":"计划","goal":"选品","kind":"PRODUCT_RESEARCH","plan":{"version":1,"stages":[{"title":"检查","description":"核对","tool":"publish"}]}}`,
		`{"title":"计划","title":"覆盖","goal":"选品","kind":"PRODUCT_RESEARCH","plan":{"version":1,"stages":[{"title":"检查","description":"核对"}]}}`,
	} {
		_, err := ParsePlanDraft([]byte(bad))
		require.ErrorIs(t, err, ErrInvalid)
	}
}
