package aicapability

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
)

var ErrTextCapacityUnknown = errors.New("dynamic text capacity is unverified")
var ErrTextBudgetInsufficient = errors.New("dynamic text budget is insufficient")

// TextCapacityEvidence is an operator-verified, expiring Responses contract.
// It certifies one token per UTF-8 byte of the two decoded text fields and the
// compact format, plus the stated framing allowance for each token measure.
// A catalogue limit or a sample usage count cannot supply this evidence.
type TextCapacityEvidence struct {
	Version                 string
	PriceVersion            string
	EndpointDigest          string
	ValidUntil              int64
	ContextTokens           int64
	InputTokens             int64
	OutputTokens            int64
	WireBytes               int64
	ContextFraming          int64
	BillingFraming          int64
	OutputIncludesReasoning bool
}

func (e TextCapacityEvidence) Valid() bool {
	return validTextFact(e.Version, 128) && validTextFact(e.PriceVersion, 128) &&
		validTextFact(e.EndpointDigest, 128) && e.ValidUntil > 0 &&
		e.ContextTokens > 0 && e.ContextTokens <= 1<<24 &&
		e.InputTokens > 0 && e.InputTokens <= e.ContextTokens &&
		e.OutputTokens > 0 && e.OutputTokens <= e.ContextTokens &&
		e.WireBytes > 0 && e.WireBytes <= 1<<20 && e.ContextFraming > 0 && e.ContextFraming <= e.InputTokens &&
		e.BillingFraming > 0 && e.BillingFraming <= 1<<20 && e.OutputIncludesReasoning
}

func (e TextCapacityEvidence) CurrentAt(now time.Time) bool {
	return e.Valid() && now.Unix() < e.ValidUntil
}

func (e TextCapacityEvidence) MatchesProfile(p ModelProfile) bool {
	return e.Valid() && e.EndpointDigest == p.EndpointIdentityDigest && e.PriceVersion == p.OfficialTariff.PriceVersion &&
		(p.AdapterKind == "openai-responses" || p.AdapterKind == "bailian-responses") &&
		p.BillingMode == ModelPlatformPoints && p.OfficialTariff.IsReferenceEstimate()
}

// TextBudgetRequest is frozen by the server at the original quote boundary.
// Resource and Run still authorize spending through their original owners.
type TextBudgetRequest struct {
	Capacity            TextCapacityEvidence
	MinimumOutput       int64
	DesiredOutput       int64
	TokensRemaining     int64
	CostMicrosRemaining int64
	PointsRemaining     int64
}

type EffectiveTextBudget struct {
	ContextInputTokens  int64
	BillableInputTokens int64
	OutputTokens        int64
	WireBytes           int64
	MaximumMicropoints  int64
}

const dynamicTextBudgetVersion = "responses-dynamic-text-v1"

// TextProfileSnapshot extends an existing opaque model-profile slot. A reader
// of the legacy profile shape cannot execute the nested versioned shape.
type TextProfileSnapshot struct {
	Version  string
	Profile  ModelProfile
	Capacity TextCapacityEvidence `json:",omitzero"`
	Budget   TextBudgetRequest    `json:",omitzero"`
}

func (s TextProfileSnapshot) Encode() ([]byte, error) {
	if s.Capacity == (TextCapacityEvidence{}) && s.Budget == (TextBudgetRequest{}) {
		return json.Marshal(s.Profile)
	}
	s.Version = dynamicTextBudgetVersion
	if !s.valid() {
		return nil, ErrTextProfile
	}
	return json.Marshal(s)
}

func DecodeTextProfileSnapshot(raw []byte) (TextProfileSnapshot, error) {
	var s TextProfileSnapshot
	if err := json.Unmarshal(raw, &s); err != nil {
		return s, ErrTextProfile
	}
	if s.Version == "" && s == (TextProfileSnapshot{}) {
		if err := json.Unmarshal(raw, &s.Profile); err != nil || s.Profile.Validate() != nil {
			return TextProfileSnapshot{}, ErrTextProfile
		}
		return s, nil
	}
	if !s.valid() {
		return TextProfileSnapshot{}, ErrTextProfile
	}
	return s, nil
}

