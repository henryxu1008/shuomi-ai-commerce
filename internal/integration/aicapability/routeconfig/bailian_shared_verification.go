package routeconfiguration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

type bailianVerificationLedger interface {
	aicapability.SharedPlatformDispatchClaimer
	aicapability.InvocationRecorder
	FindPlatformVerificationInvocation(context.Context, string, string, string, string) (aicapability.InvocationRecord, bool, error)
}

// SharedBailianVerification is the isolated composition of the original
// RouteConfig flow with the platform-owned Invocation path.
type SharedBailianVerification struct {
	Ledger        bailianVerificationLedger
	ResolvePolicy func(context.Context, string, string) (aicapability.SharedPlatformSendPolicy, error)
	Transport     http.RoundTripper
}

type bailianVerificationMember struct{ organization, member string }
type bailianVerificationMemberKey struct{}

func WithBailianVerificationMember(ctx context.Context, organization, member string) context.Context {
	return context.WithValue(ctx, bailianVerificationMemberKey{}, bailianVerificationMember{organization, member})
}

func sharedBailianSlot(record *d.BailianVerification) int {
	if record.SharedAttempt == nil || record.Status != "checking" {
		return 0
	}
	if record.Normal == nil {
		return 1
	}
	if record.Normal.Passed && record.Normal.Sent && record.Normal.UsageKnown &&
		(record.Mode == "" || record.Mode == d.BailianShortTaskVerificationMode) && record.Capped == nil {
		return 2
	}
	return 0
}

func sharedBailianContinuation(slot int) string {
	if slot == 2 {
		return "capped"
	}
	return "normal"
}

func sharedBailianTargetMatches(record *d.BailianVerification, target bailianVerificationTarget) bool {
	attempt := record.SharedAttempt
	return attempt != nil && record.ConnectionID == target.meta.ConnectionID &&
		record.CredentialReference == target.meta.Reference && record.EndpointDigest == target.meta.EndpointDigest &&
		record.Model == credential.BailianResponsesModel && record.PriceID == target.priceID &&
		record.PriceVersion == target.tariff.PriceVersion && attempt.CredentialRevision == target.meta.Revision &&
		attempt.DraftRevision == target.draftRevision && attempt.ShortRevision == target.shortVerificationRevision &&
		attempt.Tariff == target.tariff && attempt.PriceFrom.Equal(target.priceFrom) && attempt.PriceUntil.Equal(target.priceUntil)
}

