package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	routeconfiguration "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einoplanner"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/skill"
)

const (
	textSkillContract = "chat-text-skill-v2"
	textSkillSystem   = "Process only the supplied text using the personal skill. No tools, outside data or business actions. Ask when information is needed. Return the answer directly as text or Markdown. For tables write Markdown rows directly. Do not wrap the answer in JSON or a code fence."
)

func parseTextSkillReply(raw string) (aiworkbench.PlanTerminal, error) {
	answer, err := einoplanner.ParseTextReply(raw)
	if err != nil {
		return aiworkbench.PlanTerminal{}, aiworkbench.ErrInvalid
	}
	return aiworkbench.PlanTerminal{AssistantText: answer, Mode: aiworkbench.PlanClarify}, nil
}

type preparedTextSkill struct {
	input aicapability.TextInputIdentity
	quote aicapability.TextQuote
}

func textSkillContext(ctx context.Context) context.Context {
	return routeconfiguration.WithWorkbenchPlanningSource(ctx, string(aicapability.OperationCommerceGoalDecision))
}

func textSkillRoute(org string) aicapability.TextInputIdentity {
	return aicapability.TextInputIdentity{OrganizationID: org, Operation: aicapability.OperationAIWorkbenchChatPlan, ChatTextSkill: true}
}

func prepareTextSkill(scope aiworkbench.Scope, member, invocation, content, instructions string, snapshot aicapability.TextProfileSnapshot) (preparedTextSkill, error) {
	wire, err := json.Marshal(struct {
		Contract string `json:"contract"`
		Content  string `json:"content"`
		Skill    string `json:"skill"`
	}{textSkillContract, content, instructions})
	if err != nil {
		return preparedTextSkill{}, err
	}
	input := textSkillRoute(scope.OrganizationID)
	input.ActorID, input.MemberID, input.InvocationID = scope.ActorID, member, invocation
	input.System, input.Prompt = textSkillSystem, string(wire)
	input.Profile, input.Budget, input.TaskBudget = snapshot.Profile, snapshot.Budget, snapshot.TaskBudget
	quote, err := aicapability.QuoteText(input)
	return preparedTextSkill{input: input, quote: quote}, err
}

func prepareFrozenTextSkill(cmd aiworkbench.PlanningCommand, content, instructions string, snapshot aicapability.TextProfileSnapshot) (preparedTextSkill, error) {
	if snapshot.Profile.SupportsBoundedTextAllocation() {
		if snapshot.AllocationVersion != aicapability.MiniTextAllocationV1 || snapshot.TaskBudget == (aicapability.TextTaskBudget{}) {
			return preparedTextSkill{}, governed.ErrNotDispatched
		}
	} else if snapshot != (aicapability.TextProfileSnapshot{Profile: snapshot.Profile}) {
		return preparedTextSkill{}, governed.ErrNotDispatched
	}
	prepared, err := prepareTextSkill(cmd.Scope, cmd.MemberID, cmd.PlannerInvocationID, content, instructions, snapshot)
	if err != nil || prepared.quote.InputHash != cmd.InputHash {
		return preparedTextSkill{}, governed.ErrNotDispatched
	}
	return prepared, nil
}

func (p *workbenchPlanner) admitTextSkill(ctx context.Context, scope aiworkbench.Scope, conversation aiworkbench.Conversation, input aiworkbench.MessageInput) (aiworkbench.PlanPreparer, error) {
	a := p.workbench
	if a == nil || p.text == nil || conversation.BusinessScope == nil || conversation.BusinessScope.Kind != "general" || !input.ValidSelection() {
		return nil, aiworkbench.ErrInvalid
	}
	fresh, member, err := a.authoringAccess(ctx, scope, conversation.ID, true)
	if err != nil {
		return nil, err
	}
	if _, err := a.authoring.skills.Authoring(fresh, skill.GeneralAuthoringVersion); err != nil {
		return nil, aiworkbench.ErrUnavailable
	}
	frozen, err := a.scopes.reader.Freeze(fresh, scope, conversation.ID, member, *conversation.BusinessScope)
	if err != nil {
		return nil, err
	}
	selected := input.TextSkill
	v, release, err := a.authoring.repo.AcquireChatText(fresh, scope.ActorID, selected.ID, selected.Version, selected.Digest)
	if err != nil {
		return nil, aiworkbench.ErrTextSkillUnavailable
	}
	release()
	route, err := p.routes.Resolve(textSkillContext(fresh), textSkillRoute(scope.OrganizationID))
	if err != nil {
		return nil, aiworkbench.ErrUnavailable
	}
	snapshot := aicapability.TextProfileSnapshot{Profile: route.Profile}
	if route.Profile.SupportsBoundedTextAllocation() {
		task := textTaskBudget(a.agent.config.Limits, route.Profile)
		task.ModelCalls = min(task.ModelCalls, 1)
		var points int64
		if route.Profile.BillingMode != aicapability.ModelUsageOnly {
			points, err = a.agent.availableAgentModelPoints(fresh, agent.ExecutionIdentity{
				OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: member,
			})
			if pointsUnavailable(err) {
				points = 0
			} else if err != nil {
				return nil, err
			}
			boundedMini := route.Profile.PlatformMiniUSD() && route.TextPurposeSpendLimits != (aicapability.TextPurposeSpendLimits{})
			if route.Profile.PlatformEnterpriseText() || boundedMini {
				task.CostMicros = min(task.CostMicros, route.TextPurposeSpendLimits.MaximumCostMicros)
				if limit := route.TextPurposeSpendLimits.MaximumMicropoints; limit > 0 {
					points = min(points, limit)
				}
			}
		}
		snapshot.TaskBudget = task
		snapshot.AllocationVersion = aicapability.MiniTextAllocationV1
		snapshot.Budget = aicapability.MiniTextBudget(route.Profile, task.Tokens, task.CostMicros, task.ModelCalls, points)
	}
	return func(_ []aiworkbench.Message, invocation string) (aiworkbench.PreparedPlan, error) {
		prepared, err := prepareTextSkill(scope, member, invocation, input.Content, v.Package.Files[0].Text, snapshot)
		if errors.Is(err, aicapability.ErrTextBudgetInsufficient) {
			return aiworkbench.PreparedPlan{}, err
		}
		if errors.Is(err, aicapability.ErrTextInputLimit) {
			return aiworkbench.PreparedPlan{}, aiworkbench.ErrTextSkillInputLimit
		}
		if err != nil {
			return aiworkbench.PreparedPlan{}, aiworkbench.ErrInvalid
		}
		profile, err := snapshot.Encode()
		if err != nil {
			return aiworkbench.PreparedPlan{}, aiworkbench.ErrUnavailable
		}
		return aiworkbench.PreparedPlan{FrozenScope: &frozen, MemberID: member, InputHash: prepared.quote.InputHash,
			ModelProfile: profile, Deadline: time.Now().Add(route.Profile.DeadlineBound)}, nil
	}, nil
}

