package einomodel

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/sirupsen/logrus"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/googleinteractions"
)

// QualifiedRoute is returned only by the current organization credential and
// deployment policy owner. The API key must never be stored in a Workbench or
// invocation receipt.
type QualifiedRoute struct {
	CredentialOwner               string
	ProductPlanningReady          bool
	ProjectSellingPointsPublished bool
	ProjectSellingPointsReady     bool
	TextCapacity                  aicapability.TextCapacityEvidence
	strictProductPlanningBounds   aicapability.PlanningTokenBounds
	TextPurposeSpendLimits        aicapability.TextPurposeSpendLimits
	ApprovedResponseWireDigest    string
	Profile                       aicapability.ModelProfile
	Endpoint                      string
	APIKey                        string
}

type InvocationLedger interface {
	aicapability.InvocationDispatchClaimer
	aicapability.InvocationRecorder
	aicapability.InvocationUsageReservation
}

// Commerce uses the existing direct-settlement owner. This check only reads
// the current account and already-claimed original round; it never holds funds.
type commerceDirectOwner interface {
	CommerceGoalDirectPrepared() bool
	CheckCommerceGoalSpend(context.Context, aicapability.InvocationRecord) error
}

// Both payers require the same original task authorization. Ordinary claims
// do not carry it and cannot substitute for this atomic owner operation.
type commerceGoalClaimer interface {
	ClaimCommerceGoalInvocation(context.Context, aicapability.InvocationRecord, aicapability.InvocationTaskBudget) (bool, error)
}

var ErrCommerceUsageExceeded = errors.New("observed commerce usage exceeded qualified bounds")

type InvocationTerminalReserver interface {
	ReserveInvocationTerminal(context.Context, string, string) (context.Context, func(), error)
}

// Each guarded dispatch owns its terminal context. It never reaches the
// transport. Failed acquisition leaves the original no-send path intact.
type terminalWriter struct {
	ctx     context.Context
	release func()
}

func (w *terminalWriter) reserve(ctx context.Context, ledger InvocationLedger, fact aicapability.InvocationRecord) error {
	pooled, ok := ledger.(InvocationTerminalReserver)
	if !ok {
		// Non-database ledgers have no pool to reserve. The production
		// ProductAgentInvocationLedger requires the reservation interface.
		if locked, _ := ctx.Value(skillFenceKey{}).(bool); locked {
			return ErrNotDispatched
		}
		return nil
	}
	reserved, release, err := pooled.ReserveInvocationTerminal(ctx, fact.TenantID, fact.InvocationID)
	if err != nil {
		return ErrNotDispatched
	}
	w.ctx, w.release = reserved, release
	if !dispatchContextActive(ctx) {
		return ErrNotDispatched
	}
	return nil
}

func (w *terminalWriter) close() {
	if w.release != nil {
		w.release()
	}
}

type skillFenceKey struct{}

// WithSkillFence identifies a final gate that keeps a Skill transaction
// open across the provider call. Its own reads can contend with that lock.
func WithSkillFence(ctx context.Context) context.Context {
	return context.WithValue(ctx, skillFenceKey{}, true)
}

// StrictProductPlanningProfile selects current strict bounds without changing the base route.
func (r QualifiedRoute) StrictProductPlanningProfile() (aicapability.ModelProfile, bool) {
	bounds, p := r.strictProductPlanningBounds, r.Profile
	if bounds == (aicapability.PlanningTokenBounds{}) || r.CredentialOwner != credential.PlatformOwner ||
		p.AdapterKind != string(AdapterBailianResponses) || !p.UsesProductPlanning() ||
		r.TextCapacity.UsesEstimate() || !r.TextCapacity.CurrentAt(time.Now()) || !r.TextCapacity.MatchesProfile(p) {
		return aicapability.ModelProfile{}, false
	}
	p.MaximumPromptTokens, p.MaximumCompletionTokens = bounds.InputTokens, bounds.OutputTokens
	return p, ValidRouteProfile(p, aicapability.OperationAIWorkbenchChatPlan)
}

// Executor uses the same native invocation and ResourceAIPoint owners for
// planning and Product Agent title text. Resolve and Authorize must read the
// current route and permission on every call, including the final handoff.
type Executor struct {
	Ledger    InvocationLedger
	Admission *BoundedAdmission
	Resolve   func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error)
	// Counted commerce must establish current metadata without decryption before claiming.
	ResolveCommerceMetadata func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error)
	Authorize               func(context.Context, aicapability.TextInputIdentity) error
	AuthorizeInvocation     func(context.Context, aicapability.InvocationRecord) error
	// Only an explicitly assembled image consumer can use the real-time admission gate.
	AuthorizeDirectImagePlanning func(context.Context, aicapability.InvocationRecord) error
	// Set only by the scoped Bailian product-image owner. A selected scope
	// must use the shared claim, including when its policy is unavailable.
	SharedImagePlanningPolicy func(context.Context, aicapability.TextInputIdentity) (aicapability.SharedPlatformSendPolicy, error)
	BaseTransport             http.RoundTripper
	// PresetTransport is restricted to a qualified platform preset. Other
	// models must never inherit a preset's DNS or credential policy.
	PresetTransport       http.RoundTripper
	PresetVisionTransport http.RoundTripper
	OwnedPresetTransport  http.RoundTripper
	Logger                *logrus.Entry `json:"-"`
}

func endpointDigest(endpoint string) string {
	sum := sha256.Sum256([]byte(endpoint))
	return hex.EncodeToString(sum[:])
}

func sameRoute(a, b QualifiedRoute) bool {
	ad, ae := a.Profile.Digest()
	bd, be := b.Profile.Digest()
	if a.CredentialOwner != b.CredentialOwner || ae != nil || be != nil || ad != bd || a.Endpoint != b.Endpoint ||
		!a.hasBoundEndpoint() ||
		a.APIKey == "" || b.APIKey == "" {
		return false
	}
	ah, bh := sha256.Sum256([]byte(a.APIKey)), sha256.Sum256([]byte(b.APIKey))
	return subtle.ConstantTimeCompare(ah[:], bh[:]) == 1
}

func (r QualifiedRoute) countedCommerceOwner() bool {
	if !r.Profile.CountedCommerceAction() || r.TextPurposeSpendLimits != r.Profile.PlatformTextLimits {
		return false
	}
	switch r.Profile.BillingMode {
	case aicapability.ModelUsageOnly:
		return r.CredentialOwner == "" && r.Profile.OwnedEnterpriseText()
	case aicapability.ModelPlatformPoints:
		return r.CredentialOwner == credential.PlatformOwner && (r.Profile.PlatformOpenAIText() || r.Profile.BoundedCommerceAction())
	}
	return false
}

func sameCountedCommerceMetadata(a, b QualifiedRoute) bool {
	return a.countedCommerceOwner() && b.countedCommerceOwner() && a.CredentialOwner == b.CredentialOwner && a.Profile == b.Profile &&
		a.Endpoint == b.Endpoint && a.hasBoundEndpoint() && b.hasBoundEndpoint() &&
		a.ApprovedResponseWireDigest == b.ApprovedResponseWireDigest
}

func (e *Executor) admittedCountedMetadata(ctx context.Context, in aicapability.TextInputIdentity) (QualifiedRoute, error) {
	if e == nil || e.Ledger == nil || e.Admission == nil || e.Resolve == nil || e.ResolveCommerceMetadata == nil || e.Authorize == nil || e.AuthorizeInvocation == nil || !dispatchContextActive(ctx) ||
		in.Operation != aicapability.OperationCommerceGoalDecision || !in.Profile.CountedCommerceAction() || !in.Profile.OwnedCommerceAction.Capacity.CurrentAt(time.Now()) || !ValidRouteProfile(in.Profile, in.Operation) {
		return QualifiedRoute{}, ErrNotDispatched
	}
	if err := e.Authorize(ctx, admissionMetadata(in)); err != nil {
		return QualifiedRoute{}, errors.Join(ErrNotDispatched, err)
	}
	route, err := e.ResolveCommerceMetadata(ctx, admissionMetadata(in))
	if err != nil || route.APIKey != "" || !route.countedCommerceOwner() || route.Profile != in.Profile || !route.hasBoundEndpoint() {
		return QualifiedRoute{}, ErrNotDispatched
	}
	return route, nil
}

// The cancellation callback may still be pending after the absolute deadline.
// Dispatch must check the frozen bound as well as explicit cancellation.
func dispatchContextActive(ctx context.Context) bool {
	if ctx == nil || ctx.Err() != nil {
		return false
	}
	deadline, bounded := ctx.Deadline()
	return !bounded || time.Now().Before(deadline)
}

