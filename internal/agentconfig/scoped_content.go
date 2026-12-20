package agentconfig

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

// IsShortDescriptionPilotPrompt also recognizes historical tasks for the
// no-resume guard. Only the current version can enter the model.
func IsShortDescriptionPilotPrompt(prompt string) bool {
	return prompt == ShortDescriptionPilotPromptVersion || prompt == "product-content-short-description-pilot-v1"
}

func ValidContentPrompt(prompt string, ref agent.WorkbenchContextRef) bool {
	return ref.Absent() && (prompt == ContentPromptVersion || prompt == BailianContentPromptVersion) ||
		ref.Valid() && (prompt == ScopedContentPromptVersion || prompt == BailianScopedContentPromptVersion || IsBailianProjectSellingPointsPrompt(prompt) ||
			aicapability.IsProjectSellingPointsContentPrompt(prompt) || prompt == ShortDescriptionPilotPromptVersion ||
			IsNativeTextWorkbenchPrompt(prompt))
}

func IsBailianContentPrompt(prompt string) bool {
	return prompt == BailianContentPromptVersion || prompt == BailianScopedContentPromptVersion || IsBailianProjectSellingPointsPrompt(prompt)
}

func BailianProjectSellingPointsPolicyForPrompt(prompt string) string {
	switch prompt {
	case BailianProjectSellingPointsPromptVersion:
		return aicapability.BailianProjectSellingPointsPolicy
	case BailianProjectSellingPointsNonThinkingPromptVersion:
		return aicapability.BailianProjectSellingPointsNonThinkingPolicy
	case BailianProjectOneShortSellingPointPromptVersion:
		return aicapability.BailianProjectOneShortSellingPointPolicy
	case BailianProjectTwoShortSellingPointsPromptVersion:
		return aicapability.BailianProjectTwoShortSellingPointsPolicy
	case BailianProjectTwoSingleSourceSellingPointsPromptVersion:
		return aicapability.BailianProjectTwoSingleSourceSellingPointsPolicy
	default:
		return ""
	}
}

func IsBailianProjectSellingPointsPrompt(prompt string) bool {
	return BailianProjectSellingPointsPolicyForPrompt(prompt) != ""
}

func BailianProjectSellingPointsPromptForCount(count int) string {
	switch count {
	case 1:
		return BailianProjectOneShortSellingPointPromptVersion
	case 2:
		return BailianProjectTwoShortSellingPointsPromptVersion
	default:
		return BailianProjectSellingPointsNonThinkingPromptVersion
	}
}

// ScopedContentProfile is the registered prompt variant of the currently
// admitted content route. Its model, prices and bounds remain those of that
// route. A scoped request must still prove its exact Workbench command.
func ScopedContentProfile(profile aicapability.ModelProfile) aicapability.ModelProfile {
	if profile.OutputSchemaVersion != ContentActionVersion {
		return profile
	}
	switch profile.PromptVersion {
	case ContentPromptVersion:
		profile.PromptVersion = ScopedContentPromptVersion
	case BailianContentPromptVersion:
		profile.PromptVersion = BailianScopedContentPromptVersion
	}
	return profile
}

// ScopedContentProfileForPrompt reprojects a frozen variant from the current
// qualified base route so a route or pricing change cannot alter a proposal.
func ScopedContentProfileForPrompt(profile aicapability.ModelProfile, prompt string) aicapability.ModelProfile {
	profile = ScopedContentProfile(profile)
	policy := BailianProjectSellingPointsPolicyForPrompt(prompt)
	if policy != "" && profile.PromptVersion == BailianScopedContentPromptVersion &&
		profile.AdapterKind == "bailian-responses" && profile.AdapterPolicyVersion == aicapability.BailianMediumResponsesPolicy &&
		profile.BillingMode != aicapability.ModelUsageOnly && profile.MaximumPromptTokens <= 8000 && profile.MaximumCompletionTokens <= 500 &&
		(policy == aicapability.BailianProjectSellingPointsPolicy ||
			profile.ProviderID == credential.BailianResponsesProvider && profile.ModelID == credential.BailianResponsesModel &&
				profile.BillingMode == aicapability.ModelPlatformPoints) {
		profile.PromptVersion = prompt
		profile.AdapterPolicyVersion = policy
	}
	return profile
}