func (s *PlatformChannels) verifySharedBailian(ctx context.Context, connection, actor string, credentialRevision int64,
	mode, reference string, generationV2 bool, intent BailianVerificationIntent, authorize func(context.Context) bool,
) (BailianVerificationView, error) {
	member, _ := ctx.Value(bailianVerificationMemberKey{}).(bailianVerificationMember)
	shared := s.SharedBailianVerification
	if shared.Ledger == nil || shared.ResolvePolicy == nil || shared.Transport == nil ||
		member.organization == "" || member.member == "" || actor == "" {
		return BailianVerificationView{}, d.ErrNeedsConfiguration
	}
	meta, err := s.bailianVerificationMetadata(ctx, connection)
	if err != nil {
		return BailianVerificationView{}, err
	}
	if meta.Revision != credentialRevision {
		return BailianVerificationView{}, d.ErrConflict
	}
	scope := bailianProbeScope(meta, mode)
	operation, version := d.BailianSellingPointsProbe(mode)
	if operation != "" {
		var ok bool
		scope, ok = d.BailianVerificationReferenceScope(reference)
		if !ok {
			return BailianVerificationView{}, d.ErrInvalid
		}
	}
	read := func() (BailianVerificationView, error) {
		if operation != "" {
			return s.sellingPointsVerificationView(ctx, connection, mode, scope, nil, generationV2)
		}
		return s.readBailianVerification(ctx, meta, mode)
	}
	head, err := s.Reader.Current(ctx, scope)
	if err != nil && !errors.Is(err, d.ErrNotFound) {
		return BailianVerificationView{}, err
	}
	if head.ID == "" && intent.Action != "start" {
		return BailianVerificationView{}, d.ErrConflict
	}
	if head.ID != "" {
		fact := head.Payload.BailianVerification
		if head.Scope != scope || fact == nil || fact.ConnectionID != connection || fact.Mode != mode ||
			fact.ProbeVersion == d.BailianSellingPointsContentFollowUpVersion && !generationV2 ||
			operation != "" && scope != d.BailianSellingPointsVerificationScope(connection, fact.CredentialReference,
				fact.ProbeVersion, fact.SchemaSHA256, fact.PriceID, fact.PriceVersion) {
			return BailianVerificationView{}, d.ErrConflict
		}
		slot := sharedBailianSlot(fact)
		// A delayed first click must never continue a peer's attempt. A stale
		// confirmation can read the current result, even if the same slot was
		// reopened, but cannot claim or recover a different revision.
		if slot == 0 || head.ID != intent.Revision {
			return read()
		}
		if intent.Action == "recover" {
			if fact.SharedAttempt.Pending == nil {
				return read()
			}
			lease := fact.SharedAttempt.Pending
			if lease.ClaimRevision != head.ID || lease.Slot != slot {
				return BailianVerificationView{}, d.ErrConflict
			}
			if err := s.recoverSharedBailian(ctx, head, actor); err != nil {
				return BailianVerificationView{}, err
			}
			return read()
		}
		if fact.SharedAttempt.Pending != nil || intent.Action != "continue-"+sharedBailianContinuation(slot) {
			return read()
		}
	}

	target, err := s.bailianProbeTarget(ctx, connection, mode)
	if err != nil {
		return BailianVerificationView{}, err
	}
	if target.meta != meta {
		return BailianVerificationView{}, d.ErrConflict
	}
	if err := s.checkLegacyBailianContentHold(ctx, target); err != nil {
		return BailianVerificationView{}, err
	}
	if operation != "" && scope != sellerVerificationScope(target, mode) {
		if mode == d.BailianSellingPointsContentVerificationMode && generationV2 &&
			scope == sellerVerificationVersionScope(target, operation, d.BailianSellingPointsContentFollowUpVersion) {
			// A historic v2 receipt may be read or recovered above. This isolation
			// slice has no payer-owner migration that can close the prior v1 UNKNOWN.
			return BailianVerificationView{}, aicapability.ErrSharedPlatformSendStopped
		}
		return BailianVerificationView{}, d.ErrConflict
	}
	policy, err := shared.ResolvePolicy(ctx, connection, meta.Reference)
	if err != nil {
		return BailianVerificationView{}, err
	}
	if !policy.Valid() || policy.MaxInFlight != 1 {
		return BailianVerificationView{}, d.ErrNeedsConfiguration
	}
	secret, err := s.VerificationSecrets.Resolve(ctx, credential.PlatformOwner, connection, meta.Reference)
	if err != nil || secret.Metadata != meta || secret.APIKey == "" {
		return BailianVerificationView{}, d.ErrConflict
	}
	if head.ID == "" {
		head, err = s.startSharedBailian(ctx, scope, actor, mode, version, target, policy.Account)
		if errors.Is(err, d.ErrConflict) {
			return read()
		}
		if err != nil {
			return BailianVerificationView{}, err
		}
	}
	fact := head.Payload.BailianVerification
	if !sharedBailianTargetMatches(fact, target) || fact.SharedAttempt.Account != policy.Account {
		return BailianVerificationView{}, d.ErrConflict
	}

	call, cancel := context.WithTimeout(ctx, 22*time.Second)
	defer cancel()
	check := func(active context.Context, revision string) (aicapability.SharedPlatformSendPolicy, error) {
		if active.Err() != nil || !authorize(active) {
			return aicapability.SharedPlatformSendPolicy{}, ErrModelQueryForbidden
		}
		current, readErr := s.Reader.Current(active, scope)
		fresh, targetErr := s.bailianProbeTarget(active, connection, mode)
		if readErr != nil || current.ID != revision || targetErr != nil || fresh != target {
			return aicapability.SharedPlatformSendPolicy{}, d.ErrConflict
		}
		if err := s.checkLegacyBailianContentHold(active, fresh); err != nil {
			return aicapability.SharedPlatformSendPolicy{}, err
		}
		live, err := shared.ResolvePolicy(active, connection, meta.Reference)
		if err != nil || live != policy {
			return aicapability.SharedPlatformSendPolicy{}, d.ErrConflict
		}
		return live, nil
	}
	for sharedBailianSlot(head.Payload.BailianVerification) != 0 && call.Err() == nil {
		head, err = s.sendSharedBailian(call, head, actor, member, meta.BaseURL, secret.APIKey, policy, operation, check)
		if errors.Is(err, aicapability.ErrPlatformVerificationPayerBusy) || errors.Is(err, d.ErrConflict) {
			return read()
		}
		if err != nil {
			return BailianVerificationView{}, err
		}
	}
	if !authorize(ctx) {
		return BailianVerificationView{}, ErrModelQueryForbidden
	}
	return read()
}

