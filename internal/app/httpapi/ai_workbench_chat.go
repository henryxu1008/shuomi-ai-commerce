package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/knowledge"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

func (a *aiWorkbenchApplication) listConversations(c *gin.Context, ctx context.Context, scope aiworkbench.Scope) {
	values := c.Request.URL.Query()
	for name, entries := range values {
		if len(entries) != 1 || (name != "after" && name != "limit" && name != "saved" && name != "archived") {
			writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
			return
		}
	}
	if values.Has("after") && len(c.Query("after")) != 32 ||
		(values.Has("saved") && c.Query("saved") != "true") ||
		(values.Has("archived") && c.Query("archived") != "true") || values.Has("saved") && values.Has("archived") {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	limit, err := workbenchSize(c)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	items, next, err := a.store.ListConversations(ctx, scope, c.Query("after"), limit, c.Query("saved") == "true", c.Query("archived") == "true")
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	for index, item := range items {
		items[index], _ = a.authorizedConversation(ctx, scope, item)
	}
	workbenchReply(c, http.StatusOK, gin.H{"conversations": items, "next": next})
}

func (a *aiWorkbenchApplication) createConversation(c *gin.Context, ctx context.Context, scope aiworkbench.Scope) {
	if c.Request.URL.RawQuery != "" {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	key, err := workbenchKey(c)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	var body struct {
		Favorite          bool                        `json:"favorite"`
		ReceiptOnly       json.RawMessage             `json:"receiptOnly"`
		ScopeSelection    *aiworkbench.ScopeSelection `json:"scopeSelection"`
		ScopeConfirmation string                      `json:"scopeConfirmation"`
	}
	if err = workbenchJSON(c, &body); err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	receiptOnly := body.ReceiptOnly != nil
	if receiptOnly && string(body.ReceiptOnly) != "true" {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	missing := func() {
		workbenchReply(c, http.StatusOK, gin.H{"receiptOnly": true, "conversation": nil, "replay": false})
	}
	if a.agent != nil && !a.agent.workbenchKind(aiworkbench.ContentTaskKind) {
		// The existing title-only Workbench has its own registered inputs.
		// Workbench scope applies to the content consumer and metadata-only Chat.
		if body.ScopeSelection != nil || body.ScopeConfirmation != "" {
			writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
			return
		}
		input := aiworkbench.CreateInput{Favorite: body.Favorite}
		if receiptOnly {
			original, found, err := a.store.ReplayCreate(ctx, scope, key, input)
			switch {
			case err != nil:
				writeAIWorkbenchError(c, err)
			case !found:
				missing()
			case original.Archived:
				writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
			default:
				workbenchReply(c, http.StatusOK, gin.H{"conversation": original, "replay": true})
			}
			return
		}
		conversation, replay, err := a.store.Create(ctx, scope, key, input)
		if err != nil {
			writeAIWorkbenchError(c, err)
			return
		}
		workbenchReply(c, http.StatusOK, gin.H{"conversation": conversation, "replay": replay})
		return
	}
	if body.ScopeSelection == nil || !body.ScopeSelection.Valid() || len(body.ScopeConfirmation) != 64 {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	i, _ := authidentity.AuthenticatedIdentityFromContext(ctx)
	input := aiworkbench.CreateInput{Favorite: body.Favorite, Selection: body.ScopeSelection, ScopeConfirmation: body.ScopeConfirmation, MemberID: i.EffectiveMemberID}
	if original, found, err := a.store.ReplayCreate(ctx, scope, key, input); found || err != nil {
		if err != nil {
			writeAIWorkbenchError(c, err)
			return
		}
		original, readable := a.authorizedConversation(ctx, scope, original)
		if receiptOnly && (!readable || original.Archived) {
			writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
			return
		}
		workbenchReply(c, http.StatusOK, gin.H{"conversation": original, "replay": true})
		return
	}
	view, confirmation, preflight := a.scopes.reader.Preview(ctx, scope, *input.Selection)
	if preflight == nil && confirmation != input.ScopeConfirmation {
		preflight = aiworkbench.ErrProposalStale
	}
	if preflight == nil {
		if quote := a.independentContentQuote(); quote != nil && key == quote.CreateKey {
			preflight = aiworkbench.ErrProposalStale
		}
	}
	// A missing receipt is actionable only while the original selection and
	// its current authorization still match. Never claim the key on a read.
	if receiptOnly {
		if preflight != nil {
			writeAIWorkbenchError(c, preflight)
		} else {
			missing()
		}
		return
	}
	conversation, replay, err := a.store.CreateScoped(ctx, scope, key, input, &view.Scope, preflight)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	conversation, _ = a.authorizedConversation(ctx, scope, conversation)
	workbenchReply(c, http.StatusOK, gin.H{"conversation": conversation, "replay": replay})
}

func (a *aiWorkbenchApplication) getConversation(c *gin.Context, ctx context.Context, scope aiworkbench.Scope) {
	id := c.Param("conversation_id")
	if !acquisitionHTTPUUID(id) {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	query := c.Request.URL.Query()
	prepare := query.Has("prepare")
	if len(query) > 2 || prepare && (len(query["prepare"]) != 1 || query.Get("prepare") != "send" || query.Has("before") || len(query) == 2 && (len(query["limit"]) != 1 || query.Get("limit") == "")) {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	limit, err := workbenchSize(c)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	var before uint64
	if value := c.Query("before"); value != "" {
		before, err = strconv.ParseUint(value, 10, 63)
		if err != nil || before == 0 || strconv.FormatUint(before, 10) != value {
			writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
			return
		}
	}
	conversation, err := a.store.Get(ctx, scope, id)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	if visible, ok := a.authorizedConversation(ctx, scope, conversation); !ok {
		workbenchReply(c, http.StatusOK, gin.H{"conversation": visible, "messages": []any{}, "proposals": []any{}, "before": "", "scopeUnavailable": true})
		return
	}
	messages, next, err := a.store.ListMessagesPage(ctx, scope, id, before, limit)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	identity, _ := authidentity.AuthenticatedIdentityFromContext(ctx)
	ordinaryReplies := make(map[string]bool)
	for index := range messages {
		message := &messages[index]
		if a.chatImages.available() && message.Author == aiworkbench.AuthorUser {
			if command, err := a.store.ChatImageCommand(ctx, scope, id, message.ID, identity.EffectiveMemberID); err == nil {
				message.ImageCount = len(command.WorkScope.ChatImages)
			}
		}
		if message.Author != aiworkbench.AuthorAssistant || message.Kind == "STORE_OVERVIEW_REF" || message.Kind == "AGENT_SKILL_REF" {
			continue
		}
		if conversation.BusinessScope != nil && conversation.BusinessScope.Kind == "general" {
			version, plain, visible := a.store.ChatTextReply(ctx, scope, id, message.ID, identity.EffectiveMemberID)
			if !visible {
				message.Content = "当前无法查看此回复。"
				continue
			}
			if plain {
				ordinaryReplies[message.ID] = true
				continue
			}
			message.TextSkillVersion = version
		}
		if message.TextSkillVersion == 0 && a.productHistoryUnavailable(ctx, scope, id, message.Sequence) {
			message.Content = "相关商品当前不可访问，无法显示此回复。"
		}
	}
	// Only the latest proposal can match the latest USER turn and be confirmed.
	// Older proposal cards are not rendered by the current Conversation view.
	proposals, err := a.store.ListProposals(ctx, scope, id, 1)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	cards := make([]workbenchProposalCard, 0, len(proposals))
	quoteOnly := conversation.BusinessScope != nil && conversation.BusinessScope.TrialQuoteOnly
	grant := a.agent.confirmedChatVerification()
	controlledChat := grant != nil && grant.ConversationID == id
	verificationConfirmationOnly := quoteOnly || controlledChat
	for _, proposal := range proposals {
		// Preserve the confirmation boundary even when product authorization
		// filters the card out of this otherwise readable conversation.
		if snapshot, err := aicapability.DecodeTextProfileSnapshot(proposal.ExecutionModelProfile); err == nil {
			verificationConfirmationOnly = verificationConfirmationOnly || snapshot.Profile.IsConfirmedChatVerification() ||
				governed.IsBailianContentVerificationPolicy(snapshot.Profile.AdapterPolicyVersion)
		}
		i, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
		if !ok || a.proposalHistoryUnavailable(ctx, scope, proposal, i) {
			continue
		}
		card, cardErr := a.proposalReceiptCard(ctx, scope, proposal)
		if cardErr != nil {
			writeAIWorkbenchError(c, cardErr)
			return
		}
		cards = append(cards, card)
	}
	projected := a.projectStoreMessages(ctx, scope, messages)
	for i, m := range projected {
		projected[i].OrdinaryReply = ordinaryReplies[m.ID]
		if m.Author == aiworkbench.AuthorAssistant && (m.Content == aiworkbench.CommerceGoalContent || m.Content == aiworkbench.CommerceLongReplyContent) && ordinaryReplies[m.ID] {
			a.projectCommerceGoal(ctx, scope, id, identity.EffectiveMemberID, &projected[i])
		}
	}
	a.projectCommerceGoalUsage(ctx, scope, id, identity.EffectiveMemberID, projected)
	messageListingAvailable := a.projectMessageListings(ctx, scope, conversation, projected)
	var reviewLinks map[string][]chatContentResult
	if !verificationConfirmationOnly && conversation.BusinessScope != nil && conversation.BusinessScope.Kind == "general" {
		reviewLinks = a.chatContentReviewLinks(ctx, scope, id, projected)
	}
	var showShopTitleReceipts bool
	if a.shopTitleReceipts && before == 0 && !verificationConfirmationOnly && !conversation.Archived && conversation.BusinessScope != nil && conversation.BusinessScope.Kind == "general" {
		_, taskErr := a.scopeIdentity(ctx, scope, authz.PermissionWorkbenchTaskRead)
		_, storeErr := a.scopeIdentity(ctx, scope, authz.PermissionWorkbenchStoreRead)
		_, productErr := a.scopeIdentity(ctx, scope, authz.PermissionWorkbenchCollectionRead)
		controlled, trialErr := a.isContentVerificationSuccessor(ctx, scope, id)
		showShopTitleReceipts = taskErr == nil && storeErr == nil && productErr == nil && trialErr == nil && !controlled
	}
	var failure *workbenchMessageFailure
	if before == 0 {
		failure = a.latestPlanningFailure(ctx, scope, messages)
	}
	offer := a.descriptionPilotOffer(ctx, conversation)
	var verificationQuote *contentVerificationQuote
	if before == 0 {
		verificationQuote = a.previewContentVerification(ctx, conversation)
	}
	var contentAvailability directContentAvailability
	if !quoteOnly && !controlledChat && before == 0 {
		contentAvailability = a.directProductContentAvailability(ctx, conversation)
	}
	general := conversation.BusinessScope != nil && conversation.BusinessScope.Kind == "general" && !conversation.Archived && !verificationConfirmationOnly
	ordinary := a.plainReplyEnabled(scope.OrganizationID) && general
	dynamicGoal := a.dynamicCommerceChat(scope.OrganizationID) && general
	var ready bool
	var plainProfile aicapability.ModelProfile
	var goalOffer *commerceGoalOfferView
	var goalUnavailable, goalNeedsModelRefresh bool
	if ordinary || dynamicGoal {
		fresh, _, member, gateErr := a.checkGeneralConversation(ctx, scope, id, authz.PermissionWorkbenchChatRead, false)
		if gateErr == nil && member == identity.EffectiveMemberID {
			// Read-only capability discovery. A goal-capable ordinary turn does not
			// advertise legacy streamed deltas: evidence must be reauthorized on GET.
			var goalSelected bool
			if a.commerceGoals != nil {
				executionID := agent.ExecutionIdentity{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: member}
				resolve := a.commerceGoals.models.Resolve
				profile, selected, resolveErr := resolve(fresh, executionID, id)
				if routeOwner := a.configuredCommerceRouteOwner(scope.OrganizationID); prepare && errors.Is(resolveErr, routeconfig.ErrCommerceDocumentsRefresh) && routeOwner != nil {
					// Explicit send preparation only. Ordinary display, receipt recovery
					// and pagination never reach the anonymous documents owner.
					if revision := routeOwner.RefreshCommerceDecisionDocuments(fresh, scope.OrganizationID, func(check context.Context) bool {
						checked, currentChat, current, e := a.checkPlainReplyConversation(check, scope, id)
						return e == nil && current == member && currentChat.BusinessScope != nil && !currentChat.BusinessScope.TrialQuoteOnly &&
							a.goalExecutionAllowed(checked, scope, member)
					}); revision != "" {
						candidate, found, candidateErr := resolve(fresh, executionID, id)
						if candidateErr == nil && found && candidate.Revision == revision {
							profile, selected, resolveErr = candidate, found, nil
						}
					}
				}
				goalSelected = selected || resolveErr != nil
				ready = selected && resolveErr == nil && profile.Valid() && a.goalExecutionAllowed(fresh, scope, member)
				if a.commerceGoals.models.governed {
					if ready {
						goalOffer = commerceOffer(profile, executionID, id)
						if goalOffer != nil && a.configuredCommerceChat(scope.OrganizationID) && configuredCommerceProfile(profile) {
							goalOffer.RouteRevision = profile.ConfiguredRouteRevision(executionID, id)
						}
					}
					goalUnavailable = goalSelected && goalOffer == nil
					goalNeedsModelRefresh = goalUnavailable && errors.Is(resolveErr, routeconfig.ErrCommerceDocumentsRefresh)
					goalSelected = goalSelected && a.retainedFullCommerce // a retained explicit choice blocks silent fallback
					ready = false
				}
			}
			if !goalSelected && ordinary {
				var routeErr error
				plainProfile, routeErr = a.plan.routes.PlainReplyProfile(fresh, plainReplyRoute(scope.OrganizationID))
				ready = routeErr == nil
			}
		}
	}
	if ordinary || messageListingAvailable {
		var ids []string
		for _, m := range projected {
			if m.Author == aiworkbench.AuthorUser && (m.Kind == "" || m.Kind == "TEXT") {
				ids = append(ids, m.ID)
			}
		}
		if hints, readErr := a.store.PlainSuggestions(ctx, scope, id, identity.EffectiveMemberID, ids); readErr == nil {
			for i, m := range projected {
				hint := hints[m.ID]
				projected[i].ListingSuggested = messageListingAvailable && !m.ListingBound && hint.Listing
				if ordinary && !m.ListingBound {
					projected[i].RevisionHint = hint.Revision
				}
			}
		}
	}
	for {
		page := gin.H{"plainReplyAvailable": ready, "conversation": conversation, "messages": projected, "proposals": cards, "before": next}
		if goalOffer != nil {
			page["commerceGoalOffer"] = goalOffer
		} else if goalUnavailable {
			page["commerceGoalUnavailable"] = true
			if goalNeedsModelRefresh {
				page["commerceGoalNeedsModelRefresh"] = true
			}
		}
		if messageListingAvailable && a.messageListings.goals && !conversation.Archived && !conversation.BusinessScope.TrialQuoteOnly {
			page["listingGoalAvailable"] = true
		}
		if showShopTitleReceipts {
			page["shopTitleReceiptsAvailable"] = true
		}
		if ready && !quoteOnly && !controlledChat && a.plainReplyPreviewRoute(scope.OrganizationID, plainProfile) {
			page["plainReplyStreamingAvailable"] = true
		}
		linkCount := 0
		if len(reviewLinks) != 0 {
			var visibleLinks, submissions, progress []chatContentResult
			for _, message := range projected {
				for _, link := range reviewLinks[message.ID] {
					if link.ProgressOnly {
						progress = append(progress, link)
					} else if link.ReviewID == "" {
						submissions = append(submissions, link)
					} else {
						visibleLinks = append(visibleLinks, link)
					}
				}
			}
			linkCount = len(visibleLinks) + len(submissions) + len(progress)
			if len(progress) != 0 {
				page["contentProgressLinks"] = progress
			}
			if len(submissions) != 0 {
				page["contentSubmissionLinks"] = submissions
			}
			if len(visibleLinks) != 0 {
				page["contentReviewLinks"] = visibleLinks
			}
		}
		if a.listingReferences && conversation.BusinessScope != nil && conversation.BusinessScope.Kind == "general" {
			page["listingAvailable"] = true
		}
		if messageListingAvailable {
			page["messageListingAvailable"] = true
		}
		if a.ownIntake != nil && messageListingConversation(conversation) && !verificationConfirmationOnly {
			page["ownProductIntakeAvailable"] = true
		}
		if offer != nil {
			page["shortDescriptionPilot"] = offer
		}
		if verificationQuote != nil {
			page["contentVerificationQuote"] = verificationQuote
		}
		if verificationConfirmationOnly {
			page["contentVerificationConfirmationOnly"] = true
		}
		if len(contentAvailability.purposes) > 0 {
			page["directProductContentPurposes"] = contentAvailability.purposes
		}
		if contentAvailability.sellingPoints {
			page["nativeSellingPointsAvailable"] = true
		}
		if contentAvailability.description {
			page["nativeDescriptionAvailable"] = true
		}
		if contentAvailability.acquisitionTitle {
			page["nativeAcquisitionTitleAvailable"] = true
		}
		if failure != nil {
			for _, message := range projected {
				if message.ID == failure.MessageID {
					page["latestFailure"] = failure
					break
				}
			}
		}
		wire, marshalErr := json.Marshal(page)
		if marshalErr != nil {
			writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
			return
		}
		if linkCount <= 50 && len(wire) <= workbenchResponseMaxBytes {
			c.Header("Cache-Control", "private, no-store")
			c.Data(http.StatusOK, "application/json; charset=utf-8", wire)
			return
		}
		if len(projected) <= 1 {
			writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
			return
		}
		// The store returns ascending sequences. Omitted older messages must be
		// reachable on the next page, even if the original 50-row page had no
		// database cursor.
		projected = projected[1:]
		next = strconv.FormatUint(projected[0].Sequence, 10)
	}
}

func (a *aiWorkbenchApplication) postStoreRoute(c *gin.Context, ctx context.Context, scope aiworkbench.Scope) {
	id := c.Param("conversation_id")
	if !acquisitionHTTPUUID(id) || c.Request.URL.RawQuery != "" {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	key, err := workbenchKey(c)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	var body struct {
		Content string `json:"content"`
	}
	if err = workbenchJSON(c, &body); err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || identity.EffectiveMemberID == "" || a.storeRoute == nil {
		writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
		return
	}
	command, err := a.storeRoute.Route(ctx, scope, id, key, identity.EffectiveMemberID, body.Content)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	workbenchReply(c, http.StatusOK, gin.H{"state": command.State})
}

func (a *aiWorkbenchApplication) postExplicitStoreOverview(c *gin.Context, ctx context.Context, scope aiworkbench.Scope) {
	id := c.Param("conversation_id")
	if !acquisitionHTTPUUID(id) || c.Request.URL.RawQuery != "" {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	key, err := workbenchKey(c)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	var body struct {
		Status string `json:"status"`
	}
	if err = workbenchJSON(c, &body); err != nil || body.Status != "ALL_NON_DELETED" && body.Status != "ACTIVE" {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || a.scopes.storeOverview == nil || a.store == nil || identity.EffectiveMemberID == "" {
		writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
		return
	}
	if err = a.store.ConversationMember(ctx, scope, id, identity.EffectiveMemberID); err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	if _, err = a.scopes.storeOverview(ctx, scope, storecenter.OverviewScope(body.Status)); err != nil {
		writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
		return
	}
	command, replay, err := a.store.ExplicitStoreOverview(ctx, scope, id, key, identity.EffectiveMemberID, body.Status)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	if _, err = a.scopes.storeOverview(ctx, scope, storecenter.OverviewScope(body.Status)); err != nil {
		writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
		return
	}
	workbenchReply(c, http.StatusOK, gin.H{"state": command.State, "replay": replay})
}

func (a *aiWorkbenchApplication) proposalReceiptCard(ctx context.Context, scope aiworkbench.Scope, proposal aiworkbench.ExecutionProposal) (workbenchProposalCard, error) {
	if proposal.Scope != scope {
		return workbenchProposalCard{}, aiworkbench.ErrNotFound
	}
	card := a.proposalCard(ctx, proposal)
	if !proposal.WorkbenchContextRef.Absent() {
		f, err := a.authorizedFrozenScope(ctx, scope, proposal.WorkbenchContextRef, false)
		if err != nil {
			return workbenchProposalCard{}, err
		}
		card.BusinessScope = &aiworkbench.ScopeView{Scope: f.Scope, ProjectName: f.ModelInput.ProjectTitle, StoreName: f.ModelInput.StoreName}
		if f.StoreChoice != nil {
			name := ""
			if f.StoreChoice.Store != nil {
				name = f.StoreChoice.Store.Name
				card.SelectedStoreID = f.StoreChoice.Store.StoreID
			}
			card.SelectedStoreName = &name
		}
	}
	task, found, err := a.store.LookupProposalTask(ctx, scope, proposal.ConversationID, proposal.ID)
	if err != nil || found && task.ProposalDigest != proposal.Digest {
		return workbenchProposalCard{}, aiworkbench.ErrUnavailable
	}
	if found {
		card.ConfirmedTaskID = task.ID
	}
	return card, nil
}

func (a *aiWorkbenchApplication) changeConversation(c *gin.Context, ctx context.Context, scope aiworkbench.Scope) {
	id := c.Param("conversation_id")
	if !acquisitionHTTPUUID(id) || c.Request.URL.RawQuery != "" {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	version := c.GetHeader("If-Match")
	revision, err := strconv.ParseUint(version, 10, 63)
	if err != nil || revision == 0 || strconv.FormatUint(revision, 10) != version {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	var body struct {
		Title    *string `json:"title,omitempty"`
		Favorite *bool   `json:"favorite,omitempty"`
		Archived *bool   `json:"archived,omitempty"`
	}
	if err := workbenchJSON(c, &body); err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	updated, err := a.store.SetMetadata(ctx, scope, id, revision, aiworkbench.MetadataChange{Title: body.Title, Favorite: body.Favorite, Archived: body.Archived})
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	updated, _ = a.authorizedConversation(ctx, scope, updated)
	workbenchReply(c, http.StatusOK, gin.H{"conversation": updated})
}

// A receipt lookup carries the original input only to verify its identity.
// A missing receipt is distinct from a failed scope or membership check.
func (a *aiWorkbenchApplication) readMessageReceipt(c *gin.Context, ctx context.Context, scope aiworkbench.Scope) {
	id := c.Param("conversation_id")
	if a.conversationOnly || a.service == nil {
		writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
		return
	}
	key, err := workbenchKey(c)
	var body workbenchMessageBody
	if err != nil || !acquisitionHTTPUUID(id) || c.Request.URL.RawQuery != "" || workbenchJSON(c, &body) != nil ||
		(body.TextSkill == nil && !body.UseRecentProjectHistory && body.RecentProductHistory == nil) {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	conversation, err := a.store.Get(ctx, scope, id)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if _, visible := a.authorizedConversation(ctx, scope, conversation); !visible || !ok || conversation.BusinessScope == nil || conversation.Archived {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	command, found, err := a.service.ReadMessageReceipt(ctx, scope, id, key, body.input())
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	result := gin.H{"state": nil}
	if found {
		if command.MemberID != identity.EffectiveMemberID || command.FrozenScope == nil {
			writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
			return
		}
		if _, err := a.authorizedFrozenScope(ctx, scope, command.ScopeRef(), false); err != nil {
			writeAIWorkbenchError(c, err)
			return
		}
		if body.TextSkill == nil && a.productHistoryUnavailable(ctx, scope, id, command.SourceSequence) {
			writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
			return
		}
		result["state"] = command.State
	}
	if err := a.plan.AuthorizeReceipt(ctx, scope); err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	workbenchReply(c, http.StatusOK, result)
}

func (a *aiWorkbenchApplication) postMessage(c *gin.Context, ctx context.Context, scope aiworkbench.Scope) {
	id := c.Param("conversation_id")
	if !acquisitionHTTPUUID(id) || c.Request.URL.RawQuery != "" {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	key, err := workbenchKey(c)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	var body workbenchMessageBody
	if err := workbenchJSON(c, &body); err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	if body.ShortDescriptionPilot {
		ctx = context.WithValue(ctx, descriptionPilotMessageKey{}, key)
	}
	input := body.input()
	// The storage-only baseline permits an admitted dynamic commerce message,
	// never the legacy planner or an unqualified plain reply.
	if a.conversationOnly {
		if !a.dynamicCommerceChat(scope.OrganizationID) || !commerceMessage(input) || a.service == nil {
			writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
			return
		}
		command, err := a.service.Message(ctx, scope, id, key, input)
		if err != nil {
			writeAIWorkbenchError(c, err)
			return
		}
		a.plainReplyReceipt(c, ctx, scope, id, command, authz.PermissionWorkbenchChatUse)
		return
	}
	if input.PlainReply == "" && a.postPlainChoiceMessage(c, ctx, scope, id, key, input) {
		return
	}
	ctx, err = a.contentVerificationMessage(ctx, scope, id, key, input)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	ctx, err = a.confirmedChatVerificationMessage(ctx, scope, id, key, input)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	// Only the server-authorized plain input can negotiate this trial. The
	// existing command owns admission, replay, dispatch, and finalization.
	stream, ctx := a.openPlainReplyPreview(c, ctx, scope, input)
	command, err := a.service.Message(ctx, scope, id, key, input)
	if err != nil {
		if stream != nil && stream.started {
			stream.outcome()
		} else {
			writeAIWorkbenchError(c, err)
		}
		return
	}
	if input.PlainReply != "" {
		if stream != nil && stream.started {
			receipt, receiptErr := a.authorizedPlainReplyReceipt(ctx, scope, id, command, authz.PermissionWorkbenchChatUse)
			if receiptErr != nil || command.State != aiworkbench.PlanningComplete {
				stream.outcome()
			} else {
				stream.write("committed", gin.H{"receipt": receipt})
			}
		} else {
			a.plainReplyReceipt(c, ctx, scope, id, command, authz.PermissionWorkbenchChatUse)
		}
		return
	}
	through := command.SourceSequence
	if command.AssistantMessageID != "" {
		through, err = a.store.AssistantSequence(ctx, scope, id, command.AssistantMessageID)
		if err != nil {
			writeAIWorkbenchError(c, aiworkbench.ErrUnavailable)
			return
		}
	}
	if command.WorkScope.TextSkill == nil && through > 0 && a.productHistoryUnavailable(ctx, scope, id, through) {
		workbenchReply(c, http.StatusAccepted, gin.H{"state": command.State, "scopeUnavailable": true})
		return
	}
	if command.FrozenScope != nil {
		if _, scopeErr := a.authorizedFrozenScope(ctx, scope, command.ScopeRef(), false); scopeErr != nil {
			workbenchReply(c, http.StatusAccepted, gin.H{"state": command.State, "scopeUnavailable": true})
			return
		}
	}
	response := gin.H{"state": command.State, "userMessageId": command.UserMessageID,
		"sourceSequence": command.SourceSequence, "assistantMessageId": command.AssistantMessageID,
		"proposalId": command.ProposalID}
	if command.ProposalID != "" {
		proposal, err := a.store.GetProposal(ctx, scope, command.ProposalID)
		if err != nil {
			writeAIWorkbenchError(c, err)
			return
		}
		card, cardErr := a.proposalReceiptCard(ctx, scope, proposal)
		if cardErr != nil {
			writeAIWorkbenchError(c, cardErr)
			return
		}
		response["proposal"] = card
	}
	if accessErr := a.plan.AuthorizeReceipt(ctx, scope); accessErr != nil {
		writeAIWorkbenchError(c, accessErr)
		return
	}
	if feedback := a.planningFailureFeedback(ctx, scope, command); feedback != nil {
		response["failureFeedback"] = feedback
	}
	if command.State == aiworkbench.PlanningComplete {
		model, err := aicapability.DecodeTextProfileSnapshot(command.ModelProfile)
		if err == nil && model.Budget.Capacity.UsesEstimate() {
			identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
			if ok && identity.EffectiveMemberID == command.MemberID {
				if usage := a.estimatedUsage(ctx, identity, command.PlannerInvocationID, aicapability.OperationAIWorkbenchChatPlan, "", command.InputHash); usage != nil {
					response["estimatedUsage"] = usage
				}
			}
		}
	}
	status := http.StatusOK
	if command.State == aiworkbench.PlanningReadyToDispatch || command.State == aiworkbench.PlanningUnknown {
		status = http.StatusAccepted
	}
	workbenchReply(c, status, response)
}

// A plain message cannot enter the legacy planner after the organization has
// selected Choice. An existing planning command keeps its original receipt.
func (a *aiWorkbenchApplication) postPlainChoiceMessage(c *gin.Context, ctx context.Context, scope aiworkbench.Scope, id, key string, input aiworkbench.MessageInput) bool {
	if !a.storeChoiceSelected(scope.OrganizationID) || len(input.ChatImages) != 0 ||
		input.TextSkill != nil || input.TaskSelection != nil || input.StoreChoice != nil && input.StoreChoice.Kind == "store" || input.OperationID != "" ||
		input.TemplateID != "" || input.TemplateRevision != "" || input.KnowledgeBaseID != "" {
		return false
	}
	conversation, err := a.store.Get(ctx, scope, id)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return true
	}
	if conversation.BusinessScope == nil || conversation.BusinessScope.Kind != "general" {
		return false
	}
	if identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx); ok {
		_, readErr := a.store.ReadStandaloneStoreRoute(ctx, scope, id, key, identity.EffectiveMemberID)
		if readErr == nil {
			writeAIWorkbenchError(c, aiworkbench.ErrIdempotencyConflict)
			return true
		}
		if !errors.Is(readErr, aiworkbench.ErrNotFound) {
			writeAIWorkbenchError(c, readErr)
			return true
		}
	}
	original, replay, err := a.store.ReplayCommand(ctx, scope, id, key, input)
	if replay && err == nil {
		if original.State != aiworkbench.PlanningReadyToDispatch {
			return false
		}
		workbenchReply(c, http.StatusAccepted, gin.H{"state": aiworkbench.PlanningUnknown, "userMessageId": original.UserMessageID, "sourceSequence": original.SourceSequence})
		return true
	}
	if err != nil && !errors.Is(err, aiworkbench.ErrIdempotencyConflict) {
		writeAIWorkbenchError(c, err)
		return true
	}
	if err == nil {
		err = aiworkbench.ErrUnavailable
	}
	writeAIWorkbenchError(c, err)
	return true
}

func (a *aiWorkbenchApplication) confirmProposal(c *gin.Context, ctx context.Context, scope aiworkbench.Scope, receiptOnly bool) {
	conversationID, proposalID := c.Param("conversation_id"), c.Param("proposal_id")
	if !acquisitionHTTPUUID(conversationID) || !acquisitionHTTPUUID(proposalID) || c.Request.URL.RawQuery != "" {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	proposal, err := a.store.GetProposal(ctx, scope, proposalID)
	i, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if err != nil || !ok || proposal.ConversationID != conversationID || a.proposalHistoryUnavailable(ctx, scope, proposal, i) {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	key, err := workbenchKey(c)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	independent, err := a.independentQuoteConversation(ctx, scope, conversationID)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	if independent {
		writeAIWorkbenchError(c, aiworkbench.ErrProposalStale)
		return
	}
	if workbenchEmptyBody(c) != nil {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	var task aiworkbench.BusinessTask
	var replay bool
	if receiptOnly {
		task, replay, err = a.service.ReadConfirmationReceipt(ctx, scope, conversationID, proposalID, key)
		if err != nil {
			writeAIWorkbenchError(c, err)
			return
		}
		if !replay {
			workbenchReply(c, http.StatusOK, gin.H{"task": nil})
			return
		}
	} else {
		task, replay, err = a.service.Confirm(ctx, scope, conversationID, proposalID, key)
	}
	if err != nil && task.ID == "" {
		switch {
		case errors.Is(err, aiworkbench.ErrRevisionMismatch):
			err = aiworkbench.ErrProposalStale
		case errors.Is(err, knowledge.ErrContextTooLarge):
			// Preparation also reports the model envelope limit through this
			// error, even when the proposal has no Knowledge selection.
			if proposal.KnowledgeBaseID != "" {
				workbenchReply(c, http.StatusConflict, gin.H{"code": knowledge.ErrContextTooLarge.Error()})
				return
			}
			err = agent.ErrContentInputLimit
		}
		writeAIWorkbenchError(c, err)
		return
	}
	view, viewErr := a.taskView(ctx, scope, task, false)
	if viewErr != nil {
		writeAIWorkbenchError(c, viewErr)
		return
	}
	if view.ScopeUnavailable {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	if accessErr := (workbenchExecution{agent: a.agent}).AuthorizeReceipt(ctx, scope); accessErr != nil {
		writeAIWorkbenchError(c, accessErr)
		return
	}
	if receiptOnly {
		workbenchReply(c, http.StatusOK, gin.H{"task": view})
		return
	}
	workbenchReply(c, http.StatusOK, gin.H{"task": view, "replay": replay})
}
