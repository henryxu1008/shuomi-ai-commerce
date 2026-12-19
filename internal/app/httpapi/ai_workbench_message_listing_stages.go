package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

type messageListingProductView struct {
	ItemID         string `json:"itemId"`
	ProductKey     string `json:"productKey"`
	BoundVersion   uint64 `json:"boundVersion,string"`
	CurrentVersion uint64 `json:"currentVersion,omitempty,string"`
	Title          string `json:"title,omitempty"`
}

type messageListingView struct {
	Repair           *listingapp.DeliveryResult            `json:"repair,omitempty"`
	Rechecked        bool                                  `json:"rechecked,omitempty"`
	RecheckedMainID  string                                `json:"recheckedMainId,omitempty"`
	RecheckedMain    *asset.ContentMainImagePreview        `json:"recheckedMain,omitempty"`
	Bound            bool                                  `json:"bound"`
	Stale            bool                                  `json:"stale,omitempty"`
	SelectedProduct  messageListingProductView             `json:"selectedProduct"`
	ItemID           string                                `json:"itemId"`
	StoreID          string                                `json:"storeId"`
	StoreName        string                                `json:"storeName"`
	PreparationID    string                                `json:"preparationId,omitempty"`
	SourceID         string                                `json:"sourceId,omitempty"`
	TargetID         string                                `json:"targetId,omitempty"`
	TargetStage      *messageListingTargetStageView        `json:"targetStage,omitempty"`
	PlanID           string                                `json:"planId,omitempty"`
	DraftCanContinue bool                                  `json:"draftCanContinue,omitempty"`
	Stages           []aiworkbench.MessageListingStageKind `json:"stages,omitempty"`
	Draft            *listingapp.PublicationView           `json:"draft,omitempty"`
	Channel          *listingapp.ShopifyChannelResult      `json:"channel,omitempty"`
}

type messageListingTargetStageView struct {
	Key     string `json:"key"`
	Digest  string `json:"digest"`
	Version uint64 `json:"version,string"`
}

type messageListingDraftInput struct {
	PlanID string `json:"planId"`
	preparation.UploadPlanContinueInput
}

type messageListingTargetHandoff struct {
	SourceID string `json:"sourceId"`
	StoreID  string `json:"storeId"`
	Digest   string `json:"digest"`
}

// Compare through the same Go decoding and digest path used by the original
// target write. A request key by itself does not establish input identity.
func messageListingTargetMatches(stage aiworkbench.MessageListingStage, key string, input record.TargetInput, version uint64) bool {
	if input.EffectiveVersion != version {
		return false
	}
	requested, err := aiworkbench.NewMessageListingStage(aiworkbench.MessageListingTarget, key,
		messageListingTargetHandoff{SourceID: input.SourceID, StoreID: input.StoreID, Digest: collection.Digest(&input)})
	return err == nil && requested == stage
}

func messageListingTargetCheckState(view messageListingView, stage aiworkbench.MessageListingStage, key string, input record.TargetInput, version uint64) string {
	if view.Stale || input.SourceID != view.SourceID || input.StoreID != view.StoreID || input.EffectiveVersion != version {
		return "conflict"
	}
	if stage.Key == "" {
		return "pending"
	}
	// The immutable message-stage freeze precedes every target write.
	if stage.Key != key {
		return "superseded"
	}
	if !messageListingTargetMatches(stage, key, input, version) {
		return "conflict"
	}
	if view.TargetID == "" {
		return "pending"
	}
	return "complete"
}

const (
	messageListingContinuePublication      aiworkbench.MessageListingStageKind = "continue-publication"
	messageListingResumePublicationPreview aiworkbench.MessageListingStageKind = "resume-publication-preview"
	messageListingResumePublication        aiworkbench.MessageListingStageKind = "resume-publication"
	messageListingContinueDraft            aiworkbench.MessageListingStageKind = "continue-draft"
)

