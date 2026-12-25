package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"gorm.io/gorm"
)

type messageListingDependencies struct {
	originals     *goalOriginalsDependencies
	goalImages    bool
	goals         bool
	items         *collection.Service
	supply        *listingapp.Application
	contentImages *fullImageApplication
}

type messageListingItemFacts struct {
	item    collection.ItemDetail
	store   aiworkbench.StoreScopeFacts
	version uint64
	title   string
}

type messageListingChoice struct {
	ItemID     string `json:"itemId"`
	TaskID     string `json:"taskId"`
	ProposalID string `json:"proposalId"`
}

func (a *aiWorkbenchApplication) attachMessageListings(ctx context.Context, db *gorm.DB, items *collection.Service, supply *listingapp.Application) {
	if a.listingReferences && items != nil && supply != nil && supply.ShopifyChannel != nil &&
		supply.Preparations != nil && supply.UploadPlans != nil && supply.Operations != nil &&
		workstore.VerifyMessageListings(ctx, db) == nil {
		a.messageListings = &messageListingDependencies{items: items, supply: supply, goals: workstore.VerifyMessageListingGoalSelections(ctx, db) == nil, goalImages: workstore.VerifyMessageListingGoalImageActions(ctx, db) == nil}
	}
}

func (a *aiWorkbenchApplication) attachMessageListingContentImages(images *fullImageApplication) {
	if a.messageListings != nil && images != nil && images.inventories != nil && images.approvals != nil &&
		images.previewContentImage != nil && images.confirmContentImage != nil {
		a.messageListings.contentImages = images
	}
}

func messageListingConversation(conversation aiworkbench.Conversation) bool {
	return conversation.BusinessScope != nil && conversation.BusinessScope.Kind == "general"
}

func (a *aiWorkbenchApplication) projectMessageListings(ctx context.Context, scope aiworkbench.Scope, conversation aiworkbench.Conversation, page []projectedWorkbenchMessage) (available bool) {
	defer func() {
		projected := make(map[string]projectedWorkbenchMessage, len(page))
		for _, m := range page {
			projected[m.ID] = m
		}
		for i := range page {
			goal := page[i].CommerceGoal
			if goal == nil || goal.DraftSourceMessageID == "" {
				continue
			}
			source, onPage := projected[goal.DraftSourceMessageID]
			eligible := source.ListingResearchSuggested
			if own := goal.OwnPreparation; own != nil {
				eligible = own.State == "saved" && source.ListingSavedOwn != nil && source.ListingSavedOwn.ItemID == own.ItemID
			}
			if !available || onPage && !eligible {
				goal.DraftSourceMessageID = ""
			}
		}
	}()
	if a.messageListings == nil || !messageListingConversation(conversation) {
		return false
	}
	ctx, err := a.scopeIdentity(ctx, scope, authz.PermissionWorkbenchListingRead)
	if err != nil {
		return false
	}
	id, _ := authidentity.AuthenticatedIdentityFromContext(ctx)
	ids := make([]string, 0, len(page))
	for _, message := range page {
		ids = append(ids, message.ID)
	}
	bindings, err := a.store.MessageListingsPage(ctx, scope, conversation.ID, id.EffectiveMemberID, ids)
	if err != nil {
		return false
	}
	if a.messageListings.goals && !conversation.BusinessScope.TrialQuoteOnly {
		if selected, e := a.store.ListingGoalPage(ctx, scope, conversation.ID, id.EffectiveMemberID, ids); e == nil {
			for i := range page {
				page[i].ListingGoalSelected = selected[page[i].ID]
			}
		}
	}
	protected, originErr := a.store.ProtectedListingOrigins(ctx, scope, conversation.ID, ids)
	for i := range page {
		_, page[i].ListingBound = bindings[page[i].ID]
		m := page[i]
		page[i].ListingManualAllowed = originErr == nil && !m.ListingBound && !protected[m.ID] && m.Author == aiworkbench.AuthorUser && (m.Kind == "" || m.Kind == "TEXT")
		if a.messageListings.goals && !conversation.Archived && !conversation.BusinessScope.TrialQuoteOnly && originErr == nil && protected[m.ID] && !m.ListingBound && m.Author == aiworkbench.AuthorUser && (m.Kind == "" || m.Kind == "TEXT") {
			if origin, candidate, e := a.protectedListingEligibility(ctx, scope, conversation.ID, m.ID, id.EffectiveMemberID); e == nil && candidate && origin.assistant != "" {
				// Read permission alone is not authorization to start a new selection.
				if _, e := a.researchListingChoiceAccess(ctx, scope, conversation.ID, id.EffectiveMemberID); e == nil {
					if origin.own.ItemID != "" {
						page[i].ListingSavedOwn = &origin.own
					} else {
						page[i].ListingResearchSuggested = true
					}
				}
			}
		}
	}
	origins, err := a.messageListingOrigins(ctx, scope, conversation, ids)
	if err == nil {
		for i := range page {
			origin := origins[page[i].ID]
			if origin.adopted != nil {
				page[i].ListingAdopted = origin.adopted
			} else {
				page[i].ListingTitle = origin.choice
			}
		}
	}
	return true
}

