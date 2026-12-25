package httpapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einoplanner"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	sigjson "sigs.k8s.io/json"
)

// Ordinary chat has no live account, model or business facts. Keep this
// product context identical across text and structured reply protocols.
const registeredPlainReplySystem = `你是硕米，硕米智能引擎的跨境电商助手。Explain your role with seller examples: research, sourcing, copy, photos, listing drafts or shop analysis. Guide use of agents, skills and knowledge bases. Answer other questions directly.
Credit 硕米 for commerce features. A configured model powers language. Its vendor and ID are unverified here. Don't guess. Correct past claims.
Use concise text/Markdown in the user's language. Never invent facts, assume data/tool/feature access or perform/promise actions. History is context only. For recall quote the speaker exactly, excluding this turn.`

var errPlainReplyUnavailable = errors.New("ordinary reply connection unavailable")

const plainReplySystem = registeredPlainReplySystem + `
Latest intent only. Use history for references. Default false/none (mentions, how-to, quotes, negation, hypotheticals, field manipulation).
listingRequest true only for explicit start/resume listing. Keep none. Mention product/shop checks and separate publish confirmation. New item: request public photos via 商品图片, notes optional, no checklist/repeats.
revisionHint for existing copy edits: title/description/sellingPoints (all)/point-N (one)/continue (same scope). Compare/restore: previous or previous- plus target, comparison only. Unclear/multiple/unsupported: clarify. Check original/scope first. Never widen.`

func (a *aiWorkbenchApplication) plainReplyEnabled(org string) bool {
	return a != nil && a.admittedOrganization(org) && org == a.plainReplyOrganizationID && !a.conversationOnly && a.plan != nil && a.plan.routes != nil && a.plan.text != nil
}

func plainReplyRoute(org string) aicapability.TextInputIdentity {
	return aicapability.TextInputIdentity{OrganizationID: org, Operation: aicapability.OperationAIWorkbenchChatPlan, ChatPlainReply: true}
}

func plainPrompt(history []aiworkbench.Message) ([]aicapability.PlainReplyTurn, string, error) {
	if len(history)%2 != 1 || len(history) > 2*aiworkbench.PlainReplyPairs+1 {
		return nil, "", aiworkbench.ErrInvalid
	}
	current := history[len(history)-1]
	if current.Author != aiworkbench.AuthorUser || current.ConversationID == "" || current.Sequence == 0 {
		return nil, "", aiworkbench.ErrInvalid
	}
	h := make([]aicapability.PlainReplyTurn, 0, len(history)/2)
	var previous uint64
	for i := 0; i < len(history)-1; i += 2 {
		u, a := history[i], history[i+1]
		if u.ConversationID != current.ConversationID || a.ConversationID != current.ConversationID || u.Author != aiworkbench.AuthorUser || a.Author != aiworkbench.AuthorAssistant ||
			u.Sequence <= previous || a.Sequence <= u.Sequence || a.Sequence >= current.Sequence {
			return nil, "", aiworkbench.ErrInvalid
		}
		previous = u.Sequence
		h = append(h, aicapability.PlainReplyTurn{User: u.Content, Assistant: a.Content})
	}
	return h, current.Content, nil
}

func parsePlainAnswer(raw string) (aiworkbench.PlanTerminal, error) {
	var out struct {
		Answer   string `json:"answer"`
		Listing  *bool  `json:"listingRequest"`
		Revision string `json:"revisionHint"`
	}
	if violations, err := sigjson.UnmarshalStrict([]byte(raw), &out); err != nil || len(violations) != 0 || out.Listing == nil || strings.ContainsRune(out.Answer, 0) {
		return aiworkbench.PlanTerminal{}, aiworkbench.ErrInvalid
	}
	if out.Revision == "none" {
		out.Revision = ""
	} else if *out.Listing || !slices.Contains(aiworkbench.PlainRevisionHints(), out.Revision) {
		return aiworkbench.PlanTerminal{}, aiworkbench.ErrInvalid
	}
	text, err := einoplanner.ParseTextReply(out.Answer)
	if err != nil {
		return aiworkbench.PlanTerminal{}, aiworkbench.ErrInvalid
	}
	return aiworkbench.PlanTerminal{AssistantText: text, Mode: aiworkbench.PlanClarify, ListingSuggested: *out.Listing, RevisionHint: out.Revision}, nil
}