func (s *PlatformChannels) startSharedBailian(ctx context.Context, scope d.Scope, actor, mode, version string,
	target bailianVerificationTarget, account string,
) (d.Revision, error) {
	meta := target.meta
	fact := d.BailianVerification{Mode: mode, ConnectionID: meta.ConnectionID, CredentialReference: meta.Reference,
		EndpointDigest: meta.EndpointDigest, Model: credential.BailianResponsesModel,
		PriceID: target.priceID, PriceVersion: target.tariff.PriceVersion, Status: "checking",
		SharedAttempt: &d.BailianSharedAttempt{Account: account, DraftRevision: target.draftRevision,
			ShortRevision: target.shortVerificationRevision, CredentialRevision: meta.Revision, Tariff: target.tariff,
			PriceFrom: target.priceFrom, PriceUntil: target.priceUntil}}
	switch mode {
	case "":
		fact.ProbeVersion = d.BailianStandardProbeVersion
	case d.BailianShortTaskVerificationMode:
		fact.ProbeVersion = d.BailianShortTaskProbeVersion
	case d.BailianProductPlanningVerificationMode:
		fact.ProbeVersion = d.BailianProductPlanningProbeVersion
		fact.SchemaSHA256 = bailianProductPlanningSchemaDigest()
	default:
		operation, _ := d.BailianSellingPointsProbe(mode)
		fact.ProbeVersion = version
		fact.SchemaSHA256 = sellerVerificationSchemaDigest(operation)
	}
	fingerprint := uuid.NewString()
	rev, err := s.Writer.Publish(ctx, d.Command{Scope: scope, ActorID: actor, Key: "start", Fingerprint: fingerprint,
		Input: d.Input{ExpectedRevision: d.NoRevision}}, func(_ d.CredentialReader, revision string) (d.Payload, error) {
		fact.SharedAttempt.StartID = revision
		return d.Payload{BailianVerification: &fact}, nil
	})
	if err == nil && (rev.Fingerprint != fingerprint || rev.Payload.BailianVerification == nil ||
		rev.Payload.BailianVerification.SharedAttempt == nil || rev.Payload.BailianVerification.SharedAttempt.StartID != rev.ID) {
		return d.Revision{}, d.ErrOutcomeUnknown
	}
	return rev, err
}

func (s *PlatformChannels) persistSharedBailian(ctx context.Context, previous d.Revision, actor, key, fingerprint string,
	update func(*d.BailianVerification, string),
) (d.Revision, error) {
	write, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	fact := *previous.Payload.BailianVerification
	attempt := *fact.SharedAttempt
	fact.SharedAttempt = &attempt
	if fingerprint == "" {
		fingerprint = attempt.StartID
	}
	return s.Writer.Publish(write, d.Command{Scope: previous.Scope, ActorID: actor, Key: key, Fingerprint: fingerprint,
		Input: d.Input{ExpectedRevision: previous.ID}}, func(_ d.CredentialReader, revision string) (d.Payload, error) {
		update(&fact, revision)
		return d.Payload{BailianVerification: &fact}, nil
	})
}

