package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	orgresourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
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

func TestPublicImageTaskReadsRequireBothTaskAndImagePermission(t *testing.T) {
	const org = "ordinary-enterprise"
	role := authz.EnterpriseRoleKey(org, 1)
	identity := authidentity.AuthenticatedIdentity{
		TenantID: org, UserID: "actor", EffectiveOrganizationID: org,
		EffectiveMemberID: "member", TokenExpiresAt: time.Now().Add(time.Minute), Roles: []string{role},
	}
	for _, tc := range []struct {
		name    string
		modules []string
		allowed bool
	}{
		{"image only", []string{"images"}, false},
		{"task only", []string{"tasks"}, false},
		{"image and task", []string{"tasks", "images"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			authorizer := authz.DefaultListingKitAuthorizer()
			authorizer.SetRolePolicyReader(imageTaskModulesFixture{role: role, modules: tc.modules})
			app := &aiWorkbenchApplication{resolver: &imageTaskIdentityFixture{identity: identity}, authorizer: authorizer}
			request := httptest.NewRequest(http.MethodGet, workbenchTaskBase, nil).WithContext(authidentity.WithAuthenticatedIdentity(t.Context(), identity))
			request.Header.Set("Authorization", "Bearer fixture-token")
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = request
			ctx, scope, err := app.bindImageTaskRead(c, authz.PermissionWorkbenchTaskRead)
			if !tc.allowed {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, aiworkbench.Scope{OrganizationID: org, ActorID: identity.UserID}, scope)
			require.Equal(t, true, ctx.Value(imageTasksOnlyKey{}))
		})
	}
}

type imageTaskModulesFixture struct {
	role    string
	modules []string
}

func (f imageTaskModulesFixture) RoleModules(context.Context, string, []string) (map[string][]string, error) {
	return map[string][]string{f.role: f.modules}, nil
}

type absentImageInventory struct{}

func (absentImageInventory) ReadImageSetInventory(context.Context, asset.InventoryScope) (asset.ImageSetInventory, error) {
	return asset.ImageSetInventory{}, asset.ErrDeliveryNotFound
}

func TestPublicImageTaskRecoveryStaysAvailableWithoutACurrentModel(t *testing.T) {
	a := &fullImageApplication{
		imageTasks:               &aiWorkbenchApplication{allowedOrganizationIDs: []string{"legacy-only"}},
		deliveryTaskStartEnabled: true,
		delivery:                 &asset.ImageDeliveryService{BatchEnabled: true},
		inventories:              absentImageInventory{},
	}
	identity := imageagent.ExecutionIdentity{TenantID: "ordinary-enterprise", UserID: "operator", MemberID: "member"}
	flags := a.deliveryOptions(t.Context(), identity, imageagent.ImageSourceBinding{ProductID: "product"})
	require.Equal(t, true, flags["taskSupported"])
	require.NotContains(t, flags, "taskStartSupported")
	require.NotContains(t, flags, "autonomousSupported")
}

func TestImagePlanningHoldRequiresOriginalDispatchAndLiveWorker(t *testing.T) {
	agent := &productAgentApplication{points: &orgresourceadapter.GormModelInvocationRepository{}}
	worker := *agent
	scope := aiworkbench.Scope{OrganizationID: "org", ActorID: "actor"}
	fact := aicapability.InvocationRecord{Operation: aicapability.OperationProductImagePlanning, BillingMode: aicapability.ModelPlatformPoints,
		TenantID: scope.OrganizationID, UserID: scope.ActorID, MemberID: "member", BusinessTaskID: "task", InvocationID: "first",
		InputHash: "quote", ReserveBeforeSend: true, Outcome: aicapability.InvocationDispatched, SettlementVersion: aicapability.InvocationDirectSettlementV1}
	var revoked error
	var checks int
	ctx := context.WithValue(t.Context(), imagePlanningHoldKey{}, imagePlanningHold{owner: worker.points, inputHash: "quote",
		invocation: platformImageInvocation{scope: scope, member: "member", task: "task", invocation: "first"},
		check:      func(context.Context) error { checks++; return revoked }})
	require.Error(t, agent.AuthorizeModelInvocation(t.Context(), fact))
	require.Error(t, (&productAgentApplication{points: &orgresourceadapter.GormModelInvocationRepository{}}).AuthorizeModelInvocation(ctx, fact))
	for _, change := range []func(*aicapability.InvocationRecord){
		func(f *aicapability.InvocationRecord) { f.InputHash = "changed" },
		func(f *aicapability.InvocationRecord) { f.InvocationID = "retry" },
		func(f *aicapability.InvocationRecord) { f.MemberID = "other" },
		func(f *aicapability.InvocationRecord) { f.ReserveBeforeSend = false },
		func(f *aicapability.InvocationRecord) { f.Outcome = aicapability.InvocationSucceeded },
	} {
		changed := fact
		change(&changed)
		require.Error(t, agent.AuthorizeModelInvocation(ctx, changed))
	}
	require.Zero(t, checks)
	require.NoError(t, agent.AuthorizeModelInvocation(ctx, fact))
	revoked = context.Canceled
	require.ErrorIs(t, agent.AuthorizeModelInvocation(ctx, fact), revoked)
	require.Equal(t, 2, checks)
}
