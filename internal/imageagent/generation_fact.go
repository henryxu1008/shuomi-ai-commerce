package imageagent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"net/url"
	"strings"
	"time"
)

const ImageGenerationDirectSettlementV1 = "actual-image-usage-v1"

// GenerationIntent belongs to the existing V3 attempt, not to a second job.
// No mutable URL, secret, balance or browser-selected month is stored here.
type GenerationIntent struct {
	PlatformTrial               bool `json:",omitempty"`
	Billing                     ImageBilling
	Identity                    SlotExternalEffectIdentity
	MemberID                    string
	CatalogHash                 string
	SourceDigest                string
	PromptVersion               string
	RouteReference              string
	CredentialReference         string
	ConfigurationVersion        string
	Provider                    string
	Model                       string
	Protocol                    string
	Resolution                  string
	Quality                     string
	PriceVersion                string
	Points                      int64 "json:\",string\""
	LimitVersion                int64
	MonthStart                  time.Time
	InputProtocol               string                        `json:",omitempty"`
	InputDigest                 string                        `json:",omitempty"`
	BillingMode                 aicapability.ModelBillingMode `json:",omitempty"`
	ConnectionID                string                        `json:",omitempty"`
	ConfiguredMaximumReferences int                           `json:",omitempty"`
	SettlementVersion           string                        `json:",omitempty"`
	// Existing automatic task grants identify the supplier protocol, work
	// queue and authority. Freeze the hold requirement at the slot, so a
	// previously dispatched slot never acquires a second settlement path.
	ReserveBeforeSend bool `json:",omitempty"`
}

type GenerationReservationReceipt struct {
	UnitVersion    string
	IntentID       string
	Fingerprint    string
	OrganizationID string
	MemberID       string
	OperationID    string
	ReservationID  string
	ResourceType   string
	Points         int64 "json:\",string\""
	PriceVersion   string
	LimitVersion   int64
	MonthStart     time.Time
}

type GenerationSuccess struct {
	BillableUsage aicapability.BillableModelUsage
	ResponseID    string
	RequestID     string
	ResultDigest  string
	// Worker-only locator. Never expose GenerationSuccess in a public DTO.
	ResultURL          string
	ResultUnavailable  string
	ResultLocatorKind  string `json:",omitempty"`
	UsageKnown         bool
	InputTokens        int64
	OutputTokens       int64
	TotalTokens        int64
	ProviderImageCount int64 `json:",omitempty"`
}

type GenerationState string

const (
	GenerationPrepared        GenerationState = "prepared"
	GenerationDispatchStarted GenerationState = "dispatch_started"
	GenerationUnknown         GenerationState = "unknown"
	GenerationNoEffect        GenerationState = "no_generation"
	GenerationSucceeded       GenerationState = "provider_succeeded"
	GenerationSupplierFailed  GenerationState = "supplier_failed"
)

type GenerationFact struct {
	Version     int
	Intent      GenerationIntent
	IntentID    string
	Fingerprint string
	State       GenerationState
	Reservation GenerationReservationReceipt
	Success     GenerationSuccess
	Settlement  GenerationSettlementReceipt
	// An optional diagnostic on the original no-send fact, separate from the settlement proof.
	NoEffectReason string `json:",omitempty"`
	// An over-reserve observation is not success or a settlement proof. The
	// original fact retains it to stop new sends on this exact frozen binding.
	ObservedOverage GenerationSuccess `json:",omitzero"`
	// Recorded on the existing fact to find stopped accounts without replaying
	// every historic charge. Always derived from the frozen tariff and success.
	OpenAIImageOverage bool                   `json:",omitempty"`
	ProviderTask       GenerationProviderTask `json:",omitzero"`
	// Separate from the immutable supplier receipt. An unusable artifact
	// does not change the number of images the supplier confirmed.
	ProviderOutputInvalid bool `json:",omitempty"`
}

