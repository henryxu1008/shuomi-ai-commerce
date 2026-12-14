package listingapp

import (
	"context"
	"errors"
	storeapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/storecenter"
	wire "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"time"
)

type deliveryRepairAccess interface {
	CanRepairDelivery(context.Context, storecenter.ProductExecutionSubject, storecenter.ProductMerchantBinding, storeapp.ShopifyChannelWindow) bool
	VerifyDeliveryAddition(context.Context, storecenter.ProductExecutionSubject, storecenter.ProductMerchantBinding, storeapp.ShopifyChannelWindow, string, shopify.Draft, []string, shopify.DeliveryProof) (storeapp.DeliveryWriter, error)
	DeliveryMember(context.Context, storecenter.ProductExecutionSubject, storecenter.ProductMerchantBinding, storeapp.ShopifyChannelWindow, string, string, string, string, shopify.DeliverySourceEvidence) bool
}
type deliveryResponses interface {
	CanPrepareDelivery(context.Context, string, string, string) bool
	RecordShopifyRepairResponse(context.Context, submission.OfficialIntent, submission.ExecutionClaim, submission.ShopifyRepairResponse) error
	ReadShopifyRepairResponse(context.Context, submission.OfficialIntent, string, int64) (submission.ShopifyRepairResponse, error)
}
type DeliveryAddition struct {
	ShopifyChannelInput
	CollectionID       string `json:"collectionId"`
	CollectionSourceID string `json:"collectionSourceId"`
}
type DeliveryProposal struct {
	Input      DeliveryAddition `json:"input"`
	Title      string           `json:"title"`
	Domain     string           `json:"domain"`
	Collection string           `json:"collection"`
	frozen     submission.ShopifyRepairPayload
}

func (in DeliveryAddition) payload(message string) submission.ShopifyRepairPayload {
	return submission.ShopifyRepairPayload{MessageID: message, CollectionID: in.CollectionID, SourceID: in.CollectionSourceID}
}
func repairHash(o shopifyChannelDraft, w storeapp.ShopifyChannelWindow, until time.Time, p shopify.DeliveryProof, target submission.ShopifyRepairPayload) string {
	return collection.Digest([]any{submission.ShopifyRepairAction, shopifyChannelPreviewHash(o, w, until, p), target})
}

