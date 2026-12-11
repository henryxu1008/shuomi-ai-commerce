package httpapi

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
)

type platformImageInvocationKey struct{}

type platformImageInvocation struct {
	scope                    aiworkbench.Scope
	member, task, invocation string
}

func (p platformImageInvocation) matches(fact aicapability.InvocationRecord) bool {
	return fact.Operation == aicapability.OperationProductImagePlanning && fact.BillingMode == aicapability.ModelPlatformPoints &&
		fact.AgentRunID == "" && fact.TenantID == p.scope.OrganizationID && fact.UserID == p.scope.ActorID &&
		fact.MemberID == p.member && fact.BusinessTaskID == p.task && fact.InvocationID == p.invocation
}

func withPlatformImageInvocation(ctx context.Context, task aiworkbench.BusinessTask, intent aiworkbench.ImageTaskIntent, invocation string) context.Context {
	if intent.Autonomous == nil || !intent.Autonomous.PlatformPlanningDefault || invocation != aiworkbench.ImagePlanningInvocationID(task.ID) {
		return ctx
	}
	return context.WithValue(ctx, platformImageInvocationKey{}, platformImageInvocation{
		scope: task.Scope, member: intent.MemberID, task: task.ID, invocation: invocation,
	})
}

func (a *aiWorkbenchApplication) freshImageTaskIdentity(ctx context.Context, permission string) (authidentity.AuthenticatedIdentity, error) {
	if a.agent != nil {
		return freshLiveWorkbenchIdentity(ctx, a.agent.resolver, a.agent.authorizer, permission)
	}
	return freshLiveWorkbenchIdentity(ctx, a.resolver, a.authorizer, permission)
}

func (a *aiWorkbenchApplication) bindImageTaskRead(c *gin.Context, _ string) (context.Context, aiworkbench.Scope, error) {
	ctx, err := (productReviewCapabilityBinder{now: time.Now}).Bind(c.Request.Context(), c.GetHeader("Authorization"))
	if err != nil {
		return nil, aiworkbench.Scope{}, err
	}
	identity, err := a.freshImageTaskIdentity(ctx, authz.PermissionImageAgentRead)
	if err != nil {
		return nil, aiworkbench.Scope{}, err
	}
	ctx = context.WithValue(authidentity.WithAuthenticatedIdentity(ctx, identity), imageTasksOnlyKey{}, true)
	return ctx, aiworkbench.Scope{OrganizationID: identity.TenantID, ActorID: identity.UserID}, nil
}