func (p *workbenchPlanner) replyWithTextSkill(ctx context.Context, cmd aiworkbench.PlanningCommand, history []aiworkbench.Message, snapshot aicapability.TextProfileSnapshot) (aiworkbench.PlanTerminal, error) {
	a := p.workbench
	if a == nil || a.authoring == nil || p.text == nil || !cmd.ScopeRef().Valid() || cmd.FrozenScope.Scope.Kind != "general" || cmd.FrozenScope.StoreChoice != nil || len(history) == 0 {
		return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
	}
	message := history[len(history)-1]
	if message.ID != cmd.UserMessageID || message.Sequence != cmd.SourceSequence || message.Author != aiworkbench.AuthorUser {
		return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
	}
	check := func(gateCtx context.Context) (context.Context, error) {
		fresh, member, err := a.authoringAccess(gateCtx, cmd.Scope, cmd.ConversationID, true)
		if err != nil || member != cmd.MemberID {
			return nil, governed.ErrNotDispatched
		}
		identity, ok := authidentity.AuthenticatedIdentityFromContext(fresh)
		if !ok || a.scopes.reader.Check(authidentity.WithAuthenticatedIdentity(fresh, identity), *cmd.FrozenScope, member, true) != nil {
			return nil, governed.ErrNotDispatched
		}
		return fresh, nil
	}
	ctx, cancel := context.WithDeadline(ctx, cmd.Deadline)
	defer cancel()
	fresh, err := check(ctx)
	if err != nil {
		return aiworkbench.PlanTerminal{}, err
	}
	official, err := a.authoring.skills.Authoring(fresh, skill.GeneralAuthoringVersion)
	if err != nil {
		return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
	}
	selected := cmd.WorkScope.TextSkill
	v, release, err := a.authoring.repo.AcquireChatText(fresh, cmd.Scope.ActorID, selected.ID, selected.Version, selected.Digest)
	if err != nil {
		return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
	}
	release()
	prepared, err := prepareFrozenTextSkill(cmd, message.Content, v.Package.Files[0].Text, snapshot)
	if err != nil {
		return aiworkbench.PlanTerminal{}, err
	}
	var guardBudget func(context.Context) error
	if snapshot.AllocationVersion == aicapability.MiniTextAllocationV1 {
		guardBudget = func(context.Context) error {
			if !textTaskBudget(a.agent.config.Limits, snapshot.Profile).Covers(prepared.quote) {
				return governed.ErrNotDispatched
			}
			return nil
		}
	}
	var reply aiworkbench.PlanTerminal
	_, err = p.text.GenerateWithGates(governed.WithSkillFence(textSkillContext(fresh)), prepared.input, prepared.quote, func(raw string) error {
		var err error
		reply, err = parseTextSkillReply(raw)
		return err
	}, guardBudget, func(gateCtx context.Context) (func(), error) {
		current, err := check(gateCtx)
		if err != nil {
			return nil, err
		}
		release, err := a.authoring.repo.AcquireChatTextWithAuthoring(current, official.Ref(), cmd.Scope.ActorID, selected.ID, selected.Version, selected.Digest)
		if err != nil {
			return nil, err
		}
		if guardBudget != nil {
			if err := guardBudget(gateCtx); err != nil {
				release()
				return nil, err
			}
		}
		return release, nil
	})
	return reply, err
}
