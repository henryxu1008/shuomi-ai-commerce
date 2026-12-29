package aicapability

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

var ErrTextCapacityUnknown = errors.New("dynamic text capacity is unverified")
var ErrTextBudgetInsufficient = errors.New("dynamic text budget is insufficient")

// TextCapacityEvidence is an operator-verified, expiring Responses contract.
// The strict version certifies both per-byte bounds. An estimate policy
// instead uses the stated framing and margin to estimate a complete input.
type TextCapacityEvidence struct {
	EstimatePolicy          TextEstimatePolicy `json:",omitzero"`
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
	maxWire := int64(1 << 20)
	if e.Version == ProductImageTrialAllocationV1 && e.EstimatePolicy.Version == ProductImageTrialAllocationV1 ||
		e.Version == GRSaiPublicProductImageAllocationV1 && e.EstimatePolicy.Scope == GRSaiPublicProductImageRiskScope {
		maxWire = MaximumChatImageWire
	}
	common := validTextFact(e.Version, 128) && validTextFact(e.PriceVersion, 128) &&
		validTextFact(e.EndpointDigest, 128) && e.ValidUntil > 0 &&
		e.ContextTokens > 0 && e.ContextTokens <= 1<<24 &&
		e.InputTokens > 0 && e.InputTokens <= e.ContextTokens &&
		e.OutputTokens > 0 && e.OutputTokens <= e.ContextTokens &&
		e.WireBytes > 0 && e.WireBytes <= maxWire && e.ContextFraming > 0 && e.ContextFraming <= e.InputTokens &&
		e.OutputIncludesReasoning
	if e.EstimatePolicy == (TextEstimatePolicy{}) {
		return common && e.BillingFraming > 0 && e.BillingFraming <= 1<<20
	}
	return common && e.BillingFraming == 0 && e.EstimatePolicy.valid()
}

func (e TextCapacityEvidence) CurrentAt(now time.Time) bool {
	return e.Valid() && now.Unix() < e.ValidUntil
}

func validTextDigest(value string) bool {
	if len(value) != sha256.Size*2 {
		return false
	}
	raw, err := hex.DecodeString(value)
	return err == nil && hex.EncodeToString(raw) == value
}

func (p TextEstimatePolicy) SameRiskControl(other TextEstimatePolicy) bool {
	return p.Version == other.Version && p.Scope == other.Scope && p.HoldMicropoints == other.HoldMicropoints
}

func (e TextCapacityEvidence) UsesEstimate() bool { return e.EstimatePolicy != (TextEstimatePolicy{}) }

func (e TextCapacityEvidence) MatchesProfile(p ModelProfile) bool {
	return e.Valid() && e.EndpointDigest == p.EndpointIdentityDigest && e.PriceVersion == p.OfficialTariff.PriceVersion &&
		(p.AdapterKind == "openai-responses" || p.AdapterKind == "bailian-responses") &&
		p.BillingMode == ModelPlatformPoints && p.OfficialTariff.IsReferenceEstimate()
}

// PlanningTokenBounds carries the current, separately qualified shared planning bounds.
type PlanningTokenBounds struct {
	InputTokens, OutputTokens int64
}

// TextBudgetRequest is frozen by the server at the original quote boundary.
// Resource and Run still authorize spending through their original owners.
type TextBudgetRequest struct {
	AllocationVersion     string `json:",omitempty"`
	Capacity              TextCapacityEvidence
	MinimumOutput         int64
	DesiredOutput         int64
	TokensRemaining       int64
	CostMicrosRemaining   int64
	PointsRemaining       int64
	ModelCallsRemaining   int  `json:",omitempty"`
	StrictProductPlanning bool `json:",omitempty"`
}

func (b TextBudgetRequest) ValidStrictProductPlanning(profile ModelProfile) bool {
	return b.StrictProductPlanning && b.AllocationVersion == QualifiedTextAllocationV1 &&
		b.MinimumOutput == 0 && b.DesiredOutput == 0 && b.ModelCallsRemaining > 0 &&
		b.TokensRemaining > 0 && b.CostMicrosRemaining > 0 && b.PointsRemaining > 0 &&
		profile.AdapterKind == "bailian-responses" && profile.UsesProductPlanning() &&
		!b.Capacity.UsesEstimate() && b.Capacity.MatchesProfile(profile)
}