func (e *Executor) admitted(ctx context.Context, input aicapability.TextInputIdentity, quote aicapability.TextQuote) (QualifiedRoute, error) {
	if e == nil || e.Ledger == nil || e.Admission == nil || e.Resolve == nil || e.Authorize == nil || !dispatchContextActive(ctx) {
		return QualifiedRoute{}, ErrNotDispatched
	}
	if input.Profile.BillingMode == aicapability.ModelUsageOnly && e.AuthorizeInvocation == nil {
		return QualifiedRoute{}, ErrNotDispatched
	}
	if err := e.Authorize(ctx, admissionMetadata(input)); err != nil {
		return QualifiedRoute{}, errors.Join(ErrNotDispatched, err)
	}
	return e.admittedRoute(ctx, input, quote)
}

func (e *Executor) admittedRoute(ctx context.Context, input aicapability.TextInputIdentity, quote aicapability.TextQuote) (QualifiedRoute, error) {
	if input.Profile.AdapterPolicyVersion == OwnedDecisionPolicy || input.Profile.IsSharedDecision(input.Operation) {
		if _, ok := matchDecision(input.Operation, input.DecisionFormat); !ok {
			return QualifiedRoute{}, ErrNotDispatched
		}
	}
	if !dispatchContextActive(ctx) || !ValidRouteProfile(input.Profile, input.Operation) {
		return QualifiedRoute{}, ErrNotDispatched
	}
	if input.Profile.AdapterPolicyVersion == DashScopeDeepSeekV41FlashNonThinkingPolicy && !input.Profile.OfficialTariff.IsReferenceEstimate() {
		return QualifiedRoute{}, ErrNotDispatched
	}
	route, err := e.Resolve(ctx, admissionMetadata(input))
	if err != nil || input.Profile.BillingMode == aicapability.ModelUsageOnly && route.CredentialOwner != "" ||
		(standardResponsesAdapter(AdapterKind(input.Profile.AdapterKind)) && !input.Profile.OwnedEnterpriseText() || platformMiniUSD(input.Profile)) && route.CredentialOwner != credential.PlatformOwner || !sameRoute(route, QualifiedRoute{CredentialOwner: route.CredentialOwner, Profile: input.Profile, Endpoint: route.Endpoint, APIKey: route.APIKey}) {
		return QualifiedRoute{}, ErrNotDispatched
	}
	if input.Profile.IsSharedDecision(input.Operation) && input.Profile.BillingMode == aicapability.ModelPlatformPoints &&
		(route.TextPurposeSpendLimits.MaximumMicropoints <= 0 || !fixedProfileWithinTextPurpose(route)) {
		return QualifiedRoute{}, ErrNotDispatched
	}
	if input.Operation == aicapability.OperationProductAgentDecision && input.Profile.PlatformMiniUSD() &&
		!withinPaidTextPurpose(route, input.Profile, quote, false) {
		return QualifiedRoute{}, ErrNotDispatched
	}
	if input.Profile.OwnedEnterpriseText() {
		if input.Profile.AdapterPolicyVersion == aicapability.PlatformPresetTextPolicy && e.OwnedPresetTransport == nil ||
			route.TextPurposeSpendLimits != (aicapability.TextPurposeSpendLimits{}) || quote.EffectiveBudget.OutputTokens < 16 ||
			input.TaskBudget != (aicapability.TextTaskBudget{}) && !input.TaskBudget.Covers(quote) {
			return QualifiedRoute{}, ErrNotDispatched
		}
	} else if input.Profile.PlatformEnterpriseText() {
		dynamic := input.Budget.AllocationVersion == aicapability.MiniTextAllocationV1
		bounded := input.Profile.PlatformOpenAIText() || input.Profile.PlatformPresetText() || input.Profile.BoundedCommerceAction()
		counted := input.Profile.CountedCommerceAction() && input.Operation == aicapability.OperationCommerceGoalDecision && input.Budget.AllocationVersion == aicapability.CommerceCountedAllocationV1
		if !dynamic && !counted && (input.ChatPlainReply || input.Budget != (aicapability.TextBudgetRequest{})) ||
			bounded && (quote.EffectiveBudget.OutputTokens < 16 || input.Profile.PlatformTextLimits != route.TextPurposeSpendLimits) ||
			dynamic && quote.EffectiveBudget.OutputTokens <= aicapability.BailianPlainChatVerificationOutputTolerance ||
			input.TaskBudget != (aicapability.TextTaskBudget{}) && !input.TaskBudget.Covers(quote) ||
			!withinPaidTextPurpose(route, input.Profile, quote, dynamic || bounded) {
			return QualifiedRoute{}, ErrNotDispatched
		}
	}
	registeredPlain := input.Profile.RegisteredPlainChatProfile() && input.PlainReplyPurpose() && input.Budget.AllocationVersion == aicapability.RegisteredPlainChatAllocationV1 && route.CredentialOwner == ""
	if aicapability.RegisteredPlainReplyPolicy(input.Profile.AdapterPolicyVersion) && !registeredPlain {
		return QualifiedRoute{}, ErrNotDispatched
	}
	if input.Budget != (aicapability.TextBudgetRequest{}) && input.Budget.AllocationVersion != aicapability.MiniTextAllocationV1 && !registeredPlain &&
		!aicapability.MultiImageAllocation(input.Budget.AllocationVersion) &&
		!(input.Profile.CountedCommerceAction() && input.Budget.AllocationVersion == aicapability.CommerceCountedAllocationV1) &&
		input.Budget.AllocationVersion != aicapability.ImageAnalysisAllocationV1 &&
		(route.CredentialOwner != credential.PlatformOwner || route.TextCapacity != input.Budget.Capacity || !route.TextCapacity.CurrentAt(time.Now())) {
		return QualifiedRoute{}, ErrNotDispatched
	}
	if input.Profile.IsConfirmedChatVerification() {
		digest, err := DynamicResponsesWireDigest(input, quote)
		if err != nil || digest == "" || digest != route.ApprovedResponseWireDigest ||
			!route.TextPurposeSpendLimits.Covers(quote.MaximumCostMicros, quote.EffectiveBudget.MaximumMicropoints) {
			return QualifiedRoute{}, ErrNotDispatched
		}
	}
	if (input.Budget.AllocationVersion == aicapability.ProductImageTrialAllocationV1 ||
		input.Budget.AllocationVersion == aicapability.GRSaiPublicProductImageAllocationV1) &&
		(route.TextCapacity != input.Budget.Capacity || !route.TextCapacity.CurrentAt(time.Now())) {
		return QualifiedRoute{}, ErrNotDispatched
	}
	if input.Operation == aicapability.OperationProductImagePlanning && route.CredentialOwner != credential.PlatformOwner {
		return QualifiedRoute{}, ErrNotDispatched
	}
	if input.Operation == aicapability.OperationAIWorkbenchChatImages && input.Budget.AllocationVersion != aicapability.ChatImageAllocationV1 {
		return QualifiedRoute{}, ErrNotDispatched
	}
	if input.Profile.OwnedProductVision() {
		if route.CredentialOwner != "" || route.TextPurposeSpendLimits != (aicapability.TextPurposeSpendLimits{}) ||
			quote.BillingMode != aicapability.ModelUsageOnly || quote.Currency != "" || quote.MaximumCostMicros != 0 || quote.EffectiveBudget != (aicapability.EffectiveTextBudget{}) {
			return QualifiedRoute{}, ErrNotDispatched
		}
	} else if input.Profile.SharedProductVision() {
		cost, e := input.Profile.MaximumCost()
		points, pe := input.Profile.OfficialTariff.ReserveTextMicropoints(input.Profile.MaximumPromptTokens, input.Profile.MaximumCompletionTokens)
		if e != nil || pe != nil || route.CredentialOwner != credential.PlatformOwner || route.TextPurposeSpendLimits.MaximumMicropoints <= 0 || !route.TextPurposeSpendLimits.Covers(cost, points) {
			return QualifiedRoute{}, ErrNotDispatched
		}
	}
	if input.Profile.SharedChatVision() {
		if !input.TaskBudget.Covers(quote) {
			return QualifiedRoute{}, ErrNotDispatched
		}
		if input.Profile.BillingMode == aicapability.ModelUsageOnly {
			if route.CredentialOwner != "" || route.TextPurposeSpendLimits != (aicapability.TextPurposeSpendLimits{}) || quote.MaximumCostMicros != 0 || quote.EffectiveBudget.MaximumMicropoints != 0 {
				return QualifiedRoute{}, ErrNotDispatched
			}
			return route, nil
		}
		if route.CredentialOwner != credential.PlatformOwner {
			return QualifiedRoute{}, ErrNotDispatched
		}
	}
	if (aicapability.MultiImageAllocation(input.Budget.AllocationVersion) || input.Budget.AllocationVersion == aicapability.ImageAnalysisAllocationV1 ||
		input.Budget.AllocationVersion == aicapability.WorkbenchSkillEstimateV1 || input.Budget.AllocationVersion == aicapability.WorkbenchProjectPlanEstimateV1) &&
		(!input.TaskBudget.Covers(quote) || !route.TextPurposeSpendLimits.Covers(quote.MaximumCostMicros, quote.EffectiveBudget.MaximumMicropoints)) {
		return QualifiedRoute{}, ErrNotDispatched
	}
	if input.Profile.SupportsWorkbenchProjectPlanEstimate(input.Operation) &&
		(input.Budget.AllocationVersion != aicapability.WorkbenchProjectPlanEstimateV1 || !route.WorkbenchProjectPlanEstimateReady(time.Now())) {
		return QualifiedRoute{}, ErrNotDispatched
	}
	boundedMiniSkill := input.ChatTextSkill && input.Profile.PlatformMiniUSD() && route.TextPurposeSpendLimits != (aicapability.TextPurposeSpendLimits{})
	if (input.Operation == aicapability.OperationAIWorkbenchStoreRoute || input.Operation == aicapability.OperationAIWorkbenchSkillAuthoring || boundedMiniSkill) &&
		input.Profile.SupportsMiniTextAllocation() && !miniPurposeAdmitted(route, input, quote) {
		return QualifiedRoute{}, ErrNotDispatched
	}
	if input.Profile.RequiresWorkbenchSkillBudget() && input.Budget.AllocationVersion != aicapability.WorkbenchSkillEstimateV1 {
		if input.Operation == aicapability.OperationAIWorkbenchChatIntent ||
			input.Operation == aicapability.OperationAIWorkbenchSkillAuthoring && route.TextCapacity.UsesEstimate() &&
				route.TextCapacity.MatchesProfile(route.Profile) && !fixedProfileWithinTextPurpose(route) {
			return QualifiedRoute{}, ErrNotDispatched
		}
	}
	return route, nil
}