type GenerationSettlementReceipt struct {
	UnitVersion                                                           string
	ReservedMicropoints                                                   int64 "json:\",string\""
	IntentID, Fingerprint, OperationID, ReservationID, State, ProofDigest string
	Points                                                                int64  "json:\",string\""
	SettlementVersion                                                     string `json:",omitempty"`
	ActualMicropoints                                                     int64  `json:",string,omitempty"`
}

type GenerationFactRepository interface {
	PrepareGenerationIntent(context.Context, GenerationIntent) (GenerationFact, error)
	ReadGenerationFact(context.Context, SlotExternalEffectIdentity) (GenerationFact, error)
	BindGenerationReservation(context.Context, GenerationIntent, GenerationReservationReceipt) (GenerationFact, error)
	BeginGenerationDispatch(context.Context, GenerationIntent) (GenerationFact, bool, error)
	RecordGenerationNoEffect(context.Context, GenerationIntent, string) (GenerationFact, error)
	MarkGenerationUnknown(context.Context, GenerationIntent) (GenerationFact, error)
	RecordGenerationSuccess(context.Context, GenerationIntent, GenerationSuccess) (GenerationFact, error)
	BindGenerationSettlement(context.Context, GenerationIntent, GenerationSettlementReceipt) (GenerationFact, error)
}

type GenerationResources interface {
	ReserveImageGeneration(context.Context, SlotExternalEffectIdentity) (GenerationReservationReceipt, error)
	FinalizeImageGeneration(context.Context, SlotExternalEffectIdentity) (GenerationSettlementReceipt, error)
}