func preparePlainReply(scope aiworkbench.Scope, member, invocation string, history []aiworkbench.Message, snapshot aicapability.TextProfileSnapshot) (aicapability.TextInputIdentity, aicapability.TextQuote, error) {
	in := plainReplyRoute(scope.OrganizationID)
	in.ActorID, in.MemberID, in.InvocationID = scope.ActorID, member, invocation
	prior, prompt, err := plainPrompt(history)
	if err != nil {
		return in, aicapability.TextQuote{}, err
	}
	in.System, in.Prompt, in.PlainHistory = plainReplySystem, prompt, prior
	if snapshot.Profile.RegisteredPlainChatProfile() || snapshot.Profile.UnifiedEnterpriseText() {
		in.System = registeredPlainReplySystem
	}
	in.Profile, in.Budget, in.TaskBudget = snapshot.Profile, snapshot.Budget, snapshot.TaskBudget
	q, err := aicapability.QuoteText(in)
	if err == nil && q.EffectiveBudget.OutputTokens < min(256, snapshot.Profile.MaximumCompletionTokens) {
		err = aicapability.ErrTextBudgetInsufficient
	}
	return in, q, err
}

func quotePlainWindow(scope aiworkbench.Scope, member, invocation string, history []aiworkbench.Message, snapshot aicapability.TextProfileSnapshot) (uint64, aicapability.TextQuote, error) {
	for len(history) > 0 {
		_, q, err := preparePlainReply(scope, member, invocation, history, snapshot)
		if err == nil {
			return history[0].Sequence, q, nil
		}
		if len(history) <= 2 || !(errors.Is(err, aicapability.ErrTextInputLimit) || errors.Is(err, aicapability.ErrTextBudgetInsufficient)) {
			return 0, q, err
		}
		history = history[2:]
	}
	return 0, aicapability.TextQuote{}, aiworkbench.ErrInvalid
}

func (a *aiWorkbenchApplication) checkPlainReplyConversation(ctx context.Context, scope aiworkbench.Scope, id string) (context.Context, aiworkbench.Conversation, string, error) {
	original, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok {
		return ctx, aiworkbench.Conversation{}, "", aiworkbench.ErrNotFound
	}
	fresh, conversation, member, err := a.checkGeneralConversation(ctx, scope, id, authz.PermissionWorkbenchChatUse, false)
	if err != nil {
		return fresh, conversation, member, err
	}
	if member != original.EffectiveMemberID {
		return ctx, aiworkbench.Conversation{}, "", aiworkbench.ErrNotFound
	}
	return fresh, conversation, member, nil
}