func (s *PlatformChannels) sendSharedBailian(ctx context.Context, head d.Revision, actor string, member bailianVerificationMember,
	endpoint, apiKey string, policy aicapability.SharedPlatformSendPolicy, operation aicapability.Operation,
	check func(context.Context, string) (aicapability.SharedPlatformSendPolicy, error),
) (d.Revision, error) {
	record := head.Payload.BailianVerification
	slot := sharedBailianSlot(record)
	if slot == 0 || record.SharedAttempt.Pending != nil {
		return d.Revision{}, d.ErrConflict
	}
	var pending d.Revision
	var fact aicapability.InvocationRecord
	var acknowledged bool
	var gateErr error
	ledger := s.SharedBailianVerification.Ledger
	claim := func(active context.Context, wireHash string) error {
		defer func() {
			if !acknowledged && gateErr == nil {
				gateErr = d.ErrOutcomeUnknown
			}
		}()
		if _, gateErr = check(active, head.ID); gateErr != nil {
			return gateErr
		}
		fingerprint := uuid.NewString()
		pending, gateErr = s.persistSharedBailian(active, head, actor, "claim-"+head.ID, fingerprint, func(next *d.BailianVerification, revision string) {
			next.SharedAttempt.Pending = &d.BailianPendingProbe{Slot: slot, ClaimRevision: revision, Organization: member.organization,
				Actor: actor, Member: member.member, WireHash: wireHash}
		})
		if gateErr != nil {
			return gateErr
		}
		if pending.Fingerprint != fingerprint || pending.Payload.BailianVerification == nil ||
			pending.Payload.BailianVerification.SharedAttempt == nil {
			gateErr = d.ErrOutcomeUnknown
			return gateErr
		}
		lease := pending.Payload.BailianVerification.SharedAttempt.Pending
		if lease == nil || lease.ClaimRevision != pending.ID || lease.Organization != member.organization ||
			lease.Actor != actor || lease.Member != member.member || lease.WireHash != wireHash || lease.Slot != slot {
			gateErr = d.ErrOutcomeUnknown
			return gateErr
		}
		fact = sharedBailianInvocation(pending)
		acknowledged, gateErr = ledger.ClaimSharedPlatformDispatch(active, fact, policy, func(inside context.Context) (aicapability.SharedPlatformSendPolicy, error) {
			return check(inside, pending.ID)
		})
		if gateErr != nil {
			return gateErr
		}
		if !acknowledged {
			gateErr = d.ErrOutcomeUnknown
			return gateErr
		}
		// After acquisition this rejection can close the original slot only.
		_, gateErr = check(active, pending.ID)
		return gateErr
	}
	observation := governed.VerifySharedBailian(ctx, endpoint, apiKey, record.Mode == d.BailianShortTaskVerificationMode,
		record.Mode == d.BailianProductPlanningVerificationMode, slot == 2, operation, s.SharedBailianVerification.Transport, claim)
	if !acknowledged {
		if pending.ID != "" && errors.Is(gateErr, aicapability.ErrPlatformVerificationPayerBusy) {
			_, err := s.persistSharedBailian(ctx, pending, actor, "busy-"+pending.ID, "", func(next *d.BailianVerification, _ string) {
				next.SharedAttempt.Pending = nil
			})
			if err != nil {
				return d.Revision{}, d.ErrOutcomeUnknown
			}
			return d.Revision{}, gateErr
		}
		if gateErr == nil {
			return d.Revision{}, d.ErrUnavailable
		}
		return d.Revision{}, gateErr
	}

	fact = sharedBailianOutcome(fact, observation)
	write, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if err := ledger.RecordInvocation(write, fact); err != nil {
		return d.Revision{}, d.ErrOutcomeUnknown
	}
	if fact.Outcome == aicapability.InvocationDispatched {
		return d.Revision{}, d.ErrOutcomeUnknown
	}
	return s.finishSharedBailian(write, pending, actor, fact)
}

func sharedBailianInvocation(head d.Revision) aicapability.InvocationRecord {
	record := head.Payload.BailianVerification
	attempt, lease := record.SharedAttempt, record.SharedAttempt.Pending
	operation, _ := d.BailianSellingPointsProbe(record.Mode)
	output := governed.BailianVerificationNormalCap
	switch {
	case lease.Slot == 2:
		output = governed.BailianVerificationShortCap
	case operation != "":
		output = governed.BailianSellingPointsProbeOutputCap(operation)
	case record.Mode != "":
		output = governed.BailianShortTaskNormalCap
	}
	return aicapability.InvocationRecord{
		PlatformVerification: &aicapability.PlatformVerificationEvidence{
			Reference: head.Scope.Capability, ClaimRevision: lease.ClaimRevision, Account: attempt.Account,
			ConnectionID: record.ConnectionID, EndpointSHA: record.EndpointDigest, SchemaSHA: record.SchemaSHA256, PriceID: record.PriceID},
		InvocationID: aicapability.PlatformVerificationInvocationID(head.Scope.Capability, attempt.StartID, record.ProbeVersion, lease.Slot),
		TenantID:     lease.Organization, MemberID: lease.Member, UserID: lease.Actor,
		BillingMode: aicapability.ModelPlatformVerification, Capability: aicapability.CapabilityPlatformModelVerification,
		Operation: aicapability.OperationPlatformModelVerification, Outcome: aicapability.InvocationDispatched,
		ProviderID: credential.BailianResponsesProvider, ModelID: record.Model, CredentialReference: record.CredentialReference,
		ConfigurationVersion: attempt.StartID, PromptVersion: record.ProbeVersion, Attempt: lease.Slot,
		StartedAt: head.PublishedAt, InputHash: lease.WireHash, OfficialTariff: attempt.Tariff, Currency: attempt.Tariff.Currency,
		MaximumPromptTokens: governed.BailianVerificationInputBound, MaximumCompletionTokens: int64(output),
	}
}