func NewGenerationFact(intent GenerationIntent) (GenerationFact, error) {
	for _, value := range []string{intent.Identity.TenantID, intent.Identity.OwnerUserID, intent.Identity.RunID, intent.Identity.SlotID, intent.MemberID, intent.PromptVersion, intent.RouteReference, intent.CredentialReference, intent.ConfigurationVersion} {
		if strings.TrimSpace(value) != value || value == "" || len(value) > 192 {
			return GenerationFact{}, ErrValidation
		}
	}
	if intent.Identity.PlanRevision <= 0 || intent.Identity.Attempt <= 0 ||
		!validGenerationCatalogHash(intent.CatalogHash) || !generationDigest(intent.SourceDigest) ||
		intent.Resolution != "1024x1024" {
		return GenerationFact{}, ErrValidation
	}
	if intent.PlatformTrial && (!intent.UsesPlatformGRSaiProductImage() || intent.Identity.Attempt != 1) {
		return GenerationFact{}, ErrValidation
	}
	if (intent.SettlementVersion != "" || intent.ReserveBeforeSend) && (!intent.UsesDirectSettlement() || !intent.UsesPlatformGRSaiProductImage() || intent.PlatformTrial) {
		return GenerationFact{}, ErrValidation
	}
	if intent.imageQuote().UsesAbilityImage() {
		if !intent.validAbilityIntent() {
			return GenerationFact{}, ErrValidation
		}
		return GenerationFact{Version: 7, Intent: intent, IntentID: generationHash(intent.Identity), Fingerprint: generationHash(intent), State: GenerationPrepared}, nil
	}
	if intent.Billing.OfficialTariff.UsageVersion == aicapability.OpenAIImageTokensV1 || intent.Billing.OfficialTariff.IsPresetImage() {
		return GenerationFact{}, ErrValidation
	}
	if intent.UsesProviderUsage() {
		if !intent.validProviderUsage() {
			return GenerationFact{}, ErrValidation
		}
		version := 4
		if intent.UsesOwnedFlare() {
			version = 6
		}
		return GenerationFact{Version: version, Intent: intent, IntentID: generationHash(intent.Identity), Fingerprint: generationHash(intent), State: GenerationPrepared}, nil
	}
	if intent.PromptVersion == galleryMarksPromptV1 {
		// Only the provider-usage route supports verified Chat galleries.
		return GenerationFact{}, ErrValidation
	}
	if intent.UsesPlatformGRSaiProductImage() {
		if !intent.imageQuote().Valid() || intent.LimitVersion <= 0 || !validGenerationMonth(intent.MonthStart) ||
			intent.InputProtocol != ImageSetSchema || !generationDigest(intent.InputDigest) ||
			!validImageSetPromptVersion(intent.PromptVersion) {
			return GenerationFact{}, ErrValidation
		}
		return GenerationFact{Version: 5, Intent: intent, IntentID: generationHash(intent.Identity), Fingerprint: generationHash(intent), State: GenerationPrepared}, nil
	}
	if intent.BillingMode != "" || intent.ConnectionID != "" || intent.ConfiguredMaximumReferences != 0 || strings.TrimSpace(intent.PriceVersion) != intent.PriceVersion || intent.PriceVersion == "" || len(intent.PriceVersion) > 192 ||
		!validImageBilling(intent.Billing, intent.Model, intent.PriceVersion, intent.Points) || intent.Points <= 0 || intent.LimitVersion <= 0 ||
		!validGenerationRoute(intent.Provider, intent.Model, intent.Protocol) || intent.Quality != GenerationRouteQuality(intent.Provider, intent.Model, intent.Protocol) ||
		!validGenerationMonth(intent.MonthStart) {
		return GenerationFact{}, ErrValidation
	}
	version := 1
	if intent.InputProtocol != "" || intent.InputDigest != "" {
		if !generationDigest(intent.InputDigest) {
			return GenerationFact{}, ErrValidation
		}
		switch intent.InputProtocol {
		case ImageSetSchema:
			if intent.PromptVersion == ArtworkSchema {
				return GenerationFact{}, ErrValidation
			}
			version = 2
		case ArtworkSchema:
			catalog, err := NormalizeAssetCatalog(AssetCatalog{})
			if err != nil || intent.CatalogHash != catalog.Manifest.Hash || intent.SourceDigest != intent.InputDigest || intent.PromptVersion != ArtworkSchema {
				return GenerationFact{}, ErrValidation
			}
			version = 3
		default:
			return GenerationFact{}, ErrValidation
		}
	} else if intent.PromptVersion == ArtworkSchema {
		return GenerationFact{}, ErrValidation
	}
	return GenerationFact{Version: version, Intent: intent, IntentID: generationHash(intent.Identity), Fingerprint: generationHash(intent), State: GenerationPrepared}, nil
}
func validGenerationMonth(month time.Time) bool {
	return !month.IsZero() && month == time.Date(month.UTC().Year(), month.UTC().Month(), 1, 0, 0, 0, 0, time.UTC)
}

func (f GenerationFact) BindReservation(receipt GenerationReservationReceipt) (GenerationFact, error) {
	if err := f.Validate(); err != nil {
		return f, err
	}
	if f.Intent.UsesProviderUsage() || f.Intent.IsUnreservedDirectSettlement() || !f.matchesReceipt(receipt) {
		return f, ErrRevisionConflict
	}
	if f.Reservation.ReservationID != "" {
		if f.Reservation != receipt {
			return f, ErrRevisionConflict
		}
		return f, nil
	}
	if f.State != GenerationPrepared {
		return f, ErrRevisionConflict
	}
	f.Reservation = receipt
	return f, nil
}
func (f GenerationFact) BeginDispatch() (GenerationFact, bool, error) {
	if err := f.Validate(); err != nil {
		return f, false, err
	}
	if f.State != GenerationPrepared {
		return f, false, nil
	}
	if f.Reservation.ReservationID == "" && !f.Intent.UsesProviderUsage() {
		return f, false, ErrRevisionConflict
	}
	f.State = GenerationDispatchStarted
	return f, true, nil
}
func (f GenerationFact) RecordNoGeneration(reason string) (GenerationFact, error) {
	if err := f.Validate(); err != nil {
		return f, err
	}
	if f.State == GenerationNoEffect {
		return f, nil
	}
	if f.State != GenerationPrepared {
		return f, ErrRevisionConflict
	}
	next := f
	next.State = GenerationNoEffect
	next.NoEffectReason = reason
	if !next.validNoEffectReason() {
		return f, ErrValidation
	}
	return next, nil
}
func (f GenerationFact) MarkUnknown() (GenerationFact, error) {
	if err := f.Validate(); err != nil {
		return f, err
	}
	if f.State == GenerationSucceeded || f.State == GenerationSupplierFailed {
		return f, nil
	}
	if f.State != GenerationDispatchStarted && f.State != GenerationUnknown {
		return f, ErrRevisionConflict
	}
	f.State = GenerationUnknown
	return f, nil
}