func (a *aiWorkbenchApplication) readMessageListing(ctx context.Context, scope aiworkbench.Scope, owner collection.Scope, binding aiworkbench.MessageListingBinding, verifyRemote bool) (messageListingView, error) {
	sel := binding.Selection
	view := messageListingView{Bound: true, ItemID: sel.ItemID, StoreID: sel.StoreID}
	current, err := a.currentMessageListingItem(ctx, scope, owner, sel.ItemID, sel.StoreID)
	if err != nil && !errors.Is(err, record.ErrNotReady) {
		return view, err
	}
	view.SelectedProduct = messageListingProductView{
		ItemID: sel.ItemID, ProductKey: current.item.Item.Source.ProductKey,
		BoundVersion: sel.ItemVersion, CurrentVersion: current.version,
	}
	switch sel.ItemVersion {
	case current.version:
		view.SelectedProduct.Title = current.title
	case current.item.Item.Source.Version:
		view.SelectedProduct.Title = current.item.Product.Title
	}
	view.StoreName = current.store.Name
	view.Stale = current.version != sel.ItemVersion || current.store.Version != sel.StoreVersion
	supply := a.messageListings.supply
	for _, stage := range binding.Stages {
		view.Stages = append(view.Stages, stage.Kind)
	}
	if sel.SourceID != "" {
		source, err := supply.Source(ctx, sel.SourceID)
		if err != nil || source.Source.CollectionItemID != sel.ItemID {
			return view, aiworkbench.ErrNotFound
		}
		view.SourceID, view.PreparationID = source.Source.ID, source.Source.PreparationID
	}
	if stage := messageListingStage(binding, aiworkbench.MessageListingTransfer); stage.Key != "" {
		if err := readMessageListingTransfer(ctx, supply, stage, &view); err != nil && !messageListingPending(err) {
			return view, err
		}
	}
	if stage := messageListingStage(binding, aiworkbench.MessageListingPlan); stage.Key != "" {
		if err := readMessageListingPlan(ctx, supply, stage, &view); err != nil && !messageListingPending(err) {
			return view, err
		}
	}
	if stage := messageListingStage(binding, aiworkbench.MessageListingTarget); stage.Key != "" {
		var in messageListingTargetHandoff
		if json.Unmarshal([]byte(stage.Input), &in) != nil || in.SourceID != view.SourceID || in.StoreID != view.StoreID {
			return view, aiworkbench.ErrUnavailable
		}
		view.TargetStage = &messageListingTargetStageView{Key: stage.Key, Digest: in.Digest, Version: sel.ItemVersion}
		target, err := supply.ReadTargetCommand(ctx, stage.Key)
		if err == nil {
			if target.Record.Source.ID != in.SourceID || target.Record.Input.StoreID != in.StoreID ||
				target.Record.EffectiveVersion != sel.ItemVersion || collection.Digest(target.Record.Input) != in.Digest {
				return view, aiworkbench.ErrUnavailable
			}
			view.TargetID = target.Record.ID
		} else if !errors.Is(err, record.ErrNotFound) {
			return view, err
		}
	}
	if messageListingStage(binding, aiworkbench.MessageListingDelivery).Key != "" {
		result, e := a.messageRepairResult(ctx, owner, binding, false)
		if e != nil {
			result.State = "unavailable"
		}
		view.Repair = &result
	}
	if sel.DraftReceiptID != "" {
		draft, err := supply.ReadSelectedShopifyDraft(ctx, sel.SourceID, sel.StoreID, sel.DraftReceiptID, 0)
		if err != nil {
			return view, err
		}
		view.Draft = &draft
	}
	if verifyRemote {
		if stage := messageListingStage(binding, aiworkbench.MessageListingDraft); stage.Key != "" {
			if err := readMessageListingDraft(ctx, supply, stage, sel.ItemVersion, &view); err != nil && !messageListingPending(err) {
				return view, err
			}
		}
		if stage := messageListingStage(binding, aiworkbench.MessageListingPublish); stage.Key != "" {
			var in listingapp.ShopifyChannelInput
			if json.Unmarshal([]byte(stage.Input), &in) != nil || in.SourceID != view.SourceID || in.StoreID != sel.StoreID {
				return view, aiworkbench.ErrUnavailable
			}
			channel, err := supply.ShopifyChannel.ReadRequestResult(ctx, owner, stage.Key, in)
			if err == nil {
				view.Channel = &channel
			} else if !messageListingPending(err) {
				return view, err
			}
		} else if sel.DraftReceiptID != "" {
			// This is the user's explicitly selected original draft. Its known
			// channel receipt is visible without attributing a new write.
			channel, err := supply.ShopifyChannel.Result(ctx, owner, listingapp.ShopifyChannelInput{
				SourceID: sel.SourceID, StoreID: sel.StoreID, ReceiptID: sel.DraftReceiptID,
			}, "")
			if err == nil {
				view.Channel = &channel
			} else if !messageListingPending(err) {
				return view, err
			}
		}
	}
	if channel := view.Channel; channel != nil && (!channel.Active || channel.Activation != submission.ExecutionSucceeded || channel.Publication != "") {
		channel.Continuation, channel.CanContinue = nil, false
	}
	if channel := view.Channel; channel != nil && view.Stale {
		channel.RecoveryAvailable, channel.RecoveryContinuation = false, nil
	}
	if sel.StoppedPlanID != "" {
		a.readRecheckedMain(ctx, owner, sel, &view)
	}
	return view, nil
}

