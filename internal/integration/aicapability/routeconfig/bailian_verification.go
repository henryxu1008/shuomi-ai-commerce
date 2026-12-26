package routeconfiguration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

const bailianVerificationCostLimitMicros = 50_000

// BailianVerificationIntent binds a confirmation to one action on the revision
// displayed by the original verification owner. It is not a dispatch grant.
type BailianVerificationIntent struct {
	Action   string `json:"action"`
	Revision string `json:"revision,omitempty"`
}

func (i BailianVerificationIntent) valid() bool {
	switch i.Action {
	case "start":
		return i.Revision == ""
	case "recover", "continue-normal", "continue-capped":
		return credential.ValidID(i.Revision)
	}
	return false
}

type BailianVerificationView struct {
	VerificationRevision  string                                 `json:"verificationRevision,omitempty"`
	ConnectionID          string                                 `json:"connectionId"`
	Mode                  string                                 `json:"mode,omitempty"`
	Status                string                                 `json:"status"`
	Continuation          string                                 `json:"continuation,omitempty"`
	RecoveryAvailable     bool                                   `json:"recoveryAvailable,omitempty"`
	Normal                *BailianVerificationUsage              `json:"normal,omitempty"`
	Capped                *BailianVerificationUsage              `json:"capped,omitempty"`
	CheckedAt             *time.Time                             `json:"checkedAt,omitempty"`
	VerificationReference string                                 `json:"verificationReference,omitempty"`
	Quote                 *BailianSellingPointsVerificationQuote `json:"quote,omitempty"`
	Evidence              *BailianProductPlanningEvidence        `json:"evidence,omitempty"`
	PreviousAttempt       *BailianSellingPointsPreviousAttempt   `json:"previousAttempt,omitempty"`
}

type BailianProductPlanningEvidence struct {
	Revision     string `json:"revision"`
	ProbeVersion string `json:"probeVersion"`
	SchemaSHA256 string `json:"schemaSha256"`
}

type BailianVerificationUsage struct {
	InputTokens         int   `json:"inputTokens"`
	OutputTokens        int   `json:"outputTokens"`
	ReferenceCostMicros int64 `json:"referenceCostMicros"`
}

type bailianVerificationTarget struct {
	meta                      credential.Metadata
	draftRevision, priceID    string
	tariff                    aicapability.OfficialModelTariff
	priceFrom, priceUntil     time.Time
	shortVerificationRevision string
}

func (s *PlatformChannels) CanVerifyBailian() bool {
	return s != nil && s.BailianResponsesRegistration && s.VerificationSecrets != nil
}

func (s *PlatformChannels) bailianVerificationMetadata(ctx context.Context, connection string) (credential.Metadata, error) {
	if !s.CanVerifyBailian() {
		return credential.Metadata{}, d.ErrNotFound
	}
	return s.bailianPlatformMetadata(ctx, connection)
}

// The generic account projection does not grant any provider request.
func (s *PlatformChannels) bailianPlatformMetadata(ctx context.Context, connection string) (credential.Metadata, error) {
	if s == nil || !s.BailianResponsesRegistration || !credential.IsRegisteredConnection(connection) || s.Catalog == nil || s.Catalog.Managed == nil {
		return credential.Metadata{}, d.ErrNotFound
	}
	managed := s.Catalog.Managed
	registration, err := managed.Registrations.Registration(ctx, credential.PlatformOwner, connection)
	if err != nil || registration.OrganizationID != credential.PlatformOwner || registration.ConnectionID != connection || registration.Template != credential.BailianResponsesTemplate {
		return credential.Metadata{}, d.ErrNotFound
	}
	meta, err := managed.Metadata.Metadata(ctx, credential.PlatformOwner, connection)
	if err != nil {
		return credential.Metadata{}, err
	}
	if meta.OrganizationID != credential.PlatformOwner || meta.ConnectionID != connection || meta != meta.WithIdentity() ||
		meta.Provider != credential.BailianResponsesProvider || meta.Channel != credential.BailianResponsesChannel || meta.Region != credential.BailianResponsesRegion ||
		!governed.ValidAdapterEndpoint(governed.AdapterBailianResponses, meta.BaseURL) {
		return credential.Metadata{}, d.ErrUnavailable
	}
	return meta, nil
}