// Restricted usage mappings are admitted only by their own frozen tariff.
func (i GenerationIntent) acceptsImageMapping(version string) bool {
	switch version {
	case aicapability.OpenAIImageTokensV1, aicapability.PresetImageTokensV1, aicapability.PresetImageItemsV1:
		return i.Billing.OfficialTariff.UsageVersion == version
	}
	return true
}

func (f GenerationFact) RecordSuccess(success GenerationSuccess) (GenerationFact, error) {
	if err := f.Validate(); err != nil {
		return f, err
	}
	if f.Intent.UsesAsyncProductImage() {
		return f.recordProviderSuccess(success)
	}
	if f.Intent.imageQuote().UsesAbilityImage() && !f.Intent.validAbilityImageSuccess(success) ||
		!f.Intent.acceptsImageMapping(success.BillableUsage.MappingVersion) {
		return f, ErrValidation
	}
	if f.Intent.UsesOwnedFlare() {
		if !validOwnedFlareSuccess(success) {
			return f, ErrValidation
		}
	} else if success.ProviderImageCount != 0 {
		return f, ErrValidation
	}
	if !validGenerationSuccess(success) || !f.Intent.UsesOwnedFlare() && success.BillableUsage.MappingVersion == aicapability.ReferenceImagesTotalsV1 && !f.Intent.Billing.OfficialTariff.IsReferenceImageEstimate() {
		return f, ErrValidation
	}
	if f.ObservedOverage != (GenerationSuccess{}) {
		if f.ObservedOverage != success {
			return f, ErrRevisionConflict
		}
		return f, nil
	}
	if f.State == GenerationSucceeded {
		if f.Success != success {
			return f, ErrRevisionConflict
		}
		return f, nil
	}
	if f.State != GenerationDispatchStarted && f.State != GenerationUnknown {
		return f, ErrRevisionConflict
	}
	if f.Intent.Billing.OfficialTariff.IsReferenceImageEstimate() {
		actual, err := f.Intent.Billing.OfficialTariff.SettlementMicropoints(success.BillableUsage)
		if err != nil {
			return f, ErrValidation
		}
		if actual > f.Intent.Points {
			f.State, f.ObservedOverage = GenerationUnknown, success
			return f, nil
		}
	}
	f.State = GenerationSucceeded
	f.Success = success
	over, err := f.openAIImageOverage()
	if err != nil {
		return GenerationFact{}, err
	}
	f.OpenAIImageOverage = over
	return f, nil
}

