package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strconv"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	agentmodel "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/agent/einomodel"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
)

// Use the read-only selection on the same executor that generates each round.
func (a *aiWorkbenchApplication) commerceRouteOwner() *routeconfig.SharedModelService {
	if a == nil || a.agent == nil {
		return nil
	}
	read, ok := a.agent.config.CurrentTextPolicies.(qualified.SharedTextReader)
	if !ok {
		return nil
	}
	s, _ := read.Service.(*routeconfig.SharedModelService)
	return s
}

type CommerceGoalDisclosure interface {
	AdmitsCommerceGoalDestination(context.Context, agent.ExecutionIdentity, CommerceGoalProfile) bool
	AuthorizeCommerceGoalDisclosure(context.Context, agent.ExecutionIdentity, CommerceGoalProfile, agent.Binding, []agent.Observation) error
}

// This optional owner must be an existing approved deployment-wide payer gate.
// It covers all tenants/replicas sharing the payer: rate, concurrent sends and
// unresolved outcomes. Returning the transport cleanup can release an active
// permit, never remove a durable unknown. Neither callback manages funds.
type CommerceGoalPlatformRisk interface {
	AllowCommerceGoalRoute(context.Context, agent.ExecutionIdentity, CommerceGoalProfile) error
	AdmitCommerceGoalSend(context.Context, agent.ExecutionIdentity, CommerceGoalProfile, string, string) (func(), error)
}
type CommerceGoalUsageReader interface {
	ReadCommerceGoalUsage(context.Context, string, string, string, string) (aicapability.CommerceGoalUsage, error)
}
type commerceGoalOfferView struct {
	RouteRevision  string                        `json:"routeRevision,omitempty"`
	Revision       string                        `json:"revision"`
	Model          string                        `json:"model"`
	BillingMode    aicapability.ModelBillingMode `json:"billingMode"`
	MaxMicropoints string                        `json:"maxMicropoints"`
	MaxModelCalls  int                           `json:"maxModelCalls"`
	TextOnly       bool                          `json:"textOnly,omitempty"`
}

func commerceOffer(p CommerceGoalProfile, id agent.ExecutionIdentity, chat string) *commerceGoalOfferView {
	v := p.OfferRevision(id, chat)
	if v == "" {
		return nil
	}
	return &commerceGoalOfferView{Revision: v, Model: p.Model.ModelID, BillingMode: p.Model.BillingMode, MaxMicropoints: strconv.FormatInt(p.MaxMicropoints, 10), MaxModelCalls: p.Limits.ModelCalls, TextOnly: p.TextOnly}
}

// Metadata selection and actual invocation both use the enterprise's existing
// model-purpose reader. Neither supported model names nor a replacement payer
// are picked by the Chat handler. Production never constructs this by default.
func NewGovernedCommerceGoalModels(settings aiworkbench.CommerceGoalSettings, routes *routeconfig.SharedModelService, executor *governed.Executor, disclosure CommerceGoalDisclosure, usage CommerceGoalUsageReader, platform ...CommerceGoalPlatformRisk) (*CommerceGoalModels, error) {
	if len(platform) > 1 || !settings.Valid() || routes == nil || executor == nil || disclosure == nil || usage == nil {
		return nil, agent.ErrUnavailable
	}
	var risk CommerceGoalPlatformRisk
	if len(platform) == 1 {
		risk = platform[0]
	}
	out := &CommerceGoalModels{governed: true, disclosure: disclosure, readUsage: usage}
	out.Resolve = func(ctx context.Context, id agent.ExecutionIdentity, chat string) (CommerceGoalProfile, bool, error) {
		empty := CommerceGoalProfile{}
		if id.OrganizationID != settings.OrganizationID {
			return empty, false, nil
		}
		if !agent.ValidID(id.ActorID) || !agent.ValidID(id.MemberID) || !agent.ValidID(chat) {
			return empty, true, agent.ErrUnavailable
		}
		q, rev, err := routes.CommerceDecisionRoute(ctx, id.OrganizationID)
		if errors.Is(err, routeconfig.ErrCommerceDocumentsRefresh) {
			return empty, true, err
		}
		if err != nil || !q.Ready || q.OrganizationID != id.OrganizationID || q.Category != routeconfig.ModelCategoryText || rev == "" || q.Reference.ID == "" || q.Reference.Version == "" || q.BoundEvidenceVersion == "" {
			return empty, true, agent.ErrUnavailable
		}
		const op = string(aicapability.OperationCommerceGoalDecision)
		m, ok := q.TextProfiles[op]
		if !ok {
			return empty, true, agent.ErrUnavailable
		}
		m.RoutingPolicyVersion = rev // same binding as SharedTextReader.ReadPolicy
		owner := q.CredentialOwner
		points := settings.MaxMicropoints
		limits := settings.Limits
		switch m.BillingMode {
		case aicapability.ModelPlatformPoints:
			if m.CountedCommerceAction() {
				if _, ok := risk.(retainedCommerceRisk); !ok {
					return empty, true, agent.ErrUnavailable
				}
				limits, points = commercePlatformLimits(limits, m)
				if settings.MaxMicropoints > 0 {
					points = min(points, settings.MaxMicropoints)
				}
			}
			// A missing native direct-settlement gate must not fall back to
			// reserving customer funds. Metadata discovery never calls the gate.
			gate, prepared := executor.Ledger.(interface {
				CommerceGoalDirectPrepared() bool
				CheckCommerceGoalSpend(context.Context, aicapability.InvocationRecord) error
			})
			if risk == nil || owner != credential.PlatformOwner || points <= 0 || !prepared || !gate.CommerceGoalDirectPrepared() {
				return empty, true, agent.ErrUnavailable
			}
			if cap := q.TextPurposeSpendLimits[op]; cap.MaximumMicropoints > 0 {
				points = min(points, cap.MaximumMicropoints)
			}
		case aicapability.ModelUsageOnly:
			if owner != "" && owner != id.OrganizationID {
				return empty, true, agent.ErrUnavailable
			}
			owner = id.OrganizationID
			points = 0
		default:
			return empty, true, agent.ErrUnavailable
		}
		// Qualification binds both the specific owner evidence and the exact
		// commercial protocol. No API key, raw secret, prior chat, or private proof.
		raw, err := json.Marshal(struct {
			Reference                               routeconfig.ModelBindingReference
			Evidence, ProfileVersion, Owner, Source string
			Profile                                 aicapability.ModelProfile
		}{q.Reference, q.BoundEvidenceVersion, q.ProfileVersion, owner, q.Source, m})
		if err != nil {
			return empty, true, agent.ErrUnavailable
		}
		digest := sha256.Sum256(raw)
		p := CommerceGoalProfile{RouteID: q.Reference.ID, Revision: rev, ProjectID: settings.ProjectID, Limits: limits, Model: m, Qualification: hex.EncodeToString(digest[:]), MaxMicropoints: points, DisclosureRevision: settings.DisclosureRevision, CredentialOwner: owner}
		if !p.Valid() {
			return empty, true, agent.ErrUnavailable
		}
		if !disclosure.AdmitsCommerceGoalDestination(ctx, id, p) || m.BillingMode == aicapability.ModelPlatformPoints && risk.AllowCommerceGoalRoute(ctx, id, p) != nil {
			return empty, true, agent.ErrUnavailable
		}
		return p, true, nil
	}
	out.Bind = func(ctx context.Context, p CommerceGoalProfile, prior []aicapability.PlainReplyTurn) (agent.GovernedModel, error) {
		i, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
		if !ok || i.EffectiveOrganizationID != i.TenantID || i.TenantID != settings.OrganizationID {
			return nil, agent.ErrUnavailable
		}
		id := agent.ExecutionIdentity{OrganizationID: i.TenantID, ActorID: i.UserID, MemberID: i.EffectiveMemberID}
		return bindCommerceDecision(ctx, executor, risk, id, p, prior)
	}
	return out, nil
}