// FitsRemaining checks the frozen planning inputs without rereading or changing the point quote.
func (b TextBudgetRequest) FitsRemaining(tokens, costMicros int64, modelCalls int) bool {
	return b.AllocationVersion == QualifiedTextAllocationV1 && b.MinimumOutput == 0 && b.DesiredOutput == 0 &&
		b.TokensRemaining > 0 && b.TokensRemaining <= tokens &&
		b.CostMicrosRemaining > 0 && b.CostMicrosRemaining <= costMicros &&
		b.ModelCallsRemaining > 0 && b.ModelCallsRemaining <= modelCalls && b.PointsRemaining > 0
}

type EffectiveTextBudget struct {
	ContextInputTokens  int64
	BillableInputTokens int64
	OutputTokens        int64
	WireBytes           int64
	MaximumMicropoints  int64
}

const (
	QualifiedTextAllocationV1      = "qualified-text-allocation-v1"
	CommerceCountedAllocationV1    = "commerce-counted-allocation-v1"
	WorkbenchSkillEstimateV1       = "workbench-skill-estimate-v1"
	WorkbenchProjectPlanEstimateV1 = "workbench-project-plan-estimate-v1"
	MiniTextAllocationV1           = "mini-text-allocation-v1"
	OpenAIMiniTextPolicy           = "openai-mini-text-v1"
	OfficialOpenAITextEndpoint     = "https://api.openai.com/v1"
)

// OfficialMiniTextShape describes the deployment anchor before channel registration.
func (p ModelProfile) OfficialMiniTextShape() bool {
	endpoint := sha256.Sum256([]byte(OfficialOpenAITextEndpoint))
	return !p.hasOwnedTextBinding() && p.ProviderID == "openai" && p.ModelID == SingleImageMiniModel &&
		p.AdapterKind == "openai-compatible" && p.AdapterPolicyVersion == OpenAIMiniTextPolicy &&
		p.UsageMappingVersion == "openai-text-v1" && p.ImagePromptTokenEstimate == 0 &&
		p.EndpointIdentityDigest == hex.EncodeToString(endpoint[:])
}

func (p ModelProfile) SupportsMiniTextAllocation() bool {
	return p.OfficialMiniTextShape() && IsScopedCommandID("uc-", p.ConnectionID)
}

// TextPurposeSpendLimits carries the existing platform limits for one purpose.
// A zero point limit leaves the member budget in force.
type TextPurposeSpendLimits struct {
	MaximumCostMicros  int64
	MaximumMicropoints int64
}

func (l TextPurposeSpendLimits) Covers(cost, points int64) bool {
	return l.MaximumCostMicros > 0 && cost > 0 && cost <= l.MaximumCostMicros &&
		l.MaximumMicropoints >= 0 && points > 0 && (l.MaximumMicropoints == 0 || points <= l.MaximumMicropoints)
}

func MiniTextBudget(profile ModelProfile, tokens, costMicros int64, modelCalls int, points int64) TextBudgetRequest {
	if profile.BillingMode == ModelUsageOnly {
		costMicros, points = 0, 0
	}
	return TextBudgetRequest{AllocationVersion: MiniTextAllocationV1, TokensRemaining: tokens,
		CostMicrosRemaining: costMicros, ModelCallsRemaining: modelCalls, PointsRemaining: points}
}

const dynamicTextBudgetVersion = "responses-dynamic-text-v1"
const estimatedTextBudgetVersion = "responses-estimated-text-v1"

// AuthorizedTextBudgetVersion freezes a business start using current server-side allowance.
const AuthorizedTextBudgetVersion = "responses-authorized-budget-v1"

const WorkbenchTaskBudgetVersion = "workbench-text-task-budget-v1"
const WorkbenchDirectContentBudgetVersion = "workbench-direct-content-budget-v1"

const workbenchDirectEvidenceVersion = "workbench-direct-content-evidence-v1/"

func WorkbenchDirectEvidenceBudget(digest string) string {
	return workbenchDirectEvidenceVersion + digest
}

func WorkbenchDirectEvidenceDigest(version string) string {
	digest, ok := strings.CutPrefix(version, workbenchDirectEvidenceVersion)
	if !ok || !validTextDigest(digest) {
		return ""
	}
	return digest
}

func IsWorkbenchDirectContentBudget(version string) bool {
	return version == WorkbenchDirectContentBudgetVersion || WorkbenchDirectEvidenceDigest(version) != ""
}

// WorkbenchSkillEstimateShape describes the managed model before RouteConfig
// injects the selected tariff and exact purpose evidence.
func (p ModelProfile) WorkbenchSkillEstimateShape() bool {
	return p.AdapterKind == "bailian-responses" && p.ProviderID == "bailian" &&
		p.ModelID == "qwen4-max" && p.BillingMode != ModelUsageOnly
}