func (r QualifiedRoute) WorkbenchSkillEstimateReady(operation aicapability.Operation, now time.Time) bool {
	return r.CredentialOwner == credential.PlatformOwner && r.TextCapacity.AllowsWorkbenchSkillEstimate(r.Profile, operation, r.TextPurposeSpendLimits, now)
}

func (r QualifiedRoute) WorkbenchProjectPlanEstimateReady(now time.Time) bool {
	return r.CredentialOwner == credential.PlatformOwner && r.Profile.SupportsWorkbenchProjectPlanEstimate(aicapability.OperationAIWorkbenchProjectPlan) &&
		r.TextCapacity.UsesEstimate() && r.TextCapacity.CurrentAt(now) && r.TextCapacity.MatchesProfile(r.Profile) &&
		r.TextCapacity.InputTokens <= r.Profile.MaximumPromptTokens && r.TextCapacity.OutputTokens <= r.Profile.MaximumCompletionTokens &&
		r.TextPurposeSpendLimits.MaximumCostMicros > 0 && r.TextPurposeSpendLimits.MaximumMicropoints > 0
}

// The catalog admits dynamic quotes on a shared authoring route. The fixed
// general draft still has to fit the whole configured profile before sending.
func fixedProfileWithinTextPurpose(route QualifiedRoute) bool {
	profile := route.Profile
	cost, costErr := profile.MaximumCost()
	points, pointsErr := profile.OfficialTariff.ReserveTextMicropoints(profile.MaximumPromptTokens, profile.MaximumCompletionTokens)
	return costErr == nil && pointsErr == nil && route.CredentialOwner == credential.PlatformOwner &&
		route.TextPurposeSpendLimits.Covers(cost, points)
}

func miniPurposeAdmitted(route QualifiedRoute, input aicapability.TextInputIdentity, quote aicapability.TextQuote) bool {
	dynamic := input.Budget.AllocationVersion == aicapability.MiniTextAllocationV1
	if input.Operation == aicapability.OperationAIWorkbenchStoreRoute && !dynamic || dynamic && !input.TaskBudget.Covers(quote) {
		return false
	}
	if input.Profile.BillingMode == aicapability.ModelUsageOnly {
		return true
	}
	return withinPaidTextPurpose(route, input.Profile, quote, dynamic)
}

func withinPaidTextPurpose(route QualifiedRoute, profile aicapability.ModelProfile, quote aicapability.TextQuote, dynamic bool) bool {
	points := quote.EffectiveBudget.MaximumMicropoints
	if !dynamic {
		var err error
		output := profile.MaximumCompletionTokens
		points, err = profile.OfficialTariff.ReserveTextMicropoints(quote.MaximumTokens-output, output)
		if err != nil {
			return false
		}
	}
	return route.CredentialOwner == credential.PlatformOwner && route.TextPurposeSpendLimits.Covers(quote.MaximumCostMicros, points)
}

func capabilityFor(operation aicapability.Operation) aicapability.Capability {
	if operation == aicapability.OperationCommerceGoalDecision {
		return aicapability.CapabilityAIWorkbenchChatPlanning
	}
	if operation == aicapability.OperationProductImageAnalysis || operation == aicapability.OperationProductImagePlanning {
		return aicapability.CapabilityProductImageAnalysis
	}
	if operation == aicapability.OperationAIWorkbenchChatPlan || operation == aicapability.OperationAIWorkbenchStoreRoute || operation == aicapability.OperationAIWorkbenchChatIntent || operation == aicapability.OperationAIWorkbenchSkillAuthoring || operation == aicapability.OperationAIWorkbenchProjectPlan || operation == aicapability.OperationAIWorkbenchChatImages {
		return aicapability.CapabilityAIWorkbenchChatPlanning
	}
	return aicapability.CapabilityProductEnrichText
}

// Credential/permission readers need finite identity, never the image buffer or
// a mutable alias to the quote's content description.
func admissionMetadata(input aicapability.TextInputIdentity) aicapability.TextInputIdentity {
	if input.Operation == aicapability.OperationCommerceGoalDecision {
		input.System, input.Prompt = "", ""
		if input.CommerceTaskBudget != nil {
			b := *input.CommerceTaskBudget
			input.CommerceTaskBudget = &b
		}
	}
	input.PlainHistory = nil
	input.ImageContent = nil
	input.ImageContents = nil
	input.Images = append([]aicapability.SingleImageInput(nil), input.Images...)
	if input.Image != nil {
		image := *input.Image
		input.Image = &image
	}
	return input
}

func wireSystem(input aicapability.TextInputIdentity) string {
	if input.Operation == aicapability.OperationCommerceGoalDecision && input.Profile.BoundedCommerceAction() {
		return aicapability.BoundedCommerceSystem(input.System)
	}
	if input.Operation != aicapability.OperationCommerceGoalDecision && input.Profile.UnifiedEnterpriseText() && !input.UsesPlainMessages() && input.DecisionFormat == "" {
		return input.System + aicapability.PlatformTextJSONInstruction
	}
	return input.System
}

func textRecord(input aicapability.TextInputIdentity, quote aicapability.TextQuote, now time.Time) aicapability.InvocationRecord {
	p := input.Profile
	promptBytes := []byte(wireSystem(input) + "\x00" + input.Prompt)
	if input.UsesPlainMessages() {
		promptBytes, _ = json.Marshal(input.PlainMessages())
	}
	prompt := sha256.Sum256(promptBytes)
	record := aicapability.InvocationRecord{
		BillingMode:  p.BillingMode,
		InvocationID: input.InvocationID, AgentRunID: input.AgentRunID, BusinessTaskID: input.BusinessTaskID,
		TenantID: input.OrganizationID, UserID: input.ActorID, MemberID: input.MemberID,
		Capability: capabilityFor(input.Operation), Operation: input.Operation,
		ProviderID: p.ProviderID, ModelID: p.ModelID, CredentialReference: p.CredentialVersion,
		ConfigurationVersion: p.CredentialVersion, PolicyVersion: p.CostPricingVersion,
		PromptKey: p.OutputSchemaVersion, PromptVersion: p.PromptVersion, PromptHash: hex.EncodeToString(prompt[:]),
		InputHash: quote.InputHash, OfficialTariff: p.OfficialTariff,
		MaximumPromptTokens: quote.MaximumTokens - p.MaximumCompletionTokens, MaximumCompletionTokens: p.MaximumCompletionTokens,
		StartedAt: now, Attempt: 1, Outcome: aicapability.InvocationDispatched, Currency: p.Currency,
	}
	if quote.EffectiveBudget.OutputTokens != 0 {
		record.MaximumPromptTokens = quote.EffectiveBudget.BillableInputTokens
		record.MaximumCompletionTokens = quote.EffectiveBudget.OutputTokens
	}
	if quote.Estimate != (aicapability.TextEstimate{}) {
		record.TextEstimate = quote.Estimate
		record.MaximumPromptTokens = quote.Estimate.Capacity.InputTokens
		record.CacheStatus = aicapability.CacheStatusNotApplicable
	}
	if p.BillingMode == aicapability.ModelUsageOnly {
		record.RoutingKey = p.ClientName
		record.PolicyVersion = p.UsageMappingVersion
	} else if aicapability.SharedVisionPolicy(p.AdapterPolicyVersion) || input.Operation == aicapability.OperationCommerceGoalDecision {
		record.RoutingKey = p.ClientName
	}
	return record
}