func messageListingPending(err error) bool {
	return errors.Is(err, preparation.ErrNotFound) || errors.Is(err, submission.ErrExecutionNotFound)
}

func messageListingStage(binding aiworkbench.MessageListingBinding, kind aiworkbench.MessageListingStageKind) aiworkbench.MessageListingStage {
	for _, stage := range binding.Stages {
		if stage.Kind == kind {
			return stage
		}
	}
	return aiworkbench.MessageListingStage{}
}

func (a *aiWorkbenchApplication) continueMessageListingPublication(c *gin.Context, ctx context.Context, scope aiworkbench.Scope, owner collection.Scope, binding aiworkbench.MessageListingBinding) error {
	if workbenchEmptyBody(c) != nil {
		return aiworkbench.ErrInvalid
	}
	stage := messageListingStage(binding, aiworkbench.MessageListingPublish)
	var in listingapp.ShopifyChannelInput
	if stage.Key == "" || json.Unmarshal([]byte(stage.Input), &in) != nil {
		return aiworkbench.ErrNotFound
	}
	view, err := a.readMessageListing(ctx, scope, owner, binding, true)
	if err != nil {
		return err
	}
	if view.Stale || !samePendingChannelRequest(view.Channel, in) {
		return aiworkbench.ErrProposalStale
	}
	_, err = a.messageListings.supply.ShopifyChannel.Confirm(ctx, owner, stage.Key, in)
	return err
}

func (a *aiWorkbenchApplication) messageListingPublicationRecovery(ctx context.Context, scope aiworkbench.Scope, owner collection.Scope, binding aiworkbench.MessageListingBinding) (string, listingapp.ShopifyChannelInput, error) {
	stage := messageListingStage(binding, aiworkbench.MessageListingPublish)
	var original listingapp.ShopifyChannelInput
	if stage.Key == "" || json.Unmarshal([]byte(stage.Input), &original) != nil {
		return "", original, aiworkbench.ErrNotFound
	}
	view, err := a.readMessageListing(ctx, scope, owner, binding, false)
	if err != nil {
		return "", original, err
	}
	if view.Stale || view.SourceID != original.SourceID || view.StoreID != original.StoreID {
		return "", original, aiworkbench.ErrProposalStale
	}
	return stage.Key, original, nil
}

func (a *aiWorkbenchApplication) previewMessageListingPublicationRecovery(c *gin.Context, ctx context.Context, scope aiworkbench.Scope, owner collection.Scope, binding aiworkbench.MessageListingBinding) (listingapp.ShopifyChannelPreview, error) {
	if workbenchEmptyBody(c) != nil {
		return listingapp.ShopifyChannelPreview{}, aiworkbench.ErrInvalid
	}
	key, original, err := a.messageListingPublicationRecovery(ctx, scope, owner, binding)
	if err != nil {
		return listingapp.ShopifyChannelPreview{}, err
	}
	return a.messageListings.supply.ShopifyChannel.PreviewRecovery(ctx, owner, key, original)
}