func sharedBailianOutcome(fact aicapability.InvocationRecord, observed governed.BailianVerificationObservation) aicapability.InvocationRecord {
	fact.PlatformVerification.Sent = observed.Sent
	if !observed.Sent {
		fact.Outcome = aicapability.InvocationFailed
		fact.ErrorCode = "rejected_before_dispatch"
		fact.FinishedAt = time.Now().UTC()
		return fact
	}
	if observed.RequestID != "" {
		digest := sha256.Sum256([]byte(observed.RequestID))
		fact.ProviderRequestID = hex.EncodeToString(digest[:])
	}
	metered := observed.Metered
	if !metered.Known || metered.BillableUsage == nil {
		return fact
	}
	fact.PlatformVerification.Passed = observed.Passed
	fact.Outcome = aicapability.InvocationUsageObservedFailed
	if observed.Passed {
		fact.Outcome = aicapability.InvocationSucceeded
	}
	fact.UsageKnown, fact.BillableUsage = true, metered.BillableUsage
	fact.PromptTokens, fact.CompletionTokens, fact.TotalTokens = metered.PromptTokens, metered.CompletionTokens, metered.TotalTokens
	fact.FinishedAt = time.Now().UTC()
	return fact
}

func (s *PlatformChannels) recoverSharedBailian(ctx context.Context, head d.Revision, actor string) error {
	expected := sharedBailianInvocation(head)
	actual, found, err := s.SharedBailianVerification.Ledger.FindPlatformVerificationInvocation(ctx,
		expected.TenantID, expected.MemberID, expected.InvocationID, expected.InputHash)
	if err != nil || !found {
		return err
	}
	if actual.PlatformVerification == nil || actual.OfficialTariff != expected.OfficialTariff ||
		actual.InvocationID != expected.InvocationID || actual.InputHash != expected.InputHash ||
		actual.TenantID != expected.TenantID || actual.MemberID != expected.MemberID || actual.UserID != expected.UserID ||
		actual.ConfigurationVersion != expected.ConfigurationVersion || actual.Attempt != expected.Attempt ||
		actual.CredentialReference != expected.CredentialReference || actual.PromptVersion != expected.PromptVersion ||
		actual.ModelID != expected.ModelID || actual.BillingMode != expected.BillingMode ||
		actual.Operation != expected.Operation || actual.Capability != expected.Capability || actual.ProviderID != expected.ProviderID {
		return d.ErrConflict
	}
	frozen := *actual.PlatformVerification
	frozen.Sent, frozen.Passed = false, false
	if frozen != *expected.PlatformVerification {
		return d.ErrConflict
	}
	if actual.Outcome == aicapability.InvocationDispatched {
		return nil
	}
	_, err = s.finishSharedBailian(ctx, head, actor, actual)
	if errors.Is(err, d.ErrConflict) {
		// A concurrent recovery completed the same CAS. The caller reads the original attempt.
		return nil
	}
	return err
}

func (s *PlatformChannels) finishSharedBailian(ctx context.Context, pending d.Revision, actor string, fact aicapability.InvocationRecord) (d.Revision, error) {
	sample := &d.BailianVerificationSample{Sent: fact.PlatformVerification.Sent, Passed: fact.PlatformVerification.Passed,
		UsageKnown: fact.UsageKnown, InputTokens: fact.PromptTokens, OutputTokens: fact.CompletionTokens,
		RequestHash: fact.ProviderRequestID}
	if sample.UsageKnown {
		sample.ReferenceCostMicros = bailianReferenceMicros(fact.OfficialTariff.Rates, sample.InputTokens, sample.OutputTokens)
	}
	record := pending.Payload.BailianVerification
	nextCapped := fact.Attempt == 1 && sample.Sent && sample.Passed && sample.UsageKnown &&
		(record.Mode == "" || record.Mode == d.BailianShortTaskVerificationMode)
	key := "finish"
	if nextCapped {
		key = "normal"
	}
	return s.persistSharedBailian(ctx, pending, actor, key, "", func(next *d.BailianVerification, _ string) {
		next.SharedAttempt.Pending = nil
		next.Status = "not-verified"
		if fact.Attempt == 1 {
			next.Normal = sample
		} else {
			next.Capped = sample
		}
		if nextCapped {
			next.Status = "checking"
		} else if sample.Passed {
			next.Status = "verified"
		}
	})
}