// Only a bound original Chat message may offer a concrete membership action.
func (s *ShopifyChannelPublicationService) MessageDelivery(ctx context.Context, scope collection.Scope, message string, in ShopifyChannelInput, to shopify.DeliveryDestination) (ShopifyDeliveryView, error) {
	v, _, _, err := s.deliveryProposal(ctx, scope, message, in, to)
	return v, err
}
func (s *ShopifyChannelPublicationService) deliveryProposal(ctx context.Context, scope collection.Scope, message string, in ShopifyChannelInput, to shopify.DeliveryDestination) (ShopifyDeliveryView, shopifyChannelDraft, storeapp.ShopifyChannelWindow, error) {
	var v ShopifyDeliveryView
	var w storeapp.ShopifyChannelWindow
	o, err := s.Upload.readOriginalShopifyDraft(ctx, scope, in.SourceID, in.StoreID, in.ReceiptID)
	if err != nil {
		return v, o, w, err
	}
	subject := shopifyProductSubject(scope, storecenter.ProductPurposeShopifyChannel)
	w, err = s.Store.Channel(ctx, subject, o.target.Merchant)
	if err != nil {
		return v, o, w, err
	}
	v, err = s.readDelivery(ctx, o, w, to)
	if err != nil || v.Check == nil || v.Check.Repair == nil {
		return v, o, w, err
	}
	c := *v.Check.Repair
	v.Check.Repair = nil
	access, ok := s.Store.(deliveryRepairAccess)
	responses, ready := s.Resolutions.(deliveryResponses)
	product := o.receipt.Shopify.ID
	switch {
	case !ok || !ready || !collection.ValidID(message):
		v.Check.Reason = "collection_read_only"
		return v, o, w, nil
	case !responses.CanPrepareDelivery(ctx, scope.OrganizationID, o.target.Merchant.Shopify.ShopKey, product):
		v.Check.Reason = "collection_history"
		return v, o, w, nil
	case !access.CanRepairDelivery(ctx, subject, o.target.Merchant, w):
		v.Check.Reason = "collection_access"
		return v, o, w, nil
	}
	draft, _, err := submission.ShopifyDraftPayload(o.target)
	if err != nil {
		return v, o, w, err
	}
	current, seen, err := s.Store.Preview(ctx, subject, o.target.Merchant, product, draft, o.imageHashes)
	if err != nil || w != current || seen.ProductID != product || seen.Active || seen.Published {
		switch {
		case errors.Is(err, wire.ErrChannelScopeUnverified):
			v.Check.Reason = "draft_channel"
		case errors.Is(err, wire.ErrChannelProductChanged):
			v.Check.Reason = "draft_product"
		case errors.Is(err, storeapp.ErrProductAccessChanged):
			v.Check.Reason = "draft_access"
		case err != nil:
			v.Check.Reason = "draft_unverified"
		default:
			v.Check.Reason = "draft_changed"
		}
		return v, o, w, nil
	}
	now := s.now().UTC()
	limit := now.Add(4 * time.Minute)
	if w.ClosesAt.Before(limit) {
		limit = w.ClosesAt
	}
	until := in.ExpiresAt.UTC()
	if until.IsZero() {
		until = limit.Truncate(time.Microsecond)
	}
	if !until.After(now) || until.After(limit) {
		v.Check.Reason = "collection_expired"
		return v, o, w, nil
	}
	req := DeliveryAddition{ShopifyChannelInput: ShopifyChannelInput{SourceID: v.SourceID, StoreID: v.StoreID, ReceiptID: v.ReceiptID, ExpiresAt: until, Delivery: v.Check.Proof()}, CollectionID: c.CollectionID, CollectionSourceID: c.SourceID}
	frozen := req.payload(message)
	if c.SourceEvidence != (shopify.DeliverySourceEvidence{}) {
		frozen.CompletionEvidence = shopify.DeliverySourceEvidence{BindingDigest: c.SourceEvidence.BindingDigest, MembersDigest: c.ExpectedMembersDigest}
	}
	if !req.Delivery.Valid() || !frozen.Valid() {
		v.Check.Reason = "collection_details"
		return v, o, w, nil
	}
	req.PreviewHash = repairHash(o, w, until, req.Delivery, frozen)
	v.Proposal = &DeliveryProposal{Input: req, Title: draft.Title, Domain: w.Domain, Collection: c.Title, frozen: frozen}
	return v, o, w, nil
}
func (s *ShopifyChannelPublicationService) CheckDeliveryAddition(ctx context.Context, scope collection.Scope, message string, in DeliveryAddition) error {
	_, _, _, err := s.validateAddition(ctx, scope, message, in)
	return err
}
func (s *ShopifyChannelPublicationService) validateAddition(ctx context.Context, scope collection.Scope, message string, in DeliveryAddition) (shopifyChannelDraft, storeapp.ShopifyChannelWindow, submission.ShopifyRepairPayload, error) {
	v, o, w, err := s.deliveryProposal(ctx, scope, message, in.ShopifyChannelInput, in.Delivery.Destination())
	if err != nil {
		return o, w, submission.ShopifyRepairPayload{}, err
	}
	if v.Proposal == nil || v.Proposal.Input != in {
		return o, w, submission.ShopifyRepairPayload{}, record.ErrConflict
	}
	return o, w, v.Proposal.frozen, nil
}
func (s *ShopifyChannelPublicationService) ConfirmDeliveryAddition(ctx context.Context, scope collection.Scope, message, key string, in DeliveryAddition) error {
	if !collection.ValidID(key) {
		return record.ErrInvalid
	}
	o, w, frozen, err := s.validateAddition(ctx, scope, message, in)
	if err != nil {
		return err
	}
	source, err := s.Upload.source(ctx, scope, o.target)
	if err != nil {
		return err
	}
	commit, err := submission.PrepareShopifyRepair(ctx, source, o.target, o.receipt, w.Channel.PublicationID, w.Channel.ChannelID, in.PreviewHash, in.ExpiresAt, s.now(), in.Delivery, frozen, key)
	if err != nil {
		return err
	}
	v, err := s.Upload.dependencies.Intents.PrepareOfficial(ctx, commit)
	if err != nil {
		return err
	}
	if v.Kind != submission.ShopifyRepairKind || v.ShopifyChannel == nil || v.ShopifyChannel.RequestKey != key || v.ShopifyChannel.Repair != frozen || v.ShopifyChannel.PreviewHash != in.PreviewHash {
		return record.ErrConflict
	}
	if err := s.sendAddition(ctx, o, v, w); err != nil {
		return err
	}
	_, err = s.DeliveryAdditionResult(ctx, scope, message, key, in, true)
	return err
}
func (s *ShopifyChannelPublicationService) sendAddition(ctx context.Context, o shopifyChannelDraft, v submission.OfficialIntent, w storeapp.ShopifyChannelWindow) error {
	kernel, ok := s.Upload.dependencies.Kernel.(shopifySubmissionKernel)
	if !ok {
		return record.ErrUnavailable
	}
	repo, ok := s.Resolutions.(deliveryResponses)
	if !ok {
		return record.ErrUnavailable
	}
	access, ok := s.Store.(deliveryRepairAccess)
	if !ok {
		return record.ErrUnavailable
	}
	got, err := kernel.PrepareShopifyExecution(ctx, submission.AcquireExecutionCommand{Scope: submission.ExecutionScope{OrganizationID: v.Owner.OrganizationID}, IntentKey: v.Key, Target: v.Target, Action: submission.ShopifyRepairAction, Payload: submission.ShopifyChannelPayload(v), ClaimOwnerID: "shopify-delivery", Lease: time.Minute})
	if err != nil || got.Preparation == nil {
		return err
	}
	stop := func(reason string) error {
		retain, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, e := kernel.StopShopifyBeforeSend(retain, got.Preparation, reason)
		return e
	}
	p := v.ShopifyChannel
	deadline := got.Attempt.LeaseExpiresAt
	if p.ConfirmationUntil.Before(deadline) {
		deadline = p.ConfirmationUntil
	}
	if w.ClosesAt.Before(deadline) {
		deadline = w.ClosesAt
	}
	call, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	d, _, err := submission.ShopifyDraftPayload(o.target)
	if err != nil || p.PreviewHash != repairHash(o, w, p.ConfirmationUntil, p.Delivery, p.Repair) {
		return stop(submission.NoSendPayloadInvalid)
	}
	subject := shopifyProductSubject(v.Owner, storecenter.ProductPurposeShopifyChannel)
	writer, err := access.VerifyDeliveryAddition(call, subject, v.Binding, w, p.ProductID, d, o.imageHashes, p.Delivery)
	if err != nil || writer == nil {
		return stop(submission.NoSendFactsChanged)
	}
	if _, _, err := s.Upload.shopifyDraftFacts(call, v.Owner, o.target); err != nil {
		return stop(submission.NoSendFactsChanged)
	}
	send, end := context.WithDeadline(call, writer.StartDeadline())
	defer end()
	if !access.CanRepairDelivery(send, subject, v.Binding, w) || send.Err() != nil {
		return stop(submission.NoSendAccessRecheckFailed)
	}
	permit, err := kernel.BeginShopifySend(send, got.Preparation)
	if err != nil {
		return stop(submission.NoSendPreflightUnavailable)
	}
	claim := uploadClaim(v.Owner, permit)
	answer, sendErr := writer.Add(send)
	retain, done := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer done()
	if sendErr == nil {
		err = repo.RecordShopifyRepairResponse(retain, v, claim, submission.ShopifyRepairResponse(answer))
	}
	// Receipt and dispatch close only after the original response and the
	// exact postcondition have been verified in a separate transaction.
	_, unknownErr := s.Upload.dependencies.Kernel.MarkUnknown(retain, claim, submission.UnknownResponseLost)
	if err != nil {
		return err
	}
	return unknownErr
}