func (a *aiWorkbenchApplication) confirmMessageListingPublicationRecovery(c *gin.Context, ctx context.Context, scope aiworkbench.Scope, owner collection.Scope, binding aiworkbench.MessageListingBinding) error {
	key, err := workbenchKey(c)
	var input listingapp.ShopifyChannelRecoveryConfirmation
	if err != nil || workbenchJSONLimit(c, &input, 2048) != nil {
		return aiworkbench.ErrInvalid
	}
	originKey, original, err := a.messageListingPublicationRecovery(ctx, scope, owner, binding)
	if err != nil {
		return err
	}
	_, err = a.messageListings.supply.ShopifyChannel.ConfirmRecovery(ctx, owner, originKey, original, key, input)
	return err
}

func samePendingChannelRequest(channel *listingapp.ShopifyChannelResult, in listingapp.ShopifyChannelInput) bool {
	return channel != nil && channel.CanContinue && channel.Active && channel.Activation == submission.ExecutionSucceeded &&
		channel.Publication == "" && channel.Continuation != nil && channel.Continuation.SourceID == in.SourceID &&
		channel.Continuation.StoreID == in.StoreID && channel.Continuation.ReceiptID == in.ReceiptID &&
		channel.Continuation.PreviewHash == in.PreviewHash && channel.Continuation.ExpiresAt.Equal(in.ExpiresAt)
}

func (a *aiWorkbenchApplication) continueMessageListingDraft(c *gin.Context, ctx context.Context, scope aiworkbench.Scope, owner collection.Scope, binding aiworkbench.MessageListingBinding) error {
	if workbenchEmptyBody(c) != nil {
		return aiworkbench.ErrInvalid
	}
	stage := messageListingStage(binding, aiworkbench.MessageListingDraft)
	if stage.Key == "" {
		return aiworkbench.ErrNotFound
	}
	view, err := a.readMessageListing(ctx, scope, owner, binding, true)
	if err != nil {
		return err
	}
	if view.Stale || !view.DraftCanContinue {
		return aiworkbench.ErrProposalStale
	}
	supply := a.messageListings.supply
	operation, err := readMessageListingUploadOperation(ctx, supply, stage, view)
	if err != nil {
		return err
	}
	if !messageListingOperationMayStart(operation) {
		return aiworkbench.ErrProposalStale
	}
	_, err = supply.Execution.EnsureExecution(ctx, operation.ID)
	return err
}

func messageListingOperationMayStart(operation preparation.Operation) bool {
	return operation.Status == preparation.OperationPending &&
		(operation.Execution == "pending" || operation.Execution == "start_unknown")
}

func readMessageListingTransfer(ctx context.Context, supply *listingapp.Application, stage aiworkbench.MessageListingStage, view *messageListingView) error {
	var in preparation.TransferInput
	if json.Unmarshal([]byte(stage.Input), &in) != nil || len(in.ItemIDs) != 1 || in.ItemIDs[0] != view.ItemID || view.SourceID != "" {
		return aiworkbench.ErrUnavailable
	}
	receipt, err := supply.Preparations.ReadTransfer(ctx, stage.Key, in)
	if err != nil {
		return err
	}
	sources, err := supply.Preparations.ListSources(ctx, receipt.Preparation.ID, preparation.Query{Limit: 2})
	if err != nil {
		return err
	}
	if sources.Total != 1 || len(sources.Items) != 1 || sources.Items[0].CollectionItemID != view.ItemID {
		return aiworkbench.ErrUnavailable
	}
	view.PreparationID, view.SourceID = receipt.Preparation.ID, sources.Items[0].ID
	return nil
}

func (a *aiWorkbenchApplication) messageRepairResult(ctx context.Context, owner collection.Scope, binding aiworkbench.MessageListingBinding, reconcile bool) (listingapp.DeliveryResult, error) {
	stage := messageListingStage(binding, aiworkbench.MessageListingDelivery)
	var in listingapp.DeliveryAddition
	svc := a.messageListings.supply.ShopifyChannel
	if stage.Key == "" || svc == nil || json.Unmarshal([]byte(stage.Input), &in) != nil || in.StoreID != binding.Selection.StoreID {
		return listingapp.DeliveryResult{}, aiworkbench.ErrInvalid
	}
	return svc.DeliveryAdditionResult(ctx, owner, binding.MessageID, stage.Key, in, reconcile)
}