func (e *Executor) terminal(ctx context.Context, record aicapability.InvocationRecord) error {
	// A canceled HTTP request cannot erase an already observed provider outcome.
	detached := context.WithoutCancel(ctx)
	write := func() error {
		writeCtx, cancel := context.WithTimeout(detached, 2*time.Second)
		defer cancel()
		err := e.Ledger.RecordInvocation(writeCtx, record)
		if diagnostic, ok := ctx.Value(textDiagnosticKey{}).(*textDiagnostics); ok {
			category := "recorded"
			if err != nil {
				category = "record_failed"
			}
			diagnostic.emit(writeCtx, "terminal", category)
		}
		return err
	}
	err := write()
	if err != nil && record.Operation == aicapability.OperationProductImagePlanning &&
		(record.TextEstimate.AllocationVersion == aicapability.ProductImageTrialAllocationV1 ||
			record.TextEstimate.AllocationVersion == aicapability.GRSaiPublicProductImageAllocationV1) && record.UsageKnown &&
		(record.Outcome == aicapability.InvocationSucceeded || record.Outcome == aicapability.InvocationUsageObservedFailed) {
		// The original ledger and Resource operation keys enforce replay of
		// this exact terminal fact. This retry never calls the provider.
		err = write()
	}
	return err
}

// Generate requires a quote prepared with the exact frozen input. A receipt
// replay cannot acquire a second provider send: the ledger claim owns that
// boundary. The output validator runs only after provider usage is observed.
func (e *Executor) Generate(ctx context.Context, input aicapability.TextInputIdentity, expected aicapability.TextQuote, validate func(string) error) (TextOutput, error) {
	return e.GenerateWithGate(ctx, input, expected, validate, nil)
}

// GenerateWithGate lets a consumer acquire an existing-owner permit exactly
// at the final transport handoff. cleanup runs after every model outcome.
func (e *Executor) GenerateWithGate(ctx context.Context, input aicapability.TextInputIdentity, expected aicapability.TextQuote,
	validate func(string) error, beforeSend func(context.Context) (func(), error)) (TextOutput, error) {
	return e.GenerateWithGates(ctx, input, expected, validate, nil, beforeSend)
}

