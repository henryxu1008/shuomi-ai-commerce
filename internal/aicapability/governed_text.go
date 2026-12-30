package aicapability

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var ErrTextProfile = errors.New("invalid governed text profile")
var ErrTextEnvelope = errors.New("invalid governed text envelope")
var ErrTextInputLimit = fmt.Errorf("governed text input exceeds route limit: %w", ErrTextEnvelope)

type ModelBillingMode string

const (
	ModelPlatformPoints       ModelBillingMode = "platform_points"
	ModelUsageOnly            ModelBillingMode = "usage_only"
	ModelPlatformVerification ModelBillingMode = "platform_verification"
)

func ValidOwnedTextUsageMapping(version string) bool {
	return version == "openai-text-v1" || version == ReferenceTextTotalsV1
}

// ModelProfile is a non-secret, immutable use-time snapshot of the approved
// organization route and all limits that affect dispatch or settlement.
type ModelProfile struct {
	// Separately attested support for the structured commerce action format.
	// An ordinary plain-text verification is never promoted to such evidence.
	OwnedCommerceAction      OwnedCommerceActionEvidence `json:",omitzero"`
	CommerceExecutionVersion string                      `json:",omitempty"`
	CommerceDecisionEvidence string                      `json:",omitempty"`
	OwnedTextEvidence        string                      `json:",omitempty"`
	OwnedTextSnapshot        string                      `json:",omitempty"`
	OwnedInferenceDigest     string                      `json:",omitempty"`
	// An approved ceiling for the entire direct product image request.
	// This is not a customer tariff and is never posted to the point ledger.
	DirectVisionCurrency         string                 `json:",omitempty"`
	DirectVisionMaxCostMicros    int64                  `json:",omitempty"`
	VisionSnapshot               string                 `json:",omitempty"`
	PlatformTextLimits           TextPurposeSpendLimits `json:",omitzero"`
	BillingMode                  ModelBillingMode       `json:",omitempty"`
	RegisteredResponsesEvidence  string                 `json:",omitempty"`
	RegisteredResponsesReasoning string                 `json:",omitempty"`
	ThinkingMode                 string                 `json:",omitempty"`
	ImagePromptTokenEstimate     int64                  `json:",omitempty"`
	ClientName                   string
	ConnectionID                 string `json:",omitempty"`
	ProviderID                   string
	AdapterKind                  string
	ModelID                      string
	EndpointIdentityDigest       string
	CredentialVersion            string
	RoutingPolicyVersion         string
	AdapterPolicyVersion         string
	PromptVersion                string
	OutputSchemaVersion          string
	UsageMappingVersion          string
	CostPricingVersion           string
	OfficialTariff               OfficialModelTariff
	Currency                     string
	InputMicrosPerMillion        int64
	OutputMicrosPerMillion       int64
	MaximumPromptTokens          int64
	MaximumCompletionTokens      int64
	MaximumInputBytes            int
	MaximumOutputBytes           int
	DeadlineBound                time.Duration
	CommerceFXMicros             int64  `json:",omitempty"`
	CommerceFXVersion            string `json:",omitempty"`
}