func (a *aiWorkbenchApplication) messageDeliveryCheck(c *gin.Context, ctx context.Context, scope aiworkbench.Scope, owner collection.Scope, binding aiworkbench.MessageListingBinding) (listingapp.ShopifyDeliveryView, error) {
	var empty listingapp.ShopifyDeliveryView
	var q struct {
		SourceID    string                      `json:"sourceId"`
		StoreID     string                      `json:"storeId"`
		ReceiptID   string                      `json:"receiptId"`
		Destination shopify.DeliveryDestination `json:"destination,omitempty"`
	}
	svc := a.messageListings.supply.ShopifyChannel
	if svc == nil || workbenchJSONLimit(c, &q, 2048) != nil {
		return empty, aiworkbench.ErrInvalid
	}
	if messageListingStage(binding, aiworkbench.MessageListingPublish).Key != "" {
		return empty, aiworkbench.ErrProposalStale
	}
	v, err := a.readMessageListing(ctx, scope, owner, binding, false)
	if err != nil {
		return empty, err
	}
	if v.Stale || q.SourceID != v.SourceID || q.StoreID != v.StoreID {
		return empty, aiworkbench.ErrProposalStale
	}
	in := listingapp.ShopifyChannelInput{SourceID: q.SourceID, StoreID: q.StoreID, ReceiptID: q.ReceiptID}
	if stage := messageListingStage(binding, aiworkbench.MessageListingDraft); stage.Key != "" {
		op, e := readMessageListingUploadOperation(ctx, a.messageListings.supply, stage, v)
		if e != nil {
			return empty, e
		}
		if err = svc.CheckDeliveryDraft(ctx, owner, op.ID, op.Input.TargetApprovals[0].RecordID, binding.Selection.ItemVersion, in); err != nil {
			return empty, err
		}
		if v.Repair == nil && a.store.MessageDeliveryEnabled(ctx) {
			return svc.MessageDelivery(ctx, owner, binding.MessageID, in, q.Destination)
		}
	} else if v.Draft == nil || v.Draft.Shopify == nil || q.ReceiptID != v.Draft.ReceiptID {
		return empty, aiworkbench.ErrProposalStale
	}
	return svc.DeliveryPreview(ctx, owner, in, q.Destination)
}

func readMessageListingPlan(ctx context.Context, supply *listingapp.Application, stage aiworkbench.MessageListingStage, view *messageListingView) error {
	var in preparation.UploadPlanInput
	if json.Unmarshal([]byte(stage.Input), &in) != nil || in.PreparationID != view.PreparationID || in.StoreID != view.StoreID ||
		len(in.SourceIDs) != 1 || in.SourceIDs[0] != view.SourceID || in.PublicationMode != "platform_draft" {
		return aiworkbench.ErrUnavailable
	}
	receipt, err := supply.UploadPlans.ReadCreation(ctx, stage.Key)
	if err != nil {
		return err
	}
	if receipt.Plan.Count != 1 || collection.Digest(receipt.Plan.Input) != collection.Digest(in) {
		return aiworkbench.ErrUnavailable
	}
	view.PlanID = receipt.Plan.ID
	return nil
}

func readMessageListingDraft(ctx context.Context, supply *listingapp.Application, stage aiworkbench.MessageListingStage, version uint64, view *messageListingView) error {
	operation, err := readMessageListingUploadOperation(ctx, supply, stage, *view)
	if err != nil {
		return err
	}
	draft, err := supply.ReadShopifyDraftOperation(ctx, operation.ID, view.SourceID, view.StoreID, operation.Input.TargetApprovals[0].RecordID, version)
	if err == nil {
		view.Draft = &draft
	} else if errors.Is(err, submission.ErrExecutionNotFound) {
		view.DraftCanContinue = messageListingOperationMayStart(operation)
	}
	return err
}

