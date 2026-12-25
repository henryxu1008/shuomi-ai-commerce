package httpapi

import (
	"context"
	"errors"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	agentmodel "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/agent/einomodel"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

// Without a separate current source-owner publication, the task authorization
// covers only the user's current text and the selected enterprise destination.
// Read authority is never an external-disclosure grant.
type messageOnlyCommerceDisclosure struct{}

func (messageOnlyCommerceDisclosure) AdmitsCommerceGoalDestination(ctx context.Context, id agent.ExecutionIdentity, p CommerceGoalProfile) bool {
	return ctx != nil && ctx.Err() == nil && id.Valid() && p.Model.CountedCommerceAction() &&
		p.Model.OwnedCommerceAction.Capacity.CurrentAt(time.Now()) && p.CredentialOwner == id.OrganizationID &&
		p.Model.BillingMode == aicapability.ModelUsageOnly && p.MaxMicropoints == 0
}

func (g messageOnlyCommerceDisclosure) AuthorizeCommerceGoalDisclosure(ctx context.Context, id agent.ExecutionIdentity, p CommerceGoalProfile, b agent.Binding, h []agent.Observation) error {
	if !g.AdmitsCommerceGoalDestination(ctx, id, p) || !p.TextOnly || !b.Valid() ||
		b.ContextKind != agent.MessageGoalContextKind || b.MessageGoal.MemberID != id.MemberID ||
		b.MessageGoal.ProjectID != p.ProjectID {
		return agent.ErrUnavailable
	}
	// The caller checks all original owner observations before this gate.
	// This is specifically a destination restriction, not a denied local read.
	if hasGoalReads(h) {
		return agent.ErrMessageGoalLocalOnly
	}
	return nil
}

// The dynamic path constructs the same existing governed model, with settings
// derived per message from the original current Chat/project owner. A caller
// cannot supply another organization, project, model, or private evidence.
// The optional disclosure owner is independent of model configuration; absent
// that owner, only the explicitly confirmed current user message can leave.
func newDynamicCommerceGoalModels(app *aiWorkbenchApplication, routes *routeconfig.SharedModelService, executor *governed.Executor, usage CommerceGoalUsageReader, disclosure CommerceGoalDisclosure) (*CommerceGoalModels, error) {
	if app == nil || app.store == nil || !app.canAttachCommerceGoal(true) || routes == nil || executor == nil || usage == nil {
		return nil, agent.ErrUnavailable
	}
	textOnly := disclosure == nil
	if textOnly {
		disclosure = messageOnlyCommerceDisclosure{}
	}
	out := &CommerceGoalModels{governed: true, dynamic: true, disclosure: disclosure, readUsage: usage}
	out.Resolve = func(ctx context.Context, id agent.ExecutionIdentity, chat string) (CommerceGoalProfile, bool, error) {
		var none CommerceGoalProfile
		if !id.Valid() || !agent.ValidID(chat) || !app.admittedOrganization(id.OrganizationID) {
			return none, false, agent.ErrUnavailable
		}
		scope := aiworkbench.Scope{OrganizationID: id.OrganizationID, ActorID: id.ActorID}
		fresh, c, member, err := app.checkGeneralConversation(ctx, scope, chat, authz.PermissionWorkbenchChatRead, false)
		if err != nil || c.BusinessScope == nil || c.BusinessScope.TrialQuoteOnly || member != id.MemberID {
			return none, true, agent.ErrUnavailable
		}
		if app.retainedFullCommerce {
			selected, err := app.retainedCommerceSelection(fresh, id.OrganizationID)
			if err != nil {
				return none, true, err
			}
			if !selected {
				return none, false, nil
			}
		}
		if !app.goalExecutionAllowed(fresh, scope, member) {
			return none, true, agent.ErrUnavailable
		}
		frozen, err := app.scopes.reader.Freeze(fresh, scope, chat, member, *c.BusinessScope)
		if err != nil || !frozen.Scope.Valid() {
			return none, true, agent.ErrUnavailable
		}
		limits := app.commerceGoalLimits()
		limits.Steps = min(16, limits.Steps)
		limits.ModelCalls = min(4, limits.ModelCalls)
		limits.Runtime = min(2*time.Minute, limits.Runtime)
		settings := aiworkbench.CommerceGoalSettings{OrganizationID: id.OrganizationID, ProjectID: frozen.Scope.ProjectID,
			DisclosureRevision: frozen.Digest(), Limits: limits}
		// No platform risk owner is installed here. The existing factory
		// refuses platform points and preserves the same selected-purpose
		// admission and original task grant construction.
		scoped, err := NewGovernedCommerceGoalModels(settings, routes, executor, disclosure, usage)
		if err != nil {
			return none, true, err
		}
		p, selected, err := scoped.Resolve(fresh, id, chat)
		if errors.Is(err, routeconfig.ErrCommerceDocumentsRefresh) {
			return none, true, err
		}
		if err != nil || !selected || !p.Model.CountedCommerceAction() || p.Model.BillingMode != aicapability.ModelUsageOnly ||
			p.Limits.Tokens <= 16 || p.Model.CommerceExecutionVersion == "" && p.Limits.Tokens < p.Model.MaximumPromptTokens+p.Model.MaximumCompletionTokens {
			return none, true, agent.ErrUnavailable
		}
		p.TextOnly = textOnly
		if !p.Valid() {
			return none, true, agent.ErrUnavailable
		}
		return p, true, nil
	}
	out.Bind = func(ctx context.Context, p CommerceGoalProfile, prior []aicapability.PlainReplyTurn) (agent.GovernedModel, error) {
		i, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
		if !ok || i.TenantID != i.EffectiveOrganizationID || i.TenantID != p.CredentialOwner ||
			!p.Valid() || p.TextOnly != textOnly || !p.Model.CountedCommerceAction() {
			return nil, agent.ErrUnavailable
		}
		return agentmodel.NewCommerceDecisionModel(executor, agent.ExecutionIdentity{OrganizationID: i.TenantID, ActorID: i.UserID, MemberID: i.EffectiveMemberID}, p, prior)
	}
	return out, nil
}