func validTextFact(value string, max int) bool {
	if value == "" || len(value) > max || !utf8.ValidString(value) ||
		strings.TrimSpace(value) != value {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

const ConfirmedChatVerificationRoutePrefix = "confirmed-chat-verification-v1-"

func (p ModelProfile) IsConfirmedChatVerification() bool {
	return p.AdapterPolicyVersion == BailianConfirmedChatSellingPointsPolicy &&
		strings.HasPrefix(p.RoutingPolicyVersion, ConfirmedChatVerificationRoutePrefix)
}

// ValidateShape checks a trusted admission descriptor without treating a
// deployment file as a second source of customer prices. It cannot authorize
// execution: Validate still requires the use-time published official tariff.
func (p ModelProfile) ValidateShape() error {
	if p.AdapterPolicyVersion == SharedProductVisionPolicy && p.BillingMode == ModelUsageOnly {
		if p.DirectVisionMaxCostMicros <= 0 || (p.DirectVisionCurrency != "USD" && p.DirectVisionCurrency != "CNY") {
			return ErrTextProfile
		}
	} else if p.DirectVisionCurrency != "" || p.DirectVisionMaxCostMicros != 0 {
		return ErrTextProfile
	}
	if (p.CommerceFXMicros != 0 || p.CommerceFXVersion != "") && !(p.BoundedCommerceAction() && p.BillingMode == ModelPlatformPoints && p.OfficialTariff.Currency == "CNY") {
		return ErrTextProfile
	}
	if p.OwnedCommerceAction != (OwnedCommerceActionEvidence{}) || p.CommerceExecutionVersion != "" || p.CommerceDecisionEvidence != "" || IsCommerceProtocolClaim(p.OutputSchemaVersion, p.PromptVersion) {
		if !p.CommerceDecisionShape() {
			return ErrTextProfile
		}
	}
	if SharedVisionPolicy(p.AdapterPolicyVersion) {
		if !p.sharedVisionShape() {
			return ErrTextProfile
		}
	} else if p.VisionSnapshot != "" {
		return ErrTextProfile
	} else if !p.PlatformTextPolicy() || p.BillingMode != ModelUsageOnly {
		if p.hasOwnedTextBinding() {
			return ErrTextProfile
		}
	} else if !p.ownedTextShape() && !p.CountedCommerceAction() {
		return ErrTextProfile
	}
	if p.AdapterPolicyVersion != PlatformOpenAITextPolicy && p.AdapterPolicyVersion != PlatformPresetTextPolicy && !p.BoundedCommerceAction() && p.PlatformTextLimits != (TextPurposeSpendLimits{}) {
		return ErrTextProfile
	}
	for _, value := range []string{
		p.ClientName, p.ProviderID, p.ModelID, p.EndpointIdentityDigest,
		p.CredentialVersion, p.RoutingPolicyVersion, p.AdapterPolicyVersion,
		p.PromptVersion, p.OutputSchemaVersion, p.UsageMappingVersion,
	} {
		if !validTextFact(value, 128) {
			return ErrTextProfile
		}
	}
	if p.AdapterKind != "openai-compatible" && p.AdapterKind != "claude-native" && p.AdapterKind != "google-interactions" &&
		p.AdapterKind != "google-generate-content" && p.AdapterKind != "qwen-compatible" && p.AdapterKind != "grsai-responses" &&
		p.AdapterKind != "openai-responses" && p.AdapterKind != "bailian-responses" && p.AdapterKind != GRSaiProductVisionAdapter {
		return ErrTextProfile
	}
	if p.AdapterPolicyVersion == RegisteredPlainResponsesPolicy {
		if !validRegisteredResponsesEvidence(p.RegisteredResponsesEvidence) || !ValidRegisteredResponsesReasoning(p.RegisteredResponsesReasoning) {
			return ErrTextProfile
		}
	} else if p.RegisteredResponsesEvidence != "" || p.RegisteredResponsesReasoning != "" {
		return ErrTextProfile
	}
	if p.AdapterKind == "google-generate-content" && p.AdapterPolicyVersion != PlatformPresetTextPolicy && !SharedVisionPolicy(p.AdapterPolicyVersion) {
		if !ValidGeminiThinkingMode(p.ThinkingMode) {
			return ErrTextProfile
		}
	} else if p.ThinkingMode != "" {
		return ErrTextProfile
	}
	maximumInputBytes := 1 << 20
	if p.AdapterPolicyVersion == ChatImageAdapterPolicy || p.AdapterPolicyVersion == SharedChatVisionPolicy || p.AdapterPolicyVersion == GRSaiProductVisionPolicy ||
		p.AdapterPolicyVersion == GRSaiPublicProductImageAdapterPolicy || p.AdapterPolicyVersion == BailianProductVisionPolicy {
		maximumInputBytes = MaximumChatImageWire
	}
	if p.ImagePromptTokenEstimate < 0 || p.ImagePromptTokenEstimate > p.MaximumPromptTokens ||
		p.MaximumPromptTokens < 1 || p.MaximumPromptTokens > 1048576 ||
		p.MaximumCompletionTokens < 1 || p.MaximumCompletionTokens > 65536 ||
		p.MaximumInputBytes < 1 || p.MaximumInputBytes > maximumInputBytes ||
		p.MaximumOutputBytes < 1 || p.MaximumOutputBytes > 1<<20 ||
		p.DeadlineBound <= 0 || p.DeadlineBound > 2*time.Minute {
		return ErrTextProfile
	}
	if p.BillingMode == ModelUsageOnly {
		if p.ImagePromptTokenEstimate != 0 || !p.PlatformTextPolicy() && !SharedVisionPolicy(p.AdapterPolicyVersion) && p.AdapterKind != "openai-compatible" || !ValidOwnedTextUsageMapping(p.UsageMappingVersion) ||
			p.Currency != "" || p.CostPricingVersion != "" || p.InputMicrosPerMillion != 0 || p.OutputMicrosPerMillion != 0 || p.OfficialTariff != (OfficialModelTariff{}) {
			return ErrTextProfile
		}
		return nil
	}
	if p.BillingMode != "" && p.BillingMode != ModelPlatformPoints || !validTextFact(p.CostPricingVersion, 128) || len(p.Currency) != 3 ||
		p.InputMicrosPerMillion <= 0 || p.InputMicrosPerMillion > 1e12 || p.OutputMicrosPerMillion <= 0 || p.OutputMicrosPerMillion > 1e12 {
		return ErrTextProfile
	}
	if _, err := p.MaximumCost(); err != nil {
		return ErrTextProfile
	}
	return nil
}

func (p ModelProfile) Validate() error {
	if p.ValidateShape() != nil {
		return ErrTextProfile
	}
	if p.BillingMode == ModelUsageOnly {
		return nil
	}
	if !p.OfficialTariff.Valid() || !p.OfficialTariff.MatchesWireModel(p.ModelID) {
		return ErrTextProfile
	}
	if _, err := p.OfficialTariff.ReserveTextMicropoints(p.MaximumPromptTokens, p.MaximumCompletionTokens); err != nil {
		return ErrTextProfile
	}
	return nil
}

func (p ModelProfile) Digest() (string, error) {
	if err := p.Validate(); err != nil {
		return "", err
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return "", ErrTextProfile
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func (p ModelProfile) MaximumCost() (int64, error) {
	return p.CostFor(p.MaximumPromptTokens, p.MaximumCompletionTokens)
}

// CNYRatesCoverUSDTariff prevents a bounded agent cost from understating the
// current official USD tariff and its published conversion rate.
func (p ModelProfile) CNYRatesCoverUSDTariff() bool {
	t := p.OfficialTariff
	if p.Currency != "CNY" || t.Currency != "USD" || t.UsageVersion != "openai-text-v1" || t.CNYMicrosPerCurrencyUnit <= 0 || t.Rates.InputText <= 0 || t.Rates.OutputText <= 0 {
		return false
	}
	covers := func(cny, usd int64) bool {
		return new(big.Int).Mul(big.NewInt(cny), big.NewInt(1_000_000)).Cmp(new(big.Int).Mul(big.NewInt(usd), big.NewInt(t.CNYMicrosPerCurrencyUnit))) >= 0
	}
	return covers(p.InputMicrosPerMillion, t.Rates.InputText) && covers(p.OutputMicrosPerMillion, t.Rates.OutputText)
}

func (p ModelProfile) CostFor(promptTokens, completionTokens int64) (int64, error) {
	if promptTokens > p.MaximumPromptTokens || completionTokens > p.MaximumCompletionTokens {
		return 0, ErrTextProfile
	}
	return p.textReferenceCost(promptTokens, completionTokens)
}

// CommerceObservedReferenceCost accounts actual trusted usage, including a provider
// overrun. It is a runtime reference cost, never the amount debited to a customer.
func (p ModelProfile) CommerceObservedReferenceCost(in, out int64) (int64, error) {
	if !p.CommerceDecisionShape() || p.BillingMode != ModelPlatformPoints || in > 1<<30 || out > 1<<30 {
		return 0, ErrTextProfile
	}
	return p.textReferenceCost(in, out)
}

func (p ModelProfile) textReferenceCost(promptTokens, completionTokens int64) (int64, error) {
	if promptTokens < 0 || completionTokens < 0 || p.InputMicrosPerMillion <= 0 || p.OutputMicrosPerMillion <= 0 {
		return 0, ErrTextProfile
	}
	ceilMicros := func(tokens, rate int64) *big.Int {
		amount := new(big.Int).Mul(big.NewInt(tokens), big.NewInt(rate))
		amount.Add(amount, big.NewInt(999999))
		return amount.Div(amount, big.NewInt(1000000))
	}
	cost := ceilMicros(promptTokens, p.InputMicrosPerMillion)
	cost.Add(cost, ceilMicros(completionTokens, p.OutputMicrosPerMillion))
	if !cost.IsInt64() {
		return 0, ErrTextProfile
	}
	return cost.Int64(), nil
}

type TextInputIdentity struct {
	CommerceTaskBudget *InvocationTaskBudget `json:"-"`
	// Server-selected provider schema, frozen into the quote and byte bounds.
	DecisionFormat      string `json:"-"`
	ModelPurpose        string `json:",omitempty"`
	DirectImagePlanning bool   `json:"-"`
	EstimateApproval    string `json:"-"`
	TaskBinding         string `json:"-"`
	OrganizationID      string
	ActorID             string
	MemberID            string
	Operation           Operation
	InvocationID        string
	AgentRunID          string
	BusinessTaskID      string
	System              string
	Prompt              string
	Profile             ModelProfile
	Budget              TextBudgetRequest  `json:"-"`
	TaskBudget          TextTaskBudget     `json:"-"`
	Image               *SingleImageInput  `json:",omitempty"`
	Images              []SingleImageInput `json:",omitempty"`
	// Set by Workbench for a verified personal text skill on the ChatPlan route.
	ChatTextSkill  bool             `json:"-"`
	ChatPlainReply bool             `json:"-"`
	PlainHistory   []PlainReplyTurn `json:"-"`
	// Set by Workbench for an authorized project step on the ChatPlan route.
	ChatProjectStep bool `json:"-"`
	// Set by Workbench for an authorized product selection in a general conversation.
	ChatGeneralProduct      bool `json:"-"`
	ChatGeneralProductFacts bool `json:"-"`
	// ProductPlanning is set by Workbench after authorizing a supported product scope.
	ProductPlanning bool `json:"-"`
	// Transient authorized content is never part of JSON, logs or snapshots.
	ImageContent  []byte   `json:"-"`
	ImageContents [][]byte `json:"-"`
}

const (
	BailianSkillAuthoringJSONPolicy = "bailian-responses-no-thinking-skill-authoring-json-v1"
	BailianSkillAuthoringJSONFormat = `{"format":{"type":"json_object"}}`
	BailianSkillAuthoringInputCap   = 8192
	BailianSkillAuthoringOutputCap  = 2048
)

type TextQuote struct {
	BillingMode       ModelBillingMode `json:",omitempty"`
	InputHash         string
	ProfileDigest     string
	MaximumTokens     int64
	MaximumCostMicros int64
	Currency          string
	EffectiveBudget   EffectiveTextBudget `json:",omitzero"`
	Estimate          TextEstimate        `json:",omitzero"`
	ApprovalDigest    string              `json:",omitempty"`
}

func (q TextQuote) ObservedReferenceCost(p ModelProfile, promptTokens, completionTokens int64) (int64, error) {
	if q.Estimate == (TextEstimate{}) {
		return p.CostFor(promptTokens, completionTokens)
	}
	if !q.Estimate.Valid(p.OfficialTariff) {
		return 0, ErrTextProfile
	}
	return p.textReferenceCost(promptTokens, completionTokens)
}

const (
	CommerceDecisionPrompt = "commerce-goal-decision-v1"
	CommerceDecisionSchema = "commerce-goal-action-envelope-v1"
	CommerceDecisionFormat = `{"format":{"type":"json_schema","name":"commerce_action_v1","strict":true,"schema":{"type":"object","properties":{"action":{"anyOf":[{"type":"object","properties":{"kind":{"type":"string","enum":["tool"]},"tool":{"type":"object","properties":{"id":{"type":"string"},"version":{"type":"string"}},"required":["id","version"],"additionalProperties":false},"from":{"anyOf":[{"type":"object","properties":{"callId":{"type":"string"},"refs":{"type":"array","items":{"type":"string"}}},"required":["callId","refs"],"additionalProperties":false},{"type":"null"}]}},"required":["kind","tool","from"],"additionalProperties":false},{"type":"object","properties":{"kind":{"type":"string","enum":["propose"]},"text":{"type":"string"},"sources":{"type":"array","items":{"type":"object","properties":{"callId":{"type":"string"},"refs":{"type":"array","items":{"type":"string"}}},"required":["callId","refs"],"additionalProperties":false}}},"required":["kind","text","sources"],"additionalProperties":false},{"type":"object","properties":{"kind":{"type":"string","enum":["interrupt"]},"reason":{"type":"string"}},"required":["kind","reason"],"additionalProperties":false}]}},"required":["action"],"additionalProperties":false}}}`
)

func (p ModelProfile) CommerceDecisionShape() bool {
	if p.CommerceExecutionVersion == CommerceExecutionBoundedV1 {
		return p.BoundedCommerceAction()
	}
	return CommerceProtocolMatches(p.OutputSchemaVersion, p.PromptVersion) &&
		p.AdapterPolicyVersion == PlatformOpenAITextPolicy &&
		p.AdapterKind == "openai-responses" && p.ProviderID == "openai" && p.UsageMappingVersion == "openai-text-v1" &&
		p.MaximumCompletionTokens >= 16 && (p.MaximumCompletionTokens <= 4096 || p.LongCommerceReplies() && p.MaximumCompletionTokens <= 65536) &&
		(!p.LongCommerceReplies() || p.MaximumOutputBytes <= 64<<10) &&
		(p.CommerceExecutionVersion == "" || p.AdaptiveCommerceExecution() && p.CountedCommerceAction()) &&
		(p.CountedCommerceAction() || p.OutputSchemaVersion == CommerceDecisionSchema && p.OwnedCommerceAction == (OwnedCommerceActionEvidence{}) && validTextDigest(p.CommerceDecisionEvidence) && (p.PlatformOpenAIShape() || p.ownedTextShape()))
}

// This is not an allocation of one ordinary Chat grant per round. The owner
// binds one original task ceiling across every invocation; the existing points
// ledger accounts the actual round once. The model never supplies these facts.
func quoteCommerceDecision(i TextInputIdentity) (TextQuote, error) {
	p, b := i.Profile, i.CommerceTaskBudget
	counted := p.CountedCommerceAction()
	adaptive := p.AdaptiveCommerceExecution()
	var allocation *TextBudgetRequest
	if i.Budget != (TextBudgetRequest{}) {
		// Only the existing server-side commerce Run supplies its remaining
		// token/call allowance; the official capacity is already in Profile.
		want := TextBudgetRequest{AllocationVersion: CommerceCountedAllocationV1,
			TokensRemaining: i.Budget.TokensRemaining, ModelCallsRemaining: i.Budget.ModelCallsRemaining}
		if p.BillingMode == ModelPlatformPoints {
			want.CostMicrosRemaining, want.PointsRemaining = i.Budget.CostMicrosRemaining, i.Budget.PointsRemaining
			if b == nil || want.CostMicrosRemaining <= 0 || want.CostMicrosRemaining > b.MaxCostMicros ||
				want.PointsRemaining <= 0 || want.PointsRemaining > b.MaxMicropoints ||
				!p.PlatformTextLimits.Covers(b.MaxCostMicros, b.MaxMicropoints) {
				return TextQuote{}, ErrTextBudgetInsufficient
			}
		}
		if !counted || !adaptive || i.Budget != want {
			return TextQuote{}, ErrTextEnvelope
		}
		if want.TokensRemaining <= 0 || want.ModelCallsRemaining <= 0 {
			return TextQuote{}, ErrTextBudgetInsufficient
		}
		allocation = &want
	} else if adaptive {
		return TextQuote{}, ErrTextEnvelope
	}
	if i.Operation != OperationCommerceGoalDecision || !p.CommerceDecisionShape() || p.Validate() != nil || b == nil ||
		b.CommerceFXMicros != p.CommerceFXMicros || b.CommerceFXVersion != p.CommerceFXVersion || !validTextDigest(b.Qualification) || !validTextFact(i.AgentRunID, 128) || !validTextFact(i.OrganizationID, 128) ||
		!validTextFact(i.ActorID, 128) || !validTextFact(i.MemberID, 128) || i.BusinessTaskID != "" || i.ModelPurpose != "" ||
		i.DecisionFormat != "" || i.EstimateApproval != "" || i.TaskBinding != "" || i.TaskBudget != (TextTaskBudget{}) ||
		i.ChatTextSkill || i.ChatPlainReply || i.DirectImagePlanning || i.ProductPlanning || i.ChatProjectStep || i.ChatGeneralProduct || i.ChatGeneralProductFacts ||
		i.PlainHistory != nil || i.Image != nil || i.Images != nil || i.ImageContents != nil || i.ImageContent != nil || i.Prompt == "" ||
		i.System == "" || !utf8.ValidString(i.System) || !utf8.ValidString(i.Prompt) {
		return TextQuote{}, ErrTextEnvelope
	}
	if counted && !p.OwnedCommerceAction.Capacity.CurrentAt(time.Now()) ||
		(p.BillingMode == ModelPlatformPoints && counted) != (b.MaxCostMicros != 0) {
		return TextQuote{}, ErrTextProfile
	}
	protocol, _ := CommerceProtocolForSchema(p.OutputSchemaVersion)
	system, format := i.System, json.RawMessage(protocol.Format)
	bounded := p.BoundedCommerceAction()
	if bounded {
		system, format = BoundedCommerceSystem(system), nil
	}
	pd, _ := p.Digest()
	// A fixed upper bound includes JSON escaping, the strict response schema,
	// and SDK framing. Exact outgoing wire is independently bounded at handoff.
	wire, err := json.Marshal(struct {
		Org, Actor, Member, Run, Profile, System, Input string
		Format                                          json.RawMessage
		Grant                                           InvocationTaskBudget
		Allocation                                      *TextBudgetRequest `json:",omitempty"`
	}{i.OrganizationID, i.ActorID, i.MemberID, i.AgentRunID, pd, system, i.Prompt, format, *b, allocation})
	if err != nil {
		return TextQuote{}, ErrTextEnvelope
	}
	wireBound := int64(len(wire) + 1024)
	paidCounted := counted && p.BillingMode == ModelPlatformPoints
	if wireBound > int64(p.MaximumInputBytes) || (!paidCounted || bounded) && wireBound > p.MaximumPromptTokens {
		return TextQuote{}, ErrTextInputLimit
	}
	// Preserve historical zero-allocation quotes exactly. For the new
	// counted round, the complete wire bound is a provisional input allowance,
	// not a tokenizer result: the official Count must fit the same effective
	// maximum before the already-frozen Create may be sent.
	eff := EffectiveTextBudget{ContextInputTokens: p.MaximumPromptTokens, BillableInputTokens: p.MaximumPromptTokens, OutputTokens: p.MaximumCompletionTokens, WireBytes: wireBound}
	if allocation != nil {
		inputBound := wireBound
		if paidCounted && !bounded {
			// Wire size bounds the serialized bytes, not token consumption.
			// The authoritative count must fit this independent allowance.
			inputBound = min(inputBound, p.MaximumPromptTokens, allocation.TokensRemaining-16)
			if inputBound < 1 {
				return TextQuote{}, ErrTextBudgetInsufficient
			}
		}
		eff.ContextInputTokens, eff.BillableInputTokens = inputBound, inputBound
		eff.OutputTokens = min(p.MaximumCompletionTokens, p.OwnedCommerceAction.Capacity.ContextTokens-inputBound, allocation.TokensRemaining-inputBound)
		if eff.OutputTokens < 16 {
			return TextQuote{}, ErrTextBudgetInsufficient
		}
	}
	hash := sha256.Sum256(wire)
	q := TextQuote{ProfileDigest: pd, InputHash: hex.EncodeToString(hash[:]), BillingMode: p.BillingMode, Currency: p.Currency, MaximumTokens: eff.BillableInputTokens + eff.OutputTokens}
	if p.BillingMode == ModelPlatformPoints {
		if !p.PlatformEnterpriseText() || b.MaxMicropoints <= 0 || p.OfficialTariff.Rates.CachedInputText > p.OfficialTariff.Rates.InputText {
			return TextQuote{}, ErrTextEnvelope
		}
		if counted {
			if allocation == nil {
				return TextQuote{}, ErrTextEnvelope
			}
			// Price only this round's frozen upper bound. The original grant
			// covers the entire Run and the ledger rechecks the remaining balance.
			eff.OutputTokens, q.MaximumCostMicros, eff.MaximumMicropoints, err = fitTextOutput(
				16, eff.OutputTokens, eff.BillableInputTokens, *allocation, p.CostFor, p.OfficialTariff.ReserveTextMicropoints)
			if err != nil {
				return TextQuote{}, err
			}
			q.MaximumTokens, q.EffectiveBudget = eff.BillableInputTokens+eff.OutputTokens, eff
			return q, nil
		}
		q.MaximumCostMicros, err = p.MaximumCost()
		if err != nil {
			return TextQuote{}, err
		}
		eff.MaximumMicropoints, err = p.OfficialTariff.ReserveTextMicropoints(eff.BillableInputTokens, eff.OutputTokens)
		if err != nil || eff.MaximumMicropoints > b.MaxMicropoints || !p.PlatformTextLimits.Covers(q.MaximumCostMicros, eff.MaximumMicropoints) {
			return TextQuote{}, ErrTextBudgetInsufficient
		}
	} else if p.BillingMode != ModelUsageOnly || b.MaxMicropoints != 0 {
		return TextQuote{}, ErrTextEnvelope
	}
	q.EffectiveBudget = eff
	return q, nil
}

const OwnedDecisionPolicy = "openai-mini-owned-decision-v1"

type PlainReplyTurn struct{ User, Assistant string }
type PlainReplyMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// PlainMessages is the common ordered input for quoting, usage and dispatch.
// UsesPlainMessages selects the exact same transcript for quote, identity
// and wire. A saved skill supplies no conversation history.
func (input TextInputIdentity) UsesPlainMessages() bool {
	return input.ChatPlainReply || input.ChatTextSkill && input.Profile.UnifiedEnterpriseText()
}

// Only this server-side constructor assigns roles.
func (input TextInputIdentity) PlainMessages() []PlainReplyMessage {
	messages := make([]PlainReplyMessage, 0, 2*len(input.PlainHistory)+2)
	messages = append(messages, PlainReplyMessage{"system", input.System})
	for _, turn := range input.PlainHistory {
		messages = append(messages, PlainReplyMessage{"user", turn.User}, PlainReplyMessage{"assistant", turn.Assistant})
	}
	return append(messages, PlainReplyMessage{"user", input.Prompt})
}

const (
	StoreIntentPrompt = "ai-workbench-store-route-v1"
	StoreIntentSchema = "ai-workbench-store-route-decision-v1"
)

func (p ModelProfile) StoreIntentContract() bool {
	return p.PromptVersion == StoreIntentPrompt && p.OutputSchemaVersion == StoreIntentSchema
}

const PlainReplyHistoryLimit = 6
const PlainReplyPrompt = "chat-plain-roles-v7"
const PlainTextReplyPrompt = "chat-plain-text-roles-v1"

// The shared catalog uses two different system instructions under the
// same ordinary Chat operation. Registered chat has its own profile.
func (p ModelProfile) SharedPlainReplyPrompt() string {
	if p.PlatformTextPolicy() {
		return PlainTextReplyPrompt
	}
	return PlainReplyPrompt
}

const PlainReplyOutput = "chat-plain-answer-v4"
const PlainReplyFormat = `{"type":"json_schema","json_schema":{"name":"plain_reply","schema":{"properties":{"answer":{"type":"string"},"listingRequest":{"type":"boolean"},"revisionHint":{"enum":["none","title","description","sellingPoints","clarify","point-1","point-2","point-3","point-4","point-5","point-6","point-7","point-8","point-9","point-10","continue","previous","previous-title","previous-description","previous-sellingPoints","previous-point-1","previous-point-2","previous-point-3","previous-point-4","previous-point-5","previous-point-6","previous-point-7","previous-point-8","previous-point-9","previous-point-10"],"type":"string"}},"additionalProperties":false,"required":["answer","listingRequest","revisionHint"],"type":"object"},"strict":true}}`

// PlatformMiniUSD requires the exact account attached to the selected platform
// channel. The live credential owner and enterprise grant are checked separately.
func (p ModelProfile) PlatformMiniUSD() bool {
	t := p.OfficialTariff
	return p.SupportsMiniTextAllocation() && p.ClientName == "pm-"+strings.TrimPrefix(p.ConnectionID, "uc-") &&
		p.BillingMode == ModelPlatformPoints && p.Currency == "USD" && t.Channel == "openai-direct" &&
		t.Currency == "USD" && t.Model == p.ModelID && t.WireModel == "" && t.UsageVersion == "openai-text-v1" &&
		p.CostPricingVersion == t.PriceVersion && p.InputMicrosPerMillion == t.Rates.InputText && p.OutputMicrosPerMillion == t.Rates.OutputText && p.Validate() == nil
}
func (p ModelProfile) OwnedPlainMini() bool {
	return p.BillingMode == ModelUsageOnly && IsScopedCommandID("um-", p.ClientName) && p.SupportsMiniTextAllocation()
}

// SupportsPlainReplyPreview is a transport capability of the selected ordinary
// reply profile. It never grants permission to send a message or select a model.
func (p ModelProfile) SupportsPlainReplyPreview() bool {
	return p.RegisteredPlainResponsesProfile() ||
		p.OwnedPlainMini() && p.PromptVersion == PlainReplyPrompt &&
			p.OutputSchemaVersion == PlainReplyOutput && p.Validate() == nil
}

func (input TextInputIdentity) PlainReplyPurpose() bool {
	return input.ChatPlainReply && input.Operation == OperationAIWorkbenchChatPlan && !input.ChatTextSkill &&
		!input.ChatGeneralProduct && !input.ChatGeneralProductFacts && !input.ChatProjectStep && !input.ProductPlanning &&
		input.Image == nil && len(input.Images) == 0 && !input.DirectImagePlanning && input.DecisionFormat == "" && input.TaskBinding == "" && input.EstimateApproval == ""
}

// QuoteText is side-effect-free. A byte-level upper bound includes a fixed
// allowance for SDK framing; the transport checks the final serialized wire.
func QuoteText(input TextInputIdentity) (TextQuote, error) {
	if input.Operation == OperationCommerceGoalDecision || input.CommerceTaskBudget != nil || input.Profile.OwnedCommerceAction != (OwnedCommerceActionEvidence{}) || input.Profile.CommerceDecisionEvidence != "" ||
		IsCommerceProtocolClaim(input.Profile.OutputSchemaVersion, input.Profile.PromptVersion) {
		return quoteCommerceDecision(input)
	}
	if input.PlainHistory != nil && !input.ChatPlainReply || len(input.PlainHistory) > PlainReplyHistoryLimit {
		return TextQuote{}, ErrTextEnvelope
	}
	for _, turn := range input.PlainHistory {
		if turn.User == "" || turn.Assistant == "" || !utf8.ValidString(turn.User) || !utf8.ValidString(turn.Assistant) {
			return TextQuote{}, ErrTextEnvelope
		}
	}
	if RegisteredPlainReplyPolicy(input.Profile.AdapterPolicyVersion) || input.Profile.PromptVersion == RegisteredPlainChatPrompt || input.Profile.OutputSchemaVersion == RegisteredPlainChatOutput || input.Budget.AllocationVersion == RegisteredPlainChatAllocationV1 {
		if !input.PlainReplyPurpose() || !input.Profile.RegisteredPlainChatProfile() || input.Budget.AllocationVersion != RegisteredPlainChatAllocationV1 || input.Budget.ModelCallsRemaining != 1 || input.TaskBudget.ModelCalls != 1 || !input.TaskBudget.ValidFor(input.Profile) {
			return TextQuote{}, ErrTextEnvelope
		}
	} else if input.ChatPlainReply || input.Profile.PromptVersion == PlainReplyPrompt || input.Profile.PromptVersion == PlainTextReplyPrompt || input.Profile.OutputSchemaVersion == PlainReplyOutput {
		if !input.PlainReplyPurpose() || input.Profile.PromptVersion != input.Profile.SharedPlainReplyPrompt() || input.Profile.OutputSchemaVersion != PlainReplyOutput ||
			input.ModelPurpose != "" || (!input.Profile.OwnedPlainMini() && !input.Profile.PlatformMiniUSD() && !input.Profile.UnifiedEnterpriseText()) ||
			input.Budget.AllocationVersion != MiniTextAllocationV1 || input.Budget.ModelCallsRemaining != 1 || input.TaskBudget.ModelCalls != 1 || !input.TaskBudget.ValidFor(input.Profile) {
			return TextQuote{}, ErrTextEnvelope
		}
	}
	// The shared title route belongs to a product Agent Run. It never takes
	// a workbench budget, a content-purpose override or a direct task identity.
	if (input.Profile.PlatformTextPolicy() || input.Profile.UsesSharedMiniPolicy()) &&
		(input.Operation == OperationProductAgentDecision || input.Profile.HasProductTitleVersion()) &&
		(input.Operation != OperationProductAgentDecision || !input.Profile.IsSharedProductTitle() ||
			input.BusinessTaskID != "" || input.ModelPurpose != "" || input.EstimateApproval != "" ||
			input.Budget != (TextBudgetRequest{}) || input.TaskBudget != (TextTaskBudget{}) ||
			input.ChatProjectStep || input.ChatGeneralProduct || input.ChatGeneralProductFacts) {
		return TextQuote{}, ErrTextEnvelope
	}
	sharedDecision := input.Profile.IsSharedDecision(input.Operation)
	if input.Profile.ClaimsSharedDecision(input.Operation) && !sharedDecision {
		return TextQuote{}, ErrTextEnvelope
	}
	if input.Profile.PlatformTextPolicy() && (!input.Profile.UnifiedEnterpriseText() ||
		input.Budget != (TextBudgetRequest{}) && input.Budget.AllocationVersion != MiniTextAllocationV1 ||
		!sharedDecision && input.Operation != OperationAIWorkbenchChatPlan && input.Operation != OperationProductContentDecision && input.Operation != OperationProductAgentDecision &&
			!(input.Operation == OperationAIWorkbenchStoreRoute && input.Profile.StoreIntentContract() &&
				input.Budget.AllocationVersion == MiniTextAllocationV1 && input.TaskBudget.ModelCalls == 1 && input.Budget.ModelCallsRemaining == 1)) {
		return TextQuote{}, ErrTextEnvelope
	}
	if sharedDecision {
		if input.DecisionFormat == "" || input.BusinessTaskID != "" || input.ModelPurpose != "" || input.EstimateApproval != "" ||
			input.Budget != (TextBudgetRequest{}) || input.TaskBudget != (TextTaskBudget{}) || input.ChatProjectStep || input.ChatGeneralProduct || input.ChatGeneralProductFacts || input.ChatTextSkill {
			return TextQuote{}, ErrTextEnvelope
		}
	} else if input.Profile.AdapterPolicyVersion == OwnedDecisionPolicy {
		if input.DecisionFormat == "" || input.Profile.BillingMode != ModelUsageOnly || (input.Operation != OperationProductSelectionDecision && input.Operation != OperationProductResearchDecision) {
			return TextQuote{}, ErrTextEnvelope
		}
	} else if input.DecisionFormat != "" {
		return TextQuote{}, ErrTextEnvelope
	}
	if err := input.Profile.Validate(); err != nil {
		return TextQuote{}, err
	}
	if input.DirectImagePlanning && (input.Operation != OperationProductImagePlanning || !input.Profile.BailianProductVisionProfile() ||
		!validTextDigest(input.TaskBinding) || input.Budget != (TextBudgetRequest{}) || input.TaskBudget != (TextTaskBudget{})) {
		return TextQuote{}, ErrTextEnvelope
	}
	miniIntentBudget := input.Budget.AllocationVersion == MiniTextAllocationV1 &&
		(input.Operation == OperationAIWorkbenchChatIntent || input.Operation == OperationAIWorkbenchSkillAuthoring ||
			input.Operation == OperationAIWorkbenchStoreRoute)
	miniTextSkill := input.ChatTextSkill && input.Operation == OperationAIWorkbenchChatPlan &&
		input.Budget.AllocationVersion == MiniTextAllocationV1 && input.Profile.SupportsBoundedTextAllocation()
	if input.ChatTextSkill && input.Profile.PlatformTextPolicy() && (!miniTextSkill || input.ChatPlainReply || input.ChatProjectStep || input.ChatGeneralProduct || input.ChatGeneralProductFacts ||
		input.ModelPurpose != "" || input.EstimateApproval != "" || input.TaskBudget.ModelCalls != 1 || input.Budget.ModelCallsRemaining != 1 || !input.TaskBudget.ValidFor(input.Profile) ||
		input.Profile.PromptVersion != "ai-workbench-chat-plan-v4" || input.Profile.OutputSchemaVersion != "ai-workbench-plan-decision-v1") {
		return TextQuote{}, ErrTextEnvelope
	}
	publicGRSaiImageBudget := input.Budget.AllocationVersion == GRSaiPublicProductImageAllocationV1
	workbenchSkillBudget := input.Budget.AllocationVersion == WorkbenchSkillEstimateV1
	projectPlanBudget := input.Budget.AllocationVersion == WorkbenchProjectPlanEstimateV1
	if workbenchSkillBudget && (!input.Profile.SupportsWorkbenchSkillEstimate(input.Operation) ||
		!input.Budget.validWorkbenchEstimate(input.Profile, input.TaskBudget)) ||
		projectPlanBudget != input.Profile.SupportsWorkbenchProjectPlanEstimate(input.Operation) ||
		projectPlanBudget && !input.Budget.validWorkbenchEstimate(input.Profile, input.TaskBudget) ||
		input.TaskBinding != "" && ((!input.DirectImagePlanning && !workbenchSkillBudget && !publicGRSaiImageBudget && input.Budget.AllocationVersion != ProductImageTrialAllocationV1) || !validTextDigest(input.TaskBinding)) {
		return TextQuote{}, ErrTextEnvelope
	}
	chatImageBudget := input.Budget.AllocationVersion == ChatImageAllocationV1
	if input.Profile.AdapterPolicyVersion == SharedProductVisionPolicy && (!input.Profile.SharedProductVision() || input.Image == nil ||
		VisionPurpose(input.Profile.PromptVersion, input.Profile.OutputSchemaVersion) != input.Operation || input.Budget != (TextBudgetRequest{}) || input.TaskBudget != (TextTaskBudget{})) {
		return TextQuote{}, ErrTextEnvelope
	}
	sharedVision := input.Profile.AdapterPolicyVersion == SharedChatVisionPolicy
	if sharedVision && (!chatImageBudget || !input.Profile.SharedChatVision() || len(input.Images) != 1 ||
		!input.Profile.visionDimensions(input.Images[0])) {
		return TextQuote{}, ErrTextEnvelope
	}
	trialImageBudget := input.Budget.AllocationVersion == ProductImageTrialAllocationV1
	productImageBudget := input.Budget.AllocationVersion == ProductImagePlanningAllocationV1 || trialImageBudget || publicGRSaiImageBudget || input.DirectImagePlanning
	multiImageBudget := chatImageBudget || productImageBudget
	imageAnalysisBudget := input.Budget.AllocationVersion == ImageAnalysisAllocationV1
	if chatImageBudget && (input.Operation != OperationAIWorkbenchChatImages || !input.TaskBudget.ValidFor(input.Profile)) ||
		imageAnalysisBudget && (input.Operation != OperationProductImageAnalysis || !input.TaskBudget.ValidFor(input.Profile)) ||
		productImageBudget != (input.Operation == OperationProductImagePlanning) ||
		productImageBudget && !input.DirectImagePlanning && !input.TaskBudget.ValidFor(input.Profile) {
		return TextQuote{}, ErrTextEnvelope
	}
	if input.TaskBudget != (TextTaskBudget{}) &&
		(!multiImageBudget && !imageAnalysisBudget && !workbenchSkillBudget && !projectPlanBudget && (input.Operation != OperationAIWorkbenchChatPlan && !miniIntentBudget || len(input.Images) != 0) ||
			input.Budget.Capacity.UsesEstimate() && !workbenchSkillBudget && !projectPlanBudget && !trialImageBudget && !publicGRSaiImageBudget || !input.TaskBudget.ValidFor(input.Profile) ||
			input.ChatTextSkill && !miniTextSkill || input.Image != nil && !imageAnalysisBudget) {
		return TextQuote{}, ErrTextEnvelope
	}
	if !validTextFact(input.OrganizationID, 128) ||
		!validTextFact(input.ActorID, 128) || !validTextFact(input.MemberID, 128) ||
		!SupportsObservedUsageFailure(input.Operation) ||
		input.System == "" || input.Prompt == "" ||
		!utf8.ValidString(input.System) || !utf8.ValidString(input.Prompt) {
		return TextQuote{}, ErrTextEnvelope
	}
	if input.ProductPlanning != input.Profile.UsesProductPlanning() ||
		(input.Profile.PromptVersion == ProductPlanningPromptVersion || input.Profile.OutputSchemaVersion == ProductPlanningSchemaVersion) && !input.ProductPlanning ||
		input.ProductPlanning && (input.Operation != OperationAIWorkbenchChatPlan || input.ChatTextSkill ||
			input.ChatProjectStep || input.ChatGeneralProduct || input.ChatGeneralProductFacts ||
			input.Profile.BillingMode != ModelPlatformPoints || input.Image != nil || len(input.Images) != 0) {
		return TextQuote{}, ErrTextEnvelope
	}
	sellingPointsOperation := input.Profile.ProjectSellingPointsOperation()
	if input.Profile.HasProjectSellingPointsVersion() && (sellingPointsOperation != input.Operation ||
		input.ProductPlanning || input.ChatTextSkill || input.ChatProjectStep || input.ChatGeneralProduct || input.ChatGeneralProductFacts ||
		input.Profile.BillingMode != ModelPlatformPoints || input.Image != nil || len(input.Images) != 0) {
		return TextQuote{}, ErrTextEnvelope
	}
	if input.ChatTextSkill && (input.Operation != OperationAIWorkbenchChatPlan || input.Image != nil) {
		return TextQuote{}, ErrTextEnvelope
	}
	proposal := input.IntakeProposal()
	if HasIntakeVersion(input.Profile.PromptVersion, input.Profile.OutputSchemaVersion) && !proposal {
		return TextQuote{}, ErrTextEnvelope
	}
	if input.Profile.BillingMode == ModelUsageOnly && !proposal && !sharedVision && !input.Profile.OwnedProductVision() && (input.Image != nil || VisionTextOperation(input.Operation)) {
		return TextQuote{}, ErrTextEnvelope
	}
	chatImages := input.Operation == OperationAIWorkbenchChatImages
	if proposal {
		if input.Image != nil || len(input.ImageContent) != 0 || !ValidChatImages(input.Images) || input.Budget != (TextBudgetRequest{}) || input.TaskBudget != (TextTaskBudget{}) || input.BusinessTaskID != "" {
			return TextQuote{}, ErrTextEnvelope
		}
	} else if MultiImageTextOperation(input.Operation) {
		if input.Image != nil || len(input.ImageContent) != 0 || !ValidMultiImageInput(input.Operation, input.Images) ||
			!trialImageBudget && !publicGRSaiImageBudget &&
				(!sharedVision && !ChatImageProfile(input.Profile) && !(productImageBudget && input.Profile.BailianProductVisionProfile()) ||
					productImageBudget && !input.Profile.SupportsProductImagePlanningAllocation()) ||
			trialImageBudget && !input.Profile.ProductImageTrialProfile() ||
			publicGRSaiImageBudget && (!input.Budget.Capacity.MatchesGRSaiProductImage(input.Profile) ||
				!ValidGRSaiProductVisionImages(input.Images) || !validTextDigest(input.TaskBinding)) {
			return TextQuote{}, ErrTextEnvelope
		}
	} else if len(input.Images) != 0 || len(input.ImageContents) != 0 || input.Profile.AdapterPolicyVersion == ChatImageAdapterPolicy || input.Profile.AdapterPolicyVersion == BailianProductVisionPolicy {
		return TextQuote{}, ErrTextEnvelope
	} else if input.Image != nil {
		if !VisionTextOperation(input.Operation) || !input.Image.Valid() || !SingleImageProfile(input.Profile) {
			return TextQuote{}, ErrTextEnvelope
		}
	} else if input.Operation == OperationProductImageAnalysis || len(input.ImageContent) != 0 {
		return TextQuote{}, ErrTextEnvelope
	}
	if input.Operation == OperationOwnProductIntake && !proposal && !SingleImageProfile(input.Profile) {
		return TextQuote{}, ErrTextEnvelope
	}
	if input.Operation == OperationAIWorkbenchChatPlan || input.Operation == OperationAIWorkbenchStoreRoute || input.Operation == OperationAIWorkbenchChatIntent || input.Operation == OperationAIWorkbenchSkillAuthoring || input.Operation == OperationAIWorkbenchProjectPlan || chatImages {
		if input.AgentRunID != "" || input.BusinessTaskID != "" || input.Profile.AdapterKind == "google-interactions" {
			return TextQuote{}, ErrTextEnvelope
		}
	} else if productImageBudget {
		if input.AgentRunID != "" || !validTextFact(input.BusinessTaskID, 128) {
			return TextQuote{}, ErrTextEnvelope
		}
	} else if !validTextFact(input.AgentRunID, 128) {
		return TextQuote{}, ErrTextEnvelope
	}
	profileDigest, _ := input.Profile.Digest()
	envelope := struct {
		OrganizationID string
		ActorID        string
		MemberID       string
		Operation      Operation
		AgentRunID     string
		BusinessTaskID string
		ProfileDigest  string
		System         string
		Prompt         string

		TaskBinding    string              `json:",omitempty"`
		Image          *SingleImageInput   `json:",omitempty"`
		Images         []SingleImageInput  `json:",omitempty"`
		ModelPurpose   string              `json:",omitempty"`
		DecisionFormat json.RawMessage     `json:",omitempty"`
		ResponseFormat json.RawMessage     `json:",omitempty"`
		PlainMessages  []PlainReplyMessage `json:",omitempty"`
	}{input.OrganizationID, input.ActorID, input.MemberID, input.Operation,
		input.AgentRunID, input.BusinessTaskID, profileDigest, input.System, input.Prompt, input.TaskBinding, input.Image, input.Images, input.ModelPurpose, json.RawMessage(input.DecisionFormat), nil, nil}
	if input.UsesPlainMessages() {
		if !input.Profile.RegisteredPlainChatProfile() && !input.Profile.UnifiedEnterpriseText() {
			envelope.ResponseFormat = json.RawMessage(PlainReplyFormat)
		}
		envelope.System, envelope.Prompt = "", ""
		envelope.PlainMessages = input.PlainMessages()
	} else if input.Profile.UnifiedEnterpriseText() && !sharedDecision {
		envelope.System += PlatformTextJSONInstruction
		envelope.ResponseFormat = json.RawMessage(`{"type":"json_object"}`)
	}
	if proposal && input.Profile.PromptVersion == IntakeProposalPromptV2 {
		schema, err := input.IntakeResponseSchema()
		if err != nil {
			return TextQuote{}, err
		}
		envelope.ResponseFormat = json.RawMessage(IntakeResponseFormat(schema))
	}
	wire, err := json.Marshal(envelope)
	if err != nil {
		return TextQuote{}, ErrTextEnvelope
	}
	const framingBytes = 1024
	promptBound := int64(len(wire) + framingBytes)
	wireBound := len(wire) + framingBytes
	if input.ProductPlanning {
		promptBound += int64(len(ProductPlanningTextFormat))
		wireBound += len(ProductPlanningTextFormat)
	}
	if format := ProjectSellingPointsFormat(sellingPointsOperation); format != "" {
		promptBound += int64(len(format))
		wireBound += len(format)
	}
	if format := BailianProjectPlanFormat(input.Profile.AdapterPolicyVersion); format != "" {
		if IsBailianOrdinaryProjectPlanPolicy(input.Profile.AdapterPolicyVersion) &&
			(input.Operation != OperationAIWorkbenchProjectPlan || input.Profile.AdapterKind != "bailian-responses" ||
				input.Profile.BillingMode != ModelPlatformPoints || input.Image != nil || len(input.Images) != 0) {
			return TextQuote{}, ErrTextEnvelope
		}
		promptBound += int64(len(format))
		wireBound += len(format)
	}
	if IsBailianProjectSellingPointsPolicy(input.Profile.AdapterPolicyVersion) {
		if input.Operation != OperationProductContentDecision || input.Profile.AdapterKind != "bailian-responses" ||
			input.Profile.BillingMode == ModelUsageOnly || input.Image != nil || len(input.Images) != 0 ||
			IsBailianNonThinkingSellingPointsPolicy(input.Profile.AdapterPolicyVersion) && input.Profile.BillingMode != ModelPlatformPoints {
			return TextQuote{}, ErrTextEnvelope
		}
		formatBytes := len(BailianSellingPointsFormat(input.Profile.AdapterPolicyVersion))
		promptBound += int64(formatBytes)
		wireBound += formatBytes
	}
	version := input.Profile.AdapterPolicyVersion
	planning, structured := LookupBailianPlanningPolicy(version)
	general := planning.Scope == BailianPlanningGeneralProduct
	if input.ChatGeneralProduct && !general || input.ChatGeneralProductFacts != planning.FullProductFacts {
		return TextQuote{}, ErrTextEnvelope
	}
	if structured {
		if input.ChatProjectStep != (planning.Scope == BailianPlanningProjectStep) ||
			input.ChatGeneralProduct != general ||
			input.ChatTextSkill || input.Operation != OperationAIWorkbenchChatPlan ||
			input.Profile.AdapterKind != "bailian-responses" || input.Profile.BillingMode == ModelUsageOnly || input.Image != nil {
			return TextQuote{}, ErrTextEnvelope
		}
		// Identity and JSON escaping remain in the quote hash. This adapter
		// estimates the text the model sees, with the fixed schema and framing.
		formatBytes := len(planning.TextFormat)
		promptBound = int64(len(input.System) + len(input.Prompt) + formatBytes + framingBytes)
		wireBound += formatBytes
	}
	if version == BailianSkillAuthoringJSONPolicy {
		if input.Operation != OperationAIWorkbenchSkillAuthoring || input.Profile.AdapterKind != "bailian-responses" ||
			input.Profile.BillingMode != ModelPlatformPoints || input.Profile.MaximumPromptTokens > BailianSkillAuthoringInputCap ||
			input.Profile.MaximumCompletionTokens > BailianSkillAuthoringOutputCap || input.ChatProjectStep || input.Image != nil {
			return TextQuote{}, ErrTextEnvelope
		}
		promptBound += int64(len(BailianSkillAuthoringJSONFormat))
		wireBound += len(BailianSkillAuthoringJSONFormat)
	}
	if input.ChatTextSkill && !miniTextSkill && promptBound > input.Profile.MaximumPromptTokens {
		// The model only receives these two strings. The quote's identity fields
		// and the JSON escaping around the strings are not model input. Keep
		// the existing framing allowance and leave previously valid quotes intact
		// so their original invocation reservations can still be recovered.
		modelPromptBound := int64(len(input.System) + len(input.Prompt) + framingBytes)
		if modelPromptBound <= input.Profile.MaximumPromptTokens {
			promptBound = input.Profile.MaximumPromptTokens
		}
	}
	if input.Image != nil {
		if !input.Profile.visionDimensions(*input.Image) {
			return TextQuote{}, ErrTextEnvelope
		}
		promptBound += input.Profile.visionTokens(*input.Image)
		wireBound += base64.StdEncoding.EncodedLen(input.Image.ByteLength) + len("data:"+input.Image.MediaType+";base64,")
	}
	for _, image := range input.Images {
		visionTokens := SingleImagePromptTokenBound
		if sharedVision {
			visionTokens = input.Profile.visionTokens(image)
		}
		promptBound += visionTokens
		wireBound += base64.StdEncoding.EncodedLen(image.ByteLength) + len("data:"+image.MediaType+";base64,")
	}
	if input.Budget != (TextBudgetRequest{}) && input.Budget.AllocationVersion != MiniTextAllocationV1 && input.Budget.AllocationVersion != RegisteredPlainChatAllocationV1 && !multiImageBudget && !imageAnalysisBudget {
		quote, err := quoteDynamicText(input, profileDigest, wire, wireBound-len(wire)-framingBytes)
		if err != nil {
			return TextQuote{}, err
		}
		return bindTextTaskBudget(quote, input.TaskBudget)
	}
	if publicGRSaiImageBudget {
		quote, err := quoteGRSaiEstimatedImagePlanning(input, profileDigest, wire, int64(wireBound)+16<<10)
		if err != nil {
			return TextQuote{}, err
		}
		return bindTextTaskBudget(quote, input.TaskBudget)
	}
	if trialImageBudget {
		quote, err := quoteProductImageTrial(input, profileDigest, wire, int64(wireBound)+16<<10)
		if err != nil {
			return TextQuote{}, err
		}
		return bindTextTaskBudget(quote, input.TaskBudget)
	}
	if input.Profile.AdapterPolicyVersion == BailianProductVisionPolicy {
		sources, format, ok := BailianProductVisionOutputFormat(input.Prompt, len(input.Images))
		if !ok {
			return TextQuote{}, ErrTextEnvelope
		}
		for _, source := range sources {
			label, _ := json.Marshal(source)
			promptBound += int64(len(label))
			wireBound += len(label)
		}
		promptBound += int64(len(format))
		wireBound += len(format)
	}
	if wireBound > input.Profile.MaximumInputBytes || promptBound > input.Profile.MaximumPromptTokens {
		return TextQuote{}, ErrTextInputLimit
	}
	if imageAnalysisBudget {
		quote, err := quoteImageAnalysis(input, profileDigest, wire, promptBound, int64(wireBound))
		if err != nil {
			return TextQuote{}, err
		}
		return bindTextTaskBudget(quote, input.TaskBudget)
	}
	if input.DirectImagePlanning {
		output := min(input.Profile.MaximumCompletionTokens, chatImageModelContext-promptBound)
		if output <= 0 {
			return TextQuote{}, ErrTextInputLimit
		}
		cost, err := input.Profile.CostFor(promptBound, output)
		if err != nil || cost <= 0 {
			return TextQuote{}, ErrTextBudgetInsufficient
		}
		points, err := input.Profile.OfficialTariff.ReserveTextMicropoints(promptBound, output)
		if err != nil || points <= 0 {
			return TextQuote{}, ErrTextBudgetInsufficient
		}
		effective := EffectiveTextBudget{ContextInputTokens: promptBound, BillableInputTokens: promptBound,
			OutputTokens: output, WireBytes: int64(wireBound), MaximumMicropoints: points}
		hash, err := dynamicTextInputHash(InvocationDirectSettlementV1, wire, TextBudgetRequest{}, effective, TextEstimate{})
		if err != nil {
			return TextQuote{}, err
		}
		return TextQuote{BillingMode: input.Profile.BillingMode, InputHash: hash, ProfileDigest: profileDigest,
			Currency: input.Profile.Currency, MaximumTokens: promptBound + output, MaximumCostMicros: cost, EffectiveBudget: effective}, nil
	}
	if multiImageBudget {
		quote, err := quoteMultiImages(input, profileDigest, wire, promptBound, int64(wireBound))
		if err != nil {
			return TextQuote{}, err
		}
		return bindTextTaskBudget(quote, input.TaskBudget)
	}
	if input.Profile.OwnedEnterpriseText() {
		if input.TaskBudget != (TextTaskBudget{}) && !input.TaskBudget.ValidFor(input.Profile) {
			return TextQuote{}, ErrTextBudgetInsufficient
		}
		if input.Budget == (TextBudgetRequest{}) {
			input.Budget = MiniTextBudget(input.Profile, input.Profile.MaximumPromptTokens+input.Profile.MaximumCompletionTokens, 0, 1, 0)
		}
		if input.TaskBudget != (TextTaskBudget{}) {
			input.Budget.TokensRemaining = min(input.Budget.TokensRemaining, input.TaskBudget.Tokens)
			input.Budget.ModelCallsRemaining = min(input.Budget.ModelCallsRemaining, input.TaskBudget.ModelCalls)
		}
	} else if input.Profile.PlatformOpenAIText() || input.Profile.PlatformPresetText() {
		input.Budget = input.Profile.platformTextBudget(input.Budget, input.TaskBudget)
	}
	if input.Budget.AllocationVersion == MiniTextAllocationV1 || input.Budget.AllocationVersion == RegisteredPlainChatAllocationV1 {
		quote, err := quoteMiniText(input, profileDigest, wire, promptBound)
		if err != nil {
			return TextQuote{}, err
		}
		return bindTextTaskBudget(quote, input.TaskBudget)
	}
	sum := sha256.Sum256(wire)
	quote := TextQuote{InputHash: hex.EncodeToString(sum[:]), ProfileDigest: profileDigest, BillingMode: input.Profile.BillingMode,
		MaximumTokens: promptBound + input.Profile.MaximumCompletionTokens, Currency: input.Profile.Currency}
	if quote.BillingMode != ModelUsageOnly {
		quote.MaximumCostMicros, err = input.Profile.CostFor(promptBound, input.Profile.MaximumCompletionTokens)
		if err != nil {
			return TextQuote{}, err
		}
	}
	return bindTextTaskBudget(quote, input.TaskBudget)
}

func bindTextTaskBudget(quote TextQuote, budget TextTaskBudget) (TextQuote, error) {
	if budget == (TextTaskBudget{}) {
		return quote, nil
	}
	if !budget.Covers(quote) {
		return TextQuote{}, ErrTextBudgetInsufficient
	}
	envelope, err := json.Marshal(struct {
		Version, InputHash string
		Budget             TextTaskBudget
	}{WorkbenchTaskBudgetVersion, quote.InputHash, budget})
	if err != nil {
		return TextQuote{}, ErrTextEnvelope
	}
	digest := sha256.Sum256(envelope)
	quote.InputHash = hex.EncodeToString(digest[:])
	return quote, nil
}
