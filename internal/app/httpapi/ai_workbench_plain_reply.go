package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einoplanner"
)

var errPlainReplyUnavailable = errors.New("ordinary reply connection unavailable")

const plainReplySystem = "You are 硕米, a conversational assistant. Answer the current message directly, in the user's language, as concise text or Markdown. You have no tools, history, store access or business data. Never claim to have taken an action. For requests needing a business action, guide the user to select the appropriate product or action in Chat."

func (a *aiWorkbenchApplication) plainReplyEnabled(org string) bool {
	return a != nil && a.admittedOrganization(org) && org == a.plainReplyOrganizationID && !a.conversationOnly && a.plan != nil && a.plan.routes != nil && a.plan.text != nil
}

func plainReplyRoute(org string) aicapability.TextInputIdentity {
	return aicapability.TextInputIdentity{OrganizationID: org, Operation: aicapability.OperationAIWorkbenchChatPlan, ChatPlainReply: true}
}

func preparePlainReply(scope aiworkbench.Scope, member, invocation, content string, snapshot aicapability.TextProfileSnapshot) (aicapability.TextInputIdentity, aicapability.TextQuote, error) {
	in := plainReplyRoute(scope.OrganizationID)
	in.ActorID, in.MemberID, in.InvocationID = scope.ActorID, member, invocation
	in.System, in.Prompt = plainReplySystem, content
	in.Profile, in.Budget, in.TaskBudget = snapshot.Profile, snapshot.Budget, snapshot.TaskBudget
	q, err := aicapability.QuoteText(in)
	return in, q, err
}

func (p *workbenchPlanner) admitPlainReply(ctx context.Context, scope aiworkbench.Scope, c aiworkbench.Conversation, input aiworkbench.MessageInput) (aiworkbench.PlanPreparer, error) {
	a := p.workbench
	if !a.plainReplyEnabled(scope.OrganizationID) {
		return nil, errPlainReplyUnavailable
	}
	if !input.ValidSelection() || input.PlainReply != aiworkbench.PlainReplyVersion || c.BusinessScope == nil || c.BusinessScope.Kind != "general" || c.BusinessScope.TrialQuoteOnly {
		return nil, aiworkbench.ErrInvalid
	}
	fresh, conversation, member, err := a.checkGeneralConversation(ctx, scope, c.ID, authz.PermissionWorkbenchChatUse, false)
	if err != nil {
		return nil, err
	}
	f, err := a.scopes.reader.Freeze(fresh, scope, c.ID, member, *conversation.BusinessScope)
	if err != nil {
		return nil, err
	}
	route, err := p.routes.Resolve(fresh, plainReplyRoute(scope.OrganizationID))
	if err != nil {
		return nil, errPlainReplyUnavailable
	}
	budget := textTaskBudget(p.agent.config.Limits, route.Profile)
	budget.ModelCalls = min(1, budget.ModelCalls)
	snapshot := aicapability.TextProfileSnapshot{Profile: route.Profile, TaskBudget: budget, AllocationVersion: aicapability.MiniTextAllocationV1,
		Budget: aicapability.MiniTextBudget(route.Profile, budget.Tokens, budget.CostMicros, budget.ModelCalls, 0)}
	raw, err := snapshot.Encode()
	if err != nil {
		return nil, errPlainReplyUnavailable
	}
	return func(history []aiworkbench.Message, invocation string) (aiworkbench.PreparedPlan, error) {
		if len(history) != 1 || history[0].Author != aiworkbench.AuthorUser || history[0].Content != input.Content || history[0].ConversationID != c.ID {
			return aiworkbench.PreparedPlan{}, aiworkbench.ErrInvalid
		}
		_, quote, err := preparePlainReply(scope, member, invocation, history[0].Content, snapshot)
		if errors.Is(err, aicapability.ErrTextInputLimit) || errors.Is(err, aicapability.ErrTextBudgetInsufficient) {
			return aiworkbench.PreparedPlan{}, err
		}
		if err != nil {
			return aiworkbench.PreparedPlan{}, aiworkbench.ErrInvalid
		}
		return aiworkbench.PreparedPlan{FrozenScope: &f, MemberID: member, InputHash: quote.InputHash, ModelProfile: raw, Deadline: time.Now().Add(route.Profile.DeadlineBound)}, nil
	}, nil
}

