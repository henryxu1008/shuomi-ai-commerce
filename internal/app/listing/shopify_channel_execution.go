package listingapp

import (
	"context"
	"errors"
	"time"

	wire "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/shopify"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

func (s *ShopifyChannelPublicationService) sendPhase(ctx context.Context, original shopifyChannelDraft, root submission.OfficialIntent, kind string, previous *submission.OfficialReceipt) error {
	proof, err := s.Upload.source(ctx, root.Owner, original.target)
	if err != nil {
		return err
	}
	commit, err := submission.PrepareShopifyChannelPhase(ctx, proof, root, kind, previous)
	if err != nil {
		return err
	}
	intent, err := s.Upload.dependencies.Intents.PrepareOfficial(ctx, commit)
	if err != nil {
		return err
	}
	if !submission.ShopifyChannelPhaseMatchesRoot(intent, root) {
		return record.ErrConflict
	}
	return s.sendChannelIntent(ctx, original, root, intent)
}

func (s *ShopifyChannelPublicationService) sendChannelIntent(ctx context.Context, original shopifyChannelDraft, root, intent submission.OfficialIntent) error {
	kernel, supported := s.Upload.dependencies.Kernel.(shopifySubmissionKernel)
	if !supported {
		return record.ErrUnavailable
	}
	scope := submission.ExecutionScope{OrganizationID: root.Owner.OrganizationID}
	got, err := kernel.PrepareShopifyExecution(ctx, submission.AcquireExecutionCommand{
		Scope: scope, IntentKey: intent.Key, Target: intent.Target, Action: submission.ShopifyChannelActionForKind(intent.Kind),
		Payload: submission.ShopifyChannelPayload(intent), ClaimOwnerID: "shopify-channel", Lease: time.Minute,
	})
	if err != nil || got.Preparation == nil {
		return err
	}
	stop := func(reason string) error {
		retain, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, err := kernel.StopShopifyBeforeSend(retain, got.Preparation, reason)
		return err
	}
	call, cancel := context.WithDeadline(ctx, got.Attempt.LeaseExpiresAt)
	defer cancel()
	p := intent.ShopifyChannel
	draft, _, err := submission.ShopifyDraftPayload(original.target)
	if err != nil {
		return stop(submission.NoSendPayloadInvalid)
	}
	subject := shopifyProductSubject(root.Owner, storecenter.ProductPurposeShopifyChannel)
	window, err := s.Store.Channel(call, subject, root.Binding)
	if call.Err() != nil {
		return stop(submission.NoSendPreflightUnavailable)
	}
	hash := shopifyChannelPreviewHash(original, window, p.ConfirmationUntil, p.Delivery)
	if p.Recovery != nil {
		hash = shopifyRecoveryPreviewHash(hash, root, p.Recovery.OriginHash, p.Recovery.AttemptID)
	}
	if err != nil || hash != p.PreviewHash || !s.now().Before(p.ConfirmationUntil) {
		return stop(submission.NoSendAccessRecheckFailed)
	}
	writer, before, err := s.Store.VerifyWrite(call, subject, root.Binding, p.ProductID, draft, original.imageHashes, window, p.Delivery)
	if call.Err() != nil {
		return stop(submission.NoSendPreflightUnavailable)
	}
	if err != nil || writer == nil || before.ProductID != p.ProductID || before.Published || before.Active != (intent.Kind == submission.ShopifyChannelKind) {
		return stop(submission.NoSendFactsChanged)
	}
	if _, _, err := s.Upload.shopifyDraftFacts(call, root.Owner, original.target); err != nil {
		if call.Err() != nil {
			return stop(submission.NoSendPreflightUnavailable)
		}
		return stop(submission.NoSendFactsChanged)
	}
	deadline := writer.StartDeadline()
	if p.ConfirmationUntil.Before(deadline) {
		deadline = p.ConfirmationUntil
	}
	if window.ClosesAt.Before(deadline) {
		deadline = window.ClosesAt
	}
	if !s.now().Before(deadline) {
		return stop(submission.NoSendPreflightUnavailable)
	}
	send, cancelSend := context.WithDeadline(call, deadline)
	defer cancelSend()
	permit, err := kernel.BeginShopifySend(send, got.Preparation)
	if err != nil {
		return stop(submission.NoSendPreflightUnavailable)
	}
	claim := uploadClaim(root.Owner, permit)
	unknown := func() error {
		retain, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, err := s.Upload.dependencies.Kernel.MarkUnknown(retain, claim, submission.UnknownResponseLost)
		return err
	}
	if intent.Kind == submission.ShopifyActivateKind {
		err = writer.Activate(send)
	} else {
		err = writer.Publish(send)
	}
	if err != nil {
		return unknown()
	}
	observed, err := s.readChannelObservation(call, root)
	if err != nil {
		return unknown()
	}
	result, err := submission.NewShopifyChannelCompletion(intent, got.Attempt, claim, channelEvidence(root, observed))
	if err != nil {
		return unknown()
	}
	if _, err = s.Upload.complete(call, root.Owner, result, got.Attempt.AttemptID); err != nil {
		return unknown()
	}
	return nil
}

func (s *ShopifyChannelPublicationService) readChannelObservation(ctx context.Context, root submission.OfficialIntent) (wire.ChannelPublicationObservation, error) {
	p := root.ShopifyChannel
	return s.Store.Read(ctx, shopifyProductSubject(root.Owner, storecenter.ProductPurposeStatus), root.Binding, p.ProductID, wire.OnlineStorePublication{PublicationID: p.PublicationID, ChannelID: p.ChannelID})
}

func channelEvidence(root submission.OfficialIntent, observed wire.ChannelPublicationObservation) submission.ShopifyChannelEvidence {
	return submission.ShopifyChannelEvidence{ProductID: observed.ProductID, PublicationID: root.ShopifyChannel.PublicationID, Active: observed.Active, Published: observed.Published}
}

func (s *ShopifyChannelPublicationService) channelResult(ctx context.Context, original shopifyChannelDraft, root submission.OfficialIntent) (ShopifyChannelResult, error) {
	p := root.ShopifyChannel
	if p == nil || root.Kind != submission.ShopifyReleaseKind || submission.ValidateOfficialIntent(root) != nil ||
		root.Owner != original.receipt.Owner || root.RecordID != original.target.ID || root.RecordHash != collection.Digest(original.target) ||
		p.DraftReceiptID != original.receipt.ID || p.DraftHash != collection.Digest(original.receipt) ||
		p.ProductID != original.receipt.Shopify.ID || root.Binding != original.target.Merchant {
		return ShopifyChannelResult{}, record.ErrConflict
	}
	state := ShopifyChannelResult{SourceID: root.Source.ID, StoreID: root.Binding.StoreID, ReceiptID: p.DraftReceiptID, ProductID: p.ProductID, PublicationID: p.PublicationID}
	scope := submission.ExecutionScope{OrganizationID: root.Owner.OrganizationID}
	activate, err := s.readPhase(ctx, root, submission.ShopifyActivateKind, scope)
	if err != nil {
		return state, err
	}
	publish, err := s.readPhase(ctx, root, submission.ShopifyChannelKind, scope)
	if err != nil {
		return state, err
	}
	var successor submission.OfficialIntent
	recoverable := submission.CanRecoverShopifyChannel(publish)
	if recoverable {
		successor, err = s.readChannelSuccessor(ctx, root, publish)
		if err != nil && !errors.Is(err, submission.ErrExecutionNotFound) {
			return state, err
		}
		if err == nil {
			next, err := s.readChannelAttempt(ctx, scope, successor)
			if err != nil {
				return state, err
			}
			if next.AttemptID != "" {
				publish = next
			} else {
				state.pendingRecovery = &successor
			}
			recoverable = false
		}
	}
	state.Activation, state.Publication = activate.Status, publish.Status
	if activate.Status == "" {
		if publish.Status == "" {
			state.allowContinuation(p, s.now())
		}
		return state, nil
	}
	observed, err := s.readChannelObservation(ctx, root)
	if err != nil || observed.ProductID != p.ProductID {
		return state, nil
	}
	state.Active, state.Observed = observed.Active, true
	if observed.Published {
		state.pendingRecovery = nil
	}
	for _, phase := range []struct {
		attempt  submission.ExecutionAttempt
		kind     string
		eligible bool
		result   *submission.ExecutionStatus
	}{
		{activate, submission.ShopifyActivateKind, state.Active, &state.Activation},
		{publish, submission.ShopifyChannelKind, state.Active && observed.Published, &state.Publication},
	} {
		if phase.attempt.Status != submission.ExecutionOutcomeUnknown || !phase.eligible {
			continue
		}
		intent := successor
		if intent.Key == "" || intent.Key != phase.attempt.IntentKey {
			intent, err = s.Upload.dependencies.Intents.ReadOfficialIntent(ctx, root.Owner, phase.attempt.IntentKey)
			if err != nil || intent.Kind != phase.kind || !submission.ShopifyChannelPhaseMatchesRoot(intent, root) {
				return state, record.ErrConflict
			}
		}
		proof, err := submission.NewShopifyChannelResolution(intent, phase.attempt, channelEvidence(root, observed))
		if err != nil {
			return state, err
		}
		if _, err = s.Resolutions.ResolveOfficial(ctx, proof); err != nil {
			return state, err
		}
		*phase.result = submission.ExecutionSucceeded
	}
	// The live store can change independently of our attempt (e.g. a merchant
	// publishes manually after a stopped preflight). Preserve the attempt separately.
	state.Published = state.Active && observed.Published
	state.RecoveryAvailable = recoverable && state.Activation == submission.ExecutionSucceeded && state.Active && !observed.Published
	if state.Activation == submission.ExecutionSucceeded && state.Active && !observed.Published && state.Publication == "" {
		state.allowContinuation(p, s.now())
	}
	return state, nil
}

func (state *ShopifyChannelResult) allowContinuation(p *submission.ShopifyChannelIntent, now time.Time) {
	if !now.Before(p.ConfirmationUntil) {
		return
	}
	state.CanContinue = true
	state.Continuation = &ShopifyChannelInput{
		SourceID: state.SourceID, StoreID: state.StoreID, ReceiptID: state.ReceiptID,
		Delivery: p.Delivery, PreviewHash: p.PreviewHash, ExpiresAt: p.ConfirmationUntil,
	}
}

func (s *ShopifyChannelPublicationService) readPhase(ctx context.Context, root submission.OfficialIntent, kind string, scope submission.ExecutionScope) (submission.ExecutionAttempt, error) {
	key := submission.ShopifyChannelPhaseKey(root.Key, kind)
	intent, err := s.Upload.dependencies.Intents.ReadOfficialIntent(ctx, root.Owner, key)
	if errors.Is(err, submission.ErrExecutionNotFound) {
		return submission.ExecutionAttempt{}, nil
	}
	if err != nil {
		return submission.ExecutionAttempt{}, err
	}
	if !submission.ShopifyChannelPhaseMatchesRoot(intent, root) {
		return submission.ExecutionAttempt{}, record.ErrConflict
	}
	return s.readChannelAttempt(ctx, scope, intent)
}

func (s *ShopifyChannelPublicationService) readChannelAttempt(ctx context.Context, scope submission.ExecutionScope, intent submission.OfficialIntent) (submission.ExecutionAttempt, error) {
	kernel := s.Upload.dependencies.Kernel
	attempt, err := kernel.ReadIntent(ctx, scope, intent.Key)
	if errors.Is(err, submission.ErrExecutionNotFound) {
		return submission.ExecutionAttempt{}, nil
	}
	if err != nil {
		return submission.ExecutionAttempt{}, err
	}
	if attempt.Action != submission.ShopifyChannelActionForKind(intent.Kind) || attempt.Target != intent.Target || attempt.PayloadFingerprint != intent.PayloadFingerprint {
		return submission.ExecutionAttempt{}, record.ErrConflict
	}
	if attempt.Status == submission.ExecutionClaimed && !s.now().Before(attempt.LeaseExpiresAt) {
		return kernel.Expire(ctx, scope, attempt.AttemptID)
	}
	return attempt, nil
}
