package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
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
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/storagecapacity"
)

const chatImageQuestionSystem = aicapability.ChatImageQuestionSystem

type chatImageBody struct {
	Content string   `json:"content"`
	Images  [][]byte `json:"images"`
}

type chatImageUploadKey struct{}
type chatImageUpload struct {
	key    string
	images [][]byte
}

func (a *aiWorkbenchApplication) checkGeneralConversation(ctx context.Context, scope aiworkbench.Scope, id, permission string, allowArchived bool) (context.Context, aiworkbench.Conversation, string, error) {
	identity, err := a.freshWorkbenchIdentity(ctx, permission)
	if err != nil || identity.TenantID != scope.OrganizationID || identity.UserID != scope.ActorID || identity.EffectiveMemberID == "" {
		return ctx, aiworkbench.Conversation{}, "", aiworkbench.ErrNotFound
	}
	fresh := authidentity.WithAuthenticatedIdentity(ctx, identity)
	conversation, err := a.readGeneralConversation(fresh, scope, id, allowArchived)
	if err != nil {
		return fresh, conversation, "", err
	}
	return fresh, conversation, identity.EffectiveMemberID, nil
}

func (a *aiWorkbenchApplication) readGeneralConversation(ctx context.Context, scope aiworkbench.Scope, id string, allowArchived bool) (aiworkbench.Conversation, error) {
	conversation, err := a.store.Get(ctx, scope, id)
	if err != nil {
		return conversation, err
	}
	if conversation.BusinessScope == nil || conversation.BusinessScope.Kind != "general" || !allowArchived && conversation.Archived {
		return conversation, aiworkbench.ErrNotFound
	}
	if _, ok := a.authorizedConversation(ctx, scope, conversation); !ok {
		return conversation, aiworkbench.ErrNotFound
	}
	return conversation, nil
}

