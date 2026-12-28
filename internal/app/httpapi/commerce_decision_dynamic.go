package httpapi

import (
	"context"
	"errors"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

// Without a separate current source-owner publication, the task authorization
// covers only the user's current text and the selected enterprise destination.
// Read authority is never an external-disclosure grant.
type messageOnlyCommerceDisclosure struct{ platform bool }

func (g messageOnlyCommerceDisclosure) AdmitsCommerceGoalDestination(ctx context.Context, id agent.ExecutionIdentity, p CommerceGoalProfile) bool {
	return ctx != nil && ctx.Err() == nil && id.Valid() && p.Model.CountedCommerceAction() &&
		p.Model.OwnedCommerceAction.Capacity.CurrentAt(time.Now()) &&
		(p.CredentialOwner == id.OrganizationID && p.Model.BillingMode == aicapability.ModelUsageOnly && p.MaxMicropoints == 0 ||
			g.platform && id.OrganizationID != credential.PlatformOwner && p.CredentialOwner == credential.PlatformOwner && p.Model.PlatformEnterpriseText() && p.MaxMicropoints > 0)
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
	var risk CommerceGoalPlatformRisk
	if textOnly {
		if ledger, ok := executor.Ledger.(platformActionLedger); ok && app.retainedFullCommerce && app.fullCommerceRouteOwner() == routes {
			risk = retainedCommerceRisk{ledger}
		}
		disclosure = messageOnlyCommerceDisclosure{platform: risk != nil}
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
		scoped, err := NewGovernedCommerceGoalModels(settings, routes, executor, disclosure, usage, risk)
		if err != nil {
			return none, true, err
		}
		p, selected, err := scoped.Resolve(fresh, id, chat)
		if errors.Is(err, routeconfig.ErrCommerceDocumentsRefresh) {
			return none, true, err
		}
		if err != nil || !selected || !p.Model.CountedCommerceAction() || p.Model.BillingMode != aicapability.ModelUsageOnly && risk == nil ||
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
		if !ok || i.TenantID != i.EffectiveOrganizationID || !app.admittedOrganization(i.TenantID) ||
			(p.Model.BillingMode == aicapability.ModelUsageOnly && i.TenantID != p.CredentialOwner) ||
			!p.Valid() || p.TextOnly != textOnly || !p.Model.CountedCommerceAction() {
			return nil, agent.ErrUnavailable
		}
		id := agent.ExecutionIdentity{OrganizationID: i.TenantID, ActorID: i.UserID, MemberID: i.EffectiveMemberID}
		if p.Model.BillingMode == aicapability.ModelPlatformPoints {
			// A frozen platform credential owner does not identify the consuming tenant.
			// Recheck the caller's explicitly selected route before binding the model.
			selected, err := app.retainedCommerceSelection(ctx, id.OrganizationID)
			if err != nil || !selected || risk == nil {
				return nil, agent.ErrUnavailable
			}
			q, revision, err := routes.CommerceDecisionRoute(ctx, id.OrganizationID)
			if err != nil || revision != p.Revision || q.Text == nil || q.CredentialOwner != p.CredentialOwner {
				return nil, agent.ErrUnavailable
			}
			current := *q.Text
			current.RoutingPolicyVersion = revision
			if current != p.Model {
				return nil, agent.ErrUnavailable
			}
		}
		return bindCommerceDecision(ctx, executor, risk, id, p, prior)
	}
	return out, nil
}