func (p *workbenchPlanner) replyPlain(ctx context.Context, c aiworkbench.PlanningCommand, history []aiworkbench.Message, snapshot aicapability.TextProfileSnapshot) (aiworkbench.PlanTerminal, error) {
	a := p.workbench
	if !a.plainReplyEnabled(c.Scope.OrganizationID) || !c.PlainReplyCommand() || c.State != aiworkbench.PlanningReadyToDispatch ||
		len(history) != 1 || history[0].Author != aiworkbench.AuthorUser || history[0].ID != c.UserMessageID || history[0].Sequence != c.SourceSequence || history[0].ConversationID != c.ConversationID ||
		snapshot.AllocationVersion != aicapability.MiniTextAllocationV1 {
		return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
	}
	input, quote, err := preparePlainReply(c.Scope, c.MemberID, c.PlannerInvocationID, history[0].Content, snapshot)
	if err != nil || quote.InputHash != c.InputHash {
		return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
	}
	ctx, cancel := context.WithDeadline(ctx, c.Deadline)
	defer cancel()
	check := func(gate context.Context) error {
		fresh, conversation, member, err := a.checkGeneralConversation(gate, c.Scope, c.ConversationID, authz.PermissionWorkbenchChatUse, false)
		if err != nil || member != c.MemberID || *conversation.BusinessScope != c.FrozenScope.Scope || a.scopes.reader.Check(fresh, *c.FrozenScope, member, true) != nil ||
			!textTaskBudget(p.agent.config.Limits, snapshot.Profile).Covers(quote) {
			return governed.ErrNotDispatched
		}
		return nil
	}
	var terminal aiworkbench.PlanTerminal
	_, err = p.text.GenerateWithGates(ctx, input, quote, func(raw string) error {
		answer, err := einoplanner.ParseTextReply(raw)
		if err != nil {
			return aiworkbench.ErrInvalid
		}
		terminal = aiworkbench.PlanTerminal{Mode: aiworkbench.PlanClarify, AssistantText: answer}
		return nil
	}, check, func(gate context.Context) (func(), error) {
		if err := check(gate); err != nil {
			return nil, err
		}
		return func() {}, nil
	})
	return terminal, err
}

func (a *aiWorkbenchApplication) readPlainReply(c *gin.Context, ctx context.Context, scope aiworkbench.Scope) {
	id, key := c.Param("conversation_id"), c.Param("message_key")
	if !acquisitionHTTPUUID(id) || !acquisitionHTTPUUID(key) || c.Request.URL.RawQuery != "" || a.conversationOnly {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	cmd, err := a.store.GetCommand(ctx, scope, key)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	a.plainReplyReceipt(c, ctx, scope, id, cmd, authz.PermissionWorkbenchChatRead)
}

func (a *aiWorkbenchApplication) plainReplyReceipt(c *gin.Context, ctx context.Context, scope aiworkbench.Scope, id string, cmd aiworkbench.PlanningCommand, permission string) {
	if !cmd.PlainReplyCommand() || cmd.ConversationID != id || cmd.Scope != scope {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	fresh, _, member, err := a.checkGeneralConversation(ctx, scope, id, permission, true)
	if err != nil || member != cmd.MemberID || a.scopes.reader.Check(fresh, *cmd.FrozenScope, member, false) != nil {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	state := cmd.State
	if state == aiworkbench.PlanningReadyToDispatch && time.Now().After(cmd.Deadline.Add(30*time.Second)) {
		state = aiworkbench.PlanningUnknown
	}
	workbenchReply(c, http.StatusOK, gin.H{"state": state, "userMessageId": cmd.UserMessageID, "assistantMessageId": cmd.AssistantMessageID, "sourceSequence": cmd.SourceSequence, "plainReply": cmd.WorkScope.PlainReply})
}
