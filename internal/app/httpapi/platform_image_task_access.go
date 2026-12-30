package httpapi

import (
	"context"
	"slices"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	orgresourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
)

type platformImageInvocationKey struct{}

// Only the worker which owns this dispatch can issue this check. The job
// itself carries no browser credential and is not a grant to spend.
// Workbench copies the Product Agent while retaining its point owner.
type imagePlanningHoldKey struct{}
type imagePlanningHold struct {
	owner      *orgresourceadapter.GormModelInvocationRepository
	invocation platformImageInvocation
	inputHash  string
	check      func(context.Context) error
}

type platformImageInvocation struct {
	scope                    aiworkbench.Scope
	member, task, invocation string
	retry                    bool
}

func (p platformImageInvocation) matches(fact aicapability.InvocationRecord) bool {
	return fact.Operation == aicapability.OperationProductImagePlanning && fact.BillingMode == aicapability.ModelPlatformPoints &&
		fact.AgentRunID == "" && fact.TenantID == p.scope.OrganizationID && fact.UserID == p.scope.ActorID &&
		fact.MemberID == p.member && fact.BusinessTaskID == p.task && fact.InvocationID == p.invocation &&
		(!p.retry || fact.TextEstimate.AllocationVersion == aicapability.GRSaiPublicProductImageAllocationV1 && fact.TextEstimate.AllowsInvocation(fact))
}

// This is only called after the original rejection, release, and retry grant
// have been verified on the same Workbench task.
func withPlatformImageRetryInvocation(ctx context.Context, task aiworkbench.BusinessTask, intent aiworkbench.ImageTaskIntent) context.Context {
	return context.WithValue(ctx, platformImageInvocationKey{}, platformImageInvocation{
		scope: task.Scope, member: intent.MemberID, task: task.ID, invocation: aiworkbench.ImagePlanningRetryInvocationID(task.ID), retry: true,
	})
}

func withPlatformImageInvocation(ctx context.Context, task aiworkbench.BusinessTask, intent aiworkbench.ImageTaskIntent, invocation string) context.Context {
	if intent.Autonomous == nil || !intent.Autonomous.PlatformPlanningDefault || invocation != aiworkbench.ImagePlanningInvocationID(task.ID) {
		return ctx
	}
	return context.WithValue(ctx, platformImageInvocationKey{}, platformImageInvocation{
		scope: task.Scope, member: intent.MemberID, task: task.ID, invocation: invocation,
	})
}

func (a *aiWorkbenchApplication) ordinaryTaskAdmission(organization string) bool {
	return a.admittedOrganization(organization) &&
		(a.agent == nil || slices.Contains(a.agent.config.AllowedOrganizationIDs, organization))
}

func (a *aiWorkbenchApplication) freshImageTaskIdentity(ctx context.Context, permission string) (authidentity.AuthenticatedIdentity, error) {
	if a.agent != nil {
		return freshLiveWorkbenchIdentity(ctx, a.agent.resolver, a.agent.authorizer, permission)
	}
	return freshLiveWorkbenchIdentity(ctx, a.resolver, a.authorizer, permission)
}

func (a *aiWorkbenchApplication) bindImageTaskRead(c *gin.Context, permission string) (context.Context, aiworkbench.Scope, error) {
	ctx, err := (productReviewCapabilityBinder{now: time.Now}).Bind(c.Request.Context(), c.GetHeader("Authorization"))
	if err != nil {
		return nil, aiworkbench.Scope{}, err
	}
	identity, err := a.freshImageTaskIdentity(ctx, permission)
	if err != nil {
		return nil, aiworkbench.Scope{}, err
	}
	authorizer := a.authorizer
	if a.agent != nil {
		authorizer = a.agent.authorizer
	}
	if !authz.AllowedOrganization(ctx, authorizer, identity.UserID, identity.TenantID, identity.Roles, authz.PermissionImageAgentRead) {
		return nil, aiworkbench.Scope{}, review.ErrForbidden
	}
	ctx = context.WithValue(authidentity.WithAuthenticatedIdentity(ctx, identity), imageTasksOnlyKey{}, true)
	return ctx, aiworkbench.Scope{OrganizationID: identity.TenantID, ActorID: identity.UserID}, nil
}