// Preserve the historical title hint (it exists before Apply). Unlike that
// hint, the description origin below only exists for an exact, current Apply.
func (a *aiWorkbenchApplication) messageListingTitleHint(ctx context.Context, scope aiworkbench.Scope, id authidentity.AuthenticatedIdentity, proposal aiworkbench.ExecutionProposal) *messageListingChoice {
	if a.proposalHistoryUnavailable(ctx, scope, proposal, id) {
		return nil
	}
	// The execution card hides the old selection once Review.Apply advances
	// the product. This read uses the historically authorized proposal.
	selection := proposal.Selection()
	card, err := a.proposalReceiptCard(ctx, scope, proposal)
	if err != nil || card.ConfirmedTaskID == "" || selection == nil || selection.Subject.Kind != "own_product" {
		return nil
	}
	if card.TaskSelection == nil {
		if a.agent == nil || !a.agent.workbenchKind(proposal.Kind) {
			return nil
		}
		subject := selection.Subject
		original, err := a.agent.ownSource(ctx, id, subject.ID, &ownSourceSelection{CatalogVersion: subject.CatalogVersion, PublicationID: subject.PublicationID})
		if err != nil || original.Binding.ProductKey != proposal.ProductKey {
			return nil
		}
	}
	return &messageListingChoice{ItemID: selection.Subject.ID, TaskID: card.ConfirmedTaskID, ProposalID: proposal.ID}
}

type bindMessageListingInput struct {
	GoalItemVersion *uint64 `json:"goalItemVersion,omitempty"`
	ItemID          string  `json:"itemId"`
	StoreID         string  `json:"storeId"`
	SourceID        string  `json:"sourceId,omitempty"`
	DraftReceiptID  string  `json:"draftReceiptId,omitempty"`
	TaskID          string  `json:"taskId,omitempty"`
	ProposalID      string  `json:"proposalId,omitempty"`
}

// An explicitly selected goal authorizes preparation and recovery of its one
// draft only. Other channels, delivery edits, and future post-draft actions
// remain available only through their existing, separately authorized flows.
func listingGoalDraftStage(k aiworkbench.MessageListingStageKind) bool {
	switch k {
	case aiworkbench.MessageListingTransfer, aiworkbench.MessageListingTarget, "target-check", aiworkbench.MessageListingPlan, aiworkbench.MessageListingDraft, messageListingContinueDraft:
		return true
	}
	return false
}

