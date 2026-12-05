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

type BailianVerificationView struct {
	ConnectionID string                    `json:"connectionId"`
	Mode         string                    `json:"mode,omitempty"`
	Status       string                    `json:"status"`
	Normal       *BailianVerificationUsage `json:"normal,omitempty"`
	Capped       *BailianVerificationUsage `json:"capped,omitempty"`
	CheckedAt    *time.Time                `json:"checkedAt,omitempty"`
}

type BailianVerificationUsage struct {
	InputTokens         int   `json:"inputTokens"`
	OutputTokens        int   `json:"outputTokens"`
	ReferenceCostMicros int64 `json:"referenceCostMicros"`
}

type bailianVerificationTarget struct {
	meta                   credential.Metadata
	draftRevision, priceID string
	tariff                 aicapability.OfficialModelTariff
}

func (s *PlatformChannels) CanVerifyBailian() bool {
	return s != nil && s.BailianResponsesRegistration && s.VerificationSecrets != nil
}

func (s *PlatformChannels) bailianVerificationMetadata(ctx context.Context, connection string) (credential.Metadata, error) {
	if !s.CanVerifyBailian() || !credential.IsRegisteredConnection(connection) {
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
	if err != nil || !slices.ContainsFunc(snapshot.Prices, func(price d.PublishedModelPrice) bool {
		return price.ID == priceID && price.Version == tariff.PriceVersion && price.PlatformConnectionID == connection &&
			price.Provider == "qwen" && price.Currency == "CNY" && price.Region == credential.BailianResponsesRegion &&
			price.ServiceType == "standard-sync" && price.Image == nil && price.UsageVersion == aicapability.ReferenceTextTotalsV1
	}) {
		return bailianVerificationTarget{}, d.ErrNeedsConfiguration
	}
	maximum := bailianReferenceMicros(tariff.Rates, governed.BailianVerificationInputBound, normalCap) +
		bailianReferenceMicros(tariff.Rates, governed.BailianVerificationInputBound, governed.BailianVerificationShortCap)
	if maximum > bailianVerificationCostLimitMicros {
		return bailianVerificationTarget{}, d.ErrNeedsConfiguration
	}
	return bailianVerificationTarget{meta: meta, draftRevision: rev, priceID: priceID, tariff: tariff}, nil
}

func bailianReferenceMicros(rates aicapability.OfficialModelRates, input, output int) int64 {
	return (int64(input)*rates.InputText + int64(output)*rates.OutputText + 999_999) / 1_000_000
}

func (s *PlatformChannels) BailianVerification(ctx context.Context, connection string, shortTask bool) (BailianVerificationView, error) {
	meta, err := s.bailianVerificationMetadata(ctx, connection)
	if err != nil {
		return BailianVerificationView{}, err
	}
	return s.readBailianVerification(ctx, meta, shortTask)
}

func verificationScope(meta credential.Metadata, shortTask bool) (d.Scope, string) {
	if shortTask {
		return d.BailianShortTaskVerificationScope(meta.ConnectionID, meta.Reference), d.BailianShortTaskVerificationMode
	}
	return d.BailianVerificationScope(meta.ConnectionID, meta.Reference), ""
}

func (s *PlatformChannels) readBailianVerification(ctx context.Context, meta credential.Metadata, shortTask bool) (BailianVerificationView, error) {
	scope, mode := verificationScope(meta, shortTask)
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
	return bailianVerificationView(rev), nil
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

func (s *PlatformChannels) VerifyBailian(ctx context.Context, connection, actor string, credentialRevision int64, shortTask bool, authorize func(context.Context) bool) (BailianVerificationView, error) {
	probe := governed.VerifyBailianResponse
	if shortTask {
		probe = governed.VerifyBailianShortTaskResponse
	}
	return s.verifyBailian(ctx, connection, actor, credentialRevision, shortTask, authorize, probe)
}

type bailianVerificationProbe func(context.Context, string, string, bool, func(context.Context) error) governed.BailianVerificationObservation

func (s *PlatformChannels) verifyBailian(ctx context.Context, connection, actor string, credentialRevision int64, shortTask bool, authorize func(context.Context) bool, probe bailianVerificationProbe) (BailianVerificationView, error) {
	if authorize == nil || !authorize(ctx) {
		return BailianVerificationView{}, ErrModelQueryForbidden
	}
	normalCap := governed.BailianVerificationNormalCap
	if shortTask {
		normalCap = governed.BailianShortTaskNormalCap
	}
	target, err := s.bailianVerificationTarget(ctx, connection, normalCap)
	if err != nil {
		return BailianVerificationView{}, err
	}
	meta := target.meta
	if meta.Revision != credentialRevision {
		return BailianVerificationView{}, d.ErrConflict
	}
	secret, err := s.VerificationSecrets.Resolve(ctx, credential.PlatformOwner, connection, meta.Reference)
	if err != nil || secret.Metadata != meta || secret.APIKey == "" {
		return BailianVerificationView{}, d.ErrConflict
	}
	scope, mode := verificationScope(meta, shortTask)
	claim := d.BailianVerification{Mode: mode, ConnectionID: connection, CredentialReference: meta.Reference, EndpointDigest: meta.EndpointDigest,
		Model: credential.BailianResponsesModel, PriceID: target.priceID, PriceVersion: target.tariff.PriceVersion, Status: "checking"}
	// Only the caller with an acknowledged, newly committed fingerprint can dispatch.
	// Read an existing attempt on conflicts, including a concurrent administrator's attempt.
	fingerprint := uuid.NewString()
	start, err := s.Writer.Publish(ctx, d.Command{Scope: scope, ActorID: actor, Key: "start", Fingerprint: fingerprint,
		Input: d.Input{ExpectedRevision: d.NoRevision}}, func(d.CredentialReader, string) (d.Payload, error) {
		return d.Payload{BailianVerification: &claim}, nil
	})
	if errors.Is(err, d.ErrConflict) {
		return s.readBailianVerification(ctx, meta, shortTask)
	}
	if err != nil || start.Fingerprint != fingerprint {
		return BailianVerificationView{}, d.ErrOutcomeUnknown
	}
	activeRevision := start.ID
	gate := func(sendCtx context.Context) error {
		if sendCtx.Err() != nil || !authorize(sendCtx) {
			return ErrModelQueryForbidden
		}
		fresh, readErr := s.bailianVerificationTarget(sendCtx, connection, normalCap)
		if readErr != nil || fresh != target {
			return d.ErrConflict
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
	if normal.Passed {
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
	return bailianVerificationView(result), nil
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