// GenerateWithGates adds an optional owner check after the durable claim but
// before resource reservation. Both gates must be bounded and side-effect free.
func (e *Executor) GenerateWithGates(ctx context.Context, input aicapability.TextInputIdentity, expected aicapability.TextQuote,
	validate func(string) error, beforeReserve func(context.Context) error, beforeSend func(context.Context) (func(), error)) (TextOutput, error) {
	if input.Operation == aicapability.OperationCommerceGoalDecision {
		if validate == nil || beforeReserve == nil || beforeSend == nil || input.CommerceTaskBudget == nil {
			return TextOutput{}, ErrNotDispatched
		}
		grant := *input.CommerceTaskBudget
		input.CommerceTaskBudget = &grant
	}
	if (officialPlainResponsesPolicy(input.Profile.AdapterPolicyVersion) || input.Profile.AdapterPolicyVersion == aicapability.SharedChatVisionPolicy) && (validate == nil || beforeReserve == nil || beforeSend == nil) {
		return TextOutput{}, ErrNotDispatched
	}
	if input.Profile.AdapterPolicyVersion == aicapability.SharedProductVisionPolicy && (validate == nil || beforeSend == nil) {
		return TextOutput{}, ErrNotDispatched
	}
	intakeProposal := input.IntakeProposal()
	if intakeProposal && (validate == nil || beforeSend == nil || e.BaseTransport == nil) {
		return TextOutput{}, ErrNotDispatched
	}
	if input.Operation == aicapability.OperationProductImagePlanning && (validate == nil || beforeReserve == nil || beforeSend == nil) {
		return TextOutput{}, ErrNotDispatched
	}
	if input.Image != nil {
		frozen := *input.Image
		input.Image = &frozen
		input.ImageContent = append([]byte(nil), input.ImageContent...)
		if !validSingleImageContent(frozen, input.ImageContent) {
			return TextOutput{}, ErrNotDispatched
		}
	} else if len(input.ImageContent) != 0 {
		return TextOutput{}, ErrNotDispatched
	}
	if len(input.Images) != 0 {
		if !(aicapability.ValidMultiImageInput(input.Operation, input.Images) || input.IntakeProposal() && aicapability.ValidChatImages(input.Images)) || len(input.Images) != len(input.ImageContents) {
			return TextOutput{}, ErrNotDispatched
		}
		input.Images = append([]aicapability.SingleImageInput(nil), input.Images...)
		contents := make([][]byte, len(input.Images))
		for index, image := range input.Images {
			if len(input.ImageContents[index]) != image.ByteLength {
				return TextOutput{}, ErrNotDispatched
			}
			contents[index] = append([]byte(nil), input.ImageContents[index]...)
			if !validSingleImageContent(image, contents[index]) {
				return TextOutput{}, ErrNotDispatched
			}
		}
		input.ImageContents = contents
	}
	input.PlainHistory = slices.Clone(input.PlainHistory)
	var proposalSchema string
	if input.IntakeProposal() && input.Profile.PromptVersion == aicapability.IntakeProposalPromptV2 {
		var err error
		proposalSchema, err = input.IntakeResponseSchema()
		if err != nil {
			return TextOutput{}, ErrNotDispatched
		}
	}
	quote, err := aicapability.QuoteText(input)
	if err != nil || quote != expected || input.InvocationID == "" || ctx == nil {
		return TextOutput{}, ErrNotDispatched
	}
	estimated := quote.Estimate != (aicapability.TextEstimate{})
	if estimated && (quote.ApprovalDigest == "" || input.EstimateApproval != quote.ApprovalDigest) {
		return TextOutput{}, ErrNotDispatched
	}
	commerce := input.Operation == aicapability.OperationCommerceGoalDecision
	commerceDirect := commerce && input.Profile.BillingMode == aicapability.ModelPlatformPoints
	var commerceOwner commerceDirectOwner
	var commerceClaim commerceGoalClaimer
	if commerce {
		if e == nil {
			return TextOutput{}, ErrNotDispatched
		}
		var ok bool
		commerceClaim, ok = e.Ledger.(commerceGoalClaimer)
		if !ok {
			return TextOutput{}, ErrNotDispatched
		}
	}
	if commerceDirect {
		var ok bool
		commerceOwner, ok = e.Ledger.(commerceDirectOwner)
		if !ok || !commerceOwner.CommerceGoalDirectPrepared() {
			return TextOutput{}, ErrNotDispatched
		}
	}
	if commerce {
		// Recheck the original message's current disclosure before the route
		// resolver can obtain a credential, and again at the two later gates.
		if err := beforeReserve(ctx); err != nil {
			return TextOutput{}, errors.Join(ErrNotDispatched, err)
		}
	}
	if err := CheckDynamicResponsesWire(input, quote); err != nil {
		return TextOutput{}, ErrNotDispatched
	}
	// Admission and the final transport handoff share the frozen attempt bound.
	// A shorter caller deadline (such as a Workbench command) wins.
	boundedCtx, cancel := context.WithTimeout(ctx, input.Profile.DeadlineBound)
	defer cancel()
	ctx = boundedCtx
	var logger *logrus.Entry
	if e != nil {
		logger = e.Logger
	}
	diagnostic := newTextDiagnostics(ctx, input.InvocationID, logger)
	if input.AgentRunID != "" {
		diagnostic.set("agent_run_id_hash", diagnosticHash(input.AgentRunID))
	}
	diagnostic.set("profile_digest", quote.ProfileDigest)
	ctx = context.WithValue(ctx, textDiagnosticKey{}, diagnostic)
	defer func() {
		if recovered := recover(); recovered != nil {
			diagnostic.emit(ctx, "executor", "panic")
			panic(recovered) // The existing Eino recovery owner remains authoritative.
		}
	}()
	p := input.Profile
	counted := p.CountedCommerceAction()
	boundedAction := p.BoundedCommerceAction()
	var route QualifiedRoute
	if counted {
		route, err = e.admittedCountedMetadata(ctx, input)
	} else {
		route, err = e.admitted(ctx, input, quote)
	}
	if err != nil {
		diagnostic.emit(ctx, "admission", "rejected_before_claim")
		return TextOutput{}, err
	}
	usageOnly := p.BillingMode == aicapability.ModelUsageOnly
	direct := input.DirectImagePlanning || commerceDirect
	if input.DirectImagePlanning && (e.AuthorizeDirectImagePlanning == nil || !p.BailianProductVisionProfile() || estimated) {
		return TextOutput{}, ErrNotDispatched
	}
	var sharedClaimer aicapability.SharedPlatformDispatchClaimer
	var payerPolicy aicapability.SharedPlatformSendPolicy
	if e.SharedImagePlanningPolicy != nil {
		var ok bool
		sharedClaimer, ok = e.Ledger.(aicapability.SharedPlatformDispatchClaimer)
		if !direct || input.Operation != aicapability.OperationProductImagePlanning || !ok {
			return TextOutput{}, ErrNotDispatched
		}
		payerPolicy, err = e.SharedImagePlanningPolicy(ctx, admissionMetadata(input))
		if err != nil || !payerPolicy.Valid() {
			return TextOutput{}, errors.Join(ErrNotDispatched, err)
		}
	}
	var cleanup func()
	writer := terminalWriter{ctx: ctx}
	skillFence, _ := ctx.Value(skillFenceKey{}).(bool)
	defer func() {
		writer.close()
		if cleanup != nil {
			cleanup()
		}
	}()
	now := time.Now().UTC()
	record := textRecord(input, quote, now)
	if direct {
		record.SettlementVersion = aicapability.InvocationDirectSettlementV1
		record.ReserveBeforeSend = true
	}
	if route.CredentialOwner != "" || usageOnly {
		record.ConfigurationVersion = route.Profile.RoutingPolicyVersion
	}
	usageMapping := p.OfficialTariff.UsageVersion
	if usageOnly {
		usageMapping = p.UsageMappingVersion
	}
	guardCfg := GuardConfig{explicitNoCache: explicitCommerceNoCache(p), countedCommerceStream: countedCommerceStream(p), longCommerceReply: p.LongCommerceReplies(), commerceSchema: commerceWireSchema(input), registeredResponsesReasoning: p.RegisteredResponsesReasoning, operation: input.Operation, decisionFormat: input.DecisionFormat, Logger: logger, Adapter: AdapterKind(p.AdapterKind), Endpoint: route.Endpoint, ModelID: p.ModelID, estimatedSettlement: estimated, directSettlement: direct,
		ResponseModelID: p.OfficialTariff.Model, ThinkingMode: p.ThinkingMode,
		approvedResponseWireDigest: route.ApprovedResponseWireDigest,
		ProviderID:                 p.ProviderID, AdapterPolicyVersion: p.AdapterPolicyVersion, ProductPlanning: p.UsesProductPlanning(), ProjectSellingPoints: p.ProjectSellingPointsOperation(), BillingUsageVersion: usageMapping, UsageOnly: usageOnly,
		MaximumOutputTokens: int(p.MaximumCompletionTokens), MaximumRequestBytes: int64(p.MaximumInputBytes),
		MaximumResponseBytes: int64(p.MaximumOutputBytes), Timeout: p.DeadlineBound}
	if boundedAction {
		guardCfg.ResponseModelID = p.OwnedCommerceAction.Capacity.Snapshot
		guardCfg.boundedCommerceInput = quote.EffectiveBudget.BillableInputTokens
	} else if counted {
		guardCfg.ModelID = p.OwnedCommerceAction.Capacity.Snapshot
		// The exact Responses Count/Create protocol can return the request's
		// schema and metadata in its response envelope. Use the existing
		// qualification transport's finite envelope ceiling, not the model's
		// generated-output limit. The frozen profile and output checks remain.
		guardCfg.MaximumResponseBytes = maximumResponsesEnvelopeBytes
		if guardCfg.longCommerceReply {
			guardCfg.MaximumResponseBytes = 1 << 20 // Existing generic guarded response envelope ceiling.
		}
	}
	guardCfg.ownedText = p.OwnedEnterpriseText()
	if guardCfg.ownedText {
		guardCfg.ResponseModelID = p.OwnedTextSnapshot
		if p.CountedCommerceAction() {
			guardCfg.ResponseModelID = p.OwnedCommerceAction.Capacity.Snapshot
		}
	}
	guardCfg.platformCachedPrice = p.PlatformOpenAIText() && p.OfficialTariff.Rates.CachedInputText > 0
	if input.UsesPlainMessages() {
		if !p.RegisteredPlainChatProfile() && !p.UnifiedEnterpriseText() {
			guardCfg.decisionFormat = aicapability.PlainReplyFormat
			guardCfg.platformPlainMini = route.CredentialOwner == credential.PlatformOwner && input.PlainReplyPurpose() && p.PlatformMiniUSD()
		}
		guardCfg.plainMessages = input.PlainMessages()
	} else if p.UnifiedEnterpriseText() {
		guardCfg.responsesInput = &boundVisionText{System: wireSystem(input), Prompt: input.Prompt}
	}
	guardCfg.skillAuthoringDirectOpenAI = !usageOnly && (input.Operation == aicapability.OperationAIWorkbenchSkillAuthoring || input.Operation == aicapability.OperationAIWorkbenchChatIntent) &&
		guardCfg.Adapter == AdapterOpenAICompatible && route.Endpoint == TitlePilotOpenAIEndpoint &&
		p.ProviderID == "openai" && p.ModelID == aicapability.SingleImageMiniModel &&
		p.OfficialTariff.Channel == "openai-direct" && p.OfficialTariff.UsageVersion == "openai-text-v1"
	if effective := quote.EffectiveBudget; effective.OutputTokens != 0 {
		guardCfg.MaximumOutputTokens = int(effective.OutputTokens)
		guardCfg.MaximumRequestBytes = effective.WireBytes
		if isResponsesTextAdapter(guardCfg.Adapter) && !p.UnifiedEnterpriseText() {
			guardCfg.responsesInput = &boundVisionText{System: input.System, Prompt: input.Prompt}
		}
	} else if p.AdapterPolicyVersion == TitlePilotOpenAIAdapterPolicy || officialMiniPolicy(p.AdapterPolicyVersion) || p.AdapterPolicyVersion == RegisteredCompatibleMiniPolicy || p.PlatformBailianText() || isResponsesTextAdapter(guardCfg.Adapter) {
		// Keep the actual SDK wire and framing within the amount quoted and reserved.
		guardCfg.MaximumRequestBytes = min(guardCfg.MaximumRequestBytes, quote.MaximumTokens-p.MaximumCompletionTokens-128)
	}
	if input.Image != nil {
		guardCfg.SingleImage = &SingleImageRequest{Image: *input.Image, System: input.System, Prompt: input.Prompt}
	} else if aicapability.MultiImageTextOperation(input.Operation) || input.IntakeProposal() {
		guardCfg.chatImages = &chatImageRequest{proposalSchema: proposalSchema, Operation: input.Operation, Images: input.Images, System: input.System, Prompt: input.Prompt}
	} else if input.Operation == aicapability.OperationOwnProductIntake {
		guardCfg.visionText = &boundVisionText{System: input.System, Prompt: input.Prompt}
	}
	if aicapability.SharedVisionPolicy(p.AdapterPolicyVersion) {
		data := input.ImageContent
		if p.SharedChatVision() {
			data = input.ImageContents[0]
		}
		guardCfg.ResponseModelID = p.VisionSnapshot
		guardCfg.platformCachedPrice = p.OfficialTariff.Rates.CachedInputText > 0
		wire := sharedVisionWire(guardCfg, base64.StdEncoding.EncodeToString(data))
		if len(wire) == 0 || int64(len(wire)) > guardCfg.MaximumRequestBytes {
			return TextOutput{}, ErrNotDispatched
		}
		guardCfg.visionDigest = wireSHA(wire)
	}
	baseTransport := e.BaseTransport
	if boundedAction && p.AdapterPolicyVersion == aicapability.PlatformPresetTextPolicy &&
		(guardCfg.ownedText && e.OwnedPresetTransport == nil || !guardCfg.ownedText && e.PresetTransport == nil) {
		return TextOutput{}, ErrNotDispatched
	}
	if guardCfg.presetVision() {
		baseTransport = e.PresetVisionTransport
		if usageOnly {
			baseTransport = e.OwnedPresetTransport
		}
		if baseTransport == nil {
			return TextOutput{}, ErrNotDispatched
		}
	} else if guardCfg.ownedText && p.AdapterPolicyVersion == aicapability.PlatformPresetTextPolicy {
		baseTransport = e.OwnedPresetTransport
	} else if p.PlatformPresetText() && e.PresetTransport != nil {
		baseTransport = e.PresetTransport
	}
	if baseTransport == nil && credential.IsRegisteredConnection(p.ConnectionID) {
		baseTransport = NewRegisteredChannelTransport()
	}
	// The counted route freezes the exact SDK create wire before the durable
	// claim. The transport must later match this very digest, not a recreated
	// prompt or a provider-chosen alias. No count is sent here.
	var countWire OpenAISolCountWire
	if counted && (!commerce || !usageOnly && !commerceDirect || baseTransport == nil || !p.OwnedCommerceAction.Capacity.CurrentAt(time.Now())) {
		return TextOutput{}, ErrNotDispatched
	}
	if counted && !boundedAction {
		raw, err := dynamicResponsesWire(input, quote)
		if err != nil {
			return TextOutput{}, ErrNotDispatched
		}
		countWire, err = projectCommerceActionCount(raw, guardCfg)
		if err != nil {
			return TextOutput{}, ErrNotDispatched
		}
		guardCfg.approvedResponseWireDigest = countWire.CreateSHA
	}
	var sharedAttempted, sharedClaimed, sharedUncertain bool
	var sharedError, commerceSpendError, planningReserveError error
	currentPayer := func(active context.Context) (aicapability.SharedPlatformSendPolicy, error) {
		current, err := e.admittedRoute(active, input, quote)
		if err != nil || !sameRoute(route, current) {
			return aicapability.SharedPlatformSendPolicy{}, errors.Join(aicapability.ErrSharedPlatformSendStopped, err)
		}
		if err := e.AuthorizeDirectImagePlanning(active, record); err != nil {
			return aicapability.SharedPlatformSendPolicy{}, errors.Join(aicapability.ErrSharedPlatformSendStopped, err)
		}
		policy, err := e.SharedImagePlanningPolicy(active, admissionMetadata(input))
		if err != nil {
			return aicapability.SharedPlatformSendPolicy{}, errors.Join(aicapability.ErrSharedPlatformSendStopped, err)
		}
		return policy, nil
	}
	guard, err := NewGuardedClient(guardCfg, baseTransport, func(gateCtx context.Context) error {
		ctx := ctx
		// The SDK may construct its own request context. The frozen caller bound
		// remains authoritative at the actual guarded network handoff.
		if !dispatchContextActive(ctx) || !dispatchContextActive(gateCtx) {
			return ErrNotDispatched
		}
		if counted && (beforeReserve(ctx) != nil || !p.OwnedCommerceAction.Capacity.CurrentAt(time.Now())) {
			return ErrNotDispatched
		}
		current, checkErr := e.admitted(ctx, input, quote)
		if checkErr != nil || !sameRoute(route, current) {
			return ErrNotDispatched
		}
		if sharedClaimer != nil {
			// GuardedClient validated the actual request bytes before calling
			// this gate. Claim before taking any consumer permit.
			if sharedAttempted {
				return ErrNotDispatched
			}
			sharedAttempted = true
			if err := beforeReserve(ctx); err != nil {
				sharedError = err
				return err
			}
			sharedClaimed, sharedError = sharedClaimer.ClaimSharedPlatformDispatch(gateCtx, record, payerPolicy, currentPayer)
			if !sharedClaimed {
				sharedUncertain = !errors.Is(sharedError, aicapability.ErrSharedPlatformSendStopped)
				return ErrNotDispatched
			}
		}
		if beforeSend != nil && !intakeProposal {
			var permitErr error
			cleanup, permitErr = beforeSend(ctx)
			if permitErr != nil {
				return permitErr
			}
			if skillFence {
				// Concurrent Skill readers may occupy all remaining slots.
				// Bound the final reads, not the transaction or the model call.
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, time.Second)
				defer cancel()
			}
			// Chat images use the original enterprise deployment binding, whose
			// implicit credential owner must also be rechecked after this gate.
			if route.CredentialOwner != "" || p.SharedProductVision() || aicapability.MultiImageTextOperation(input.Operation) ||
				input.Budget.AllocationVersion == aicapability.ImageAnalysisAllocationV1 {
				current, err := e.admitted(ctx, input, quote)
				if err != nil || !sameRoute(route, current) {
					return ErrNotDispatched
				}
			}
		}
		if usageOnly || counted {
			if err := e.AuthorizeInvocation(ctx, record); err != nil {
				return ErrNotDispatched
			}
			current, err := e.admitted(ctx, input, quote)
			if err != nil || !sameRoute(route, current) {
				return ErrNotDispatched
			}
		}
		// New-product proposals are usage-only. An edit or a save can win
		// while authorization or the route is being read. Take the original
		// card owner's permit once, after both, at the actual handoff.
		if intakeProposal {
			var permitErr error
			cleanup, permitErr = beforeSend(ctx)
			if permitErr != nil {
				return permitErr
			}
		}
		if !dispatchContextActive(ctx) || !dispatchContextActive(gateCtx) {
			return ErrNotDispatched
		}
		if sharedClaimer != nil {
			live, err := currentPayer(ctx)
			if err != nil || live != payerPolicy || !dispatchContextActive(ctx) || !dispatchContextActive(gateCtx) {
				return errors.Join(ErrNotDispatched, err)
			}
		} else if commerceDirect {
			commerceSpendError = commerceOwner.CheckCommerceGoalSpend(ctx, record)
			if commerceSpendError != nil {
				return commerceSpendError
			}
		} else if direct {
			if err := e.AuthorizeDirectImagePlanning(ctx, record); err != nil {
				return err
			}
		}
		// Planning may claim inside this gate. Take the hold after the last
		// available-balance check, before allocating the terminal writer.
		if input.DirectImagePlanning {
			planningReserveError = e.reserveClaimedUsage(ctx, record)
			if planningReserveError != nil {
				return errors.Join(ErrNotDispatched, planningReserveError)
			}
		}
		if estimated {
			authorizer, ok := e.Ledger.(aicapability.EstimatedTextSendAuthorizer)
			if !ok || authorizer.AuthorizeEstimatedTextSend(ctx, record) != nil {
				diagnostic.emit(ctx, "estimated_risk", "send_refused")
				return ErrNotDispatched
			}
		}
		// An ordinary request already in flight must keep its writer when
		// another request takes a Skill lock on the same pool.
		if skillFence && cleanup == nil {
			return ErrNotDispatched
		}
		if writer.reserve(ctx, e.Ledger, record) != nil || !dispatchContextActive(gateCtx) ||
			input.Budget.Capacity != (aicapability.TextCapacityEvidence{}) && !input.Budget.Capacity.CurrentAt(time.Now()) {
			return ErrNotDispatched
		}
		return nil
	})
	if err != nil {
		diagnostic.emit(ctx, "component", "rejected_before_claim")
		return TextOutput{}, ErrNotDispatched
	}
	// Once the counted invocation is claimed, even a local component/key
	// failure must close that original fact, never return to the pre-claim path.
	failCountedBeforeDispatch := func(cause error) (TextOutput, error) {
		record.Outcome = aicapability.InvocationFailed
		record.FinishedAt = time.Now().UTC()
		record.ErrorCode = "rejected_before_dispatch"
		record.UsageKnown, record.EstimatedCostKnown = !usageOnly, !usageOnly
		if e.terminal(ctx, record) != nil {
			return TextOutput{}, ErrOutcomeUnknown
		}
		return TextOutput{}, errors.Join(ErrNotDispatched, cause)
	}
	if counted {
		// The full create/count wire and authoritative metadata are already
		// frozen. Recheck disclosure and current owner before the single claim.
		if beforeReserve(ctx) != nil {
			return TextOutput{}, ErrNotDispatched
		}
		current, checkErr := e.admittedCountedMetadata(ctx, input)
		if checkErr != nil || !sameCountedCommerceMetadata(route, current) {
			return TextOutput{}, ErrNotDispatched
		}
		acquired, claimErr := commerceClaim.ClaimCommerceGoalInvocation(ctx, record, *input.CommerceTaskBudget)
		if commerceDirect && !acquired && errors.Is(claimErr, aicapability.ErrSharedPlatformSendStopped) {
			// A pre-insert payer denial has no dispatch to reconcile.
			return TextOutput{}, errors.Join(ErrNotDispatched, claimErr)
		}
		if !acquired && aicapability.CategoryOf(claimErr) == aicapability.ErrorBudgetExceeded && errors.Is(claimErr, aicapability.ErrTextBudgetInsufficient) {
			return TextOutput{}, errors.Join(ErrNotDispatched, claimErr)
		}
		if claimErr != nil || !acquired {
			return TextOutput{}, ErrOutcomeUnknown
		}
		// No credential decryption is permitted until this successful claim.
		if beforeReserve(ctx) != nil || e.AuthorizeInvocation(ctx, record) != nil {
			return failCountedBeforeDispatch(ErrNotDispatched)
		}
		current, checkErr = e.admittedCountedMetadata(ctx, input)
		if checkErr != nil || !sameCountedCommerceMetadata(route, current) {
			return failCountedBeforeDispatch(ErrNotDispatched)
		}
		live, checkErr := e.admitted(ctx, input, quote)
		if checkErr != nil || !sameCountedCommerceMetadata(route, live) || live.APIKey == "" {
			return failCountedBeforeDispatch(ErrNotDispatched)
		}
		route = live
	}
	componentConfig := ComponentConfig{explicitNoCache: guardCfg.explicitNoCache, countedCommerceStream: guardCfg.countedCommerceStream, commerceSchema: commerceWireSchema(input), commerceDecision: input.Operation == aicapability.OperationCommerceGoalDecision, Adapter: guardCfg.Adapter, Endpoint: route.Endpoint,
		ThinkingMode: p.ThinkingMode,
		ProviderID:   p.ProviderID, AdapterPolicyVersion: p.AdapterPolicyVersion,
		ProductPlanning: guardCfg.ProductPlanning, ProjectSellingPoints: guardCfg.ProjectSellingPoints, APIKey: route.APIKey, ModelID: guardCfg.ModelID, MaximumOutputTokens: guardCfg.MaximumOutputTokens}
	component, err := NewComponent(ctx, componentConfig, guard)
	if err != nil {
		if counted {
			return failCountedBeforeDispatch(err)
		}
		diagnostic.emit(ctx, "component", "rejected_before_claim")
		return TextOutput{}, ErrNotDispatched
	}
	if sharedClaimer == nil && !counted {
		var acquired bool
		var err error
		if commerce {
			acquired, err = commerceClaim.ClaimCommerceGoalInvocation(ctx, record, *input.CommerceTaskBudget)
		} else {
			acquired, err = e.Ledger.ClaimInvocation(ctx, record)
		}
		// Only this typed pre-insert denial is definitely not sent. Ambiguous
		// claims and duplicates continue to be unknown and never resend.
		if commerce && !acquired && aicapability.CategoryOf(err) == aicapability.ErrorBudgetExceeded && errors.Is(err, aicapability.ErrTextBudgetInsufficient) {
			return TextOutput{}, errors.Join(ErrNotDispatched, err)
		}

		if err != nil || !acquired {
			category := "existing"
			if err != nil {
				category = "claim_unconfirmed"
			}
			diagnostic.emit(ctx, "claim", category)
			// The claim may have committed even when its response was lost. A
			// duplicate also has an existing durable fact. Neither proves a
			// terminal no-send outcome or permits another provider attempt.
			return TextOutput{}, ErrOutcomeUnknown
		}
		// Rechecks after a successful claim must see all other outstanding
		// work but must not invalidate the reply proof with this claim itself.
		if usageOnly && !commerce && p.OwnedEnterpriseText() {
			ctx = aicapability.WithOwnedTextClaim(ctx, record)
		}
	}
	if beforeReserve != nil && sharedClaimer == nil {
		if gateErr := beforeReserve(ctx); gateErr != nil {
			record.Outcome = aicapability.InvocationFailed
			record.FinishedAt = time.Now().UTC()
			record.ErrorCode = "rejected_before_dispatch"
			record.UsageKnown, record.EstimatedCostKnown = !usageOnly, !usageOnly
			if e.terminal(ctx, record) != nil {
				return TextOutput{}, ErrOutcomeUnknown
			}
			if direct || commerce {
				return TextOutput{}, errors.Join(ErrNotDispatched, gateErr)
			}
			return TextOutput{}, errors.Join(ErrNotDispatched, ErrNoDispatchReleased)
		}
	}
	if !usageOnly && !input.DirectImagePlanning {
		if err := e.Ledger.ReserveAIInvocationUsage(ctx, record.TenantID, record.MemberID, record.InvocationID, quote.MaximumTokens, now); err != nil {
			diagnostic.emit(ctx, "reservation", "reserve_failed")
			record.Outcome = aicapability.InvocationFailed
			record.FinishedAt = time.Now().UTC()
			record.ErrorCode = "reservation_failed_before_dispatch"
			if commerceDirect || p.ProductTextFailureFeedback() || input.Operation == aicapability.OperationProductImagePlanning {
				switch cause := aicapability.CategoryOf(err); cause {
				case aicapability.ErrorMemberPointLimit, aicapability.ErrorOrganizationPointBalance:
					record.ErrorCategory = cause
				}
			}
			record.UsageKnown, record.EstimatedCostKnown = !usageOnly, !usageOnly
			if e.terminal(ctx, record) != nil {
				return TextOutput{}, ErrOutcomeUnknown
			}
			if commerceDirect {
				return TextOutput{}, errors.Join(ErrNotDispatched, err)
			}
			return TextOutput{}, errors.Join(ErrNotDispatched, ErrNoDispatchReleased)
		}
	}
	var output TextOutput
	var generationErr error
	countUnknown, countAttempted := false, false
	release, admissionErr := e.Admission.Acquire(ctx, input)
	if admissionErr == nil {
		func() {
			defer release()
			if counted && !boundedAction {
				// Claim won, and this very task authorized the exact source and
				// destination. Counting itself discloses the whole input: it
				// must pass the owner checks, never happen during Quote, and
				// never become actual billable generation usage.
				countCtx, cancelCount := context.WithTimeout(ctx, 30*time.Second)
				defer cancelCount()
				_, reason := sendInputCount(countCtx, countWire, route.APIKey, func(active context.Context) bool {
					if beforeReserve(active) != nil || !p.OwnedCommerceAction.Capacity.CurrentAt(time.Now()) {
						return false
					}
					current, err := e.admitted(active, input, quote)
					if err != nil || !sameRoute(route, current) || e.AuthorizeInvocation(active, record) != nil {
						return false
					}
					if commerceDirect {
						// Count exposes the same content as Create. Require the
						// same original payer claim at both handoffs.
						cleanup, commerceSpendError = beforeSend(active)
						if commerceSpendError != nil {
							return false
						}
						commerceSpendError = commerceOwner.CheckCommerceGoalSpend(active, record)
						if commerceSpendError != nil {
							return false
						}
					}
					// Recheck the original authorization and exact current
					// route after the invocation owner checked the claim.
					if beforeReserve(active) != nil {
						return false
					}
					current, err = e.admitted(active, input, quote)
					return err == nil && sameRoute(route, current) && dispatchContextActive(active) && p.OwnedCommerceAction.Capacity.CurrentAt(time.Now())
				}, baseTransport, quote.EffectiveBudget.BillableInputTokens, func() { countAttempted = true })
				if cleanup != nil {
					cleanup()
					cleanup = nil
				}
				if reason == "" && !dispatchContextActive(countCtx) {
					reason = "input-count-unknown"
				}
				if reason != "" {
					diagnostic.emit(countCtx, "input_count", reason)
					// An indeterminate count never sends create or triggers
					// another count. Leave the original durable claim unknown.
					countUnknown = countAttempted && (reason == "input-count-unknown" || reason == "input-count-failed")
					if reason == "input-count-exceeded" {
						commerceSpendError = aicapability.NewError(aicapability.ErrorBudgetExceeded, "commerce_count", aicapability.ErrTextBudgetInsufficient)
					}
					generationErr = ErrNotDispatched
					return
				}
				// The guarded create handoff checks current disclosure,
				// exact credential and capacity again. A revocation that
				// happened during Count cannot authorize generation.
			}
			if input.Image != nil {
				output, generationErr = generateSingleImage(ctx, component, input, guard)
			} else if len(input.Images) != 0 {
				output, generationErr = generateChatImages(ctx, component, input, guard)
			} else if input.UsesPlainMessages() {
				output, generationErr = generatePlainMessages(ctx, component, guard)
			} else {
				output, generationErr = GenerateText(ctx, component, wireSystem(input), input.Prompt, guard)
			}
		}()
	}
	if sharedClaimer != nil && !sharedClaimed {
		if sharedUncertain {
			return TextOutput{}, ErrOutcomeUnknown
		}
		// A definite refusal or a wire rejection did not create an original
		// invocation. Do not persist a synthetic terminal for it.
		return TextOutput{}, errors.Join(ErrNotDispatched, sharedError, admissionErr)
	}
	if countUnknown {
		return TextOutput{}, ErrOutcomeUnknown
	}
	if admissionErr != nil || guard.NetworkSends() == 0 || guard.rejectedBeforeDial() {
		if skillFence && writer.release == nil && cleanup != nil {
			// No dispatch and no writer. Return the unused permit before
			// recording the refusal so concurrent refusals cannot deadlock.
			cleanup()
			cleanup = nil
		}
		diagnostic.emit(ctx, "handoff", "not_dispatched")
		record.Outcome = aicapability.InvocationFailed
		record.FinishedAt = time.Now().UTC()
		record.ErrorCode = "rejected_before_dispatch"
		if planningReserveError != nil {
			record.ErrorCode = "reservation_failed_before_dispatch"
		}
		if counted && countAttempted {
			record.ErrorCode = aicapability.CommerceCountWithoutGenerationCode
		}
		record.UsageKnown, record.EstimatedCostKnown = !usageOnly, !usageOnly
		if direct {
			switch category := aicapability.CategoryOf(errors.Join(commerceSpendError, planningReserveError, admissionErr, generationErr)); category {
			case aicapability.ErrorMemberPointLimit, aicapability.ErrorOrganizationPointBalance:
				record.ErrorCategory = category
			}
		}
		if e.terminal(writer.ctx, record) != nil {
			return TextOutput{}, ErrOutcomeUnknown
		}
		if commerce {
			return TextOutput{}, errors.Join(ErrNotDispatched, commerceSpendError)
		}
		if direct {
			if record.ErrorCategory != "" {
				return TextOutput{}, aicapability.NewError(record.ErrorCategory, "admit_direct_image_planning", ErrNotDispatched)
			}
			return TextOutput{}, ErrNotDispatched
		}
		return TextOutput{}, errors.Join(ErrNotDispatched, ErrNoDispatchReleased)
	}
	if requestIDHash := guard.openAIParameterRejection(); requestIDHash != "" {
		record.Outcome = aicapability.InvocationFailed
		record.ErrorCategory = aicapability.ErrorProviderRejected
		record.ErrorCode = aicapability.SkillAuthoringOpenAIParameterRejectedV1
		if input.Operation == aicapability.OperationAIWorkbenchChatIntent {
			record.ErrorCode = aicapability.ChatIntentOpenAIParameterRejectedV1
		}
		record.ProviderRequestID = requestIDHash
		record.FinishedAt = time.Now().UTC()
		record.LatencyMilliseconds = record.FinishedAt.Sub(now).Milliseconds()
		record.EstimatedCostKnown = true
		if e.terminal(writer.ctx, record) != nil {
			return TextOutput{}, ErrOutcomeUnknown
		}
		return TextOutput{}, errOpenAIParameterRejected
	}
	boundExceeded := output.Usage.PromptTokens > int(record.MaximumPromptTokens) || output.Usage.CompletionTokens > int(record.MaximumCompletionTokens)
	if !output.Usage.Known || output.Usage.BillableUsage == nil ||
		!estimated && !direct && !commerce && boundExceeded ||
		errors.Is(generationErr, ErrOutcomeUnknown) || errors.Is(generationErr, ErrUsageUnknown) {
		category := "outcome_or_usage_unknown"
		if output.Usage.Known && !estimated && !direct && boundExceeded {
			category = "usage_bound_exceeded"
		}
		diagnostic.emit(ctx, "usage", category)
		return TextOutput{}, ErrOutcomeUnknown
	}
	// Both successful and invalid answers become terminal usage facts. For a
	// reserved, metered call the frozen tariff must price that fact first.
	if !usageOnly && !estimated && !direct {
		if _, err := record.OfficialTariff.SettlementMicropoints(*output.Usage.BillableUsage); err != nil {
			diagnostic.emit(ctx, "usage", "outcome_or_usage_unknown")
			return TextOutput{}, ErrOutcomeUnknown
		}
	}
	record.FinishedAt = time.Now().UTC()
	record.ProviderRequestID = googleinteractions.SafeRequestID(output.ProviderRequestID)
	record.LatencyMilliseconds = record.FinishedAt.Sub(now).Milliseconds()
	record.PromptTokens, record.CompletionTokens, record.TotalTokens = output.Usage.PromptTokens, output.Usage.CompletionTokens, output.Usage.TotalTokens
	billable := *output.Usage.BillableUsage
	record.BillableUsage = &billable
	record.UsageKnown = true
	if !usageOnly && !direct {
		record.EstimatedCostKnown = true
		record.EstimatedCostMicros, err = quote.ObservedReferenceCost(p, int64(record.PromptTokens), int64(record.CompletionTokens))
		if err != nil {
			diagnostic.emit(ctx, "cost_mapping", "rejected")
			if !estimated {
				return TextOutput{}, ErrOutcomeUnknown
			}
			record.EstimatedCostKnown = false
		}
	}
	record.Outcome = aicapability.InvocationUsageObservedFailed
	record.ErrorCategory = aicapability.ErrorStructuredOutputInvalid
	validErr := generationErr
	usageExceeded := estimated && quote.Estimate.UsageExceedsCapacity(int64(record.PromptTokens), int64(record.CompletionTokens))
	if usageExceeded || commerce && boundExceeded || direct && int64(output.Usage.CompletionTokens) > record.MaximumCompletionTokens {
		validErr = ErrInvalid
	}
	if counted && len(output.Content) > p.MaximumOutputBytes {
		validErr = ErrInvalid // Generated action bytes remain bounded by the frozen profile.
	}
	if validErr == nil && validate != nil {
		validErr = validate(output.Content)
	}
	if validErr != nil {
		if p.ProductTextFailureFeedback() {
			record.ErrorCode = guard.textFailureCode
			if record.ErrorCode == "" && generationErr == nil && errors.Is(validErr, ErrInvalid) {
				record.ErrorCode = aicapability.TextOutputFormatInvalidCode
			}
		}
		if planning, _ := aicapability.LookupBailianPlanningPolicy(p.AdapterPolicyVersion); planning.Scope == aicapability.BailianPlanningGeneralProduct || p.PromptVersion == aicapability.ProjectSellingPointsBriefPlanPromptVersion {
			diagnostic.setOutputValidationReason(validErr)
		}
		category := "schema_rejected"
		if p.AdapterKind == string(AdapterBailianResponses) && generationErr != nil {
			category = "response_rejected"
		}
		diagnostic.emit(ctx, "output_validation", category)
	}
	if validErr == nil {
		record.Outcome = aicapability.InvocationSucceeded
		record.ErrorCategory = ""
	}
	if usageExceeded {
		record.ErrorCode = aicapability.TextEstimatedUsageExceededCode
		diagnostic.emit(ctx, "estimated_risk", "verified_execution_limit_exceeded")
	}
	sum := sha256.Sum256([]byte(output.Content))
	record.OutputHash = hex.EncodeToString(sum[:])
	if e.terminal(writer.ctx, record) != nil {
		return TextOutput{}, ErrOutcomeUnknown
	}
	if commerce && boundExceeded {
		return output, errors.Join(ErrObservedInvalidSettled, ErrCommerceUsageExceeded)
	}
	if validErr != nil {
		// The terminal invocation and its observed usage are already durable.
		// Consumers need that usage to settle their own run budget even though
		// the content cannot be admitted.
		return output, errors.Join(ErrInvalid, ErrObservedInvalidSettled)
	}
	return output, nil
}

// Only for the shared calls whose claim is made at the wire gate. The
// resource owner prices the persisted claim, never a caller-supplied amount.
func (e *Executor) reserveClaimedUsage(ctx context.Context, f aicapability.InvocationRecord) error {
	if !f.ReserveBeforeSend || f.BillingMode != aicapability.ModelPlatformPoints || !dispatchContextActive(ctx) {
		return ErrNotDispatched
	}
	return e.Ledger.ReserveAIInvocationUsage(ctx, f.TenantID, f.MemberID, f.InvocationID, f.MaximumPromptTokens+f.MaximumCompletionTokens, f.StartedAt)
}