func (f GenerationFact) Validate() error {
	base, err := NewGenerationFact(f.Intent)
	if err != nil || f.Version != base.Version || f.IntentID != base.IntentID || f.Fingerprint != base.Fingerprint || !f.validNoEffectReason() {
		return ErrValidation
	}
	if over, err := f.openAIImageOverage(); err != nil || over != f.OpenAIImageOverage {
		return ErrValidation
	}
	if f.Intent.UsesAsyncProductImage() {
		return f.validateAsyncProductImage()
	}
	ability := f.Intent.imageQuote().UsesAbilityImage()
	if ability && f.State == GenerationSucceeded && !f.Intent.validAbilityImageSuccess(f.Success) ||
		!f.Intent.acceptsImageMapping(f.Success.BillableUsage.MappingVersion) {
		return ErrValidation
	}
	if f.Intent.UsesOwnedFlare() || ability && f.Intent.UsesProviderUsage() {
		if f.ProviderTask != (GenerationProviderTask{}) || f.ProviderOutputInvalid || f.Reservation != (GenerationReservationReceipt{}) || f.Settlement != (GenerationSettlementReceipt{}) || f.ObservedOverage != (GenerationSuccess{}) {
			return ErrValidation
		}
		switch f.State {
		case GenerationPrepared, GenerationNoEffect, GenerationDispatchStarted, GenerationUnknown:
			if f.Success != (GenerationSuccess{}) {
				return ErrValidation
			}
		case GenerationSucceeded:
			if !ability && !validOwnedFlareSuccess(f.Success) {
				return ErrValidation
			}
		default:
			return ErrValidation
		}
		return nil
	}
	if f.ProviderTask != (GenerationProviderTask{}) || f.ProviderOutputInvalid || f.Success.ProviderImageCount != 0 || f.ObservedOverage.ProviderImageCount != 0 {
		return ErrValidation
	}
	if f.Reservation != (GenerationReservationReceipt{}) && !f.matchesReceipt(f.Reservation) {
		return ErrValidation
	}
	switch f.State {
	case GenerationPrepared, GenerationNoEffect:
		if f.Success != (GenerationSuccess{}) {
			return ErrValidation
		}
	case GenerationDispatchStarted, GenerationUnknown:
		if f.Reservation.ReservationID == "" || f.Success != (GenerationSuccess{}) {
			return ErrValidation
		}
	case GenerationSucceeded:
		if f.Reservation.ReservationID == "" || !validGenerationSuccess(f.Success) || f.Success.BillableUsage.MappingVersion == aicapability.ReferenceImagesTotalsV1 && !f.Intent.Billing.OfficialTariff.IsReferenceImageEstimate() {
			return ErrValidation
		}
	default:
		return ErrValidation
	}
	if f.Settlement != (GenerationSettlementReceipt{}) && !f.matchesSettlement(f.Settlement) {
		return ErrValidation
	}
	if f.ObservedOverage != (GenerationSuccess{}) {
		if f.State != GenerationUnknown || !f.Intent.Billing.OfficialTariff.IsReferenceImageEstimate() || !validGenerationSuccess(f.ObservedOverage) {
			return ErrValidation
		}
		actual, err := f.Intent.Billing.OfficialTariff.SettlementMicropoints(f.ObservedOverage.BillableUsage)
		if err != nil || actual <= f.Intent.Points {
			return ErrValidation
		}
	}
	return nil
}

func (f GenerationFact) validNoEffectReason() bool {
	return f.NoEffectReason == "" || f.NoEffectReason == SlotPointsInsufficientCode && f.State == GenerationNoEffect &&
		!f.Intent.UsesProviderUsage() && f.Reservation == (GenerationReservationReceipt{})
}

