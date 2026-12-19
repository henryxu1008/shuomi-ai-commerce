package aicapability

import (
	"encoding/hex"
	"net/url"
	"regexp"
	"time"
)

// This is a platform-maintenance diagnostic, not a customer activation, quote,
// point debit or any of the existing Bailian verification modes.
const (
	OpenAITextProbeVersion                = "openai-platform-responses-text-v1"
	OpenAIPlainChatVerificationPurpose    = "ordinary-chat"
	OpenAIPlainChatVerificationVersion    = "openai-platform-ordinary-chat-v1"
	OpenAIFixedMiniDiagnosticPurpose      = "fixed-mini-text"
	OpenAIFixedMiniDiagnosticVersion      = "openai-platform-fixed-mini-chat-completions-v1"
	OpenAIFixedMiniResponsesVersion       = "openai-platform-fixed-mini-responses-v2"
	OpenAIFixedMiniDiagnosticModel        = SingleImageMiniModel
	OpenAITextProbeAccount                = "openai-platform-text-probe-conservative-payer-v1"
	OpenAITextProbeMaximumInput           = 128
	OpenAITextProbeMaximumOutput          = 32
	OpenAITextProbeMaximumBudgetUSDMicros = 100_000
)

type OpenAITextProbePrice struct {
	Reference       string    `json:"reference"`
	Version         string    `json:"version"`
	Model           string    `json:"model"`
	ServiceTier     string    `json:"serviceTier"`
	Source          string    `json:"source"`
	ValidFrom       time.Time `json:"validFrom"`
	ValidUntil      time.Time `json:"validUntil"`
	InputUSDMicros  int64     `json:"inputUsdMicrosPerMillion"`
	OutputUSDMicros int64     `json:"outputUsdMicrosPerMillion"`
}

func (p OpenAITextProbePrice) Valid() bool {
	u, err := url.Parse(p.Source)
	// The official Mini page lists the fixed snapshot under the family URL.
	// Keep this exact pairing separate from the full reviewed-price comparison.
	miniPage := p.Model == OpenAIFixedMiniDiagnosticModel && p.Source == "https://developers.openai.com/api/docs/models/gpt-5.4-mini"
	return err == nil && u.Scheme == "https" && u.Host == "developers.openai.com" && u.User == nil &&
		u.RawQuery == "" && u.Fragment == "" && (u.Path == "/api/docs/pricing" || u.Path == "/api/docs/models/"+p.Model || miniPage) &&
		validTextFact(p.Reference, 128) && validTextFact(p.Version, 128) && ValidRegisteredPlainChatModel(p.Model) &&
		p.ServiceTier == "default" && !p.ValidFrom.IsZero() && p.ValidUntil.After(p.ValidFrom) &&
		p.InputUSDMicros > 0 && p.OutputUSDMicros > 0 && p.InputUSDMicros <= 1_000_000_000_000 && p.OutputUSDMicros <= 1_000_000_000_000
}

func (p OpenAITextProbePrice) Active(now time.Time) bool {
	return p.Valid() && !now.Before(p.ValidFrom) && now.Before(p.ValidUntil)
}

// Cost uses full uncached input and all output, including reasoning. It is a
// frozen supplier reference, never an invoice or an enterprise price.
func (p OpenAITextProbePrice) Cost(input, output int64) (int64, bool) {
	if !p.Valid() || input < 0 || input > OpenAITextProbeMaximumInput || output < 0 || output > OpenAITextProbeMaximumOutput {
		return 0, false
	}
	return (input*p.InputUSDMicros + output*p.OutputUSDMicros + 999_999) / 1_000_000, true
}

type OpenAIFixedMiniReceipt struct {
	PriceFenceVersion    string    `json:"priceFenceVersion,omitempty"`
	InputCount           int64     `json:"inputCount,omitempty"`
	CountFailure         string    `json:"countFailure,omitempty"`
	RequestKey           string    `json:"requestKey"`
	Project              string    `json:"project"`
	RegistrationRevision int64     `json:"registrationRevision"`
	OfferID              string    `json:"offerId"`
	Expires              time.Time `json:"expires"`
}

func ValidOpenAIFixedMiniRequestKey(v string) bool {
	// Preserve the original receipt format: lowercase canonical UUID with
	// version 4, without changing the accepted variant nibble.
	if len(v) != 36 || v[14] != '4' {
		return false
	}
	for i := 0; i < len(v); i++ {
		c := v[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
				return false
			}
		}
	}
	return true
}
func OpenAIFixedMiniInvocationID(connection string) string {
	return ScopedCommandID("oaip-", OpenAIFixedMiniDiagnosticVersion, connection, OpenAIFixedMiniDiagnosticModel, "one")
}

