package listingapp

import (
	"context"
	"errors"
	"time"

	storeapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/storecenter"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

type ShopifyChannelRecoveryConfirmation struct {
	PreviewHash string    `json:"previewHash"`
	ExpiresAt   time.Time `json:"expiresAt"`
}

type ShopifyChannelRecoveryContinuation struct {
	Key         string    `json:"key"`
	PreviewHash string    `json:"previewHash"`
	ExpiresAt   time.Time `json:"expiresAt"`
}

type shopifyChannelRecoveryState struct {
	original    shopifyChannelDraft
	alias, root submission.OfficialIntent
	previous    submission.ExecutionAttempt
}

func shopifyRecoveryPreviewHash(base string, root submission.OfficialIntent, aliasHash, attemptID string) string {
	return collection.Digest([]string{base, collection.Digest(root), aliasHash, attemptID})
}

func (s *ShopifyChannelPublicationService) channelRecoveryState(ctx context.Context, scope collection.Scope, originKey string, origin ShopifyChannelInput) (shopifyChannelRecoveryState, error) {
	var state shopifyChannelRecoveryState
	if ctx == nil || !collection.ValidID(originKey) {
		return state, record.ErrInvalid
	}
	var err error
	state.original, err = s.Upload.readOriginalShopifyDraft(ctx, scope, origin.SourceID, origin.StoreID, origin.ReceiptID)
	if err != nil {
		return state, err
	}
	state.alias, state.root, err = s.readOriginalChannelRequest(ctx, scope, originKey, origin, state.original)
	if err != nil {
		return state, err
	}
	state.previous, err = s.readPhase(ctx, state.root, submission.ShopifyChannelKind, submission.ExecutionScope{OrganizationID: scope.OrganizationID})
	if err != nil {
		return state, err
	}
	if !submission.CanRecoverShopifyChannel(state.previous) {
		return state, record.ErrNotReady
	}
	return state, nil
}

func (s *ShopifyChannelPublicationService) readChannelSuccessor(ctx context.Context, root submission.OfficialIntent, previous submission.ExecutionAttempt) (submission.OfficialIntent, error) {
	intents := s.Upload.dependencies.Intents
	intent, err := intents.ReadOfficialIntent(ctx, root.Owner, submission.ShopifyChannelRecoveryKey(root.Key, previous.AttemptID))
	if err != nil {
		return intent, err
	}
	if intent.ShopifyChannel == nil || intent.ShopifyChannel.Recovery == nil ||
		intent.ShopifyChannel.Recovery.AttemptID != previous.AttemptID {
		return intent, record.ErrConflict
	}
	alias, err := intents.ReadOfficialIntent(ctx, root.Owner, submission.ShopifyChannelRequestKey(intent.ShopifyChannel.Recovery.OriginKey))
	if err != nil || !submission.ShopifyChannelRecoveryMatchesRoot(intent, root, alias) {
		return intent, record.ErrConflict
	}
	return intent, nil
}

func (s *ShopifyChannelPublicationService) recoveryDelivery(ctx context.Context, original shopifyChannelDraft, window storeapp.ShopifyChannelWindow, frozen shopify.DeliveryProof) (shopify.DeliveryProof, *shopify.DeliveryCheck, error) {
	if frozen == (shopify.DeliveryProof{}) {
		return frozen, nil, s.checkDelivery(ctx, original, window, frozen)
	}
	check, err := s.releaseDelivery(ctx, original, window, frozen.Destination())
	if err != nil {
		return shopify.DeliveryProof{}, nil, err
	}
	return check.PublicationProof, &check, nil
}

func (s *ShopifyChannelPublicationService) PreviewRecovery(ctx context.Context, scope collection.Scope, originKey string, origin ShopifyChannelInput) (ShopifyChannelPreview, error) {
	state, err := s.channelRecoveryState(ctx, scope, originKey, origin)
	if err != nil {
		return ShopifyChannelPreview{}, err
	}
	if _, err := s.readChannelSuccessor(ctx, state.root, state.previous); !errors.Is(err, submission.ErrExecutionNotFound) {
		if err == nil {
			err = record.ErrConflict
		}
		return ShopifyChannelPreview{}, err
	}
	if _, err := s.readActivation(ctx, state.root); err != nil {
		return ShopifyChannelPreview{}, err
	}
	draft, _, err := submission.ShopifyDraftPayload(state.original.target)
	if err != nil {
		return ShopifyChannelPreview{}, err
	}
	p := state.root.ShopifyChannel
	subject := shopifyProductSubject(scope, storecenter.ProductPurposeShopifyChannel)
	window, observed, err := s.Store.Preview(ctx, subject, state.root.Binding, p.ProductID, draft, state.original.imageHashes)
	if err != nil || !observed.Active || observed.Published || observed.ProductID != p.ProductID ||
		window.Channel.PublicationID != p.PublicationID || window.Channel.ChannelID != p.ChannelID {
		return ShopifyChannelPreview{}, record.ErrNotReady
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
	delivery, check, err := s.recoveryDelivery(ctx, state.original, window, p.Delivery)
	if err != nil {
		return ShopifyChannelPreview{}, err
	}
	if !s.now().Before(until) {
		return ShopifyChannelPreview{}, record.ErrNotReady
	}
	base := shopifyChannelPreviewHash(state.original, window, until, delivery)
	return ShopifyChannelPreview{Delivery: delivery, DeliveryCheck: check, SourceID: origin.SourceID, StoreID: origin.StoreID, ReceiptID: origin.ReceiptID,
		ProductID: p.ProductID, PublicationID: p.PublicationID, Title: draft.Title, ShopDomain: window.Domain, ExpiresAt: until,
		PreviewHash: shopifyRecoveryPreviewHash(base, state.root, collection.Digest(state.alias), state.previous.AttemptID)}, nil
}

func (s *ShopifyChannelPublicationService) ConfirmRecovery(ctx context.Context, scope collection.Scope, originKey string, origin ShopifyChannelInput, key string, input ShopifyChannelRecoveryConfirmation) (ShopifyChannelResult, error) {
	if !collection.ValidID(key) || len(input.PreviewHash) != 64 || input.ExpiresAt.IsZero() {
		return ShopifyChannelResult{}, record.ErrInvalid
	}
	state, err := s.channelRecoveryState(ctx, scope, originKey, origin)
	if err != nil {
		return ShopifyChannelResult{}, err
	}
	successor, err := s.readChannelSuccessor(ctx, state.root, state.previous)
	if err == nil {
		p := successor.ShopifyChannel
		if p.Recovery.OriginKey != originKey || p.Recovery.RequestKey != key ||
			p.PreviewHash != input.PreviewHash || !p.ConfirmationUntil.Equal(input.ExpiresAt) {
			return ShopifyChannelResult{}, record.ErrConflict
		}
		attempt, err := s.readChannelAttempt(ctx, submission.ExecutionScope{OrganizationID: scope.OrganizationID}, successor)
		if err != nil {
			return ShopifyChannelResult{}, err
		}
		if attempt.AttemptID != "" || !s.now().Before(p.ConfirmationUntil) {
			return s.channelResult(ctx, state.original, state.root)
		}
	} else if !errors.Is(err, submission.ErrExecutionNotFound) {
		return ShopifyChannelResult{}, err
	}
	now := s.now().UTC()
	subject := shopifyProductSubject(scope, storecenter.ProductPurposeShopifyChannel)
	window, err := s.Store.Channel(ctx, subject, state.root.Binding)
	p := state.root.ShopifyChannel
	if err != nil || !now.Before(input.ExpiresAt) || input.ExpiresAt.After(now.Add(5*time.Minute)) ||
		input.ExpiresAt.After(window.ClosesAt) || window.Channel.PublicationID != p.PublicationID || window.Channel.ChannelID != p.ChannelID {
		return ShopifyChannelResult{}, record.ErrNotReady
	}
	delivery := p.Delivery
	if successor.Key == "" {
		delivery, _, err = s.recoveryDelivery(ctx, state.original, window, delivery)
	} else {
		delivery = successor.ShopifyChannel.Delivery
		err = s.checkDelivery(ctx, state.original, window, delivery)
	}
	if err != nil {
		return ShopifyChannelResult{}, err
	}
	base := shopifyChannelPreviewHash(state.original, window, input.ExpiresAt, delivery)
	if shopifyRecoveryPreviewHash(base, state.root, collection.Digest(state.alias), state.previous.AttemptID) != input.PreviewHash {
		return ShopifyChannelResult{}, record.ErrNotReady
	}
	if successor.Key == "" {
		activation, err := s.readActivation(ctx, state.root)
		if err != nil {
			return ShopifyChannelResult{}, err
		}
		proof, err := s.Upload.source(ctx, scope, state.original.target)
		if err != nil {
			return ShopifyChannelResult{}, err
		}
		now = s.now().UTC()
		if !now.Before(input.ExpiresAt) {
			return ShopifyChannelResult{}, record.ErrNotReady
		}
		commit, err := submission.PrepareShopifyChannelRecovery(ctx, proof, state.root, state.alias, state.previous,
			activation, key, input.PreviewHash, input.ExpiresAt, now, delivery)
		if err != nil {
			return ShopifyChannelResult{}, err
		}
		if !s.now().Before(input.ExpiresAt) {
			return ShopifyChannelResult{}, record.ErrNotReady
		}
		successor, err = s.Upload.dependencies.Intents.PrepareOfficial(ctx, commit)
		if errors.Is(err, submission.ErrExecutionIntentConflict) {
			return ShopifyChannelResult{}, record.ErrConflict
		}
		if err != nil {
			return ShopifyChannelResult{}, err
		}
	}
	if !submission.ShopifyChannelRecoveryMatchesRoot(successor, state.root, state.alias) {
		return ShopifyChannelResult{}, record.ErrConflict
	}
	ctx, cancel := context.WithDeadline(ctx, successor.ShopifyChannel.ConfirmationUntil)
	defer cancel()
	if err := s.sendChannelIntent(ctx, state.original, state.root, successor); err != nil {
		return ShopifyChannelResult{}, err
	}
	return s.channelResult(ctx, state.original, state.root)
}