func readMessageListingUploadOperation(ctx context.Context, supply *listingapp.Application, stage aiworkbench.MessageListingStage, view messageListingView) (preparation.Operation, error) {
	var in messageListingDraftInput
	if json.Unmarshal([]byte(stage.Input), &in) != nil || in.PlanID != view.PlanID || len(in.SourceIDs) != 1 || in.SourceIDs[0] != view.SourceID {
		return preparation.Operation{}, aiworkbench.ErrUnavailable
	}
	receipt, err := supply.UploadPlans.ReadConfirmedContinuation(ctx, in.PlanID, stage.Key, in.UploadPlanContinueInput)
	if err != nil {
		return preparation.Operation{}, err
	}
	if receipt.PlanID != in.PlanID || len(receipt.OperationIDs) != 1 {
		return preparation.Operation{}, aiworkbench.ErrUnavailable
	}
	operation, err := supply.Operations.Read(ctx, receipt.OperationIDs[0])
	if err != nil {
		return preparation.Operation{}, err
	}
	if operation.Input.PlanID != in.PlanID || operation.Input.PlanCommandKey != stage.Key ||
		operation.Input.StoreID != view.StoreID || operation.Input.Action != preparation.OperationUpload ||
		len(operation.Input.SourceIDs) != 1 || operation.Input.SourceIDs[0] != view.SourceID ||
		len(operation.Input.TargetApprovals) != 1 || operation.Input.TargetApprovals[0].SourceID != view.SourceID {
		return preparation.Operation{}, aiworkbench.ErrUnavailable
	}
	return operation, nil
}