func (s *PlatformChannels) bailianVerificationTarget(ctx context.Context, connection string, normalCap int) (bailianVerificationTarget, error) {
	target, err := s.bailianVerificationQuoteTarget(ctx, connection)
	if err != nil {
		return bailianVerificationTarget{}, err
	}
	maximum := bailianReferenceMicros(target.tariff.Rates, governed.BailianVerificationInputBound, normalCap) +
		bailianReferenceMicros(target.tariff.Rates, governed.BailianVerificationInputBound, governed.BailianVerificationShortCap)
	if maximum > bailianVerificationCostLimitMicros {
		return bailianVerificationTarget{}, d.ErrNeedsConfiguration
	}
	return target, nil
}

func (s *PlatformChannels) bailianVerificationQuoteTarget(ctx context.Context, connection string) (bailianVerificationTarget, error) {
	meta, err := s.bailianVerificationMetadata(ctx, connection)
	if err != nil {
		return bailianVerificationTarget{}, err
	}
	if !meta.Enabled || !meta.KeyPresent || s.Catalog.Prices == nil {
		return bailianVerificationTarget{}, d.ErrNeedsConfiguration
	}
	release, rev, err := s.read(ctx, connection)
	if err != nil {
		return bailianVerificationTarget{}, err
	}
	i := slices.IndexFunc(release.TextModels, func(model d.PlatformTextModel) bool { return model.Model == credential.BailianResponsesModel })
	if i == -1 || release.TextModels[i].PriceID == "" {
		return bailianVerificationTarget{}, d.ErrNeedsConfiguration
	}
	priceID := release.TextModels[i].PriceID
	published, err := s.Catalog.Prices.Current(ctx)
	if err != nil {
		return bailianVerificationTarget{}, err
	}
	snapshot := published.Payload.PlatformPrices
	if snapshot == nil {
		return bailianVerificationTarget{}, d.ErrUnavailable
	}
	now := time.Now().UTC()
	tariff, err := snapshot.Resolve(priceID, credential.BailianResponsesModel, credential.BailianResponsesChannel, now)
	index := slices.IndexFunc(snapshot.Prices, func(price d.PublishedModelPrice) bool {
		return price.ID == priceID && price.Version == tariff.PriceVersion && price.PlatformConnectionID == connection &&
			price.Provider == "qwen" && price.Currency == "CNY" && price.Region == credential.BailianResponsesRegion &&
			price.ServiceType == "standard-sync" && price.Image == nil && price.UsageVersion == aicapability.ReferenceTextTotalsV1
	})
	if err != nil || index < 0 {
		return bailianVerificationTarget{}, d.ErrNeedsConfiguration
	}
	price := snapshot.Prices[index]
	return bailianVerificationTarget{meta: meta, draftRevision: rev, priceID: priceID, tariff: tariff,
		priceFrom: price.EffectiveFrom.UTC(), priceUntil: price.EffectiveUntil.UTC()}, nil
}

func (s *PlatformChannels) bailianProbeTarget(ctx context.Context, connection, mode string) (bailianVerificationTarget, error) {
	if operation, _ := d.BailianSellingPointsProbe(mode); operation != "" {
		return s.bailianSellingPointsTarget(ctx, connection)
	}
	switch mode {
	case d.BailianProductPlanningVerificationMode:
		target, err := s.bailianVerificationQuoteTarget(ctx, connection)
		if err != nil {
			return bailianVerificationTarget{}, err
		}
		if bailianReferenceMicros(target.tariff.Rates, governed.BailianVerificationInputBound, governed.BailianShortTaskNormalCap) > bailianVerificationCostLimitMicros {
			return bailianVerificationTarget{}, d.ErrNeedsConfiguration
		}
		revision, err := s.matchingBailianVerificationRevision(ctx, target, true)
		if err != nil {
			return bailianVerificationTarget{}, err
		}
		target.shortVerificationRevision = revision
		return target, nil
	case d.BailianShortTaskVerificationMode:
		return s.bailianVerificationTarget(ctx, connection, governed.BailianShortTaskNormalCap)
	default:
		return s.bailianVerificationTarget(ctx, connection, governed.BailianVerificationNormalCap)
	}
}

func bailianReferenceMicros(rates aicapability.OfficialModelRates, input, output int) int64 {
	return (int64(input)*rates.InputText + int64(output)*rates.OutputText + 999_999) / 1_000_000
}