func (f GenerationFact) BindSettlement(receipt GenerationSettlementReceipt) (GenerationFact, error) {
	if err := f.Validate(); err != nil {
		return f, err
	}
	if f.Intent.UsesProviderUsage() || !f.matchesSettlement(receipt) {
		return f, ErrRevisionConflict
	}
	if f.Settlement != (GenerationSettlementReceipt{}) && f.Settlement != receipt {
		return f, ErrRevisionConflict
	}
	f.Settlement = receipt
	return f, nil
}
func (f GenerationFact) TerminalProofDigest() string {
	if f.Intent.UsesAsyncProductImage() {
		return f.providerUsageProofDigest()
	}
	if f.State != GenerationSucceeded && f.State != GenerationNoEffect {
		return ""
	}
	return generationHash(struct {
		Fingerprint string
		State       GenerationState
		Success     GenerationSuccess
	}{f.Fingerprint, f.State, f.Success})
}
func (f GenerationFact) matchesSettlement(r GenerationSettlementReceipt) bool {
	if f.Intent.IsUnreservedDirectSettlement() {
		return f.matchesDirectSettlement(r)
	}
	if r.SettlementVersion != "" || r.ActualMicropoints != 0 {
		return false
	}
	if r.IntentID != f.IntentID || r.Fingerprint != f.Fingerprint || r.OperationID != "image-finalize:"+f.IntentID || r.ReservedMicropoints != f.Intent.Points || r.UnitVersion != aicapability.AIPointMicrounitV1 || r.ProofDigest == "" || r.ProofDigest != f.TerminalProofDigest() {
		return false
	}
	if f.State == GenerationSucceeded {
		actual, err := f.Intent.Billing.ActualMicropoints(f.Intent.Model, f.Success.BillableUsage)
		return err == nil && r.Points == actual && r.State == "committed" && r.ReservationID == f.Reservation.ReservationID
	}
	if !f.ReleasesReservationWithoutOutput() || r.Points != 0 {
		return false
	}
	if f.Reservation.ReservationID != "" {
		return r.State == "released" && r.ReservationID == f.Reservation.ReservationID
	}
	// A reserve may have committed after cancellation but before its binding.
	return (r.State == "no_reservation" && r.ReservationID == "") || (r.State == "released" && r.ReservationID != "" && strings.TrimSpace(r.ReservationID) == r.ReservationID && len(r.ReservationID) <= 128)
}

func (i GenerationIntent) UsesDirectSettlement() bool {
	return i.SettlementVersion == ImageGenerationDirectSettlementV1
}

// IsUnreservedDirectSettlement applies only to records created before
// automatic product images adopted the ordinary reservation transaction.
func (i GenerationIntent) IsUnreservedDirectSettlement() bool {
	return i.UsesDirectSettlement() && !i.ReserveBeforeSend
}

func (f GenerationFact) matchesDirectSettlement(r GenerationSettlementReceipt) bool {
	proof := f.TerminalProofDigest()
	if r.SettlementVersion != f.Intent.SettlementVersion || r.UnitVersion != aicapability.AIPointMicrounitV1 ||
		r.IntentID != f.IntentID || r.Fingerprint != f.Fingerprint || r.OperationID != "image-finalize:"+f.IntentID ||
		proof == "" || r.ProofDigest != proof || r.ReservationID != "" || r.ReservedMicropoints != 0 {
		return false
	}
	if f.State == GenerationSucceeded {
		actual, err := f.Intent.Billing.ActualMicropoints(f.Intent.Model, f.Success.BillableUsage)
		return err == nil && r.ActualMicropoints == actual && r.Points >= 0 && r.Points <= actual && r.State == "committed"
	}
	return f.ReleasesReservationWithoutOutput() && r.State == "no_charge" && r.Points == 0 && r.ActualMicropoints == 0
}

func (f GenerationFact) matchesReceipt(r GenerationReservationReceipt) bool {
	return r.UnitVersion == aicapability.AIPointMicrounitV1 && r.IntentID == f.IntentID && r.Fingerprint == f.Fingerprint && r.OrganizationID == f.Intent.Identity.TenantID && r.MemberID == f.Intent.MemberID &&
		r.OperationID == "image-reserve:"+f.IntentID && r.ReservationID != "" && strings.TrimSpace(r.ReservationID) == r.ReservationID && len(r.ReservationID) <= 128 &&
		r.ResourceType == "ai_point" && r.Points == f.Intent.Points && r.PriceVersion == f.Intent.PriceVersion && r.LimitVersion == f.Intent.LimitVersion && r.MonthStart == f.Intent.MonthStart
}