func (s TextProfileSnapshot) valid() bool {
	return s.Version == dynamicTextBudgetVersion && s.Profile.Validate() == nil &&
		(s.Capacity.MatchesProfile(s.Profile) && s.Budget == (TextBudgetRequest{}) ||
			s.Capacity == (TextCapacityEvidence{}) && s.Budget.Capacity.MatchesProfile(s.Profile))
}

func quoteDynamicText(input TextInputIdentity, profileDigest string, legacyEnvelope []byte, formatBytes int) (TextQuote, error) {
	p, budget := input.Profile, input.Budget
	e := budget.Capacity
	if !e.MatchesProfile(p) ||
		(input.Operation != OperationAIWorkbenchChatPlan && input.Operation != OperationProductContentDecision) ||
		input.Image != nil || len(input.Images) != 0 || input.ChatTextSkill {
		return TextQuote{}, ErrTextCapacityUnknown
	}
	if budget.MinimumOutput < 16 || budget.DesiredOutput < budget.MinimumOutput ||
		budget.TokensRemaining <= 0 || budget.CostMicrosRemaining <= 0 || budget.PointsRemaining <= 0 {
		return TextQuote{}, ErrTextBudgetInsufficient
	}
	textBytes := int64(len(input.System)) + int64(len(input.Prompt)) + int64(formatBytes)
	contextInput, billableInput := textBytes+e.ContextFraming, textBytes+e.BillingFraming
	wireBytes := min(int64(p.MaximumInputBytes), e.WireBytes)
	if textBytes >= wireBytes || contextInput > min(e.InputTokens, p.MaximumPromptTokens) || billableInput > p.MaximumPromptTokens ||
		e.ContextTokens-contextInput < budget.MinimumOutput {
		return TextQuote{}, ErrTextInputLimit
	}
	upper := min(p.MaximumCompletionTokens, e.OutputTokens, e.ContextTokens-contextInput,
		budget.DesiredOutput, budget.TokensRemaining-billableInput)
	selected := EffectiveTextBudget{ContextInputTokens: contextInput, BillableInputTokens: billableInput, WireBytes: wireBytes}
	var selectedCost int64
	for lower := budget.MinimumOutput; lower <= upper; {
		candidate := lower + (upper-lower)/2
		cost, err := p.CostFor(billableInput, candidate)
		if err != nil {
			return TextQuote{}, err
		}
		points, err := p.OfficialTariff.ReserveTextMicropoints(billableInput, candidate)
		if err != nil {
			return TextQuote{}, err
		}
		if cost > budget.CostMicrosRemaining || points > budget.PointsRemaining {
			upper = candidate - 1
			continue
		}
		selected.OutputTokens, selected.MaximumMicropoints, selectedCost = candidate, points, cost
		lower = candidate + 1
	}
	if selected.OutputTokens == 0 {
		return TextQuote{}, ErrTextBudgetInsufficient
	}
	frozen, err := json.Marshal(struct {
		Version   string
		Envelope  json.RawMessage
		Budget    TextBudgetRequest
		Effective EffectiveTextBudget
	}{Version: dynamicTextBudgetVersion, Envelope: legacyEnvelope, Budget: budget, Effective: selected})
	if err != nil {
		return TextQuote{}, ErrTextEnvelope
	}
	sum := sha256.Sum256(frozen)
	return TextQuote{BillingMode: p.BillingMode, InputHash: hex.EncodeToString(sum[:]), ProfileDigest: profileDigest,
		MaximumTokens: billableInput + selected.OutputTokens, MaximumCostMicros: selectedCost, Currency: p.Currency, EffectiveBudget: selected}, nil
}