// SharedProjectSellingPoints identifies the confirmed exact-count project contract.
func SharedProjectSellingPoints(request agent.Request) bool {
	count := request.ContentSelection.SellingPointsCount
	return aicapability.IsProjectSellingPointsContentPrompt(request.PromptVersion) &&
		(request.PromptVersion != aicapability.ProjectSellingPointsContentPromptVersion || request.WorkbenchContextRef.Contract == agent.WorkbenchProductTaskContextContract) &&
		request.ManualReviewOnly && request.ContentSelection.SellingPointsOnly() &&
		(count == 1 || count == 2) && request.ContentSelection.TargetLanguage == "en-US" &&
		request.WorkbenchContextRef.Valid() && request.Binding.ContextKind == "own_product" &&
		request.Binding.TargetPlatform == "product" && request.SkillVersionRef.Absent() &&
		request.ScheduledSource.Absent() && request.ValidScript() && !request.ScriptSelected()
}

func ContentSellingPointFactsProfile(profile aicapability.ModelProfile) bool {
	return SellingPointFactsAction(profile.OutputSchemaVersion) &&
		profile.PromptVersion == BailianScopedContentPromptVersion &&
		profile.AdapterKind == "bailian-responses" &&
		(profile.AdapterPolicyVersion == aicapability.BailianBuyerCopyVerificationPolicy ||
			profile.AdapterPolicyVersion == aicapability.BailianConfirmedChatSellingPointsPolicy &&
				profile.OutputSchemaVersion == ContentConfirmedSellingPointsActionVersion)
}

func SellingPointFactsAction(version string) bool {
	return version == ContentSellingPointFactsActionVersion || version == ContentConfirmedSellingPointsActionVersion
}

// DirectWorkbenchContent describes the frozen request shape. Workbench verifies
// the exact source command and selected fields again before dispatch.
func DirectWorkbenchContent(request agent.Request) bool {
	s := request.ContentSelection
	return aicapability.IsWorkbenchDirectContentBudget(request.BudgetVersion) &&
		request.ManualReviewOnly && request.Limits.ModelCalls == 1 &&
		request.WorkbenchContextRef.Contract == agent.WorkbenchProductTaskContextContract && request.WorkbenchContextRef.Valid() &&
		request.Binding.ContextKind == "own_product" && request.Binding.TargetPlatform == "product" &&
		request.SkillVersionRef.Absent() && request.ScheduledSource.Absent() && !request.ScriptSelected() &&
		(request.PromptVersion == ScopedContentPromptVersion || request.PromptVersion == BailianScopedContentPromptVersion) &&
		s.ReadyForDirectGeneration()
}

// UsesFixedContentPreRead identifies the existing Workbench read-first path.
func UsesFixedContentPreRead(request agent.Request) bool {
	return DirectWorkbenchContent(request) || SharedProjectSellingPoints(request) ||
		(request.PromptVersion == BailianScopedContentPromptVersion || IsBailianProjectSellingPointsPrompt(request.PromptVersion)) &&
			request.WorkbenchContextRef.Valid() && request.Binding.ContextKind == "own_product" &&
			request.Binding.TargetPlatform == "product" && request.ContentSelection.Valid() &&
			request.SkillVersionRef.Absent() && request.ScheduledSource.Absent()
}

func DirectOwnTitleADKEligible(request agent.Request) bool {
	return request.Binding.ContextKind == "own_product" && request.Binding.TargetPlatform == "product" &&
		request.ContentSelection.TitleOnly() && request.WorkbenchContextRef.Absent() && request.GoalSummary == "" &&
		request.ScheduledSource.Absent() && request.SkillVersionRef.Absent() && !request.ScriptSelected() &&
		ValidContentPrompt(request.PromptVersion, request.WorkbenchContextRef)
}

// ProjectContentADKEligible narrows the admitted read-first path to the A1
// contract. The caller supplies a managed project admission and the Store
// enforces the original mode at the snapshot boundary.
func ProjectContentADKEligible(request agent.Request) bool {
	if !request.ManualReviewOnly || !request.ValidContentSelection() || !UsesFixedContentPreRead(request) ||
		!request.ValidScript() || request.ScriptSelected() {
		return false
	}
	if request.ContentSelection.TitleOnly() {
		return request.PromptVersion == BailianScopedContentPromptVersion
	}
	return SharedProjectSellingPoints(request) || request.ContentSelection.SellingPointsOnly() &&
		aicapability.BailianShortSellingPointsCount(BailianProjectSellingPointsPolicyForPrompt(request.PromptVersion)) != 0
}

// NativeTitleWorkbenchRequest describes the isolated saved acquisition title
// scope shared by Workbench and the original Agent configuration owner.
func NativeTitleWorkbenchRequest(r agent.Request) bool {
	return nativeContentWorkbenchRequest(r) && r.Binding.ContextKind == "acquisition" &&
		r.ContentSelection.TitleOnly() && r.ContentSelection.TargetLanguage == "en-US" &&
		r.PromptVersion == ScopedContentPromptVersion
}