func (a *aiWorkbenchApplication) messageListing(c *gin.Context, ctx context.Context, scope aiworkbench.Scope, action string) {
	conversationID, messageID := c.Param("conversation_id"), c.Param("message_id")
	if !acquisitionHTTPUUID(conversationID) || !acquisitionHTTPUUID(messageID) || c.Request.URL.RawQuery != "" {
		writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
		return
	}
	if a.messageListings == nil {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	permission := authz.PermissionWorkbenchListingRead
	if c.Request.Method == http.MethodPost {
		permission = authz.PermissionWorkbenchListingManage
	}
	stageKind := aiworkbench.MessageListingStageKind(c.Param("listing_action"))
	if stageKind == aiworkbench.MessageListingDelivery || stageKind == "delivery-check" || stageKind == "delivery-recheck" || stageKind == aiworkbench.MessageListingDraft || stageKind == aiworkbench.MessageListingPublish ||
		stageKind == messageListingContinuePublication || stageKind == messageListingContinueDraft ||
		stageKind == messageListingResumePublicationPreview || stageKind == messageListingResumePublication {
		permission = authz.PermissionWorkbenchListingSubmit
	}
	ctx, err := a.scopeIdentity(ctx, scope, permission)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	conversation, err := a.store.Get(ctx, scope, conversationID)
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	if _, allowed := a.authorizedConversation(ctx, scope, conversation); !allowed || !messageListingConversation(conversation) {
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	if action != "message-listing" && conversation.Archived {
		writeAIWorkbenchError(c, aiworkbench.ErrConversationArchived)
		return
	}
	i, _ := authidentity.AuthenticatedIdentityFromContext(ctx)
	owner := collection.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: i.EffectiveMemberID}
	bindings, err := a.store.MessageListingsPage(ctx, scope, conversationID, owner.MemberID, []string{messageID})
	if err != nil {
		writeAIWorkbenchError(c, err)
		return
	}
	binding, found := bindings[messageID]
	if action == "message-listing-action" && !listingGoalDraftStage(stageKind) {
		_, goal, e := a.store.OptionalListingGoal(ctx, scope, conversationID, messageID, owner.MemberID)
		if e != nil || goal {
			writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
			return
		}
	}
	if action == "message-listing-bind" {
		binding, err = a.bindMessageListing(c, ctx, scope, owner, conversation, messageID, binding)
		if err != nil {
			writeAIWorkbenchError(c, messageListingError(err))
			return
		}
		found = true
	}
	if !found {
		if action == "message-listing" {
			workbenchReply(c, http.StatusOK, gin.H{"bound": false})
			return
		}
		writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
		return
	}
	if action == "message-listing-action" {
		origin, protected, e := a.protectedListingEligibility(ctx, scope, conversationID, messageID, owner.MemberID)
		if e != nil {
			writeAIWorkbenchError(c, e)
			return
		}
		if protected {
			// Never let a protected source continue via a historical
			// manual binding or a post-draft action.
			goal, found, e := a.store.OptionalListingGoal(ctx, scope, conversationID, messageID, owner.MemberID)
			if e != nil || !found || !listingGoalDraftStage(stageKind) || goal.ItemID != binding.Selection.ItemID || goal.StoreID != binding.Selection.StoreID {
				writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
				return
			}
			if origin.own.ItemID != "" {
				fresh, e := a.researchListingChoiceAccess(ctx, scope, conversationID, owner.MemberID)
				if e != nil {
					writeAIWorkbenchError(c, e)
					return
				}
				current, e := a.currentMessageListingItem(fresh, scope, owner, goal.ItemID, goal.StoreID)
				if e != nil || !origin.acceptsItem(current.item.Item) {
					writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
					return
				}
			}
		}
		binding, err = a.inheritGoalImageTransfer(ctx, scope, conversationID, owner.MemberID, binding, nil)
		if err != nil {
			writeAIWorkbenchError(c, messageListingError(err))
			return
		}
		switch stageKind {
		case "delivery-check":
			preview, e := a.messageDeliveryCheck(c, ctx, scope, owner, binding)
			if e != nil {
				writeAIWorkbenchError(c, messageListingError(e))
				return
			}
			workbenchReply(c, http.StatusOK, preview)
			return
		case "delivery-recheck":
			if c.Request.ContentLength != 0 {
				err = aiworkbench.ErrInvalid
			} else {
				_, err = a.messageRepairResult(ctx, owner, binding, true)
			}
		case "confirm-content-main":
			err = a.confirmRecheckedMainImage(c, ctx, owner, binding)
		case "target-check":
			key, keyErr := workbenchKey(c)
			var input record.TargetInput
			if keyErr != nil || workbenchJSONLimit(c, &input, record.MaxPayloadBytes) != nil {
				writeAIWorkbenchError(c, aiworkbench.ErrInvalid)
				return
			}
			view, readErr := a.readMessageListing(ctx, scope, owner, binding, false)
			if readErr != nil {
				writeAIWorkbenchError(c, messageListingError(readErr))
				return
			}
			stage := messageListingStage(binding, aiworkbench.MessageListingTarget)
			state := messageListingTargetCheckState(view, stage, key, input, binding.Selection.ItemVersion)
			result := gin.H{"state": state}
			if state == "complete" {
				result["targetId"] = view.TargetID
			}
			workbenchReply(c, http.StatusOK, result)
			return
		case messageListingResumePublicationPreview:
			preview, err := a.previewMessageListingPublicationRecovery(c, ctx, scope, owner, binding)
			if err != nil {
				writeAIWorkbenchError(c, messageListingError(err))
				return
			}
			workbenchReply(c, http.StatusOK, preview)
			return
		case messageListingResumePublication:
			err = a.confirmMessageListingPublicationRecovery(c, ctx, scope, owner, binding)
		case messageListingContinuePublication:
			err = a.continueMessageListingPublication(c, ctx, scope, owner, binding)
		case messageListingContinueDraft:
			err = a.continueMessageListingDraft(c, ctx, scope, owner, binding)
		default:
			err = a.runMessageListingStage(c, ctx, scope, owner, conversationID, binding, stageKind)
		}
		if err != nil {
			if stageKind == aiworkbench.MessageListingDraft && errors.Is(err, errMessageListingDraftPreviewChanged) {
				workbenchReply(c, http.StatusConflict, gin.H{"code": "PROPOSAL_STALE", "commandAccepted": false})
				return
			}
			if stageKind == aiworkbench.MessageListingTarget && errors.Is(err, errMessageListingTargetRejected) {
				workbenchReply(c, http.StatusBadRequest, gin.H{"code": "INVALID_REQUEST", "commandAccepted": false})
				return
			}
			writeAIWorkbenchError(c, messageListingError(err))
			return
		}
		bindings, err = a.store.MessageListingsPage(ctx, scope, conversationID, owner.MemberID, []string{messageID})
		if err != nil {
			writeAIWorkbenchError(c, err)
			return
		}
		binding, found = bindings[messageID]
		if !found {
			writeAIWorkbenchError(c, aiworkbench.ErrNotFound)
			return
		}
	}
	binding, err = a.inheritGoalImageTransfer(ctx, scope, conversationID, owner.MemberID, binding, nil)
	if err != nil {
		writeAIWorkbenchError(c, messageListingError(err))
		return
	}
	view, err := a.readMessageListing(ctx, scope, owner, binding, action == "message-listing")
	if err != nil {
		writeAIWorkbenchError(c, messageListingError(err))
		return
	}
	workbenchReply(c, http.StatusOK, view)
}

func (a *aiWorkbenchApplication) bindMessageListing(c *gin.Context, ctx context.Context, scope aiworkbench.Scope, owner collection.Scope, chat aiworkbench.Conversation, message string, prior aiworkbench.MessageListingBinding) (aiworkbench.MessageListingBinding, error) {
	conversation := chat.ID
	var in bindMessageListingInput
	key, err := workbenchKey(c)
	if err != nil || workbenchJSONLimit(c, &in, 2048) != nil || !acquisitionHTTPUUID(in.ItemID) || !acquisitionHTTPUUID(in.StoreID) ||
		(in.TaskID == "") != (in.ProposalID == "") || in.DraftReceiptID != "" && (in.SourceID == "" || in.TaskID != "") {
		return aiworkbench.MessageListingBinding{}, aiworkbench.ErrInvalid
	}
	goal, foundGoal, err := a.store.OptionalListingGoal(ctx, scope, conversation, message, owner.MemberID)
	if err != nil {
		return aiworkbench.MessageListingBinding{}, err
	}
	if foundGoal || in.GoalItemVersion != nil {
		if !foundGoal || !a.messageListings.goals || in.GoalItemVersion == nil || *in.GoalItemVersion == 0 || goal.ItemID != in.ItemID || goal.StoreID != in.StoreID || in.TaskID != "" || in.SourceID != "" {
			return aiworkbench.MessageListingBinding{}, aiworkbench.ErrProposalStale
		}
		ctx, err = a.scopeIdentity(ctx, scope, authz.PermissionWorkbenchListingSubmit)
		if err != nil {
			return aiworkbench.MessageListingBinding{}, err
		}
		if prior.RequestKey != "" && prior.Selection.ItemVersion != *in.GoalItemVersion {
			return aiworkbench.MessageListingBinding{}, aiworkbench.ErrIdempotencyConflict
		}
	}
	if prior.RequestKey != "" {
		if prior.RequestKey != key || prior.Selection.ItemID != in.ItemID || prior.Selection.StoreID != in.StoreID ||
			prior.Selection.SourceID != in.SourceID || prior.Selection.DraftReceiptID != in.DraftReceiptID ||
			prior.Selection.ProposalID != in.ProposalID || prior.Selection.TaskID != in.TaskID {
			return aiworkbench.MessageListingBinding{}, aiworkbench.ErrIdempotencyConflict
		}
		return prior, nil
	}
	isIntake, err := a.store.IsOwnIntakeMessage(ctx, scope, conversation, message)
	if err != nil {
		return aiworkbench.MessageListingBinding{}, err
	}
	var intakeItem *collection.Item
	if isIntake {
		if a.ownIntake == nil || in.SourceID != "" || in.DraftReceiptID != "" || in.TaskID != "" {
			return aiworkbench.MessageListingBinding{}, aiworkbench.ErrNotFound
		}
		frozen, err := a.store.ReadOwnIntake(ctx, scope, conversation, message, owner.MemberID)
		if err != nil || frozen == nil {
			return aiworkbench.MessageListingBinding{}, aiworkbench.ErrNotFound
		}
		proof, err := a.readOwnIntakeProof(ctx, *frozen)
		if err != nil || proof.Item == nil || proof.Item.ID != in.ItemID {
			return aiworkbench.MessageListingBinding{}, aiworkbench.ErrNotFound
		}
		intakeItem = proof.Item
	}
	current, err := a.currentMessageListingItem(ctx, scope, owner, in.ItemID, in.StoreID)
	if err != nil {
		return aiworkbench.MessageListingBinding{}, err
	}
	var goalGuard *workstore.ListingGoalBindingGuard
	if foundGoal {
		origin, protected, e := a.protectedListingEligibility(ctx, scope, conversation, message, owner.MemberID)
		if e != nil {
			return aiworkbench.MessageListingBinding{}, e
		}
		if !origin.acceptsItem(current.item.Item) {
			return aiworkbench.MessageListingBinding{}, aiworkbench.ErrNotFound
		}
		if current.version != *in.GoalItemVersion {
			return aiworkbench.MessageListingBinding{}, aiworkbench.ErrProposalStale
		}
		goalGuard, err = a.goalReadyToBind(ctx, scope, owner, conversation, current)
		if err != nil {
			return aiworkbench.MessageListingBinding{}, err
		}
		if protected {
			goalGuard.ResearchAssistant = origin.assistant
			goalGuard.RecheckResearch = func() error {
				f, e := a.researchListingChoiceAccess(ctx, scope, conversation, owner.MemberID)
				member := owner.MemberID
				if e != nil {
					return aiworkbench.ErrNotFound
				}
				if _, e := a.scopeIdentity(f, scope, authz.PermissionWorkbenchListingSubmit); e != nil {
					return e
				}
				source, candidate, e := a.protectedListingEligibility(f, scope, conversation, message, member)
				if e != nil || !candidate || !origin.sameProof(source) {
					return aiworkbench.ErrNotFound
				}
				now, e := a.currentMessageListingItem(f, scope, owner, in.ItemID, in.StoreID)
				if e != nil {
					return messageListingError(e)
				}
				if !source.acceptsItem(now.item.Item) || now.version != current.version || now.store.Version != current.store.Version || now.item.Item.Source != current.item.Item.Source || now.item.Item.Revision != current.item.Item.Revision {
					return aiworkbench.ErrProposalStale
				}
				return nil
			}
		}
	}
	item := current.item.Item
	if intakeItem != nil && (item.Source != intakeItem.Source || current.version != intakeItem.Source.Version) {
		return aiworkbench.MessageListingBinding{}, aiworkbench.ErrProposalStale
	}
	selection := aiworkbench.MessageListingSelection{
		ItemID: item.ID, ItemVersion: current.version, StoreID: current.store.ID, StoreVersion: current.store.Version,
		SourceID: in.SourceID, DraftReceiptID: in.DraftReceiptID,
	}
	if in.TaskID != "" {
		selection.TaskID, selection.ProposalID, selection.ProposalDigest = in.TaskID, in.ProposalID, ""
		selection.ProposalDigest, err = a.messageListingAdoption(ctx, scope, chat, message, selection, item)
		if err != nil {
			return aiworkbench.MessageListingBinding{}, err
		}
	}
	if selection.SourceID != "" {
		source, err := a.messageListings.supply.Source(ctx, selection.SourceID)
		if err != nil || source.Source.CollectionItemID != item.ID || source.Source.Source != item.Source {
			return aiworkbench.MessageListingBinding{}, aiworkbench.ErrNotFound
		}
	}
	if selection.DraftReceiptID != "" {
		_, err := a.messageListings.supply.ReadSelectedShopifyDraft(ctx, selection.SourceID, selection.StoreID, selection.DraftReceiptID, selection.ItemVersion)
		if err != nil {
			return aiworkbench.MessageListingBinding{}, err
		}
	}
	if foundGoal {
		// A prepared image's original transfer must be readable before binding.
		// Never commit an unusable final binding after an unknown transfer result.
		if _, err = a.inheritGoalImageTransfer(ctx, scope, conversation, owner.MemberID, aiworkbench.MessageListingBinding{MessageID: message, Selection: selection}, &current); err != nil {
			return aiworkbench.MessageListingBinding{}, err
		}
	}
	result, _, err := a.store.BindMessageListingForGoal(ctx, scope, conversation, message, owner.MemberID, key, selection, goalGuard)
	return result, err
}

func (a *aiWorkbenchApplication) currentMessageListingItem(ctx context.Context, scope aiworkbench.Scope, owner collection.Scope, itemID, storeID string) (messageListingItemFacts, error) {
	storeRead := a.scopes.reader.Store
	if storeRead == nil {
		return messageListingItemFacts{}, aiworkbench.ErrUnavailable
	}
	shop, err := storeRead(ctx, scope, storeID)
	if err != nil || shop.ID != storeID || shop.Platform != string(storecenter.PlatformShopify) {
		return messageListingItemFacts{}, aiworkbench.ErrNotFound
	}
	detail, err := a.messageListings.items.ReadItem(ctx, itemID)
	if err != nil || detail.Item.ID != itemID || detail.Item.Source.Kind != "own" || detail.Item.ArchivedAt != nil {
		return messageListingItemFacts{}, aiworkbench.ErrNotFound
	}
	effective, ok := a.messageListings.supply.Products.(listingapp.EffectiveProductReader)
	if !ok {
		return messageListingItemFacts{}, aiworkbench.ErrUnavailable
	}
	version, title, err := effective.ItemContent(ctx, owner, detail.Item)
	return messageListingItemFacts{item: detail, store: shop, version: version, title: title}, err
}

func (a *aiWorkbenchApplication) messageListingAdoption(ctx context.Context, scope aiworkbench.Scope, chat aiworkbench.Conversation, message string, selection aiworkbench.MessageListingSelection, item collection.Item) (string, error) {
	if a.agent == nil || a.agent.reviews == nil {
		return "", aiworkbench.ErrUnavailable
	}
	origins, err := a.messageListingOrigins(ctx, scope, chat, []string{message})
	if err != nil {
		return "", err
	}
	o := origins[message]
	if o.choice == nil || o.choice.ItemID != item.ID || o.choice.TaskID != selection.TaskID || o.choice.ProposalID != selection.ProposalID || o.proposal.ProductKey != item.Source.ProductKey {
		return "", aiworkbench.ErrNotFound
	}
	if o.adopted != nil {
		if o.adopted.ProductVersion != selection.ItemVersion {
			return "", aiworkbench.ErrProposalStale
		}
		return o.proposal.Digest, nil
	}
	// Existing title hints still need their original Apply check on first bind.
	proposal, conversation := o.proposal, chat.ID
	task, err := a.store.GetTask(ctx, scope, selection.TaskID)
	if err != nil || task.ConversationID != conversation || task.SourceMessageID != message ||
		task.ProposalID != proposal.ID || task.ProposalDigest != proposal.Digest || task.ProductKey != item.Source.ProductKey {
		return "", aiworkbench.ErrNotFound
	}
	view, err := a.taskView(ctx, scope, task, false)
	if err != nil || !view.ProductDetailsAvailable || view.ReviewID == "" {
		return "", aiworkbench.ErrNotFound
	}
	review, err := a.agent.reviews.Get(ctx, view.ReviewID)
	if err != nil || review.State != "applied" || review.Receipt == nil || review.Receipt.ProductVersion != selection.ItemVersion ||
		review.Receipt.Actor != scope.ActorID || review.Input.ProductKey != item.Source.ProductKey || review.Execution == nil ||
		review.Execution.RequestKey != task.ExecutionRequestKey {
		return "", aiworkbench.ErrProposalStale
	}
	return proposal.Digest, nil
}

func messageListingError(err error) error {
	switch {
	case errors.Is(err, preparation.ErrInvalid), errors.Is(err, record.ErrInvalid), errors.Is(err, collection.ErrInvalid), errors.Is(err, asset.ErrInvalidApproval):
		return aiworkbench.ErrInvalid
	case errors.Is(err, preparation.ErrForbidden), errors.Is(err, record.ErrForbidden), errors.Is(err, collection.ErrForbidden),
		errors.Is(err, preparation.ErrNotFound), errors.Is(err, record.ErrNotFound), errors.Is(err, collection.ErrNotFound), errors.Is(err, asset.ErrSourceApprovalForbidden):
		return aiworkbench.ErrNotFound
	case errors.Is(err, preparation.ErrConflict), errors.Is(err, record.ErrConflict), errors.Is(err, record.ErrNotReady), errors.Is(err, asset.ErrApprovalConflict), errors.Is(err, asset.ErrApprovedAssetsNotReady):
		return aiworkbench.ErrProposalStale
	case errors.Is(err, submission.ErrExecutionNotFound):
		return aiworkbench.ErrNotFound
	case errors.Is(err, preparation.ErrUnknown), errors.Is(err, submission.ErrExecutionOutcomeUnknown):
		return aiworkbench.ErrUnavailable
	default:
		return err
	}
}
