package httpapi

import (
	"context"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
)

func TestPlatformImageInvocationStaysBoundToConsumingTask(t *testing.T) {
	task := aiworkbench.BusinessTask{
		ID:    "c7e4554e-c160-49f7-a93d-72bb21f46671",
		Scope: aiworkbench.Scope{OrganizationID: "ordinary-enterprise", ActorID: "operator"},
	}
	intent := aiworkbench.ImageTaskIntent{MemberID: "member", Autonomous: &aiworkbench.AutonomousImageExecution{PlatformPlanningDefault: true}}
	invocation := aiworkbench.ImagePlanningInvocationID(task.ID)
	ctx := withPlatformImageInvocation(t.Context(), task, intent, invocation)
	admission, ok := ctx.Value(platformImageInvocationKey{}).(platformImageInvocation)
	require.True(t, ok)
	fact := aicapability.InvocationRecord{Operation: aicapability.OperationProductImagePlanning, BillingMode: aicapability.ModelPlatformPoints,
		TenantID: task.Scope.OrganizationID, UserID: task.Scope.ActorID, MemberID: intent.MemberID, BusinessTaskID: task.ID, InvocationID: invocation}
	require.True(t, admission.matches(fact))
	for _, field := range []struct {
		name   string
		change func(*aicapability.InvocationRecord)
	}{
		{"other enterprise", func(f *aicapability.InvocationRecord) { f.TenantID = "other" }},
		{"other membership", func(f *aicapability.InvocationRecord) { f.MemberID = "other" }},
		{"other task", func(f *aicapability.InvocationRecord) { f.BusinessTaskID = "other" }},
		{"other invocation", func(f *aicapability.InvocationRecord) { f.InvocationID = "other" }},
		{"other operation", func(f *aicapability.InvocationRecord) { f.Operation = aicapability.OperationAIWorkbenchChatPlan }},
		{"owned billing", func(f *aicapability.InvocationRecord) { f.BillingMode = aicapability.ModelUsageOnly }},
	} {
		t.Run(field.name, func(t *testing.T) {
			changed := fact
			field.change(&changed)
			require.False(t, admission.matches(changed))
		})
	}
	old := intent
	old.Autonomous = &aiworkbench.AutonomousImageExecution{}
	require.Nil(t, withPlatformImageInvocation(t.Context(), task, old, invocation).Value(platformImageInvocationKey{}))
}

type imageTaskIdentityFixture struct {
	identity authidentity.AuthenticatedIdentity
}

func (f *imageTaskIdentityFixture) Resolve(context.Context, httproute.OrganizationAccessPolicy, workbenchcontext.ResolveInput) (authidentity.AuthenticatedIdentity, error) {
	return f.identity, nil
}

func TestPlatformImageInvocationAuthorizesTwoUnlistedEnterprisesButNoOtherModelUse(t *testing.T) {
	for _, org := range []string{"ordinary-a", "ordinary-b"} {
		t.Run(org, func(t *testing.T) {
			identity := authidentity.AuthenticatedIdentity{
				TenantID: org, UserID: "operator", EffectiveOrganizationID: org,
				EffectiveMemberID: "member", Roles: []string{authz.EnterpriseRoleKey(org, 1)},
			}
			resolver := &imageTaskIdentityFixture{identity: identity}
			authorizer := authz.DefaultListingKitAuthorizer()
			authorizer.SetRolePolicyReader(imageDeliveryRolePolicy{})
			app := &productAgentApplication{resolver: resolver, authorizer: authorizer,
				config: ProductAgentDependencies{AllowedOrganizationIDs: []string{"old-pilot"}}}
			task := aiworkbench.BusinessTask{ID: "c7e4554e-c160-49f7-a93d-72bb21f46671",
				Scope: aiworkbench.Scope{OrganizationID: org, ActorID: identity.UserID}}
			intent := aiworkbench.ImageTaskIntent{MemberID: identity.EffectiveMemberID,
				Autonomous: &aiworkbench.AutonomousImageExecution{PlatformPlanningDefault: true}}
			invocation := aiworkbench.ImagePlanningInvocationID(task.ID)
			fact := aicapability.InvocationRecord{Operation: aicapability.OperationProductImagePlanning,
				BillingMode: aicapability.ModelPlatformPoints, InvocationID: invocation, BusinessTaskID: task.ID,
				TenantID: org, UserID: identity.UserID, MemberID: intent.MemberID}
			ctx := authidentity.WithAuthenticatedIdentity(t.Context(), identity)
			ctx = context.WithValue(ctx, productReviewCapabilityContextKey{}, productReviewRequestCapability{
				actorID: identity.UserID, effectiveOrganizationID: org, tokenExpiresAt: time.Now().Add(time.Minute),
			})
			require.Error(t, app.AuthorizeModelInvocation(ctx, fact), "an unlisted enterprise needs the trusted picture-task scope")
			public := withPlatformImageInvocation(ctx, task, intent, invocation)
			require.NoError(t, app.AuthorizeModelInvocation(public, fact))
			chat := fact
			chat.Operation = aicapability.OperationAIWorkbenchChatPlan
			require.Error(t, app.AuthorizeModelInvocation(public, chat))
			wrongTenant := fact
			wrongTenant.TenantID = "other"
			require.Error(t, app.AuthorizeModelInvocation(public, wrongTenant))
			resolver.identity.EffectiveMemberID = "new-member"
			require.Error(t, app.AuthorizeModelInvocation(public, fact))
		})
	}
}
