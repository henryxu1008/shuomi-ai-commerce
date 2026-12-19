package routeconfig

import (
	"encoding/hex"
	"slices"
	"strings"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

// Only the service can attach observations. This metadata is deliberately
// absent from PlatformPricesInput, including for the manual editor.
type AutomaticTextPrice struct {
	PresetProtocol     string             `json:"presetProtocol,omitempty"`
	OpenAIProtocol     string             `json:"openAIProtocol,omitempty"`
	OpenAISnapshot     string             `json:"openAISnapshot,omitempty"`
	ConnectionID       string             `json:"connectionId"`
	Model              string             `json:"model"`
	CredentialRevision int64              `json:"credentialRevision,string"`
	ModelVersion       string             `json:"modelVersion"`
	SourceDigest       string             `json:"sourceDigest"`
	MaxInput           int64              `json:"maxInput"`
	PriceID            string             `json:"priceId,omitempty"`
	PriceVersion       string             `json:"priceVersion,omitempty"`
	Draft              *DraftTextEstimate `json:"draft,omitempty"`
}

// A draft has no price ID, channel publication or tariff. Resolve never
// looks at these observations.
type DraftTextEstimate struct {
	InputText      int64     `json:"inputText"`
	OutputText     int64     `json:"outputText"`
	Currency       string    `json:"currency"`
	VerifiedAt     time.Time `json:"verifiedAt"`
	EffectiveUntil time.Time `json:"effectiveUntil"`
}

func (a AutomaticTextPrice) matches(p PublishedModelPrice) bool {
	if profile, known := providerpreset.PlatformTextProfile(p.Channel); known || a.PresetProtocol != "" {
		return known && a.PresetProtocol == providerpreset.PresetTextPolicy && a.OpenAIProtocol == "" && a.OpenAISnapshot == "" &&
			a.Draft == nil && p.ID == a.PriceID && p.Version == a.PriceVersion && p.PlatformConnectionID == a.ConnectionID && p.Model == a.Model &&
			p.ServiceType == "standard-sync" && p.Image == nil && p.UsageVersion == ai.ReferenceTextTotalsV1 && p.Provider == profile.BillingService &&
			p.Currency == profile.Currency && p.Region == profile.Region && p.Rates == (ai.OfficialModelRates{InputText: p.Rates.InputText, OutputText: p.Rates.OutputText})
	}
	if a.OpenAIProtocol != "" {
		if a.OpenAIProtocol != ai.PlatformOpenAITextPolicy || a.Model == ai.OpenAIFixedMiniDiagnosticModel ||
			p.Channel != credential.OfficialOpenAIChannel || p.UsageVersion != "openai-text-v1" ||
			p.Rates != (ai.OfficialModelRates{InputText: p.Rates.InputText, OutputText: p.Rates.OutputText, CachedInputText: p.Rates.CachedInputText}) ||
			a.OpenAISnapshot != "" && (a.OpenAISnapshot == a.Model || !ai.ValidRegisteredPlatformTextModel(a.OpenAISnapshot) || ai.TextTestLimit("openai", a.OpenAISnapshot) != ai.TextTestLimit("openai", a.Model)) {
			return false
		}
	}
	return a.Draft == nil && p.ID == a.PriceID && p.Version == a.PriceVersion && p.PlatformConnectionID == a.ConnectionID && p.Model == a.Model &&
		p.ServiceType == "standard-sync" && p.Image == nil &&
		(p.Channel == credential.OfficialOpenAIChannel && p.Provider == "openai" && p.Region == "global" && p.Currency == "USD" &&
			(p.UsageVersion == ai.ReferenceTextTotalsV1 || (p.Model == ai.OpenAIFixedMiniDiagnosticModel || a.OpenAIProtocol == ai.PlatformOpenAITextPolicy) && p.UsageVersion == "openai-text-v1") ||
			(p.Channel == credential.BailianResponsesChannel || p.Channel == providerpreset.PlatformBailianTextSetup && p.Region == credential.BailianResponsesRegion) && p.Provider == "qwen" && p.Currency == "CNY" && p.UsageVersion == ai.ReferenceTextTotalsV1)
}

func (s PlatformPricesSnapshot) validAutomatic(now time.Time) bool {
	if len(s.Automatic) > 128 {
		return false
	}
	seen := map[[2]string]bool{}
	for _, a := range s.Automatic {
		key := [2]string{a.ConnectionID, a.Model}
		_, err := hex.DecodeString(a.SourceDigest)
		if a.PresetProtocol != "" && (a.Draft != nil || a.OpenAIProtocol != "" || a.PresetProtocol != providerpreset.PresetTextPolicy) || a.OpenAIProtocol == "" && a.OpenAISnapshot != "" || a.OpenAIProtocol != "" && a.Draft != nil || seen[key] || !credential.IsRegisteredConnection(a.ConnectionID) || !ai.ValidRegisteredPlatformTextModel(a.Model) || a.CredentialRevision < 1 ||
			!ValidFact(a.ModelVersion, 128) || len(a.SourceDigest) != 64 || err != nil || strings.ToLower(a.SourceDigest) != a.SourceDigest || a.MaxInput < 1 || a.MaxInput > 1_000_000_000 {
			return false
		}
		seen[key] = true
		if r := a.Draft; r != nil {
			if a.PriceID != "" || a.PriceVersion != "" || r.InputText <= 0 || r.OutputText <= 0 || r.InputText > 1e12 || r.OutputText > 1e12 || r.Currency != "USD" && r.Currency != "CNY" || !validPriceInterval(r.VerifiedAt, r.VerifiedAt, r.EffectiveUntil, now) {
				return false
			}
		} else if !slices.ContainsFunc(s.Prices, a.matches) {
			return false
		}
	}
	return true
}

func (s *PlatformPricesSnapshot) inheritAutomatic(old *PlatformPricesSnapshot) {
	if old == nil {
		return
	}
	for _, a := range old.Automatic {
		if a.Draft != nil {
			copy := *a.Draft
			a.Draft = &copy
		} else if !slices.ContainsFunc(s.Prices, a.matches) {
			continue
		}
		s.Automatic = append(s.Automatic, a)
	}
}