// RequiresWorkbenchSkillBudget also recognizes an admitted route with missing
// evidence, so loss of qualification cannot reactivate the fixed quote.
func (p ModelProfile) RequiresWorkbenchSkillBudget() bool {
	return p.WorkbenchSkillEstimateShape() && p.BillingMode == ModelPlatformPoints
}

func (e TextCapacityEvidence) AllowsWorkbenchSkillEstimate(p ModelProfile, op Operation, limits TextPurposeSpendLimits, now time.Time) bool {
	return p.SupportsWorkbenchSkillEstimate(op) && e.UsesEstimate() && e.CurrentAt(now) && e.MatchesProfile(p) && limits.MaximumCostMicros > 0
}

func (p ModelProfile) SupportsWorkbenchSkillEstimate(operation Operation) bool {
	return p.RequiresWorkbenchSkillBudget() &&
		(operation == OperationAIWorkbenchChatIntent && p.AdapterPolicyVersion == BailianMediumResponsesPolicy ||
			operation == OperationAIWorkbenchSkillAuthoring && p.AdapterPolicyVersion == BailianSkillAuthoringJSONPolicy)
}

func (p ModelProfile) SupportsWorkbenchProjectPlanEstimate(operation Operation) bool {
	return operation == OperationAIWorkbenchProjectPlan && p.RequiresWorkbenchSkillBudget() &&
		p.AdapterPolicyVersion == BailianEstimatedProjectPlanPolicy
}

func (b TextBudgetRequest) validWorkbenchEstimate(p ModelProfile, task TextTaskBudget) bool {
	return b.Capacity.UsesEstimate() && b.Capacity.MatchesProfile(p) &&
		task.ValidFor(p) && !b.StrictProductPlanning && b.MinimumOutput == 0 && b.DesiredOutput == 0 &&
		b.TokensRemaining > 0 && b.TokensRemaining <= task.Tokens &&
		b.CostMicrosRemaining > 0 && b.CostMicrosRemaining <= task.CostMicros &&
		b.PointsRemaining > 0 && b.ModelCallsRemaining > 0 && b.ModelCallsRemaining <= task.ModelCalls
}

// TextTaskBudget bounds a Workbench task independently of its first call's
// pricing and capacity evidence. Usage-only channels have no monetary bound.
type TextTaskBudget struct {
	Tokens, CostMicros int64
	ModelCalls         int
	Currency           string
}

func (b TextTaskBudget) ValidFor(p ModelProfile) bool {
	if b.Tokens <= 0 || b.ModelCalls <= 0 || b.Currency != p.Currency {
		return false
	}
	if p.BillingMode == ModelUsageOnly {
		return b.Currency == "" && b.CostMicros == 0
	}
	return b.Currency != "" && b.CostMicros > 0
}

func (b TextTaskBudget) Covers(q TextQuote) bool {
	return b.ModelCalls > 0 && q.Currency == b.Currency && q.MaximumTokens > 0 &&
		q.MaximumTokens <= b.Tokens && q.MaximumCostMicros >= 0 && q.MaximumCostMicros <= b.CostMicros
}

const TextEstimatedUsageExceededCode = "estimated_text_usage_exceeds_capacity"

// TextEstimatePolicy qualifies a specific Responses publication for managed
// exposure. Aggregate limits and availability are decided by Resource.
type TextEstimatePolicy struct {
	Version                   string
	Scope                     string
	HoldMicropoints           int64
	InputMarginBPS            int64
	InputUsageMatchesCapacity bool
}

func (p TextEstimatePolicy) valid() bool {
	return validTextFact(p.Version, 128) && validTextFact(p.Scope, 128) &&
		p.HoldMicropoints > 0 && p.InputMarginBPS > 0 && p.InputMarginBPS <= 10_000
}

func (p TextEstimatePolicy) reserveInput(estimated int64) int64 {
	return estimated + (estimated*p.InputMarginBPS+9999)/10_000
}

// TextEstimate freezes the figures that the original invocation and Resource
// owners check independently from the physical capability limits.
type TextEstimate struct {
	AllocationVersion    string `json:",omitempty"`
	Capacity             TextCapacityEvidence
	EstimatedInput       int64
	ReservedInput        int64
	OutputLimit          int64
	WireBytes            int64
	EstimatedMicropoints int64
	CustomerMicropoints  int64
}

