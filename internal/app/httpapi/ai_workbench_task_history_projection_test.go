package httpapi

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
)

func TestTaskHistoryUnavailableUsesSafeWireProjection(t *testing.T) {
	scope := aiworkbench.Scope{OrganizationID: "tenant", ActorID: "actor"}
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), authidentity.AuthenticatedIdentity{
		TenantID: scope.OrganizationID, UserID: scope.ActorID,
	})
	task := aiworkbench.BusinessTask{ID: "task", Scope: scope, Kind: aiworkbench.ContentTaskKind,
		ConversationID: "unreadable-conversation", SourceMessageID: "unreadable-message", ProposalID: "unreadable-proposal",
		Title: "protected title", GoalSummary: "protected summary", ProductKey: "protected-product",
		CreatedAt: time.Date(2026, time.December, 11, 0, 0, 0, 0, time.UTC)}
	// Missing product/proposal authority must still produce a safe task DTO.
	view, err := (&aiWorkbenchApplication{}).taskView(ctx, scope, task, true)
	require.NoError(t, err)
	body, err := json.Marshal(view)
	require.NoError(t, err)
	require.JSONEq(t, `{"id":"task","kind":"product.content.localize","historyUnavailable":true,
 "conversationId":"","proposalId":"","title":"相关商品当前不可访问","goalSummary":"","createdAt":"2026-12-11T00:00:00Z",
 "projectionAvailable":false,"canStart":false,"canReconcile":false,"canResume":false,"canReview":false,
 "productDetailsAvailable":false}`, string(body))
}
