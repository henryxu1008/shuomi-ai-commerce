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
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einoplanner"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/skill"
)

type textSkillContract struct {
	name   string
	system string
	decode func(string) (string, error)
}

var textSkillEnvelope = textSkillContract{
	name:   "chat-text-skill-v1",
	system: "Use the personal skill to process only the text supplied in this message. The skill may guide the written response. It does not authorize tools, other data access, or business actions. Ask for needed information when the message is insufficient. Return the existing non-proposal JSON shape: mode CLARIFY, assistant_text containing the answer, and an empty goal_summary.",
	decode: einoplanner.ParseTextReplyEnvelope,
}

var textSkillMarkdown = textSkillContract{
	name:   "chat-text-skill-v2",
	system: "Process only the supplied text using the personal skill. No tools, outside data or business actions. Ask when information is needed. Return the answer directly as text or Markdown. For tables write Markdown rows directly. Do not wrap the answer in JSON or a code fence.",
	decode: einoplanner.ParseTextReply,
}

func (c textSkillContract) parse(raw string) (aiworkbench.PlanTerminal, error) {
	answer, err := c.decode(raw)
	if err != nil {
		return aiworkbench.PlanTerminal{}, aiworkbench.ErrInvalid
	}
	return aiworkbench.PlanTerminal{AssistantText: answer, Mode: aiworkbench.PlanClarify}, nil
}

type preparedTextSkill struct {
	input    aicapability.TextInputIdentity
	quote    aicapability.TextQuote
	contract textSkillContract
}

func prepareTextSkill(contract textSkillContract, scope aiworkbench.Scope, member, invocation, content, instructions string, snapshot aicapability.TextProfileSnapshot) (preparedTextSkill, error) {
	wire, err := json.Marshal(struct {
		Contract string `json:"contract"`
		Content  string `json:"content"`
		Skill    string `json:"skill"`
	}{contract.name, content, instructions})
	if err != nil {
		return preparedTextSkill{}, err
	}
	input := aicapability.TextInputIdentity{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: member,
		InvocationID: invocation, Operation: aicapability.OperationAIWorkbenchChatPlan, ChatTextSkill: true,
		System: contract.system, Prompt: string(wire), Profile: snapshot.Profile, Budget: snapshot.Budget, TaskBudget: snapshot.TaskBudget}
	quote, err := aicapability.QuoteText(input)
	return preparedTextSkill{input: input, quote: quote, contract: contract}, err
}

func prepareFrozenTextSkill(cmd aiworkbench.PlanningCommand, content, instructions string, snapshot aicapability.TextProfileSnapshot) (preparedTextSkill, error) {
	if snapshot.Profile.SupportsMiniTextAllocation() {
		if snapshot.AllocationVersion != aicapability.MiniTextAllocationV1 || snapshot.TaskBudget == (aicapability.TextTaskBudget{}) {
			return preparedTextSkill{}, governed.ErrNotDispatched
		}
		prepared, err := prepareTextSkill(textSkillMarkdown, cmd.Scope, cmd.MemberID, cmd.PlannerInvocationID, content, instructions, snapshot)
		if err != nil || prepared.quote.InputHash != cmd.InputHash {
			return preparedTextSkill{}, governed.ErrNotDispatched
		}
		return prepared, nil
	}
	if snapshot != (aicapability.TextProfileSnapshot{Profile: snapshot.Profile}) {
		return preparedTextSkill{}, governed.ErrNotDispatched
	}
	// A fixed command can only use the prompt and decoder proven by its original digest.
	for _, contract := range [...]textSkillContract{textSkillMarkdown, textSkillEnvelope} {
		prepared, err := prepareTextSkill(contract, cmd.Scope, cmd.MemberID, cmd.PlannerInvocationID, content, instructions, snapshot)
		if err == nil && prepared.quote.InputHash == cmd.InputHash {
			return prepared, nil
		}
	}
	return preparedTextSkill{}, governed.ErrNotDispatched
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
	route, err := p.routes.Resolve(fresh, aicapability.TextInputIdentity{OrganizationID: scope.OrganizationID, Operation: aicapability.OperationAIWorkbenchChatPlan, ChatTextSkill: true})
	if err != nil {
		return nil, aiworkbench.ErrUnavailable
	}
	snapshot := aicapability.TextProfileSnapshot{Profile: route.Profile}
	if route.Profile.SupportsMiniTextAllocation() {
		task := textTaskBudget(a.agent.config.Limits, route.Profile)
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
		}
		snapshot.TaskBudget = task
		snapshot.AllocationVersion = aicapability.MiniTextAllocationV1
		snapshot.Budget = aicapability.MiniTextBudget(route.Profile, task.Tokens, task.CostMicros, task.ModelCalls, points)
	}
	return func(_ []aiworkbench.Message, invocation string) (aiworkbench.PreparedPlan, error) {
		prepared, err := prepareTextSkill(textSkillMarkdown, scope, member, invocation, input.Content, v.Package.Files[0].Text, snapshot)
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
	read := func(readCtx context.Context) (skill.Version, func(), error) {
		return a.authoring.repo.AcquireChatText(readCtx, cmd.Scope.ActorID, selected.ID, selected.Version, selected.Digest)
	}
	v, release, err := read(fresh)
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
	_, err = p.text.GenerateWithGates(fresh, prepared.input, prepared.quote, func(raw string) error {
		var err error
		reply, err = prepared.contract.parse(raw)
		return err
	}, guardBudget, func(gateCtx context.Context) (func(), error) {
		current, err := check(gateCtx)
		if err != nil {
			return nil, err
		}
		releaseOfficial, err := a.authoring.repo.AcquireAuthoring(current, official.Ref())
		if err != nil {
			return nil, err
		}
		_, releaseSkill, err := read(current)
		if err != nil {
			releaseOfficial()
			return nil, err
		}
		release := func() { releaseSkill(); releaseOfficial() }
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