func (a *aiWorkbenchApplication) runMessageListingStage(c *gin.Context, ctx context.Context, scope aiworkbench.Scope, owner collection.Scope, conversation string, binding aiworkbench.MessageListingBinding, kind aiworkbench.MessageListingStageKind) error {
	key, err := workbenchKey(c)
	if err != nil {
		return err
	}
	var input any
	switch kind {
	case aiworkbench.MessageListingTransfer:
		input = &preparation.TransferInput{}
	case aiworkbench.MessageListingTarget:
		input = &record.TargetInput{}
	case aiworkbench.MessageListingPlan:
		input = &preparation.UploadPlanInput{}
	case aiworkbench.MessageListingDraft:
		input = &messageListingDraftInput{}
	case aiworkbench.MessageListingDelivery:
		input = &listingapp.DeliveryAddition{}
	case aiworkbench.MessageListingPublish:
		input = &listingapp.ShopifyChannelInput{}
	default:
		return aiworkbench.ErrInvalid
	}
	var maximum int64 = 3072
	if kind == aiworkbench.MessageListingTarget {
		maximum = record.MaxPayloadBytes
	}
	if workbenchJSONLimit(c, input, maximum) != nil {
		return aiworkbench.ErrInvalid
	}
	handoff := input
	if target, ok := input.(*record.TargetInput); ok {
		handoff = messageListingTargetHandoff{SourceID: target.SourceID, StoreID: target.StoreID, Digest: collection.Digest(target)}
	}
	stage, err := aiworkbench.NewMessageListingStage(kind, key, handoff)
	if err != nil {
		return err
	}
	if existing := messageListingStage(binding, kind); existing.Key != "" {
		if existing != stage {
			return aiworkbench.ErrIdempotencyConflict
		}
		if kind != aiworkbench.MessageListingDelivery {
			return nil
		}
		result, e := a.messageRepairResult(ctx, owner, binding, false)
		if e != nil || result.State != "unobserved" {
			return e
		}
	}
	if kind == aiworkbench.MessageListingDelivery && (messageListingStage(binding, aiworkbench.MessageListingPublish).Key != "" || binding.Selection.DraftReceiptID != "") {
		return aiworkbench.ErrProposalStale
	}
	view, err := a.readMessageListing(ctx, scope, owner, binding, kind == aiworkbench.MessageListingPublish || kind == aiworkbench.MessageListingDelivery)
	if err != nil {
		return err
	}
	if view.Stale {
		return aiworkbench.ErrProposalStale
	}
	if messageListingStage(binding, aiworkbench.MessageListingTarget).Key != "" && view.TargetID == "" {
		return aiworkbench.ErrUnavailable
	}
	if addition, ok := input.(*listingapp.DeliveryAddition); ok {
		if a.messageListings.supply.ShopifyChannel == nil || !a.store.MessageDeliveryEnabled(ctx) || messageListingStage(binding, aiworkbench.MessageListingDraft).Key == "" || messageListingStage(binding, aiworkbench.MessageListingPublish).Key != "" || view.Channel != nil || view.Draft == nil || view.Draft.Shopify == nil || addition.SourceID != view.SourceID || addition.StoreID != view.StoreID || addition.ReceiptID != view.Draft.ReceiptID {
			return aiworkbench.ErrProposalStale
		}
		if err := a.messageListings.supply.ShopifyChannel.CheckDeliveryAddition(ctx, owner, binding.MessageID, *addition); err != nil {
			return err
		}
	} else if err := a.preflightMessageListingStage(ctx, owner, binding.Selection, view, input); err != nil {
		return err
	}
	if confirmation, ok := input.(*listingapp.ShopifyChannelInput); ok {
		if err := a.messageListings.supply.ShopifyChannel.CheckConfirmation(ctx, owner, *confirmation); err != nil {
			return err
		}
	}
	_, first, err := a.store.FreezeMessageListingStage(ctx, scope, conversation, binding.MessageID, owner.MemberID, stage)
	if err != nil || !first && kind != aiworkbench.MessageListingDelivery {
		return err
	}
	supply := a.messageListings.supply
	switch in := input.(type) {
	case *preparation.TransferInput:
		_, err = supply.Preparations.Transfer(ctx, key, *in)
	case *record.TargetInput:
		_, err = supply.Targets.Create(ctx, key, *in)
	case *preparation.UploadPlanInput:
		_, err = supply.UploadPlans.Create(ctx, key, *in)
	case *messageListingDraftInput:
		receipt, advanceErr := supply.UploadPlans.Continue(ctx, in.PlanID, key, in.UploadPlanContinueInput)
		if advanceErr != nil {
			return advanceErr
		}
		for _, operation := range receipt.OperationIDs {
			if _, err = supply.Execution.EnsureExecution(ctx, operation); err != nil {
				return err
			}
		}
	case *listingapp.DeliveryAddition:
		err = supply.ShopifyChannel.ConfirmDeliveryAddition(ctx, owner, binding.MessageID, key, *in)
	case *listingapp.ShopifyChannelInput:
		_, err = supply.ShopifyChannel.Confirm(ctx, owner, key, *in)
	}
	return err
}

// This rejection is emitted only before the message stage can be frozen.
var errMessageListingTargetRejected = errors.New("message listing target rejected before save")

// The preview changed before this command could reserve a draft stage.
var errMessageListingDraftPreviewChanged = errors.New("message listing draft preview changed before submission")