type DeliveryResult struct {
	State       string                      `json:"state"`
	Destination shopify.DeliveryDestination `json:"destination"`
}

func (s *ShopifyChannelPublicationService) DeliveryAdditionResult(ctx context.Context, scope collection.Scope, message, key string, in DeliveryAddition, reconcile bool) (DeliveryResult, error) {
	result := DeliveryResult{State: "unobserved", Destination: in.Delivery.Destination()}
	o, err := s.Upload.loadOriginalShopifyDraft(ctx, scope, in.SourceID, in.StoreID, in.ReceiptID, storecenter.ProductPurposeStatus)
	if err != nil {
		return result, err
	}
	// The repair subject has no dependency on a publication or on a message key.
	target, err := submission.ShopifyRepairTarget(scope.OrganizationID, o.receipt.Binding.Shopify.ShopKey, o.receipt.Shopify.ID)
	if err != nil {
		return result, err
	}
	v, err := s.Upload.dependencies.Intents.ReadOfficialIntent(ctx, scope, target.SubjectID)
	if errors.Is(err, submission.ErrExecutionNotFound) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	p := v.ShopifyChannel
	if v.Kind != submission.ShopifyRepairKind || p == nil || v.Target != target || v.Binding != o.receipt.Binding ||
		p.Repair.MessageID != message || p.Repair.CollectionID != in.CollectionID || p.Repair.SourceID != in.CollectionSourceID ||
		p.RequestKey != key || p.DraftReceiptID != in.ReceiptID || p.DraftHash != collection.Digest(o.receipt) ||
		p.PreviewHash != in.PreviewHash || p.Delivery != in.Delivery || !p.ConfirmationUntil.Equal(in.ExpiresAt) {
		return result, record.ErrConflict
	}
	result.State = "pending"
	es := submission.ExecutionScope{OrganizationID: scope.OrganizationID}
	attempt, err := s.Upload.dependencies.Kernel.ReadIntent(ctx, es, v.Key)
	if errors.Is(err, submission.ErrExecutionNotFound) {
		return result, nil
	}
	if err != nil || attempt.Action != submission.ShopifyRepairAction || attempt.PayloadFingerprint != v.PayloadFingerprint || attempt.Target != target {
		return result, record.ErrConflict
	}
	if attempt.Status == submission.ExecutionSucceeded {
		receipt, err := s.Upload.dependencies.Receipts.ReadOfficial(ctx, scope, attempt.AttemptID)
		if err != nil || !submission.ShopifyChannelReceiptMatchesIntent(receipt, v) {
			return result, record.ErrConflict
		}
		result.State = "complete"
		return result, nil
	}
	if attempt.Status == submission.ExecutionNotSent || attempt.Status == submission.ExecutionFailedDefinitive || attempt.Status == submission.ExecutionCancelled {
		result.State = "stopped"
		return result, nil
	}
	if !reconcile {
		if attempt.Status == submission.ExecutionOutcomeUnknown && p.Repair.CompletionEvidence.Valid() {
			if repo, ok := s.Resolutions.(deliveryResponses); ok {
				fact, e := repo.ReadShopifyRepairResponse(ctx, v, attempt.AttemptID, attempt.FenceEpoch)
				if e == nil && fact.Rejected {
					result.State = "stopped"
				}
			}
		}
		return result, nil
	}
	repo, ok := s.Resolutions.(deliveryResponses)
	access, can := s.Store.(deliveryRepairAccess)
	if !ok || !can {
		return result, record.ErrUnavailable
	}
	if _, err := s.Upload.readOriginalShopifyDraft(ctx, scope, in.SourceID, in.StoreID, in.ReceiptID); err != nil {
		return result, err
	}
	attempt, err = s.readChannelAttempt(ctx, es, v)
	if err != nil || attempt.Status != submission.ExecutionOutcomeUnknown {
		return result, err
	}
	fact, err := repo.ReadShopifyRepairResponse(ctx, v, attempt.AttemptID, attempt.FenceEpoch)
	if errors.Is(err, submission.ErrExecutionNotFound) {
		return result, nil
	}
	if err != nil {
		return result, err
	}
	if fact.Rejected {
		// Shopify responded with a refusal. Keep the original evidence and
		// retained occupation; do not claim the product was joined or resend.
		result.State = "stopped"
		return result, nil
	}
	subject := shopifyProductSubject(scope, storecenter.ProductPurposeShopifyChannel)
	w, err := s.Store.Channel(ctx, subject, v.Binding)
	if err != nil || w.Channel.PublicationID != p.PublicationID || w.Channel.ChannelID != p.ChannelID ||
		!access.DeliveryMember(ctx, subject, v.Binding, w, p.ProductID, p.Repair.CollectionID, p.Repair.SourceID, fact.JobID, p.Repair.CompletionEvidence) {
		return result, nil
	}
	resolution, err := submission.NewShopifyChannelResolution(v, attempt, submission.ShopifyChannelEvidence{ProductID: p.ProductID, PublicationID: p.PublicationID, Repair: p.Repair, RepairDigest: collection.Digest(fact)})
	if err != nil {
		return result, err
	}
	if _, err = s.Resolutions.ResolveOfficial(ctx, resolution); err == nil {
		result.State = "complete"
	}
	return result, err
}

// Inspect the original immutable receipt directly. A diagnostic request must
// never expire an open attempt or reconcile a publication or draft.
func (s *ShopifyChannelPublicationService) CheckDeliveryDraft(ctx context.Context, scope collection.Scope, operation, recordID string, version uint64, in ShopifyChannelInput) error {
	o, err := s.Upload.readOriginalShopifyDraft(ctx, scope, in.SourceID, in.StoreID, in.ReceiptID)
	if err != nil {
		return err
	}
	if o.receipt.IntentKey != preparation.ItemCommandID(operation, in.SourceID, preparation.OperationUpload) || o.target.ID != recordID || o.target.EffectiveVersion != version {
		return record.ErrConflict
	}
	return nil
}
