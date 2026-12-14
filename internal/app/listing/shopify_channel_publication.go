package listingapp

import (
	"context"
	"errors"
	"time"

	storeapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/storecenter"
	wire "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/shopify"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

type ShopifyChannelProvider interface {
	Channel(context.Context, storecenter.ProductExecutionSubject, storecenter.ProductMerchantBinding) (storeapp.ShopifyChannelWindow, error)
	Preview(context.Context, storecenter.ProductExecutionSubject, storecenter.ProductMerchantBinding, string, shopify.Draft, []string) (storeapp.ShopifyChannelWindow, wire.ChannelPublicationObservation, error)
	VerifyWrite(context.Context, storecenter.ProductExecutionSubject, storecenter.ProductMerchantBinding, string, shopify.Draft, []string, storeapp.ShopifyChannelWindow, shopify.DeliveryProof) (storeapp.ShopifyChannelWriter, wire.ChannelPublicationObservation, error)
	Read(context.Context, storecenter.ProductExecutionSubject, storecenter.ProductMerchantBinding, string, wire.OnlineStorePublication) (wire.ChannelPublicationObservation, error)
}

type ShopifyChannelPublicationService struct {
	Upload      *UploadService
	Store       ShopifyChannelProvider
	Resolutions submission.OfficialResolutionRepository
	now         func() time.Time
}

func NewShopifyChannelPublicationService(upload *UploadService, store ShopifyChannelProvider, recovery submission.OfficialResolutionRepository) (*ShopifyChannelPublicationService, error) {
	if upload == nil || store == nil || recovery == nil {
		return nil, record.ErrUnavailable
	}
	return &ShopifyChannelPublicationService{Upload: upload, Store: store, Resolutions: recovery, now: time.Now}, nil
}

type ShopifyChannelInput struct {
	Delivery    shopify.DeliveryProof `json:"delivery,omitzero"`
	SourceID    string                `json:"sourceId"`
	StoreID     string                `json:"storeId"`
	ReceiptID   string                `json:"receiptId"`
	PreviewHash string                `json:"previewHash,omitempty"`
	ExpiresAt   time.Time             `json:"expiresAt,omitempty,omitzero"`
}

type ShopifyChannelPreview struct {
	Delivery      shopify.DeliveryProof  `json:"delivery,omitzero"`
	DeliveryCheck *shopify.DeliveryCheck `json:"deliveryCheck,omitempty"`
	SourceID      string                 `json:"sourceId"`
	StoreID       string                 `json:"storeId"`
	ReceiptID     string                 `json:"receiptId"`
	ProductID     string                 `json:"productId"`
	PublicationID string                 `json:"publicationId"`
	Title         string                 `json:"title"`
	ShopDomain    string                 `json:"shopDomain"`
	PreviewHash   string                 `json:"previewHash"`
	ExpiresAt     time.Time              `json:"expiresAt"`
}

type ShopifyChannelResult struct {
	Continuation         *ShopifyChannelInput                `json:"continuation,omitempty"`
	SourceID             string                              `json:"sourceId"`
	StoreID              string                              `json:"storeId"`
	ReceiptID            string                              `json:"receiptId"`
	ProductID            string                              `json:"productId"`
	PublicationID        string                              `json:"publicationId"`
	Activation           submission.ExecutionStatus          `json:"activation,omitempty"`
	Publication          submission.ExecutionStatus          `json:"publication,omitempty"`
	Active               bool                                `json:"active"`
	Published            bool                                `json:"published"`
	Observed             bool                                `json:"observed"`
	CanContinue          bool                                `json:"canContinue"`
	RecoveryAvailable    bool                                `json:"recoveryAvailable,omitempty"`
	RecoveryContinuation *ShopifyChannelRecoveryContinuation `json:"recoveryContinuation,omitempty"`
	pendingRecovery      *submission.OfficialIntent
}

func (s *ShopifyChannelPublicationService) Preview(ctx context.Context, scope collection.Scope, in ShopifyChannelInput) (ShopifyChannelPreview, error) {
	if ctx == nil {
		return ShopifyChannelPreview{}, record.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	original, err := s.Upload.readOriginalShopifyDraft(ctx, scope, in.SourceID, in.StoreID, in.ReceiptID)
	if err != nil {
		return ShopifyChannelPreview{}, err
	}
	draft, _, err := submission.ShopifyDraftPayload(original.target)
	if err != nil {
		return ShopifyChannelPreview{}, err
	}
	subject := shopifyProductSubject(scope, storecenter.ProductPurposeShopifyChannel)
	window, observed, err := s.Store.Preview(ctx, subject, original.target.Merchant, original.receipt.Shopify.ID, draft, original.imageHashes)
	if err != nil || observed.Active || observed.Published || observed.ProductID != original.receipt.Shopify.ID {
		return ShopifyChannelPreview{}, record.ErrNotReady
	}
	if window.DeliveryVersion == 1 && in.Delivery.Version != shopify.DeliveryPublicationProofVersion {
		return ShopifyChannelPreview{}, record.ErrNotReady
	}
	if err := s.checkDelivery(ctx, original, window, in.Delivery); err != nil {
		return ShopifyChannelPreview{}, err
	}
	domainReader, ok := s.Upload.dependencies.ShopifyStores.(interface {
		ShopifyPlanDomain(context.Context, collection.Scope, storecenter.ProductMerchantBinding) (string, error)
	})
	if !ok {
		return ShopifyChannelPreview{}, record.ErrUnavailable
	}
	domain, err := domainReader.ShopifyPlanDomain(ctx, scope, original.target.Merchant)
	if err != nil {
		return ShopifyChannelPreview{}, err
	}
	now := s.now().UTC()
	until := now.Add(4 * time.Minute)
	if window.ClosesAt.Before(until) {
		until = window.ClosesAt
	}
	until = until.Truncate(time.Microsecond)
	if !until.After(now) {
		return ShopifyChannelPreview{}, record.ErrNotReady
	}
	return ShopifyChannelPreview{SourceID: in.SourceID, StoreID: in.StoreID, ReceiptID: in.ReceiptID, ProductID: original.receipt.Shopify.ID,
		PublicationID: window.Channel.PublicationID, Title: draft.Title, ShopDomain: domain,
		Delivery: in.Delivery, PreviewHash: shopifyChannelPreviewHash(original, window, until, in.Delivery), ExpiresAt: until}, nil
}

func shopifyChannelPreviewHash(original shopifyChannelDraft, window storeapp.ShopifyChannelWindow, expires time.Time, delivery shopify.DeliveryProof) string {
	if delivery != (shopify.DeliveryProof{}) {
		return collection.Digest([]any{original.receipt, collection.Digest(original.target), window, expires.UTC(), delivery})
	}
	return collection.Digest([]any{original.receipt, collection.Digest(original.target), window, expires.UTC()})
}

func (s *ShopifyChannelPublicationService) Confirm(ctx context.Context, scope collection.Scope, key string, in ShopifyChannelInput) (ShopifyChannelResult, error) {
	if ctx == nil || !collection.ValidID(key) || len(in.PreviewHash) != 64 || in.ExpiresAt.IsZero() {
		return ShopifyChannelResult{}, record.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	original, err := s.Upload.readOriginalShopifyDraft(ctx, scope, in.SourceID, in.StoreID, in.ReceiptID)
	if err != nil {
		return ShopifyChannelResult{}, err
	}

	var frozenRequest bool
	if command, e := s.Upload.dependencies.Intents.ReadOfficialIntent(ctx, scope, submission.ShopifyChannelRequestKey(key)); e == nil {
		if command.Kind != submission.ShopifyRequestKind || command.ShopifyChannel == nil || command.ShopifyChannel.RequestKey != key ||
			command.ShopifyChannel.Delivery != in.Delivery || command.ShopifyChannel.PreviewHash != in.PreviewHash || !command.ShopifyChannel.ConfirmationUntil.Equal(in.ExpiresAt) ||
			command.ShopifyChannel.DraftReceiptID != original.receipt.ID || command.RecordHash != collection.Digest(original.target) {
			return ShopifyChannelResult{}, record.ErrConflict
		}
		root, readErr := s.Upload.dependencies.Intents.ReadOfficialIntent(ctx, scope, command.Target.SubjectID)
		if readErr == nil {
			return s.resumeShopifyChannelRequest(ctx, original, command, root)
		}
		if !errors.Is(readErr, submission.ErrExecutionNotFound) {
			return ShopifyChannelResult{}, readErr
		}
		frozenRequest = true
	} else if !errors.Is(e, submission.ErrExecutionNotFound) {
		return ShopifyChannelResult{}, e
	}

	now := s.now().UTC()
	window, err := s.confirmationWindow(ctx, scope, original, in, now, frozenRequest)
	if err != nil {
		return ShopifyChannelResult{}, err
	}
	proof, err := s.Upload.source(ctx, scope, original.target)
	if err != nil {
		return ShopifyChannelResult{}, err
	}
	confirmation, err := submission.PrepareShopifyChannelConfirmation(ctx, proof, original.target, original.receipt, window.Channel.PublicationID, window.Channel.ChannelID, in.PreviewHash, in.ExpiresAt, now, in.Delivery)
	if err != nil {
		return ShopifyChannelResult{}, err
	}
	root, err := confirmation.Read(ctx)
	if err != nil {
		return ShopifyChannelResult{}, err
	}
	command, err := submission.PrepareShopifyChannelRequest(ctx, proof, root, key)
	if err != nil {
		return ShopifyChannelResult{}, err
	}
	request, err := s.Upload.dependencies.Intents.PrepareOfficial(ctx, command)
	if err != nil {
		return ShopifyChannelResult{}, err
	}
	canonical, err := s.Upload.dependencies.Intents.PrepareOfficial(ctx, confirmation)
	if errors.Is(err, submission.ErrExecutionIntentConflict) {
		canonical, err = s.Upload.dependencies.Intents.ReadOfficialIntent(ctx, scope, root.Key)
	}
	if err != nil {
		return ShopifyChannelResult{}, err
	}
	return s.resumeShopifyChannelRequest(ctx, original, request, canonical)
}

// CheckConfirmation verifies a preview before a caller freezes a new request.
// The original Confirm repeats this check before persisting a first request.
func (s *ShopifyChannelPublicationService) CheckConfirmation(ctx context.Context, scope collection.Scope, in ShopifyChannelInput) error {
	if ctx == nil || len(in.PreviewHash) != 64 || in.ExpiresAt.IsZero() {
		return record.ErrInvalid
	}
	original, err := s.Upload.readOriginalShopifyDraft(ctx, scope, in.SourceID, in.StoreID, in.ReceiptID)
	if err != nil {
		return err
	}
	_, err = s.confirmationWindow(ctx, scope, original, in, s.now().UTC(), false)
	return err
}

func (s *ShopifyChannelPublicationService) confirmationWindow(ctx context.Context, scope collection.Scope, original shopifyChannelDraft, in ShopifyChannelInput, now time.Time, frozenRequest bool) (storeapp.ShopifyChannelWindow, error) {
	subject := shopifyProductSubject(scope, storecenter.ProductPurposeShopifyChannel)
	window, err := s.Store.Channel(ctx, subject, original.target.Merchant)
	if err != nil || !now.Before(in.ExpiresAt) || in.ExpiresAt.After(now.Add(5*time.Minute)) ||
		in.ExpiresAt.After(window.ClosesAt) || shopifyChannelPreviewHash(original, window, in.ExpiresAt, in.Delivery) != in.PreviewHash {
		return storeapp.ShopifyChannelWindow{}, record.ErrNotReady
	}
	if original.target.Shopify != nil && original.target.Shopify.InitialInventory != nil {
		draft, _, e := submission.ShopifyDraftPayload(original.target)
		if e != nil || window.InventoryVersion != 1 {
			return storeapp.ShopifyChannelWindow{}, record.ErrNotReady
		}
		check, observed, e := s.Store.Preview(ctx, subject, original.target.Merchant, original.receipt.Shopify.ID, draft, original.imageHashes)
		if e != nil || check != window || observed.Active || observed.Published || observed.ProductID != original.receipt.Shopify.ID || !s.now().Before(in.ExpiresAt) {
			return storeapp.ShopifyChannelWindow{}, record.ErrNotReady
		}
	}
	if !frozenRequest && window.DeliveryVersion == 1 && in.Delivery.Version != shopify.DeliveryPublicationProofVersion {
		return storeapp.ShopifyChannelWindow{}, record.ErrNotReady
	}
	if err := s.checkDelivery(ctx, original, window, in.Delivery); err != nil || !s.now().Before(in.ExpiresAt) {
		return storeapp.ShopifyChannelWindow{}, record.ErrNotReady
	}
	return window, nil
}

func (s *ShopifyChannelPublicationService) resumeShopifyChannelRequest(ctx context.Context, original shopifyChannelDraft, request, root submission.OfficialIntent) (ShopifyChannelResult, error) {
	if !submission.ShopifyChannelRequestMatchesRoot(request, root) {
		return ShopifyChannelResult{}, record.ErrConflict
	}
	until := request.ShopifyChannel.ConfirmationUntil
	if !s.now().Before(until) {
		return s.channelResult(ctx, original, root)
	}
	ctx, cancel := context.WithDeadline(ctx, until)
	defer cancel()
	return s.advance(ctx, original, root)
}

func (s *ShopifyChannelPublicationService) Result(ctx context.Context, scope collection.Scope, in ShopifyChannelInput, publicationID string) (ShopifyChannelResult, error) {
	if ctx == nil {
		return ShopifyChannelResult{}, record.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	original, err := s.Upload.loadOriginalShopifyDraft(ctx, scope, in.SourceID, in.StoreID, in.ReceiptID, storecenter.ProductPurposeStatus)
	if err != nil {
		return ShopifyChannelResult{}, err
	}
	if publicationID == "" {
		discovery, ok := s.Upload.dependencies.Intents.(interface {
			FindShopifyChannelConfirmation(context.Context, collection.Scope, string) (submission.OfficialIntent, error)
		})
		if !ok {
			return ShopifyChannelResult{}, record.ErrUnavailable
		}
		root, err := discovery.FindShopifyChannelConfirmation(ctx, scope, in.ReceiptID)
		if err != nil {
			return ShopifyChannelResult{}, err
		}
		return s.channelResult(ctx, original, root)
	}
	key, err := submission.ShopifyChannelConfirmationKey(scope.OrganizationID, original.target.Merchant.Shopify.ShopKey, original.receipt.Shopify.ID, publicationID)
	if err != nil {
		return ShopifyChannelResult{}, err
	}
	root, err := s.Upload.dependencies.Intents.ReadOfficialIntent(ctx, scope, key)
	if err != nil {
		return ShopifyChannelResult{}, err
	}
	return s.channelResult(ctx, original, root)
}

// ReadRequestResult reads the alias accepted for this specific confirmation.
// Discovering a channel root for the draft alone does not prove this request.
func (s *ShopifyChannelPublicationService) ReadRequestResult(ctx context.Context, scope collection.Scope, key string, in ShopifyChannelInput) (ShopifyChannelResult, error) {
	if ctx == nil || !collection.ValidID(key) || len(in.PreviewHash) != 64 || in.ExpiresAt.IsZero() {
		return ShopifyChannelResult{}, record.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	original, err := s.Upload.loadOriginalShopifyDraft(ctx, scope, in.SourceID, in.StoreID, in.ReceiptID, storecenter.ProductPurposeStatus)
	if err != nil {
		return ShopifyChannelResult{}, err
	}
	request, root, err := s.readOriginalChannelRequest(ctx, scope, key, in, original)
	if err != nil {
		return ShopifyChannelResult{}, err
	}
	result, err := s.channelResult(ctx, original, root)
	if pending := result.pendingRecovery; err == nil && pending != nil && result.Active && result.Observed &&
		result.Activation == submission.ExecutionSucceeded && result.Publication == submission.ExecutionNotSent {
		p := pending.ShopifyChannel
		if p.Recovery.OriginKey == key && s.now().Before(p.ConfirmationUntil) {
			result.RecoveryContinuation = &ShopifyChannelRecoveryContinuation{
				Key: p.Recovery.RequestKey, PreviewHash: p.PreviewHash, ExpiresAt: p.ConfirmationUntil,
			}
		}
	}
	result.pendingRecovery = nil
	if result.CanContinue && s.now().Before(request.ShopifyChannel.ConfirmationUntil) {
		// A second dialog is not the canonical preview. Keep its own accepted
		// alias and original window for any explicit continuation.
		result.Continuation = &in
	} else {
		result.Continuation, result.CanContinue = nil, false
	}
	return result, err
}

func (s *ShopifyChannelPublicationService) readOriginalChannelRequest(ctx context.Context, scope collection.Scope, key string, in ShopifyChannelInput, original shopifyChannelDraft) (submission.OfficialIntent, submission.OfficialIntent, error) {
	request, err := s.Upload.dependencies.Intents.ReadOfficialIntent(ctx, scope, submission.ShopifyChannelRequestKey(key))
	if err != nil {
		return request, submission.OfficialIntent{}, err
	}
	if request.Kind != submission.ShopifyRequestKind || request.ShopifyChannel == nil || request.ShopifyChannel.RequestKey != key ||
		request.ShopifyChannel.Delivery != in.Delivery || request.ShopifyChannel.PreviewHash != in.PreviewHash || !request.ShopifyChannel.ConfirmationUntil.Equal(in.ExpiresAt) ||
		request.ShopifyChannel.DraftReceiptID != original.receipt.ID || request.RecordHash != collection.Digest(original.target) {
		return request, submission.OfficialIntent{}, record.ErrConflict
	}
	root, err := s.Upload.dependencies.Intents.ReadOfficialIntent(ctx, scope, request.Target.SubjectID)
	if err != nil {
		return request, root, err
	}
	if !submission.ShopifyChannelRequestMatchesRoot(request, root) {
		return request, root, record.ErrConflict
	}
	return request, root, nil
}

func (s *ShopifyChannelPublicationService) advance(ctx context.Context, original shopifyChannelDraft, root submission.OfficialIntent) (ShopifyChannelResult, error) {
	state, err := s.channelResult(ctx, original, root)
	if err != nil || state.Publication != "" || !s.now().Before(root.ShopifyChannel.ConfirmationUntil) {
		return state, err
	}
	if state.Activation == "" {
		if err := s.sendPhase(ctx, original, root, submission.ShopifyActivateKind, nil); err != nil {
			return state, err
		}
		state, err = s.channelResult(ctx, original, root)
		if err != nil {
			return state, err
		}
	}
	if !state.CanContinue {
		return state, nil
	}
	activation, err := s.readActivation(ctx, root)
	if err != nil {
		return state, err
	}
	if err := s.sendPhase(ctx, original, root, submission.ShopifyChannelKind, &activation); err != nil {
		return state, err
	}
	return s.channelResult(ctx, original, root)
}

func (s *ShopifyChannelPublicationService) readActivation(ctx context.Context, root submission.OfficialIntent) (submission.OfficialReceipt, error) {
	a, err := s.Upload.dependencies.Kernel.ReadIntent(ctx, submission.ExecutionScope{OrganizationID: root.Owner.OrganizationID}, submission.ShopifyChannelPhaseKey(root.Key, submission.ShopifyActivateKind))
	if err != nil || a.Status != submission.ExecutionSucceeded {
		return submission.OfficialReceipt{}, record.ErrNotReady
	}
	return s.Upload.dependencies.Receipts.ReadOfficial(ctx, root.Owner, a.AttemptID)
}