func bindCommerceDecision(ctx context.Context, executor *governed.Executor, risk CommerceGoalPlatformRisk, id agent.ExecutionIdentity, p CommerceGoalProfile, prior []aicapability.PlainReplyTurn) (agent.GovernedModel, error) {
	if p.Model.BillingMode == aicapability.ModelPlatformPoints {
		if risk == nil || !p.Valid() || risk.AllowCommerceGoalRoute(ctx, id, p) != nil {
			return nil, agent.ErrUnavailable
		}
		return agentmodel.NewCommerceDecisionModel(executor, id, p, prior, func(ctx context.Context, in aicapability.TextInputIdentity) (func(), error) {
			if in.Operation != aicapability.OperationCommerceGoalDecision || in.OrganizationID != id.OrganizationID || in.ActorID != id.ActorID || in.MemberID != id.MemberID || in.Profile != p.Model || !agent.ValidID(in.AgentRunID) || !agent.ValidID(in.InvocationID) || in.CommerceTaskBudget == nil || in.CommerceTaskBudget.Qualification != p.Qualification || in.CommerceTaskBudget.MaxMicropoints != p.MaxMicropoints || p.Model.CountedCommerceAction() && in.CommerceTaskBudget.MaxCostMicros != p.Limits.CostMicros {
				return nil, agent.ErrUnavailable
			}
			return risk.AdmitCommerceGoalSend(ctx, id, p, in.AgentRunID, in.InvocationID)
		})
	}
	return agentmodel.NewCommerceDecisionModel(executor, id, p, prior)
}

// Source-owner opt-in applies only to the existing research view of one
// project. The gateway has already reverified the canonical observations,
// and all its reads in a project-bound run enforce that same frozen project.
type configuredCommerceDestination struct {
	d aiworkbench.CommerceGoalDeployment
}

func (g configuredCommerceDestination) AdmitsCommerceGoalDestination(ctx context.Context, id agent.ExecutionIdentity, p CommerceGoalProfile) bool {
	d := g.d
	dest := aiworkbench.CommerceGoalDestination{Owner: p.CredentialOwner, ConnectionID: p.Model.ConnectionID, CredentialVersion: p.Model.CredentialVersion, EndpointDigest: p.Model.EndpointIdentityDigest}
	return ctx != nil && ctx.Err() == nil && d.Valid() && p.Qualified() && id.Valid() && d.Task.OrganizationID == id.OrganizationID && d.Task.ProjectID == p.ProjectID && d.Task.DisclosureRevision == p.DisclosureRevision && slices.Contains(d.Destinations, dest)
}
func (g configuredCommerceDestination) AuthorizeCommerceGoalDisclosure(ctx context.Context, id agent.ExecutionIdentity, p CommerceGoalProfile, b agent.Binding, _ []agent.Observation) error {
	if !g.AdmitsCommerceGoalDestination(ctx, id, p) || !b.Valid() || b.ContextKind != agent.MessageGoalContextKind || b.MessageGoal.ProjectID != g.d.Task.ProjectID || b.MessageGoal.MemberID != id.MemberID {
		return agent.ErrUnavailable
	}
	return nil
}