func validOwnedFlareSuccess(s GenerationSuccess) bool {
	var count int64
	if s.ResultLocatorKind == "artifact_bundle" {
		count = 1
	}
	return s.ProviderImageCount == count && s.ResultURL == "" && s.BillableUsage.MappingVersion == aicapability.ReferenceImagesTotalsV1 && validGenerationSuccess(s)
}

func validGenerationSuccess(s GenerationSuccess) bool {
	reference := s.BillableUsage.MappingVersion == aicapability.ReferenceImagesTotalsV1
	if reference {
		t := s.BillableUsage.ReferenceImageTotals
		if s.BillableUsage.Validate() != nil || !s.UsageKnown || t.Input != s.InputTokens || t.Output != s.OutputTokens || t.Total != s.TotalTokens {
			return false
		}
	}
	if !reference && s.BillableUsage.Complete && (s.BillableUsage.Validate() != nil || s.BillableUsage.MappingVersion != aicapability.PresetImageItemsV1 && s.BillableUsage.OutputImageItems == 0 && (!s.UsageKnown || s.BillableUsage.InputText+s.BillableUsage.InputImage != s.InputTokens || s.BillableUsage.OutputText+s.BillableUsage.OutputImage != s.OutputTokens)) {
		return false
	}
	if s.ResultLocatorKind != "" {
		if !reference && s.BillableUsage.MappingVersion != aicapability.OpenAIImageTokensV1 && s.BillableUsage.MappingVersion != aicapability.PresetImageTokensV1 && s.BillableUsage.MappingVersion != aicapability.PresetImageItemsV1 || s.ResultLocatorKind != "artifact_bundle" || s.ResultURL != "" || s.ResultUnavailable != "" {
			return false
		}
	} else if s.ResultURL != "" {
		if s.ResultUnavailable != "" || !validGenerationResultURL(s.ResultURL) {
			return false
		}
	} else if s.ResultUnavailable != "invalid_result" {
		return false
	}
	if s.ResponseID == "" || strings.TrimSpace(s.ResponseID) != s.ResponseID || len(s.ResponseID) > 192 || len(s.RequestID) > 192 || strings.TrimSpace(s.RequestID) != s.RequestID || !generationDigest(s.ResultDigest) {
		return false
	}
	if !s.UsageKnown {
		return s.InputTokens == 0 && s.OutputTokens == 0 && s.TotalTokens == 0
	}
	return s.InputTokens >= 0 && s.OutputTokens >= 0 && (s.TotalTokens > 0 || reference || s.BillableUsage.MappingVersion == aicapability.PresetImageItemsV1) && s.InputTokens <= s.TotalTokens && s.OutputTokens == s.TotalTokens-s.InputTokens
}

// Bound the original signed URL without rewriting its query. All actual GETs
// additionally use the public-image DNS/dial and download/decoding limits.
func validGenerationResultURL(raw string) bool {
	if len(raw) == 0 || len(raw) > 4096 || strings.ContainsAny(raw, "\r\n\x00") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Fragment != "" || u.Scheme != "https" {
		return false
	}
	validated, err := ValidateSafeImageURL(raw)
	return err == nil && validated == raw
}

func (s GenerationSuccess) WithResultLocator(raw, unavailable string) GenerationSuccess {
	s.ResultLocatorKind = ""
	s.ResultURL, s.ResultUnavailable = "", "invalid_result"
	if unavailable == "" && validGenerationResultURL(raw) {
		s.ResultURL, s.ResultUnavailable = raw, ""
	}
	return s
}

func generationDigest(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == sha256.Size && strings.ToLower(value) == value
}
func validGenerationCatalogHash(value string) bool {
	for _, prefix := range []string{"catalog-v1:", "catalog-v2:"} {
		if strings.HasPrefix(value, prefix) {
			return generationDigest(strings.TrimPrefix(value, prefix))
		}
	}
	return false
}
func generationHash(value any) string {
	encoded, _ := json.Marshal(value)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}