func (e TextEstimate) Valid(tariff OfficialModelTariff) bool {
	switch e.AllocationVersion {
	case "", WorkbenchSkillEstimateV1, WorkbenchProjectPlanEstimateV1, ProductImageTrialAllocationV1, GRSaiPublicProductImageAllocationV1:
	default:
		return false
	}
	visual := e.AllocationVersion == GRSaiPublicProductImageAllocationV1
	if visual != (e.Capacity.EstimatePolicy.Scope == GRSaiPublicProductImageRiskScope) ||
		!e.Capacity.Valid() || e.Capacity.EstimatePolicy == (TextEstimatePolicy{}) ||
		!tariff.IsReferenceEstimate() || tariff.PriceVersion != e.Capacity.PriceVersion ||
		e.EstimatedInput <= 0 || e.EstimatedInput > e.Capacity.InputTokens ||
		e.ReservedInput != e.Capacity.EstimatePolicy.reserveInput(e.EstimatedInput) ||
		e.ReservedInput > e.Capacity.InputTokens || e.OutputLimit <= 0 || e.OutputLimit > e.Capacity.OutputTokens ||
		e.OutputLimit > e.Capacity.ContextTokens-e.ReservedInput || e.WireBytes <= 0 || e.WireBytes > e.Capacity.WireBytes {
		return false
	}
	estimate, err := tariff.estimateTextMicropoints(e.EstimatedInput, e.OutputLimit)
	ceiling, ceilingErr := tariff.estimateTextMicropoints(e.ReservedInput, e.OutputLimit)
	return err == nil && ceilingErr == nil && e.EstimatedMicropoints == estimate && e.CustomerMicropoints == ceiling
}

// AllowsInvocation is shared by the Invocation and Resource owners when accepting
// a persisted estimated dispatch or receipt, independently of a live publication.
func (e TextEstimate) AllowsInvocation(fact InvocationRecord) bool {
	switch e.AllocationVersion {
	case GRSaiPublicProductImageAllocationV1:
		return fact.ProviderID == "grsai" && fact.ModelID == GRSaiProductVisionModel &&
			fact.Operation == OperationProductImagePlanning && fact.AgentRunID == "" && fact.BusinessTaskID != "" &&
			fact.PromptKey == ProductImageEvidenceSchemaVersion && fact.PromptVersion == GRSaiPublicProductImagePromptVersion &&
			fact.OfficialTariff.Channel == GRSaiPublicProductImagePriceChannel && e.Capacity.Version == GRSaiPublicProductImageAllocationV1 && e.Capacity.EstimatePolicy.Scope == GRSaiPublicProductImageRiskScope
	case ProductImageTrialAllocationV1:
		return fact.ProviderID == "grsai" && fact.ModelID == GRSaiProductVisionModel &&
			fact.Operation == OperationProductImagePlanning && fact.AgentRunID == "" && fact.BusinessTaskID != "" &&
			fact.PromptKey == ProductImageObservationSchema && fact.PromptVersion == ProductImageObservationPrompt &&
			fact.OfficialTariff.Channel == productImageTrialChannel && e.Capacity.Version == ProductImageTrialAllocationV1 &&
			e.Capacity.EstimatePolicy.Scope == ProductImageTrialScope(fact.TenantID, fact.BusinessTaskID)
	case WorkbenchSkillEstimateV1:
		return fact.ProviderID == "bailian" && fact.ModelID == "qwen4-max" &&
			(fact.Operation == OperationAIWorkbenchChatIntent || fact.Operation == OperationAIWorkbenchSkillAuthoring)
	case WorkbenchProjectPlanEstimateV1:
		return fact.ProviderID == "bailian" && fact.ModelID == "qwen4-max" && fact.Operation == OperationAIWorkbenchProjectPlan
	case "":
		return fact.Operation == OperationAIWorkbenchChatPlan || fact.Operation == OperationProductContentDecision
	default:
		return false
	}
}

func (e TextEstimate) UsageExceedsCapacity(promptTokens, outputTokens int64) bool {
	return outputTokens > e.OutputLimit || e.Capacity.EstimatePolicy.InputUsageMatchesCapacity &&
		(promptTokens > e.Capacity.InputTokens || promptTokens > e.Capacity.ContextTokens-outputTokens)
}

// TextProfileSnapshot extends an existing opaque model-profile slot. A reader
// of the legacy profile shape cannot execute the nested versioned shape.
type TextProfileSnapshot struct {
	Version               string
	AllocationVersion     string            `json:",omitempty"`
	FrozenExecutionBudget TextBudgetRequest `json:",omitzero"`
	Profile               ModelProfile
	Capacity              TextCapacityEvidence `json:",omitzero"`
	Budget                TextBudgetRequest    `json:",omitzero"`
	TaskBudget            TextTaskBudget       `json:",omitzero"`
	EstimateApproval      string               `json:",omitempty"`
	EstimatedMicropoints  int64                `json:",omitempty"`
	MaximumMicropoints    int64                `json:",omitempty"`
}