const (
	NativeSellingPointsPromptVersion       = "product-content-scoped-selling-points-native-v1"
	NativeSellingPointsOutputSchemaVersion = "product-content-selling-points-result-v1"
	NativeDescriptionPromptVersion         = "product-content-scoped-description-native-v1"
	NativeDescriptionOutputSchemaVersion   = "product-content-description-result-v1"
)

func NativeSellingPointsWorkbenchRequest(r agent.Request) bool {
	return r.RuntimeVersion == agent.RuntimeADKNativeContentV1 && nativeContentWorkbenchRequest(r) &&
		r.Binding.ContextKind == "own_product" && r.ContentSelection.SellingPointsOnly() &&
		r.ContentSelection.ReadyForDirectGeneration() && r.PromptVersion == NativeSellingPointsPromptVersion
}

func NativeDescriptionWorkbenchRequest(r agent.Request) bool {
	return r.RuntimeVersion == agent.RuntimeADKNativeContentV1 && nativeContentWorkbenchRequest(r) &&
		r.Binding.ContextKind == "own_product" && r.ContentSelection.DescriptionOnly() &&
		r.ContentSelection.ReadyForDirectGeneration() && r.PromptVersion == NativeDescriptionPromptVersion
}

func IsNativeTextWorkbenchPrompt(prompt string) bool {
	return prompt == NativeSellingPointsPromptVersion || prompt == NativeDescriptionPromptVersion
}

func NativeTextWorkbenchRequest(r agent.Request) bool {
	return NativeSellingPointsWorkbenchRequest(r) || NativeDescriptionWorkbenchRequest(r)
}

func nativeContentWorkbenchRequest(r agent.Request) bool {
	return r.RuntimeVersion.UsesNativeContentADK() && r.ManualReviewOnly &&
		r.Binding.Valid() && r.Binding.TargetPlatform == "product" && r.ValidContentSelection() &&
		r.WorkbenchContextRef.Valid() && r.SkillVersionRef.Absent() && !r.ScriptSelected() &&
		r.ContextSnapshotRef.Absent() && r.ScheduledSource.Absent() && r.BudgetVersion == "" &&
		r.EstimatedTextApproval == "" && r.ValidExecutionLimits()
}

func NativeContentWorkbenchConfiguration(r agent.Request, p aicapability.ModelProfile) bool {
	return NativeTitleWorkbenchRequest(r) && NativeTitleProfile(p) ||
		NativeTextWorkbenchRequest(r) && r.PromptVersion == p.PromptVersion && NativeTextWorkbenchProfile(p)
}

func NativeTitleProfile(profile aicapability.ModelProfile) bool {
	if profile.IsSharedProductTitle() || BailianNativeTitleProfile(profile) {
		return true
	}
	return profile.PromptVersion == ScopedContentPromptVersion && profile.OutputSchemaVersion == ContentActionVersion &&
		profile.BillingMode == aicapability.ModelPlatformPoints && profile.OfficialMiniTextShape()
}

const BailianNativeTitlePolicy = "bailian-responses-native-title-v1"

func BailianNativeTitleProfile(p aicapability.ModelProfile) bool {
	return p.AdapterPolicyVersion == BailianNativeTitlePolicy &&
		p.PromptVersion == BailianScopedContentPromptVersion && p.OutputSchemaVersion == ContentActionVersion &&
		nativeBailianTextProfile(p)
}

func NativeTextWorkbenchProfile(p aicapability.ModelProfile) bool {
	return p.AdapterPolicyVersion == aicapability.BailianMediumResponsesPolicy && nativeBailianTextProfile(p) &&
		(p.PromptVersion == NativeSellingPointsPromptVersion && p.OutputSchemaVersion == NativeSellingPointsOutputSchemaVersion ||
			p.PromptVersion == NativeDescriptionPromptVersion && p.OutputSchemaVersion == NativeDescriptionOutputSchemaVersion)
}

func nativeBailianTextProfile(p aicapability.ModelProfile) bool {
	return p.ProviderID == credential.BailianResponsesProvider && p.ModelID == credential.BailianResponsesModel &&
		p.AdapterKind == "bailian-responses" && p.BillingMode == aicapability.ModelPlatformPoints && p.Currency == "CNY" &&
		p.UsageMappingVersion == aicapability.ReferenceTextTotalsV1 && p.OfficialTariff.IsReferenceEstimate() &&
		p.OfficialTariff.Channel == credential.BailianResponsesChannel
}
