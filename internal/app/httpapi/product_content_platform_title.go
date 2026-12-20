package httpapi

import (
	"context"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	einoplanner "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einoplanner"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
)

type platformTextTitleRoundKey struct{}

// The active ADK round supplies the invocation key before it is recorded by
// the shared send gate. The persisted Task and claimed Run bind that key to
// the same Workbench execution. An HTTP request cannot supply this context.
type platformTextTitleRound struct {
	input      aicapability.TextInputIdentity
	request    agent.Request
	beforeSend func(context.Context) error
}

func (a *productAgentApplication) authorizePlatformTextTitle(ctx context.Context, input aicapability.TextInputIdentity) error {
	if a == nil || !a.platformTextTitleSelected(input.OrganizationID) || !agentconfig.BailianNativeTitleProfile(input.Profile) {
		return review.ErrForbidden
	}
	return a.authorizePlatformTextRound(ctx, input, agentconfig.NativeTitleWorkbenchRequest)
}

func (a *productAgentApplication) authorizePlatformTextDescription(ctx context.Context, input aicapability.TextInputIdentity) error {
	if a == nil || !a.platformTextDescriptionSelected(input.OrganizationID) || !platformTextDescriptionProfile(input.Profile) {
		return review.ErrForbidden
	}
	return a.authorizePlatformTextRound(ctx, input, agentconfig.NativeDescriptionWorkbenchRequest)
}

func (a *productAgentApplication) authorizePlatformTextSellingPoints(ctx context.Context, input aicapability.TextInputIdentity) error {
	if a == nil || !a.platformTextSellingPointsSelected(input.OrganizationID) || !platformTextSellingPointsProfile(input.Profile) {
		return review.ErrForbidden
	}
	return a.authorizePlatformTextRound(ctx, input, agentconfig.NativeSellingPointsWorkbenchRequest)
}

func (a *productAgentApplication) authorizePlatformTextRound(ctx context.Context, input aicapability.TextInputIdentity,
	qualifiedRequest func(agent.Request) bool,
) error {
	if a == nil || a.workbenchScopes == nil || ctx == nil {
		return review.ErrForbidden
	}
	round, ok := ctx.Value(platformTextTitleRoundKey{}).(platformTextTitleRound)
	if !ok || round.beforeSend == nil ||
		input.Operation != aicapability.OperationProductContentDecision ||
		round.input.OrganizationID != input.OrganizationID || round.input.ActorID != input.ActorID ||
		round.input.MemberID != input.MemberID || round.input.BusinessTaskID != input.BusinessTaskID ||
		round.input.AgentRunID != input.AgentRunID || round.input.InvocationID != input.InvocationID ||
		round.input.Profile != input.Profile {
		return review.ErrForbidden
	}
	return a.authorizeNativeWorkbenchRound(ctx, input, round, qualifiedRequest)
}

func (a *productAgentApplication) authorizeNativeWorkbenchRound(ctx context.Context, input aicapability.TextInputIdentity,
	round platformTextTitleRound, qualifiedRequest func(agent.Request) bool,
) error {
	r := round.request
	if !qualifiedRequest(r) || r.RuntimeVersion != agent.RuntimeADKNativeContentV1 {
		return review.ErrForbidden
	}
	identity, err := a.freshWorkbenchIdentity(ctx, authz.PermissionWorkbenchChatUse)
	if err != nil || identity.TenantID != input.OrganizationID || identity.UserID != input.ActorID || identity.EffectiveMemberID != input.MemberID {
		return review.ErrForbidden
	}
	ctx = authidentity.WithAuthenticatedIdentity(ctx, identity)
	owner := aiworkbench.Scope{OrganizationID: input.OrganizationID, ActorID: input.ActorID}
	task, err := a.workbenchScopes.store.TaskForExecution(ctx, owner, r.Key)
	if err != nil || task.ID != input.BusinessTaskID || task.ConfigurationSnapshotRef != r.ConfigurationSnapshotRef ||
		task.WorkbenchContextRef != r.WorkbenchContextRef || task.ScheduledOccurrenceID != "" {
		return review.ErrForbidden
	}
	frozen, err := a.workbenchScopes.authorizedFrozenScope(ctx, owner, r.WorkbenchContextRef, false)
	if err != nil || frozen.MemberID != input.MemberID || !einoplanner.IsGeneralScopeWithoutStore(&frozen) || frozen.Scope.TrialQuoteOnly {
		return review.ErrForbidden
	}
	scope := agent.Scope{OrganizationID: input.OrganizationID, ActorID: input.ActorID}
	run, found, err := a.store.Lookup(ctx, scope, r.Binding, r.Key)
	if err != nil || !found || run.State.RunID != input.AgentRunID || run.State.Phase != agent.Running ||
		run.State.Request.ConfigurationSnapshotRef != r.ConfigurationSnapshotRef || run.State.Request.WorkbenchContextRef != r.WorkbenchContextRef ||
		!time.Now().Before(run.State.Deadline) {
		return review.ErrForbidden
	}
	return round.beforeSend(ctx)
}