func (s TextProfileSnapshot) Encode() ([]byte, error) {
	if s.AllocationVersion == RegisteredPlainChatAllocationV1 && s.Profile.PromptVersion != RegisteredPlainChatPrompt {
		return nil, ErrTextProfile
	}
	if s.AllocationVersion != MiniTextAllocationV1 && s.Capacity == (TextCapacityEvidence{}) &&
		s.Budget == (TextBudgetRequest{}) && s.TaskBudget == (TextTaskBudget{}) {
		if s.EstimateApproval != "" || s.EstimatedMicropoints != 0 || s.MaximumMicropoints != 0 ||
			s.AllocationVersion != "" || s.FrozenExecutionBudget != (TextBudgetRequest{}) {
			return nil, ErrTextProfile
		}
		return json.Marshal(s.Profile)
	}
	s.Version = s.contractVersion()
	if !s.valid() {
		return nil, ErrTextProfile
	}
	if s.AllocationVersion != "" {
		s.Version = s.AllocationVersion + "/" + s.Version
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
	if s.AllocationVersion != "" {
		version, found := strings.CutPrefix(s.Version, s.AllocationVersion+"/")
		if !found {
			return TextProfileSnapshot{}, ErrTextProfile
		}
		s.Version = version
	}
	if !s.valid() {
		return TextProfileSnapshot{}, ErrTextProfile
	}
	return s, nil
}

func (s TextProfileSnapshot) valid() bool {
	if s.FrozenExecutionBudget.StrictProductPlanning || s.Budget.StrictProductPlanning &&
		(s.AllocationVersion != QualifiedTextAllocationV1 || !s.Budget.ValidStrictProductPlanning(s.Profile)) {
		return false
	}
	if s.AllocationVersion == WorkbenchSkillEstimateV1 {
		return s.Version == WorkbenchTaskBudgetVersion && s.Profile.Validate() == nil &&
			s.Profile.SupportsWorkbenchSkillEstimate(OperationAIWorkbenchChatIntent) &&
			s.Budget.validWorkbenchEstimate(s.Profile, s.TaskBudget) &&
			s.Capacity == (TextCapacityEvidence{}) && s.FrozenExecutionBudget == (TextBudgetRequest{}) &&
			validTextDigest(s.EstimateApproval) && s.EstimatedMicropoints > 0 && s.MaximumMicropoints >= s.EstimatedMicropoints
	}
	if s.AllocationVersion == MiniTextAllocationV1 || s.AllocationVersion == RegisteredPlainChatAllocationV1 || MultiImageAllocation(s.AllocationVersion) {
		eligible := s.Profile.SupportsBoundedTextAllocation()
		switch s.AllocationVersion {
		case RegisteredPlainChatAllocationV1:
			eligible = s.Profile.registeredPlainChatSnapshot() && s.TaskBudget.ModelCalls == 1 && s.Budget.ModelCallsRemaining == 1
		case ChatImageAllocationV1:
			eligible = s.Profile.SupportsChatImageAllocation() && s.TaskBudget != (TextTaskBudget{})
		case ProductImagePlanningAllocationV1:
			eligible = s.Profile.SupportsProductImagePlanningAllocation() && s.TaskBudget != (TextTaskBudget{})
		}
		if !eligible || s.Profile.Validate() != nil ||
			s.Version != s.contractVersion() || s.Capacity != (TextCapacityEvidence{}) ||
			s.FrozenExecutionBudget != (TextBudgetRequest{}) || s.EstimateApproval != "" ||
			s.EstimatedMicropoints != 0 || s.MaximumMicropoints != 0 {
			return false
		}
		if s.TaskBudget == (TextTaskBudget{}) {
			return s.Budget == (TextBudgetRequest{})
		}
		return s.TaskBudget.ValidFor(s.Profile) && s.Budget.validFixedAllocation(s.Profile, s.AllocationVersion) &&
			s.Budget.TokensRemaining <= s.TaskBudget.Tokens && s.Budget.CostMicrosRemaining <= s.TaskBudget.CostMicros &&
			s.Budget.ModelCallsRemaining <= s.TaskBudget.ModelCalls
	}
	if s.AllocationVersion == "" {
		if s.Budget.AllocationVersion != "" || s.FrozenExecutionBudget != (TextBudgetRequest{}) {
			return false
		}
	} else {
		if s.AllocationVersion != QualifiedTextAllocationV1 ||
			(s.Budget == (TextBudgetRequest{}) && s.Capacity == (TextCapacityEvidence{})) ||
			(s.Budget != (TextBudgetRequest{}) && s.Budget.AllocationVersion != s.AllocationVersion) {
			return false
		}
		if s.Capacity.UsesEstimate() {
			if s.FrozenExecutionBudget.AllocationVersion != s.AllocationVersion ||
				s.FrozenExecutionBudget.Capacity != s.Capacity || len(s.EstimateApproval) != 64 {
				return false
			}
		} else if s.FrozenExecutionBudget != (TextBudgetRequest{}) {
			return false
		}
	}
	if s.TaskBudget != (TextTaskBudget{}) {
		return s.Version == WorkbenchTaskBudgetVersion && s.Profile.Validate() == nil &&
			s.TaskBudget.ValidFor(s.Profile) && s.Capacity == (TextCapacityEvidence{}) &&
			s.EstimateApproval == "" && s.EstimatedMicropoints == 0 && s.MaximumMicropoints == 0 &&
			!s.Budget.Capacity.UsesEstimate() &&
			(s.Budget == (TextBudgetRequest{}) || s.Budget.Capacity.MatchesProfile(s.Profile))
	}
	estimateAuthorized := s.Version == AuthorizedTextBudgetVersion || IsWorkbenchDirectContentBudget(s.Version) && s.Capacity.UsesEstimate()
	if IsWorkbenchDirectContentBudget(s.Version) &&
		(s.Budget != (TextBudgetRequest{}) || s.AllocationVersion != QualifiedTextAllocationV1 || !s.Capacity.MatchesProfile(s.Profile)) {
		return false
	}
	return s.Version == s.contractVersion() && s.Profile.Validate() == nil &&
		(!estimateAuthorized || len(s.EstimateApproval) == 64) &&
		(s.EstimateApproval == "" || (s.Version == estimatedTextBudgetVersion || estimateAuthorized) && len(s.EstimateApproval) == 64) &&
		(s.EstimatedMicropoints == 0 && s.MaximumMicropoints == 0 ||
			s.Capacity.UsesEstimate() && s.EstimateApproval != "" && s.EstimatedMicropoints > 0 && s.MaximumMicropoints >= s.EstimatedMicropoints) &&
		(s.Capacity.MatchesProfile(s.Profile) && s.Budget == (TextBudgetRequest{}) ||
			s.Capacity == (TextCapacityEvidence{}) && s.Budget.Capacity.MatchesProfile(s.Profile))
}

func (s TextProfileSnapshot) contractVersion() string {
	if s.TaskBudget != (TextTaskBudget{}) {
		return WorkbenchTaskBudgetVersion
	}
	if IsWorkbenchDirectContentBudget(s.Version) {
		return s.Version
	}
	if s.Capacity.UsesEstimate() || s.Budget.Capacity.UsesEstimate() {
		if s.Version == AuthorizedTextBudgetVersion {
			return s.Version
		}
		return estimatedTextBudgetVersion
	}
	return dynamicTextBudgetVersion
}

func quoteDynamicText(input TextInputIdentity, profileDigest string, legacyEnvelope []byte, formatBytes int) (TextQuote, error) {
	p, budget := input.Profile, input.Budget
	e := budget.Capacity
	workbenchSkill := budget.AllocationVersion == WorkbenchSkillEstimateV1 && p.SupportsWorkbenchSkillEstimate(input.Operation)
	projectPlan := budget.AllocationVersion == WorkbenchProjectPlanEstimateV1 && p.SupportsWorkbenchProjectPlanEstimate(input.Operation)
	if !e.MatchesProfile(p) || budget.StrictProductPlanning &&
		(input.Operation != OperationAIWorkbenchChatPlan || !input.ProductPlanning || !budget.ValidStrictProductPlanning(p)) ||
		(!workbenchSkill && !projectPlan && input.Operation != OperationAIWorkbenchChatPlan && input.Operation != OperationProductContentDecision) ||
		input.Image != nil || len(input.Images) != 0 || input.ChatTextSkill {
		return TextQuote{}, ErrTextCapacityUnknown
	}
	minimumOutput, desiredOutput := budget.MinimumOutput, budget.DesiredOutput
	switch budget.AllocationVersion {
	case QualifiedTextAllocationV1, WorkbenchSkillEstimateV1, WorkbenchProjectPlanEstimateV1:
		if minimumOutput != 0 || desiredOutput != 0 || budget.ModelCallsRemaining <= 0 {
			return TextQuote{}, ErrTextBudgetInsufficient
		}
		minimumOutput, desiredOutput = 16, e.OutputTokens // Responses wire minimum and qualified maximum.
	case "":
		if minimumOutput < 16 || desiredOutput < minimumOutput {
			return TextQuote{}, ErrTextBudgetInsufficient
		}
	default:
		return TextQuote{}, ErrTextBudgetInsufficient
	}
	if budget.TokensRemaining <= 0 || budget.CostMicrosRemaining <= 0 || budget.PointsRemaining <= 0 {
		return TextQuote{}, ErrTextBudgetInsufficient
	}
	textBytes := int64(len(input.System)) + int64(len(input.Prompt)) + int64(formatBytes)
	contextInput, billableInput := textBytes+e.ContextFraming, textBytes+e.BillingFraming
	wireBytes := min(int64(p.MaximumInputBytes), e.WireBytes)
	inputLimit, outputLimit, billingInputLimit := min(e.InputTokens, p.MaximumPromptTokens), min(e.OutputTokens, p.MaximumCompletionTokens), p.MaximumPromptTokens
	priceCost, pricePoints := p.CostFor, p.OfficialTariff.ReserveTextMicropoints
	var estimated TextEstimate
	version := dynamicTextBudgetVersion
	if e.EstimatePolicy != (TextEstimatePolicy{}) {
		estimated = TextEstimate{Capacity: e, EstimatedInput: contextInput, ReservedInput: e.EstimatePolicy.reserveInput(contextInput), WireBytes: wireBytes}
		if workbenchSkill || projectPlan {
			estimated.AllocationVersion = budget.AllocationVersion
		}
		contextInput, billableInput = estimated.ReservedInput, estimated.ReservedInput
		inputLimit, outputLimit, billingInputLimit = e.InputTokens, e.OutputTokens, e.InputTokens
		priceCost, pricePoints = p.textReferenceCost, p.OfficialTariff.estimateTextMicropoints
		version = estimatedTextBudgetVersion
	}
	if textBytes >= wireBytes || contextInput > inputLimit || billableInput > billingInputLimit ||
		e.ContextTokens-contextInput < minimumOutput {
		return TextQuote{}, ErrTextInputLimit
	}
	upper := min(outputLimit, e.ContextTokens-contextInput,
		desiredOutput, budget.TokensRemaining-billableInput)
	selected := EffectiveTextBudget{ContextInputTokens: contextInput, BillableInputTokens: billableInput, WireBytes: wireBytes}
	output, selectedCost, points, err := fitTextOutput(minimumOutput, upper, billableInput, budget, priceCost, pricePoints)
	if err != nil {
		return TextQuote{}, err
	}
	selected.OutputTokens, selected.MaximumMicropoints = output, points
	if version == estimatedTextBudgetVersion {
		estimated.OutputLimit, estimated.CustomerMicropoints = selected.OutputTokens, selected.MaximumMicropoints
		points, err := pricePoints(estimated.EstimatedInput, estimated.OutputLimit)
		if err != nil {
			return TextQuote{}, err
		}
		estimated.EstimatedMicropoints = points
	}
	inputHash, err := dynamicTextInputHash(version, legacyEnvelope, budget, selected, estimated)
	if err != nil {
		return TextQuote{}, err
	}
	var approvalDigest string
	if version == estimatedTextBudgetVersion {
		// The approval predates creation of a Run or task. Bind the content
		// and exact authorization independently from those later identities.
		approved, err := json.Marshal(struct {
			Version, Organization, Actor, Member string
			Operation                            Operation
			Profile, System, Prompt              string
			Estimate                             TextEstimate
		}{version, input.OrganizationID, input.ActorID, input.MemberID, input.Operation, profileDigest, input.System, input.Prompt, estimated})
		if err != nil {
			return TextQuote{}, ErrTextEnvelope
		}
		digest := sha256.Sum256(approved)
		approvalDigest = hex.EncodeToString(digest[:])
	}
	return TextQuote{BillingMode: p.BillingMode, InputHash: inputHash, ProfileDigest: profileDigest,
		MaximumTokens: billableInput + selected.OutputTokens, MaximumCostMicros: selectedCost, Currency: p.Currency,
		EffectiveBudget: selected, Estimate: estimated, ApprovalDigest: approvalDigest}, nil
}

func (b TextBudgetRequest) validFixedAllocation(profile ModelProfile, version string) bool {
	if b.StrictProductPlanning || b.AllocationVersion != version || b.Capacity != (TextCapacityEvidence{}) ||
		b.MinimumOutput != 0 || b.DesiredOutput != 0 || b.TokensRemaining <= 0 || b.ModelCallsRemaining <= 0 {
		return false
	}
	if profile.BillingMode == ModelUsageOnly {
		return b.CostMicrosRemaining == 0 && b.PointsRemaining == 0
	}
	return b.CostMicrosRemaining > 0 && b.PointsRemaining > 0
}

func quoteMiniText(input TextInputIdentity, profileDigest string, envelope []byte, promptBound int64) (TextQuote, error) {
	p, budget := input.Profile, input.Budget
	plain := budget.AllocationVersion == RegisteredPlainChatAllocationV1 && p.RegisteredPlainChatProfile() && input.PlainReplyPurpose()
	if !plain && !p.SupportsBoundedTextAllocation() ||
		(input.Operation != OperationAIWorkbenchChatPlan && input.Operation != OperationProductContentDecision &&
			!(input.Operation == OperationProductAgentDecision && p.IsSharedProductTitle()) && !p.IsSharedDecision(input.Operation) &&
			input.Operation != OperationAIWorkbenchChatIntent && input.Operation != OperationAIWorkbenchSkillAuthoring &&
			input.Operation != OperationAIWorkbenchStoreRoute) ||
		input.ChatTextSkill && (input.Operation != OperationAIWorkbenchChatPlan || !input.TaskBudget.ValidFor(p)) ||
		input.Image != nil || len(input.Images) != 0 {
		return TextQuote{}, ErrTextEnvelope
	}
	if !budget.validFixedAllocation(p, budget.AllocationVersion) || budget.AllocationVersion != MiniTextAllocationV1 && !plain {
		return TextQuote{}, ErrTextBudgetInsufficient
	}
	upper := min(p.MaximumCompletionTokens, budget.TokensRemaining-promptBound)
	if upper <= 0 || p.OwnedEnterpriseText() && (upper < 16 || p.AdapterPolicyVersion == PlatformBailianTextPolicy && upper <= BailianPlainChatVerificationOutputTolerance) {
		return TextQuote{}, ErrTextBudgetInsufficient
	}
	effective := EffectiveTextBudget{ContextInputTokens: promptBound, BillableInputTokens: promptBound,
		OutputTokens: upper, WireBytes: min(int64(p.MaximumInputBytes), promptBound-128)}
	var cost int64
	if p.BillingMode != ModelUsageOnly {
		minimum := int64(1)
		if p.PlatformBailianText() {
			minimum += BailianPlainChatVerificationOutputTolerance
		} else if p.PlatformOpenAIText() || p.PlatformPresetText() {
			minimum = 16
		}
		output, selectedCost, points, err := fitTextOutput(minimum, upper, promptBound, budget, p.CostFor, p.OfficialTariff.ReserveTextMicropoints)
		if err != nil {
			return TextQuote{}, err
		}
		effective.OutputTokens, effective.MaximumMicropoints, cost = output, points, selectedCost
	}
	hash, err := dynamicTextInputHash(budget.AllocationVersion, envelope, budget, effective, TextEstimate{})
	if err != nil {
		return TextQuote{}, err
	}
	return TextQuote{BillingMode: p.BillingMode, InputHash: hash, ProfileDigest: profileDigest, Currency: p.Currency,
		MaximumTokens: promptBound + effective.OutputTokens, MaximumCostMicros: cost, EffectiveBudget: effective}, nil
}

func fitTextOutput(minimumOutput, upper, inputTokens int64, budget TextBudgetRequest,
	priceCost, pricePoints func(int64, int64) (int64, error)) (int64, int64, int64, error) {
	var output, selectedCost, selectedPoints int64
	for lower := minimumOutput; lower <= upper; {
		candidate := lower + (upper-lower)/2
		cost, err := priceCost(inputTokens, candidate)
		if err != nil {
			return 0, 0, 0, err
		}
		points, err := pricePoints(inputTokens, candidate)
		if err != nil {
			return 0, 0, 0, err
		}
		if cost > budget.CostMicrosRemaining || points > budget.PointsRemaining {
			upper = candidate - 1
			continue
		}
		output, selectedCost, selectedPoints = candidate, cost, points
		lower = candidate + 1
	}
	if output == 0 {
		return 0, 0, 0, ErrTextBudgetInsufficient
	}
	return output, selectedCost, selectedPoints, nil
}

func dynamicTextInputHash(version string, envelope []byte, budget TextBudgetRequest, effective EffectiveTextBudget, estimate TextEstimate) (string, error) {
	frozen, err := json.Marshal(struct {
		Version   string
		Envelope  json.RawMessage
		Budget    TextBudgetRequest
		Effective EffectiveTextBudget
		Estimate  TextEstimate `json:",omitzero"`
	}{Version: version, Envelope: envelope, Budget: budget, Effective: effective, Estimate: estimate})
	if err != nil {
		return "", ErrTextEnvelope
	}
	sum := sha256.Sum256(frozen)
	return hex.EncodeToString(sum[:]), nil
}