// OpenAIFixedMiniReference retains the historical reference identity even when
// the protocol changes, so an original-key receipt is never a new attempt.
func OpenAIFixedMiniReference(connection, credentialReference, endpointDigest, modelRevision string) string {
	return ScopedCommandID("oaip-ref-", OpenAIFixedMiniDiagnosticVersion, connection, credentialReference, endpointDigest+":"+modelRevision)
}

const OpenAIResponsesConfirmationVersion = "responses-original-confirmation-v1"
const OpenAIResponsesConfirmationWindow = 2 * time.Minute

var openAIResponsesRequestKey = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func ValidOpenAIResponsesRequestKey(key string) bool {
	return openAIResponsesRequestKey.MatchString(key)
}

// The existing invocation binds the owner, connection, credential, model,
// wire and provider. Confirmation adds original operator intent to that row;
// it is written in the same payer transaction, not in another command table.
type OpenAIResponsesProbeConfirmation struct {
	Version              string    `json:"version"`
	RequestKey           string    `json:"requestKey"`
	Project              string    `json:"project"`
	RegistrationRevision int64     `json:"registrationRevision"`
	OfferID              string    `json:"offerId"`
	Expires              time.Time `json:"expires"`
}

type OpenAITextProbeEvidence struct {
	Confirmation       *OpenAIResponsesProbeConfirmation `json:"confirmation,omitempty"`
	Mini               *OpenAIFixedMiniReceipt           `json:"mini,omitempty"`
	Purpose            string                            `json:"purpose,omitempty"`
	PriceHead          string                            `json:"priceHead,omitempty"`
	GrantVersion       string                            `json:"grantVersion"`
	GrantFingerprint   string                            `json:"grantFingerprint"`
	CredentialRevision int64                             `json:"credentialRevision"`
	ModelRevision      string                            `json:"modelRevision"`
	BoundsProofVersion string                            `json:"boundsProofVersion"`
	WireSHA            string                            `json:"wireSha"`
	Price              OpenAITextProbePrice              `json:"price"`
	WorstCaseUSDMicros int64                             `json:"worstCaseUsdMicros"`
}

func OpenAITextProbeReference(connection, credentialReference, endpointDigest, model, modelRevision string) string {
	return ScopedCommandID("oaip-ref-", OpenAITextProbeVersion, connection,
		ScopedCommandID("", "openai-probe-target", endpointDigest, credentialReference, model), modelRevision)
}

// The ordinary Chat proof cannot reuse the Responses reference or receipt.
func OpenAIPlatformVerificationReference(purpose, connection, credentialReference, endpointDigest, model, modelRevision string) string {
	if purpose == "" {
		return OpenAITextProbeReference(connection, credentialReference, endpointDigest, model, modelRevision)
	}
	if purpose != OpenAIPlainChatVerificationPurpose {
		return ""
	}
	return ScopedCommandID("oaip-ref-", OpenAIPlainChatVerificationVersion, connection,
		ScopedCommandID("", "openai-probe-target", endpointDigest, credentialReference, model), modelRevision)
}

func OpenAITextProbeInvocationID(reference string) string {
	return ScopedCommandID("oaip-", OpenAITextProbeVersion, reference, "one", "standard-responses")
}

// MiniProbeReview is server-owned, never populated from configuration. A paid
// fixed Mini attempt requires independently reviewed framing AND tariff.
type MiniProbeReview func(wireSHA, proof string, input, output int64) (OpenAITextProbePrice, bool)

type OpenAITextProbeBudgetPolicy struct {
	FixedMiniPriceFenceV2        *FixedMiniPriceFenceV2Seal                                                                   `json:"-"`
	RequireResponsesConfirmation bool                                                                                         `json:"-"`
	MiniWireApproved             func(connection, version string, evidence OpenAITextProbeEvidence, input, output int64) bool `json:"-"`
	MiniReview                   MiniProbeReview                                                                              `json:"-"`
	Bounds                       OpenAITextProbeBounds                                                                        `json:"-"`
	GrantVersion                 string
	GrantFingerprint             string
	ValidFrom                    time.Time
	ValidUntil                   time.Time
	LimitUSD                     int64
}

func ValidOpenAITextProbeGrantFingerprint(v string) bool {
	b, err := hex.DecodeString(v)
	return err == nil && len(b) == 32 && hex.EncodeToString(b) == v
}

func (p OpenAITextProbeBudgetPolicy) Active(now time.Time) bool {
	return validTextFact(p.GrantVersion, 128) && ValidOpenAITextProbeGrantFingerprint(p.GrantFingerprint) && !p.ValidFrom.IsZero() && p.ValidUntil.After(p.ValidFrom) &&
		!now.Before(p.ValidFrom) && now.Before(p.ValidUntil) && p.LimitUSD > 0 && p.LimitUSD <= OpenAITextProbeMaximumBudgetUSDMicros
}