func (s *PlatformChannels) BailianVerification(ctx context.Context, connection string, shortTask bool) (BailianVerificationView, error) {
	meta, err := s.bailianVerificationMetadata(ctx, connection)
	if err != nil {
		return BailianVerificationView{}, err
	}
	_, mode := verificationScope(meta, shortTask)
	return s.readBailianVerification(ctx, meta, mode)
}

func (s *PlatformChannels) BailianProductPlanningVerification(ctx context.Context, connection string) (BailianVerificationView, error) {
	meta, err := s.bailianVerificationMetadata(ctx, connection)
	if err != nil {
		return BailianVerificationView{}, err
	}
	return s.readBailianVerification(ctx, meta, d.BailianProductPlanningVerificationMode)
}

func verificationScope(meta credential.Metadata, shortTask bool) (d.Scope, string) {
	if shortTask {
		return d.BailianShortTaskVerificationScope(meta.ConnectionID, meta.Reference), d.BailianShortTaskVerificationMode
	}
	return d.BailianVerificationScope(meta.ConnectionID, meta.Reference), ""
}

func successfulPilotProbe(sample *d.BailianVerificationSample) bool {
	return sample != nil && sample.Sent && sample.Passed && sample.UsageKnown
}

func (s *PlatformChannels) matchingBailianVerificationRevision(ctx context.Context, target bailianVerificationTarget, shortTask bool) (string, error) {
	key, mode := verificationScope(target.meta, shortTask)
	revision, err := s.Reader.Current(ctx, key)
	record := revision.Payload.BailianVerification
	if err != nil || revision.Scope != key || revision.ID == "" || record == nil || record.Status != "verified" || record.Mode != mode ||
		record.ConnectionID != target.meta.ConnectionID || record.CredentialReference != target.meta.Reference || record.EndpointDigest != target.meta.EndpointDigest ||
		record.Model != credential.BailianResponsesModel || record.PriceID != target.priceID || record.PriceVersion != target.tariff.PriceVersion ||
		!successfulPilotProbe(record.Normal) || !successfulPilotProbe(record.Capped) {
		return "", d.ErrNeedsConfiguration
	}
	return revision.ID, nil
}

func bailianProbeScope(meta credential.Metadata, mode string) d.Scope {
	if mode == d.BailianProductPlanningVerificationMode {
		return d.BailianProductPlanningVerificationScope(meta.ConnectionID, meta.Reference)
	}
	scope, _ := verificationScope(meta, mode == d.BailianShortTaskVerificationMode)
	return scope
}

func bailianProductPlanningSchemaDigest() string {
	digest := sha256.Sum256([]byte(aicapability.ProductPlanningTextFormat))
	return hex.EncodeToString(digest[:])
}

func (s *PlatformChannels) readBailianVerification(ctx context.Context, meta credential.Metadata, mode string) (BailianVerificationView, error) {
	scope := bailianProbeScope(meta, mode)
	rev, err := s.Reader.Current(ctx, scope)
	if errors.Is(err, d.ErrNotFound) {
		return BailianVerificationView{ConnectionID: meta.ConnectionID, Mode: mode, Status: "not-started"}, nil
	}
	if err != nil {
		return BailianVerificationView{}, err
	}
	record := rev.Payload.BailianVerification
	if rev.Scope != scope || record == nil || record.ConnectionID != meta.ConnectionID || record.CredentialReference != meta.Reference ||
		record.EndpointDigest != meta.EndpointDigest || record.Model != credential.BailianResponsesModel || record.Mode != mode {
		return BailianVerificationView{}, d.ErrUnavailable
	}
	return s.currentBailianVerificationView(ctx, meta, rev), nil
}