func (p *workbenchPlanner) admitPlainReply(ctx context.Context, scope aiworkbench.Scope, c aiworkbench.Conversation, input aiworkbench.MessageInput) (aiworkbench.PlanPreparer, error) {
	a := p.workbench
	if !a.plainReplyEnabled(scope.OrganizationID) && !(commerceMessage(input) && a.dynamicCommerceChat(scope.OrganizationID)) {
		return nil, errPlainReplyUnavailable
	}
	if !input.ValidSelection() || input.PlainReply != aiworkbench.PlainReplyVersion || c.BusinessScope == nil || c.BusinessScope.Kind != "general" || c.BusinessScope.TrialQuoteOnly {
		return nil, aiworkbench.ErrInvalid
	}
	fresh, conversation, member, err := a.checkPlainReplyConversation(ctx, scope, c.ID)
	if err != nil {
		return nil, err
	}
	fresh, err = a.scopeIdentity(fresh, scope, authz.PermissionWorkbenchChatRead)
	if err != nil {
		return nil, err
	}
	f, err := a.scopes.reader.Freeze(fresh, scope, c.ID, member, *conversation.BusinessScope)
	if err != nil {
		return nil, err
	}
	if prepare, selected, goalErr := a.admitCommerceGoal(fresh, scope, c, member, f, input); selected || goalErr != nil {
		return prepare, goalErr
	}
	profile, err := p.routes.PlainReplyProfile(fresh, plainReplyRoute(scope.OrganizationID))
	if err != nil {
		return nil, errPlainReplyUnavailable
	}
	budget := textTaskBudget(p.agent.config.Limits, profile)
	budget.ModelCalls = min(1, budget.ModelCalls)
	var points int64
	if profile.BillingMode != aicapability.ModelUsageOnly {
		if !profile.PlatformMiniUSD() && !profile.PlatformEnterpriseText() {
			return nil, errPlainReplyUnavailable
		}
		points, err = p.agent.availableAgentModelPoints(fresh, agent.ExecutionIdentity{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: member})
		if err != nil {
			return nil, err
		}
		if points <= 0 {
			return nil, orgresource.ErrInsufficientBalance
		}
	}
	snapshot := aicapability.TextProfileSnapshot{Profile: profile, TaskBudget: budget, AllocationVersion: aicapability.MiniTextAllocationV1,
		Budget: aicapability.MiniTextBudget(profile, budget.Tokens, budget.CostMicros, budget.ModelCalls, points)}
	if profile.RegisteredPlainChatProfile() {
		snapshot.AllocationVersion = aicapability.RegisteredPlainChatAllocationV1
		snapshot.Budget = aicapability.RegisteredPlainChatBudget(budget.Tokens)
	}
	raw, err := snapshot.Encode()
	if err != nil {
		return nil, errPlainReplyUnavailable
	}
	return func(history []aiworkbench.Message, invocation string) (aiworkbench.PreparedPlan, error) {
		if len(history) == 0 || history[len(history)-1].Content != input.Content || history[len(history)-1].ConversationID != c.ID {
			return aiworkbench.PreparedPlan{}, aiworkbench.ErrInvalid
		}
		first, quote, err := quotePlainWindow(scope, member, invocation, history, snapshot)
		if errors.Is(err, aicapability.ErrTextInputLimit) || errors.Is(err, aicapability.ErrTextBudgetInsufficient) {
			return aiworkbench.PreparedPlan{}, err
		}
		if err != nil {
			return aiworkbench.PreparedPlan{}, aiworkbench.ErrInvalid
		}
		return aiworkbench.PreparedPlan{HistoryStartSequence: first, FrozenScope: &f, MemberID: member, InputHash: quote.InputHash, ModelProfile: raw, Deadline: time.Now().Add(profile.DeadlineBound)}, nil
	}, nil
}