func (a *aiWorkbenchApplication) chatImageReadiness(c *gin.Context, ctx context.Context, scope aiworkbench.Scope) {
	if c.Request.URL.RawQuery != "" {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	ready := a.chatImages.available() && a.plan != nil && a.plan.routes != nil &&
		a.plan.routes.Readiness(ctx, aicapability.TextInputIdentity{OrganizationID: scope.OrganizationID, Operation: aicapability.OperationAIWorkbenchChatImages}) == governed.RouteAvailable
	workbenchReply(c, http.StatusOK, gin.H{"available": ready})
}

// A lookup accepts image identities only. It never enters admission, storage
// dispatch, model execution or reconciliation, including for a ready command.
func (a *aiWorkbenchApplication) readChatImageReceipt(c *gin.Context, ctx context.Context, scope aiworkbench.Scope) {
	id := c.Param("conversation_id")
	key, err := workbenchKey(c)
	var body struct {
		Content string                  `json:"content"`
		Images  []aiworkbench.ChatImage `json:"images"`
	}
	if err != nil || !acquisitionHTTPUUID(id) || c.Request.URL.RawQuery != "" ||
		workbenchJSONLimit(c, &body, 50<<10) != nil || strings.TrimSpace(body.Content) == "" ||
		len(body.Content) > 8192 || !aiworkbench.ValidChatImageSelection(body.Images) {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	fresh, _, member, err := a.checkGeneralConversation(ctx, scope, id, authz.PermissionWorkbenchChatUse, false)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	input := aiworkbench.MessageInput{Content: body.Content, ChatImages: body.Images}
	command, found, err := a.service.ReadMessageReceipt(fresh, scope, id, key, input)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	result := gin.H{"state": nil}
	if found {
		if command.MemberID != member || command.FrozenScope == nil {
			writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
			return
		}
		if _, err := a.authorizedFrozenScope(fresh, scope, command.ScopeRef(), false); err != nil {
			writeAIWorkbenchError(c, err)
			return
		}
		result["state"] = command.State
	} else {
		// Storage precedes message acceptance. Even two missing reads are
		// not proof of rejection and must never authorize a new request key.
		if !a.chatImages.available() {
			writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
			return
		}
		operation := aiworkbench.ChatImageOperation(scope, member, id, key)
		held, err := a.chatImages.Capacity.FindWrite(fresh, scope.OrganizationID, chatImageCapacityOwner, operation)
		switch {
		case errors.Is(err, storagecapacity.ErrNotFound):
			result["storage"] = "missing"
		case err != nil || held.ID == "":
			writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
			return
		case held.Intent != chatImageWriteIntent(scope.OrganizationID, operation, body.Content, body.Images):
			writeAIWorkbenchError(c, aiworkbench.ErrIdempotencyConflict)
			return
		case held.State == "ABORTED":
			result["storage"] = "aborted"
		case held.State == "RESERVED" || held.State == "DISPATCHED" || held.State == "CLOSED":
			result["storage"] = "reserved"
		default:
			writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
			return
		}
	}
	if _, _, current, err := a.checkGeneralConversation(ctx, scope, id, authz.PermissionWorkbenchChatUse, false); err != nil || current != member {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	workbenchReply(c, http.StatusOK, result)
}

func (a *aiWorkbenchApplication) postChatImages(c *gin.Context, ctx context.Context, scope aiworkbench.Scope) {
	id := c.Param("conversation_id")
	key, err := workbenchKey(c)
	if err != nil || !acquisitionHTTPUUID(id) || c.Request.URL.RawQuery != "" {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	fresh, _, member, err := a.checkGeneralConversation(ctx, scope, id, authz.PermissionWorkbenchChatUse, true)
	if err != nil || a.service == nil {
		writeAIWorkbenchError(c, errors.Join(aiworkbench.ErrUnavailable, err))
		return
	}
	var body chatImageBody
	if workbenchJSONLimit(c, &body, aicapability.MaximumChatImageWire) != nil || strings.TrimSpace(body.Content) == "" || len(body.Content) > 8192 {
		writeAIWorkbenchError(c, &aiworkbench.MessageNotAcceptedError{Cause: aiworkbench.ErrInvalid})
		return
	}
	pictures, err := inspectChatImages(body.Images)
	if err != nil {
		writeAIWorkbenchError(c, &aiworkbench.MessageNotAcceptedError{Cause: err})
		return
	}
	fresh = context.WithValue(fresh, chatImageUploadKey{}, chatImageUpload{key: key, images: body.Images})
	command, err := a.service.Message(fresh, scope, id, key, aiworkbench.MessageInput{Content: body.Content, ChatImages: pictures})
	if err != nil {
		// A missing Workbench message does not prove absence of an earlier
		// capacity claim or immutable upload for this request.
		var unaccepted *aiworkbench.MessageNotAcceptedError
		provenUnaccepted := errors.As(err, &unaccepted)
		if provenUnaccepted {
			err = unaccepted.Cause
		}
		switch {
		case errors.Is(err, storagecapacity.ErrExceeded):
			c.Header("Cache-Control", "private, no-store")
			body := gin.H{"code": "STORAGE_LIMIT_EXCEEDED"}
			if provenUnaccepted {
				body["messageAccepted"] = false
			}
			c.JSON(http.StatusConflict, body)
		case provenUnaccepted && errors.Is(err, storagecapacity.ErrRejected):
			writeAIWorkbenchError(c, &aiworkbench.MessageNotAcceptedError{Cause: aicapability.ErrTextBudgetInsufficient})
		case errors.Is(err, storagecapacity.ErrConflict):
			writeAIWorkbenchError(c, aiworkbench.ErrIdempotencyConflict)
		default:
			writeAIWorkbenchError(c, err)
		}
		return
	}
	if _, _, current, err := a.checkGeneralConversation(ctx, scope, id, authz.PermissionWorkbenchChatUse, true); err != nil || current != member || member != command.MemberID {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	workbenchReply(c, http.StatusOK, gin.H{"state": command.State, "userMessageId": command.UserMessageID,
		"sourceSequence": command.SourceSequence, "assistantMessageId": command.AssistantMessageID})
}

func (a *aiWorkbenchApplication) readChatImage(c *gin.Context, ctx context.Context, scope aiworkbench.Scope) {
	id, message := c.Param("conversation_id"), c.Param("message_id")
	index, err := strconv.Atoi(c.Param("index"))
	if err != nil || index < 0 || index >= aicapability.MaximumChatImages || strconv.Itoa(index) != c.Param("index") ||
		!acquisitionHTTPUUID(id) || !acquisitionHTTPUUID(message) || c.Request.URL.RawQuery != "" {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	fresh, _, member, err := a.checkGeneralConversation(ctx, scope, id, authz.PermissionWorkbenchChatRead, true)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	command, err := a.store.ChatImageCommand(fresh, scope, id, message, member)
	if err != nil || index >= len(command.WorkScope.ChatImages) {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	picture := command.WorkScope.ChatImages[index]
	data, found, err := a.chatImages.read(fresh, aiworkbench.ChatImageOperation(scope, member, id, command.IdempotencyKey), index, picture)
	if err != nil || !found {
		writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
		return
	}
	if _, _, current, err := a.checkGeneralConversation(ctx, scope, id, authz.PermissionWorkbenchChatRead, true); err != nil || current != member {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	c.Header("Cache-Control", "private, no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, picture.MIME, data)
}

func chatImageModelInput(scope aiworkbench.Scope, member, invocation, operation, question string, images []aiworkbench.ChatImage, profile aicapability.ModelProfile) aicapability.TextInputIdentity {
	identities := make([]aicapability.SingleImageInput, len(images))
	for n, image := range images {
		identities[n] = image.ModelInput(storagecapacity.Digest(aiworkbench.ChatImageObject(operation, n)))
	}
	return aicapability.TextInputIdentity{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: member,
		InvocationID: invocation, Operation: aicapability.OperationAIWorkbenchChatImages, System: chatImageQuestionSystem, Prompt: question, Profile: profile, Images: identities}
}

// A shared image profile can have a spend limit with no separate point cap.
// Never discard the lower member or wallet balance in that case.
func chatImagePointBudget(shared bool, available, ceiling int64) int64 {
	if shared && ceiling == 0 {
		return max(0, available)
	}
	return max(0, min(available, ceiling))
}

func (p *workbenchPlanner) admitChatImages(ctx context.Context, scope aiworkbench.Scope, conversation aiworkbench.Conversation, input aiworkbench.MessageInput) (aiworkbench.PlanPreparer, error) {
	a := p.workbench
	upload, ok := ctx.Value(chatImageUploadKey{}).(chatImageUpload)
	if !ok || a == nil || a.agent == nil || !input.ValidSelection() || !a.chatImages.available() || p.routes == nil || len(upload.images) != len(input.ChatImages) {
		return nil, aiworkbench.ErrUnavailable
	}
	fresh, conversation, member, err := a.checkGeneralConversation(ctx, scope, conversation.ID, authz.PermissionWorkbenchChatUse, false)
	if err != nil {
		return nil, err
	}
	frozen, err := a.scopes.reader.Freeze(fresh, scope, conversation.ID, member, *conversation.BusinessScope)
	if err != nil {
		return nil, err
	}
	route, err := p.routes.Resolve(fresh, aicapability.TextInputIdentity{OrganizationID: scope.OrganizationID, Operation: aicapability.OperationAIWorkbenchChatImages})
	sharedVision := route.Profile.SharedChatVision()
	ownedVision := sharedVision && route.Profile.BillingMode == aicapability.ModelUsageOnly
	if err != nil || !route.Profile.SupportsChatImageAllocation() || !ownedVision && (route.TextPurposeSpendLimits.MaximumCostMicros <= 0 ||
		route.TextPurposeSpendLimits.MaximumMicropoints < 0 || !sharedVision && route.TextPurposeSpendLimits.MaximumMicropoints == 0) {
		return nil, aiworkbench.ErrUnavailable
	}
	if sharedVision && len(input.ChatImages) != 1 {
		return nil, aiworkbench.ErrInvalid
	}
	operation := aiworkbench.ChatImageOperation(scope, member, conversation.ID, upload.key)
	reject := func() (aiworkbench.PlanPreparer, error) {
		return nil, a.chatImages.rejectBudget(fresh, scope.OrganizationID, operation, input.Content, input.ChatImages)
	}
	task := textTaskBudget(a.agent.config.Limits, route.Profile)
	if !task.ValidFor(route.Profile) {
		return reject()
	}
	var points int64
	if !ownedVision {
		points, err = a.agent.availableAgentModelPoints(fresh, agent.ExecutionIdentity{
			OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: member,
		})
		if pointsUnavailable(err) {
			return reject()
		}
		if err != nil {
			return nil, err
		}
	}
	budget := aicapability.TextBudgetRequest{
		AllocationVersion: aicapability.ChatImageAllocationV1,
		TokensRemaining:   task.Tokens, ModelCallsRemaining: task.ModelCalls,
		CostMicrosRemaining: min(task.CostMicros, route.TextPurposeSpendLimits.MaximumCostMicros),
		PointsRemaining:     chatImagePointBudget(sharedVision, points, route.TextPurposeSpendLimits.MaximumMicropoints),
	}
	model := chatImageModelInput(scope, member, "", operation, input.Content, input.ChatImages, route.Profile)
	model.Budget, model.TaskBudget = budget, task
	quote, err := aicapability.QuoteText(model)
	if errors.Is(err, aicapability.ErrTextBudgetInsufficient) || errors.Is(err, aicapability.ErrTextInputLimit) {
		return reject()
	}
	if err != nil {
		return nil, aiworkbench.ErrUnavailable
	}
	profile, err := (aicapability.TextProfileSnapshot{Profile: route.Profile, AllocationVersion: budget.AllocationVersion,
		Budget: budget, TaskBudget: task}).Encode()
	if err != nil {
		return nil, aiworkbench.ErrUnavailable
	}
	if err = a.chatImages.store(fresh, scope.OrganizationID, operation, input.Content, input.ChatImages, upload.images); err != nil {
		return nil, err
	}
	return func([]aiworkbench.Message, string) (aiworkbench.PreparedPlan, error) {
		return aiworkbench.PreparedPlan{MemberID: member, FrozenScope: &frozen, InputHash: quote.InputHash,
			ModelProfile: profile, Deadline: time.Now().Add(route.Profile.DeadlineBound)}, nil
	}, nil
}

func (p *workbenchPlanner) replyWithChatImages(ctx context.Context, command aiworkbench.PlanningCommand, history []aiworkbench.Message, snapshot aicapability.TextProfileSnapshot) (aiworkbench.PlanTerminal, error) {
	a := p.workbench
	if a == nil || a.agent == nil || p.text == nil || snapshot.AllocationVersion != aicapability.ChatImageAllocationV1 ||
		!command.ScopeRef().Valid() || len(history) == 0 ||
		!aiworkbench.ValidChatImageSelection(command.WorkScope.ChatImages) {
		return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
	}
	message := history[len(history)-1]
	if message.ID != command.UserMessageID || message.Sequence != command.SourceSequence || message.Author != aiworkbench.AuthorUser {
		return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
	}
	check := func(ctx context.Context) (context.Context, error) {
		fresh, _, member, err := a.checkGeneralConversation(ctx, command.Scope, command.ConversationID, authz.PermissionWorkbenchChatUse, false)
		if err != nil || member != command.MemberID || a.scopes.reader.Check(fresh, *command.FrozenScope, member, true) != nil {
			return fresh, governed.ErrNotDispatched
		}
		return fresh, nil
	}
	ctx, cancel := context.WithDeadline(ctx, command.Deadline)
	defer cancel()
	fresh, err := check(ctx)
	if err != nil {
		return aiworkbench.PlanTerminal{}, err
	}
	operation := aiworkbench.ChatImageOperation(command.Scope, command.MemberID, command.ConversationID, command.IdempotencyKey)
	images := command.WorkScope.ChatImages
	model := chatImageModelInput(command.Scope, command.MemberID, command.PlannerInvocationID, operation, message.Content, images, snapshot.Profile)
	model.Budget, model.TaskBudget = snapshot.Budget, snapshot.TaskBudget
	quote, err := aicapability.QuoteText(model)
	if err != nil || quote.InputHash != command.InputHash {
		return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
	}
	checkBudget := func(context.Context) error {
		if !textTaskBudget(a.agent.config.Limits, snapshot.Profile).Covers(quote) {
			return governed.ErrNotDispatched
		}
		return nil
	}
	for n, image := range images {
		data, found, err := a.chatImages.read(fresh, operation, n, image)
		if err != nil || !found {
			return aiworkbench.PlanTerminal{}, governed.ErrNotDispatched
		}
		model.ImageContents = append(model.ImageContents, data)
	}
	var answer string
	_, err = p.text.GenerateWithGates(fresh, model, quote, func(raw string) error {
		var parseErr error
		answer, parseErr = einoplanner.ParseTextReply(raw)
		return parseErr
	}, checkBudget, func(gate context.Context) (func(), error) {
		if _, err := check(gate); err != nil {
			return nil, err
		}
		return nil, checkBudget(gate)
	})
	return aiworkbench.PlanTerminal{Mode: aiworkbench.PlanClarify, AssistantText: answer}, err
}