func (a *aiWorkbenchApplication) preflightMessageListingStage(ctx context.Context, owner collection.Scope, selection aiworkbench.MessageListingSelection, view messageListingView, input any) error {
	supply := a.messageListings.supply
	switch in := input.(type) {
	case *preparation.TransferInput:
		if in.Validate() != nil || view.SourceID != "" || len(in.ItemIDs) != 1 || in.ItemIDs[0] != selection.ItemID {
			return aiworkbench.ErrInvalid
		}
		item, err := a.messageListings.items.ReadItem(ctx, selection.ItemID)
		if err != nil || item.Item.BatchID != in.BatchID {
			return aiworkbench.ErrNotFound
		}
	case *record.TargetInput:
		if in.Shopify == nil || view.SourceID == "" || view.Draft != nil || view.PlanID != "" ||
			in.SourceID != view.SourceID || in.StoreID != view.StoreID || in.EffectiveVersion != selection.ItemVersion {
			return aiworkbench.ErrProposalStale
		}
		if err := a.verifyRecheckedTarget(ctx, owner, selection, view, *in, nil); err != nil {
			return err
		}
		// Reject incomplete product and pricing data before reserving the
		// message's save key, so corrections can be made in the same message.
		rules, err := supply.CheckShopifyTarget(ctx, *in)
		if err != nil && in.Shopify.InitialInventory != nil && (errors.Is(err, record.ErrInvalid) || errors.Is(err, record.ErrNotReady)) {
			return errMessageListingTargetRejected
		}
		if err != nil {
			return err
		}
		if rules.Shopify == nil || in.Shopify.Currency != rules.Shopify.Currency || !rules.Shopify.ProductCheck.AcceptsPrices(in.Shopify.Prices) {
			return errMessageListingTargetRejected
		}
		if selection.StoppedPlanID != "" {
			// The old target may be readable but stale for content and images.
			// Its revision still belongs to the same target owner and CAS.
			expected := rules.Shopify.PriorRevision
			current, err := supply.ReadTarget(ctx, view.SourceID, view.StoreID)
			if err == nil {
				expected = current.Revision
			} else if !errors.Is(err, record.ErrNotFound) {
				return err
			}
			if in.ExpectedRevision != expected {
				return errMessageListingTargetRejected
			}
		}
	case *preparation.UploadPlanInput:
		if in.Validate() != nil || view.SourceID == "" || view.Draft != nil || in.PreparationID != view.PreparationID || in.StoreID != view.StoreID ||
			in.PublicationMode != "platform_draft" || in.TitleTemplateID != "" || len(in.SourceIDs) != 1 || in.SourceIDs[0] != view.SourceID {
			return aiworkbench.ErrInvalid
		}
		target, err := supply.ReadTarget(ctx, view.SourceID, view.StoreID)
		if err != nil || !record.PublicationReady(target) || target.EffectiveVersion != selection.ItemVersion ||
			view.TargetID != "" && view.TargetID != target.ID {
			return aiworkbench.ErrProposalStale
		}
		if err := a.verifyRecheckedTarget(ctx, owner, selection, view, target.Input, &target); err != nil {
			return err
		}
	case *messageListingDraftInput:
		if in.Validate() != nil || view.PlanID == "" || in.PlanID != view.PlanID || view.Draft != nil ||
			len(in.SourceIDs) != 1 || in.SourceIDs[0] != view.SourceID {
			return aiworkbench.ErrInvalid
		}
		if selection.StoppedPlanID != "" {
			target, err := supply.ReadTarget(ctx, view.SourceID, view.StoreID)
			if err != nil {
				return err
			}
			if err := a.verifyRecheckedTarget(ctx, owner, selection, view, target.Input, &target); err != nil {
				return err
			}
		}
		preview, err := supply.UploadPlans.Preview(ctx, in.PlanID, in.UploadPlanContinueInput)
		if err != nil {
			if errors.Is(err, preparation.ErrConflict) {
				return errMessageListingDraftPreviewChanged
			}
			return err
		}
		if preview.Hash != in.PreviewHash || len(preview.Items) != 1 || preview.Items[0].Step != preparation.OperationUpload ||
			preview.Items[0].Facts.ShopifyConfirmation == nil || !in.MatchesInventory(preview.Items[0]) ||
			view.TargetID != "" && view.TargetID != preview.Items[0].Facts.Target.RecordID {
			return errMessageListingDraftPreviewChanged
		}
	case *listingapp.ShopifyChannelInput:
		if view.Repair != nil && view.Repair.State != "complete" || len(in.PreviewHash) != 64 || in.ExpiresAt.IsZero() || view.Draft == nil || view.Draft.Shopify == nil ||
			view.Channel != nil && !samePendingChannelRequest(view.Channel, *in) ||
			in.SourceID != view.SourceID || in.StoreID != view.StoreID || in.ReceiptID != view.Draft.ReceiptID {
			return aiworkbench.ErrProposalStale
		}
		if _, err := supply.ReadSelectedShopifyDraft(ctx, in.SourceID, in.StoreID, in.ReceiptID, selection.ItemVersion); err != nil {
			return err
		}
	}
	return nil
}