func (s *PlatformChannels) currentBailianVerificationView(ctx context.Context, meta credential.Metadata, rev d.Revision) BailianVerificationView {
	view := bailianVerificationView(rev)
	record := rev.Payload.BailianVerification
	if s.SharedBailianVerification != nil {
		if slot := sharedBailianSlot(record); slot != 0 {
			if record.SharedAttempt.Pending != nil {
				view.RecoveryAvailable = true
				view.VerificationRevision = rev.ID
			} else if target, err := s.bailianProbeTarget(ctx, meta.ConnectionID, record.Mode); err == nil &&
				sharedBailianTargetMatches(record, target) {
				view.Continuation = sharedBailianContinuation(slot)
				view.VerificationRevision = rev.ID
				view.Status = "checking"
			}
		}
	}
	if record.Mode != d.BailianProductPlanningVerificationMode || view.Status != "verified" || rev.ID == "" ||
		record.ProbeVersion != d.BailianProductPlanningProbeVersion || record.SchemaSHA256 != bailianProductPlanningSchemaDigest() ||
		!successfulPilotProbe(record.Normal) || record.Normal.RequestHash == "" || record.Capped != nil {
		return view
	}
	target, err := s.bailianProbeTarget(ctx, meta.ConnectionID, record.Mode)
	if err == nil && target.meta == meta && target.priceID == record.PriceID && target.tariff.PriceVersion == record.PriceVersion {
		view.Evidence = &BailianProductPlanningEvidence{Revision: rev.ID, ProbeVersion: record.ProbeVersion, SchemaSHA256: record.SchemaSHA256}
	}
	return view
}

func bailianVerificationView(rev d.Revision) BailianVerificationView {
	record := rev.Payload.BailianVerification
	status := record.Status
	if status == "checking" && time.Since(rev.PublishedAt) >= 30*time.Second {
		status = "unconfirmed"
	}
	usage := func(sample *d.BailianVerificationSample) *BailianVerificationUsage {
		if sample == nil || !sample.UsageKnown {
			return nil
		}
		return &BailianVerificationUsage{InputTokens: sample.InputTokens, OutputTokens: sample.OutputTokens, ReferenceCostMicros: sample.ReferenceCostMicros}
	}
	return BailianVerificationView{ConnectionID: record.ConnectionID, Mode: record.Mode, Status: status, CheckedAt: &rev.PublishedAt,
		Normal: usage(record.Normal), Capped: usage(record.Capped)}
}

func (s *PlatformChannels) VerifyBailian(ctx context.Context, connection, actor string, credentialRevision int64, shortTask bool, intent BailianVerificationIntent, authorize func(context.Context) bool) (BailianVerificationView, error) {
	probe := governed.VerifyBailianResponse
	if shortTask {
		probe = governed.VerifyBailianShortTaskResponse
	}
	return s.verifyBailian(ctx, connection, actor, credentialRevision, shortTask, intent, authorize, probe)
}

func (s *PlatformChannels) VerifyBailianProductPlanning(ctx context.Context, connection, actor string, credentialRevision int64, intent BailianVerificationIntent, authorize func(context.Context) bool) (BailianVerificationView, error) {
	return s.verifyBailianProductPlanning(ctx, connection, actor, credentialRevision, intent, authorize,
		func(active context.Context, endpoint, key string, _ bool, gate func(context.Context) error) governed.BailianVerificationObservation {
			return governed.VerifyBailianProductPlanningResponse(active, endpoint, key, gate)
		})
}

type bailianVerificationProbe func(context.Context, string, string, bool, func(context.Context) error) governed.BailianVerificationObservation

func (s *PlatformChannels) verifyBailian(ctx context.Context, connection, actor string, credentialRevision int64, shortTask bool, intent BailianVerificationIntent, authorize func(context.Context) bool, probe bailianVerificationProbe) (BailianVerificationView, error) {
	mode := ""
	if shortTask {
		mode = d.BailianShortTaskVerificationMode
	}
	return s.verifyBailianMode(ctx, connection, actor, credentialRevision, mode, intent, authorize, probe)
}

func (s *PlatformChannels) verifyBailianProductPlanning(ctx context.Context, connection, actor string, credentialRevision int64, intent BailianVerificationIntent, authorize func(context.Context) bool, probe bailianVerificationProbe) (BailianVerificationView, error) {
	return s.verifyBailianMode(ctx, connection, actor, credentialRevision, d.BailianProductPlanningVerificationMode, intent, authorize, probe)
}

func (s *PlatformChannels) verifyBailianMode(ctx context.Context, connection, actor string, credentialRevision int64, mode string, intent BailianVerificationIntent, authorize func(context.Context) bool, probe bailianVerificationProbe) (BailianVerificationView, error) {
	return s.verifyBailianModeAtReference(ctx, connection, actor, credentialRevision, mode, "", false, intent, authorize, probe)
}