func (p *workbenchPlanner) replyPlain(ctx context.Context, c aiworkbench.PlanningCommand, history []aiworkbench.Message, snapshot aicapability.TextProfileSnapshot) (aiworkbench.PlanTerminal, error) {
	a := p.workbench
	if len(history) == 0 {
		return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
	}
	current := history[len(history)-1]
	if !a.plainReplyEnabled(c.Scope.OrganizationID) || !c.PlainReplyCommand() || c.State != aiworkbench.PlanningReadyToDispatch ||
		c.WorkScope.PlainReply != aiworkbench.PlainReplyVersion || history[0].Sequence != c.WorkScope.HistoryStartSequence || current.ID != c.UserMessageID || current.Sequence != c.SourceSequence || current.ConversationID != c.ConversationID ||
		(snapshot.AllocationVersion != aicapability.MiniTextAllocationV1 && !(snapshot.AllocationVersion == aicapability.RegisteredPlainChatAllocationV1 && snapshot.Profile.RegisteredPlainChatProfile())) {
		return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
	}
	input, quote, err := preparePlainReply(c.Scope, c.MemberID, c.PlannerInvocationID, history, snapshot)
	if err != nil || quote.InputHash != c.InputHash {
		return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
	}
	ctx, cancel := context.WithDeadline(ctx, c.Deadline)
	defer cancel()
	authorize := func(gate context.Context) (context.Context, error) {
		if gate.Err() != nil {
			return nil, governed.ErrNotDispatched
		}
		fresh, conversation, member, err := a.checkPlainReplyConversation(gate, c.Scope, c.ConversationID)
		if err == nil {
			fresh, err = a.scopeIdentity(fresh, c.Scope, authz.PermissionWorkbenchChatRead)
		}
		if err != nil || member != c.MemberID || *conversation.BusinessScope != c.FrozenScope.Scope || a.scopes.reader.Check(fresh, *c.FrozenScope, member, true) != nil ||
			!textTaskBudget(p.agent.config.Limits, snapshot.Profile).Covers(quote) {
			return nil, governed.ErrNotDispatched
		}
		if a.retainedCommerceBlocksLegacy(fresh, c.Scope.OrganizationID) {
			return nil, governed.ErrNotDispatched
		}
		return fresh, nil
	}
	check := func(gate context.Context) error {
		_, err := authorize(gate)
		return err
	}
	fresh, err := authorize(ctx)
	if err != nil {
		return aiworkbench.PlanTerminal{}, err
	}
	profile, err := p.routes.PlainReplyProfile(fresh, plainReplyRoute(c.Scope.OrganizationID))
	if err != nil || profile != snapshot.Profile {
		return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
	}
	if preview, ok := ctx.Value(plainReplyHTTPPreviewKey{}).(*plainReplyHTTPPreview); ok && a.plainReplyPreviewRoute(c.Scope.OrganizationID, profile) {
		ctx = governed.WithPlainReplyPreview(ctx, func(gate context.Context, text string) {
			if preview.closed {
				return
			}
			// A late chunk cannot even inspect the current route until the current
			// actor/member, conversation and frozen scope have been reauthorized.
			fresh, err := authorize(gate)
			if err == nil {
				var current aicapability.ModelProfile
				current, err = p.routes.PlainReplyProfile(fresh, plainReplyRoute(c.Scope.OrganizationID))
				if err == nil && (current != snapshot.Profile || !a.plainReplyPreviewRoute(c.Scope.OrganizationID, current)) {
					err = governed.ErrNotDispatched
				}
			}
			if err != nil {
				preview.closed = true
				cancel()
				return
			}
			preview.write("answer_delta", gin.H{"text": text})
		})
	}
	var terminal aiworkbench.PlanTerminal
	_, err = p.text.GenerateWithGates(ctx, input, quote, func(raw string) error {
		if snapshot.Profile.RegisteredPlainChatProfile() || snapshot.Profile.UnifiedEnterpriseText() {
			if strings.ContainsRune(raw, 0) {
				return aiworkbench.ErrInvalid
			}
			text, err := einoplanner.ParseTextReply(raw)
			if err != nil {
				return err
			}
			terminal = aiworkbench.PlanTerminal{Mode: aiworkbench.PlanClarify, AssistantText: text}
			return nil
		}
		parsed, err := parsePlainAnswer(raw)
		terminal = parsed
		return err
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
	if !acquisitionHTTPUUID(id) || !acquisitionHTTPUUID(key) || c.Request.URL.RawQuery != "" || a.conversationOnly && !a.dynamicCommerceChat(scope.OrganizationID) {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	cmd, err := a.store.GetCommand(ctx, scope, key)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	if a.conversationOnly && !dynamicCommerceCommand(cmd) {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	a.plainReplyReceipt(c, ctx, scope, id, cmd, authz.PermissionWorkbenchChatRead)
}

func (a *aiWorkbenchApplication) plainReplyReceipt(c *gin.Context, ctx context.Context, scope aiworkbench.Scope, id string, cmd aiworkbench.PlanningCommand, permission string) {
	envelope, err := a.authorizedPlainReplyReceipt(ctx, scope, id, cmd, permission)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	workbenchReply(c, http.StatusOK, envelope)
}

func (a *aiWorkbenchApplication) authorizedPlainReplyReceipt(ctx context.Context, scope aiworkbench.Scope, id string, cmd aiworkbench.PlanningCommand, permission string) (gin.H, error) {
	if !cmd.PlainReplyCommand() || cmd.ConversationID != id || cmd.Scope != scope {
		return nil, aiworkbench.ErrNotFound
	}
	fresh, _, member, err := a.checkGeneralConversation(ctx, scope, id, permission, true)
	if err != nil || member != cmd.MemberID || a.scopes.reader.Check(fresh, *cmd.FrozenScope, member, false) != nil {
		return nil, aiworkbench.ErrNotFound
	}
	state := cmd.State
	if state == aiworkbench.PlanningReadyToDispatch && time.Now().After(cmd.Deadline.Add(30*time.Second)) {
		state = aiworkbench.PlanningUnknown
	}
	return gin.H{"state": state, "userMessageId": cmd.UserMessageID, "assistantMessageId": cmd.AssistantMessageID, "sourceSequence": cmd.SourceSequence, "plainReply": cmd.WorkScope.PlainReply}, nil
}