func (s *PlatformChannels) verifyBailianModeAtReference(ctx context.Context, connection, actor string, credentialRevision int64, mode, reference string, generationV2 bool, intent BailianVerificationIntent, authorize func(context.Context) bool, probe bailianVerificationProbe) (BailianVerificationView, error) {
	if authorize == nil || !authorize(ctx) {
		return BailianVerificationView{}, ErrModelQueryForbidden
	}
	if !intent.valid() {
		return BailianVerificationView{}, d.ErrInvalid
	}
	if s.SharedBailianVerification != nil {
		return s.verifySharedBailian(ctx, connection, actor, credentialRevision, mode, reference, generationV2, intent, authorize)
	}
	if intent.Action != "start" {
		return BailianVerificationView{}, d.ErrConflict
	}
	if mode == d.BailianProductPlanningVerificationMode {
		meta, err := s.bailianVerificationMetadata(ctx, connection)
		if err != nil {
			return BailianVerificationView{}, err
		}
		if meta.Revision != credentialRevision {
			return BailianVerificationView{}, d.ErrConflict
		}
		if view, err := s.readBailianVerification(ctx, meta, mode); err != nil || view.Status != "not-started" {
			return view, err
		}
	}
	target, err := s.bailianProbeTarget(ctx, connection, mode)
	if err != nil {
		return BailianVerificationView{}, err
	}
	meta := target.meta
	if meta.Revision != credentialRevision {
		return BailianVerificationView{}, d.ErrConflict
	}
	sellerOperation, sellerVersion := d.BailianSellingPointsProbe(mode)
	scope := bailianProbeScope(meta, mode)
	followUp := false
	if sellerOperation != "" {
		scope = sellerVerificationScope(target, mode)
		if scope.Capability != reference && generationV2 && mode == d.BailianSellingPointsContentVerificationMode {
			sellerVersion = d.BailianSellingPointsContentFollowUpVersion
			scope = sellerVerificationVersionScope(target, sellerOperation, sellerVersion)
			followUp = true
		}
		if scope.Capability != reference {
			return BailianVerificationView{}, d.ErrConflict
		}
		if view, readErr := s.sellingPointsVerificationView(ctx, connection, mode, scope, &target, generationV2); readErr != nil || view.Status != "not-started" {
			return view, readErr
		}
		if probe == nil {
			probe = func(active context.Context, endpoint, key string, _ bool, gate func(context.Context) error) governed.BailianVerificationObservation {
				return governed.VerifyBailianSellingPointsResponse(active, endpoint, key, sellerOperation, followUp, gate)
			}
		}
	}
	secret, err := s.VerificationSecrets.Resolve(ctx, credential.PlatformOwner, connection, meta.Reference)
	if err != nil || secret.Metadata != meta || secret.APIKey == "" {
		return BailianVerificationView{}, d.ErrConflict
	}
	claim := d.BailianVerification{Mode: mode, ConnectionID: connection, CredentialReference: meta.Reference, EndpointDigest: meta.EndpointDigest,
		Model: credential.BailianResponsesModel, PriceID: target.priceID, PriceVersion: target.tariff.PriceVersion, Status: "checking"}
	if mode == d.BailianProductPlanningVerificationMode {
		claim.ProbeVersion = d.BailianProductPlanningProbeVersion
		claim.SchemaSHA256 = bailianProductPlanningSchemaDigest()
	} else if sellerOperation != "" {
		claim.ProbeVersion, claim.SchemaSHA256 = sellerVersion, sellerVerificationSchemaDigest(sellerOperation)
	}
	if followUp {
		if !authorize(ctx) {
			return BailianVerificationView{}, ErrModelQueryForbidden
		}
		fresh, readErr := s.bailianSellingPointsTarget(ctx, connection)
		if readErr != nil || fresh != target {
			return BailianVerificationView{}, d.ErrConflict
		}
		previous, readErr := s.sellingPointsPreviousAttempt(ctx, fresh)
		if readErr != nil || previous == nil {
			return BailianVerificationView{}, d.ErrConflict
		}
	}
	// Only the caller with an acknowledged, newly committed fingerprint can dispatch.
	// Read an existing attempt on conflicts, including a concurrent administrator's attempt.
	fingerprint := uuid.NewString()
	start, err := s.Writer.Publish(ctx, d.Command{Scope: scope, ActorID: actor, Key: "start", Fingerprint: fingerprint,
		Input: d.Input{ExpectedRevision: d.NoRevision}}, func(d.CredentialReader, string) (d.Payload, error) {
		return d.Payload{BailianVerification: &claim}, nil
	})
	if errors.Is(err, d.ErrConflict) {
		if sellerOperation != "" {
			return s.sellingPointsVerificationView(ctx, connection, mode, scope, nil, generationV2)
		}
		return s.readBailianVerification(ctx, meta, mode)
	}
	if err != nil || start.Fingerprint != fingerprint {
		return BailianVerificationView{}, d.ErrOutcomeUnknown
	}
	activeRevision := start.ID
	gate := func(sendCtx context.Context) error {
		if sendCtx.Err() != nil || !authorize(sendCtx) {
			return ErrModelQueryForbidden
		}
		fresh, readErr := s.bailianProbeTarget(sendCtx, connection, mode)
		if readErr != nil || fresh != target {
			return d.ErrConflict
		}
		if followUp {
			previous, readErr := s.sellingPointsPreviousAttempt(sendCtx, fresh)
			if readErr != nil || previous == nil {
				return d.ErrConflict
			}
		}
		active, readErr := s.Reader.Current(sendCtx, scope)
		if readErr != nil || active.ID != activeRevision {
			return d.ErrConflict
		}
		return sendCtx.Err()
	}
	persist := func(key string, fact d.BailianVerification) (d.Revision, error) {
		writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		return s.Writer.Publish(writeCtx, d.Command{Scope: scope, ActorID: actor, Key: key, Fingerprint: start.ID,
			Input: d.Input{ExpectedRevision: activeRevision}}, func(d.CredentialReader, string) (d.Payload, error) {
			return d.Payload{BailianVerification: &fact}, nil
		})
	}
	callCtx, cancel := context.WithTimeout(ctx, 22*time.Second)
	defer cancel()
	normal := probe(callCtx, meta.BaseURL, secret.APIKey, false, gate)
	claim.Normal = bailianSample(normal, target.tariff.Rates)
	claim.Status = bailianSampleStatus(normal)
	if normal.Passed && mode != d.BailianProductPlanningVerificationMode && sellerOperation == "" {
		// Keep the trusted first result durable before offering the second send.
		claim.Status = "checking"
		progress, err := persist("normal", claim)
		if err != nil {
			return BailianVerificationView{}, d.ErrOutcomeUnknown
		}
		activeRevision = progress.ID
		capped := probe(callCtx, meta.BaseURL, secret.APIKey, true, gate)
		claim.Capped = bailianSample(capped, target.tariff.Rates)
		claim.Status = bailianSampleStatus(capped)
	}
	result, err := persist("finish", claim)
	if err != nil {
		return BailianVerificationView{}, d.ErrOutcomeUnknown
	}
	if !authorize(ctx) {
		return BailianVerificationView{}, ErrModelQueryForbidden
	}
	current, err := s.bailianVerificationMetadata(ctx, connection)
	if err != nil || current != meta {
		return BailianVerificationView{}, d.ErrConflict
	}
	if sellerOperation != "" {
		return s.sellingPointsVerificationView(ctx, connection, mode, scope, nil, generationV2)
	}
	return s.currentBailianVerificationView(ctx, meta, result), nil
}

func bailianSampleStatus(sample governed.BailianVerificationObservation) string {
	if sample.Passed {
		return "verified"
	}
	if sample.Sent && !sample.UsageKnown {
		return "unconfirmed"
	}
	return "not-verified"
}

func bailianSample(sample governed.BailianVerificationObservation, rates aicapability.OfficialModelRates) *d.BailianVerificationSample {
	result := &d.BailianVerificationSample{Sent: sample.Sent, Passed: sample.Passed, UsageKnown: sample.UsageKnown,
		InputTokens: sample.InputTokens, OutputTokens: sample.OutputTokens}
	if sample.RequestID != "" {
		digest := sha256.Sum256([]byte(sample.RequestID))
		result.RequestHash = hex.EncodeToString(digest[:])
	}
	if sample.UsageKnown {
		result.ReferenceCostMicros = bailianReferenceMicros(rates, sample.InputTokens, sample.OutputTokens)
	}
	return result
}
