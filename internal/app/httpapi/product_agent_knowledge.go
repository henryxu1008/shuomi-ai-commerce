package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"go.opentelemetry.io/otel/trace"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/commercetoolauth"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/knowledge"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	skill "github.com/henryxu1008/shuomi-ai-commerce/internal/skill"
	sigjson "sigs.k8s.io/json"
)

type productAgentRequestBody struct {
	productModelInput
	ExpectedModelDigest string          `json:"expectedModelDigest,omitempty"`
	ManualReviewOnly    bool            `json:"manualReviewOnly,omitempty"`
	TemplateSelection   json.RawMessage `json:"templateSelection,omitempty"`
	Revision            string          `json:"revision,omitempty"`
	Feedback            string          `json:"feedback,omitempty"`
	KnowledgeSelection  json.RawMessage `json:"knowledgeSelection,omitempty"`
	SkillSelection      json.RawMessage `json:"skillSelection,omitempty"`
}

type productSkillSelection struct {
	SkillID string `json:"skillId"`
	Version uint64 `json:"version"`
	Digest  string `json:"digest"`
}

func (b productAgentRequestBody) skillSelection(action string) (*productSkillSelection, error) {
	if len(b.SkillSelection) == 0 {
		return nil, nil
	}
	if action != "start" {
		return nil, agent.ErrInvalid
	}
	var s productSkillSelection
	violations, e := sigjson.UnmarshalStrict(b.SkillSelection, &s)
	ref := agent.SkillVersionRef{Kind: "skill-version-v1", ID: s.SkillID, Version: s.Version, Digest: s.Digest, OwnerKind: "PLATFORM", OwnerID: "official", PolicyVersion: "skill-method-v1"}
	if e != nil || len(violations) > 0 || !ref.Valid() {
		return nil, agent.ErrInvalid
	}
	return &s, nil
}

func (b productAgentRequestBody) templateSelection(action string) (*agentconfig.TemplateRef, error) {
	if len(b.TemplateSelection) == 0 {
		return nil, nil
	}
	if action != "start" {
		return nil, agent.ErrInvalid
	}
	var ref agentconfig.TemplateRef
	violations, e := sigjson.UnmarshalStrict(b.TemplateSelection, &ref)
	n, ne := strconv.ParseUint(ref.Revision, 10, 63)
	if e != nil || len(violations) > 0 || !agentconfig.UUID(ref.TemplateID) || ne != nil || n == 0 || strconv.FormatUint(n, 10) != ref.Revision {
		return nil, agent.ErrInvalid
	}
	return &ref, nil
}

func (b productAgentRequestBody) knowledgeSelection(action string) (string, error) {
	if len(b.KnowledgeSelection) == 0 {
		return "", nil
	}
	if action != "start" {
		return "", agent.ErrInvalid
	}
	var selection struct {
		KnowledgeBaseID string `json:"knowledgeBaseId"`
	}
	violations, err := sigjson.UnmarshalStrict(b.KnowledgeSelection, &selection)
	if err != nil || len(violations) != 0 || !knowledge.ValidID(selection.KnowledgeBaseID) {
		return "", agent.ErrInvalid
	}
	return selection.KnowledgeBaseID, nil
}

// Reuse the existing verified, request-local bearer capability. No credential
// is copied into the Agent request, provenance, response or persistence.
func knowledgeRequestContext(ctx context.Context) (context.Context, error) {
	identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	capability, bound := ctx.Value(productReviewCapabilityContextKey{}).(productReviewRequestCapability)
	if !ok || !bound || capability.actorID != identity.UserID || capability.effectiveOrganizationID != identity.TenantID ||
		identity.TenantID != identity.EffectiveOrganizationID {
		return ctx, knowledge.ErrForbidden
	}
	return commercetoolauth.WithOrganizationRequest(ctx, commercetoolauth.OrganizationRequest{Identity: identity, BearerToken: capability.bearerToken, RequestedOrganizationID: identity.TenantID}), nil
}

func (a *productAgentApplication) startRequest(ctx context.Context, binding agent.Binding, key, baseID string, template *agentconfig.TemplateRef, expectedModeRevision string) (agent.Request, error) {
	return a.startRequestWithProfile(ctx, binding, key, baseID, "", template, aicapability.ModelProfile{}, "", expectedModeRevision)
}

func (a *productAgentApplication) startRequestWithProfile(ctx context.Context, binding agent.Binding, key, baseID, expectedRevisionSet string, template *agentconfig.TemplateRef, expectedProfile aicapability.ModelProfile, goalSummary, expectedModeRevision string) (agent.Request, error) {
	return a.startTextRequest(ctx, binding, key, baseID, expectedRevisionSet, template, expectedProfile, goalSummary, expectedModeRevision, reviewproposal.ContentSelection{})
}

func (a *productAgentApplication) startTextRequest(ctx context.Context, binding agent.Binding, key, baseID, expectedRevisionSet string, template *agentconfig.TemplateRef, expectedProfile aicapability.ModelProfile, goalSummary, expectedModeRevision string, selection reviewproposal.ContentSelection) (agent.Request, error) {
	approval := textExecutionApproval{Profile: expectedProfile, ModeRevision: expectedModeRevision}
	return a.prepareTextRequest(ctx, binding, key, baseID, expectedRevisionSet, template, approval, goalSummary, selection, agent.WorkbenchContextRef{}, nil)
}

type textExecutionApproval struct {
	Profile      aicapability.ModelProfile
	ModeRevision string
	Activation   *agentconfig.ActivationPrecondition
	// Set by interactive starts. Other consumers already bind their own
	// approved profile through a frozen proposal or template quote.
	ExpectedModelDigest *string
}

func (a *productAgentApplication) prepareTextRequest(ctx context.Context, binding agent.Binding, key, baseID, expectedRevisionSet string, template *agentconfig.TemplateRef, approval textExecutionApproval, goalSummary string, selection reviewproposal.ContentSelection, workbench agent.WorkbenchContextRef, method *productSkillSelection, manualOnly ...bool) (agent.Request, error) {
	expectedProfile := approval.Profile
	if len(manualOnly) > 1 || len(manualOnly) == 1 && manualOnly[0] && a.definition.ID != agentconfig.ContentAgentID {
		return agent.Request{}, agent.ErrInvalid
	}
	if err := a.checkContentTitleSelection(selection); err != nil {
		return agent.Request{}, err
	}
	if !agent.ValidGoalSummary(goalSummary) {
		return agent.Request{}, agent.ErrInvalid
	}
	request := agent.Request{Key: key, Binding: binding, GoalSummary: goalSummary, PolicyVersion: agentconfig.TitlePolicyVersion, PromptVersion: agentconfig.TitlePromptVersion, Limits: a.config.Limits}
	if binding.ContextKind == titlePilotContext {
		if _, err := a.Authorize(ctx, binding); err != nil {
			return agent.Request{}, err
		}
		slot := ctx.Value(titlePilotSlotKey{}).(*titlePilotSlot)
		if key != slot.key || expectedProfile != slot.plan.profile || baseID != "" || template != nil || method != nil || !workbench.Absent() || !selection.Absent() || len(manualOnly) != 0 || goalSummary != "" {
			return agent.Request{}, agent.ErrInvalid
		}
		request.Limits = slot.limits
	}
	request.ManualReviewOnly = len(manualOnly) == 1 && manualOnly[0]
	if scheduledExecutionContext(ctx) {
		command := ctx.Value(scheduledExecutionKey{}).(scheduledExecutionCommand)
		request.ScheduledSource = agent.ScheduledSourceRef{PlanID: command.planID, OccurrenceID: key}
		if !request.ManualReviewOnly || !request.ScheduledSource.Valid() {
			return agent.Request{}, agent.ErrInvalid
		}
	}
	content := a.definition.ID == agentconfig.ContentAgentID
	if !workbench.ValidOrAbsent() || !workbench.Absent() && (!content || method != nil) {
		return agent.Request{}, agent.ErrInvalid
	}
	if method != nil && (!content || !selection.TitleOnly()) {
		return agent.Request{}, agent.ErrInvalid
	}
	if content {
		if !selection.Valid() {
			return agent.Request{}, agent.ErrInvalid
		}
		request.ContentSelection, request.PolicyVersion, request.PromptVersion = selection, reviewproposal.ContentPolicyVersion, agentconfig.ContentPromptVersion
		if !workbench.Absent() {
			request.WorkbenchContextRef, request.PromptVersion = workbench, agentconfig.ScopedContentPromptVersion
		}
		if expectedProfile.PromptVersion == agentconfig.ShortDescriptionPilotPromptVersion {
			if ctx.Value(descriptionPilotScopeKey{}) == nil ||
				!request.ManualReviewOnly || !selection.DescriptionOnly() || !workbench.Valid() || !request.ScheduledSource.Absent() {
				return agent.Request{}, agent.ErrUnavailable
			}
			request.PromptVersion = agentconfig.ShortDescriptionPilotPromptVersion
			request.Limits = descriptionPilotLimits(request.Limits)
		}
	} else if !selection.Absent() {
		return agent.Request{}, agent.ErrInvalid
	}
	scope, err := a.requestOrExecutionScope(ctx)
	if err != nil {
		return agent.Request{}, err
	}
	if a.configuration == nil || a.store == nil {
		return agent.Request{}, agentconfig.ErrUnavailable
	}
	identity, err := a.currentModeIdentity(ctx)
	if err != nil {
		return agent.Request{}, err
	}
	if _, err = agentconfig.ParseModeRevision(approval.ModeRevision); err != nil {
		return agent.Request{}, agentconfig.ErrPrecondition
	}
	if baseID != "" && !content {
		request.PromptVersion = agentconfig.TitleKnowledgePromptVersion
	}
	input := agentconfig.StartCommand{Scope: scope, MemberID: identity.MemberID, ExpectedModeRevision: approval.ModeRevision,
		ExpectedActivation: approval.Activation, AgentID: a.definition.ID, AgentVersion: a.definition.Version,
		KnowledgeBaseID: baseID, Template: template, Request: request}
	preview, _ := ctx.Value(workbenchQuoteKey{}).(workbenchQuote)
	if preview.ref == workbench && preview.key == key && preview.binding == binding {
		input.DynamicTextCapacity = preview.dynamicTextCapacity
		input.TextAllocationVersion = preview.textAllocationVersion
		input.FrozenTextBudget = preview.frozenTextBudget
		if preview.generationLimits.Valid() {
			input.Request.Limits = preview.generationLimits
		}
		if preview.dynamicTextCapacity.UsesEstimate() {
			input.Request.BudgetVersion = preview.budgetVersion
			input.Request.EstimatedTextApproval = preview.estimatedTextApproval
		} else if preview.budgetVersion == aicapability.WorkbenchTaskBudgetVersion || aicapability.IsWorkbenchDirectContentBudget(preview.budgetVersion) {
			input.Request.BudgetVersion = preview.budgetVersion
		}
	}
	confirmed := approval.ExpectedModelDigest
	existing, found, readErr := a.store.Lookup(ctx, input.Scope, binding, key)
	if readErr != nil {
		return agent.Request{}, readErr
	}
	if found {
		// An exact old Start key is a read of its frozen receipt, not a
		// request to run the new registration. Match still checks the public
		// selection/member/key; only the retained finite version is restored.
		if !content && agentconfig.StoredTitleVersion("v1.0.0", existing.State.Request.PolicyVersion, existing.State.Request.PromptVersion) {
			input.AgentVersion = "v1.0.0"
		}
		if content && (agentconfig.IsBailianContentPrompt(existing.State.Request.PromptVersion) ||
			agentconfig.SharedProjectSellingPoints(existing.State.Request)) {
			input.Request.PromptVersion = existing.State.Request.PromptVersion
		}
		if method != nil {
			ref := existing.State.Request.SkillVersionRef
			if !ref.Valid() || ref.ID != method.SkillID || ref.Version != method.Version || ref.Digest != method.Digest {
				return agent.Request{}, agentconfig.ErrConflict
			}
			input.Request.SkillVersionRef = ref
			input.Request.ScriptDescriptor = existing.State.Request.ScriptDescriptor
		}
		frozen, err := a.configuration.Match(ctx, input, existing.State.Request.ConfigurationSnapshotRef)
		if err != nil {
			return agent.Request{}, err
		}
		if expectedProfile.Validate() == nil && frozen.ExecutionModelProfile != expectedProfile {
			return agent.Request{}, agentconfig.ErrConflict
		}
		if confirmed != nil && (frozen.Request.ManualReviewOnly != input.Request.ManualReviewOnly || *confirmed != "" &&
			*confirmed != productModelDigest(identity, frozen.AgentID, frozen.ExpectedModeRevision, binding, selection, frozen.ExecutionModelProfile)) {
			return agent.Request{}, agentconfig.ErrConflict
		}
		if baseID != "" {
			if a.context == nil {
				return agent.Request{}, knowledge.ErrUnavailable
			}
			ref := existing.State.Request.ContextSnapshotRef
			command := knowledge.ContextRequest{Scope: knowledge.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}, Binding: binding, Key: key, Selection: "knowledge-base:" + baseID, PolicyVersion: knowledge.ContextPolicyVersion, ExpectedRevisionSetDigest: expectedRevisionSet}
			if err := a.context.ValidateMaterializedRequest(ctx, command, knowledge.ContextSnapshotRef{Kind: ref.Kind, ID: ref.ID, Digest: ref.Digest}); err != nil {
				return agent.Request{}, err
			}
		}
		if err := a.checkManualReviewMode(ctx, identity, existing.State.Request); err != nil {
			return agent.Request{}, err
		}
		return existing.State.Request, nil
	}
	if confirmed != nil && *confirmed == "" {
		return agent.Request{}, agentconfig.ErrPrecondition
	}
	if method != nil {
		if a.skills == nil {
			return agent.Request{}, skill.ErrUnavailable
		}
		p, e := a.skillPrincipal(ctx, identity)
		if e != nil {
			return agent.Request{}, e
		}
		ref, e := a.skills.ResolveSelection(ctx, p, method.SkillID, method.Version, method.Digest)
		if e != nil {
			return agent.Request{}, e
		}
		input.Request.SkillVersionRef = ref
		if input.Request.ScriptSelected() {
			if err := a.checkScriptTrialIdentity(identity); err != nil {
				return agent.Request{}, err
			}
			if a.script == nil || !a.scriptDescriptor.Valid() || !input.Request.ScheduledSource.Absent() {
				return agent.Request{}, agent.ErrUnavailable
			}
			input.Request.ScriptDescriptor = a.scriptDescriptor
		}
	}
	if a.selectTitleProfile == nil {
		return agent.Request{}, agent.ErrUnavailable
	}
	var profile aicapability.ModelProfile
	if expectedProfile.ProjectSellingPointsOperation() == aicapability.OperationProductContentDecision {
		if !content || !request.ManualReviewOnly || !workbench.Valid() || selection.SellingPointsCount == 0 {
			return agent.Request{}, agent.ErrInvalid
		}
		profile, err = a.projectSellingPointsProfile(ctx, scope.OrganizationID, expectedProfile.PromptVersion)
	} else {
		profile, err = a.selectedProfile(ctx, scope.OrganizationID, agentconfig.ContentPurpose(selection))
		if !workbench.Absent() {
			profile = agentconfig.ScopedContentProfileForPrompt(profile, expectedProfile.PromptVersion)
		}
	}
	if err != nil || profile.Validate() != nil || (expectedProfile.Validate() == nil && profile != expectedProfile) {
		// This command has no claimed execution. If the selected account can
		// no longer be used, the original preview cannot authorize a start.
		if confirmed != nil && ctx.Err() == nil && (err == nil || errors.Is(err, governed.ErrNotDispatched) || errors.Is(err, agent.ErrUnavailable)) {
			return agent.Request{}, agentconfig.ErrPrecondition
		}
		return agent.Request{}, agent.ErrUnavailable
	}
	if content && (agentconfig.IsBailianContentPrompt(profile.PromptVersion) || profile.ProjectSellingPointsOperation() == aicapability.OperationProductContentDecision) {
		input.Request.PromptVersion = profile.PromptVersion
	}
	if confirmed != nil &&
		*confirmed != productModelDigest(identity, input.AgentID, input.ExpectedModeRevision, binding, selection, profile) {
		return agent.Request{}, agentconfig.ErrChanged
	}
	input.ExecutionModelProfile = profile
	snapshot, err := a.configuration.Prepare(ctx, input)
	if err != nil {
		return agent.Request{}, err
	}
	// Prepare may return a snapshot saved before the first Claim.
	if confirmed != nil && snapshot.Request.ManualReviewOnly != input.Request.ManualReviewOnly {
		return agent.Request{}, agentconfig.ErrConflict
	}
	request = snapshot.Request
	request.ConfigurationSnapshotRef = agent.ConfigurationSnapshotRef{Kind: agentconfig.SnapshotKind, ID: snapshot.ID, Digest: snapshot.Digest}
	if err := a.checkManualReviewMode(ctx, identity, request); err != nil {
		return agent.Request{}, err
	}
	if baseID != "" {
		if a.context == nil {
			return agent.Request{}, knowledge.ErrUnavailable
		}
		command := knowledge.ContextRequest{
			Scope: knowledge.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}, Binding: binding, Key: key,
			Selection: "knowledge-base:" + baseID, PolicyVersion: knowledge.ContextPolicyVersion, ExpectedRevisionSetDigest: expectedRevisionSet,
		}
		ref, err := a.context.Materialize(ctx, command)
		if err != nil {
			return agent.Request{}, err
		}
		request.ContextSnapshotRef = agent.ContextSnapshotRef{Kind: ref.Kind, ID: ref.ID, Digest: ref.Digest}
		if !content {
			request.PromptVersion = agentconfig.TitleKnowledgePromptVersion
		}
	}
	if a.model == nil {
		return agent.Request{}, agent.ErrUnavailable
	}
	// New, authorized script requests depend on the current control link.
	// Exact old receipts returned above; this GET creates no sandbox and
	// reserves no capacity. The original model before-send gate checks again.
	if request.ScriptSelected() {
		if a.script == nil || request.ScriptDescriptor != a.scriptDescriptor {
			return agent.Request{}, agent.ErrUnavailable
		}
		if err := a.script.CheckControl(ctx); err != nil {
			return agent.Request{}, err
		}
	}
	// Reserve the real UUID width without creating a run. Trace and the empty
	// first state match execution; the quote is never reserved or dispatched.
	initial := agent.State{Request: request, RunID: strings.Repeat("0", 36)}
	if span := trace.SpanContextFromContext(ctx); span.IsValid() {
		initial.TraceID = span.TraceID().String()
	}
	modelInput := initial.ModelInput(a.definition)
	var quoteErr error
	switch {
	case input.DynamicTextCapacity.UsesEstimate():
		quoteErr = a.model.CheckConfirmedEstimatedText(ctx, modelInput, preview.sellingPointEvidence)
	case aicapability.IsWorkbenchDirectContentBudget(request.BudgetVersion):
		quoteErr = a.model.CheckConfirmedDirectContent(ctx, modelInput, preview.sellingPointEvidence)
	case len(preview.sellingPointEvidence) != 0:
		quoteErr = a.model.QuoteInitialSingleSourceSellingPoints(ctx, modelInput, preview.sellingPointEvidence)
	case preview.checkInitialPoints:
		quoteErr = a.checkWorkbenchDescriptionPoints(ctx, identity, binding, modelInput)
	case request.RuntimeVersion == agent.RuntimeADKFixedReadV2:
		quoteErr = a.model.CheckInitialDirectTitleQuote(ctx, modelInput)
	default:
		_, quoteErr = a.model.Quote(ctx, modelInput)
	}
	if quoteErr != nil {
		if errors.Is(quoteErr, aicapability.ErrTextEnvelope) {
			return agent.Request{}, knowledge.ErrContextTooLarge
		}
		return agent.Request{}, quoteErr
	}
	return request, nil
}

func (a *productAgentApplication) checkContentTitleSelection(selection reviewproposal.ContentSelection) error {
	if a.config.ContentTitleOnly && (a.definition.ID != agentconfig.ContentAgentID || !selection.TitleOnly()) {
		return agent.ErrInvalid
	}
	return nil
}

func agentContextProvenance(state agent.State) (*review.ContextProvenanceRef, error) {
	ref := state.Request.ContextSnapshotRef
	if !agent.ValidContextCitations(ref, state.ContextCitationRefs) {
		return nil, agent.ErrConflict
	}
	if ref.Absent() {
		return nil, nil
	}
	if ref.Kind != knowledge.ContextKind || !knowledge.ValidID(ref.ID) {
		return nil, agent.ErrConflict
	}
	provenance := &review.ContextProvenanceRef{Kind: ref.Kind, BundleID: ref.ID, BundleDigest: ref.Digest, OriginAgentRunID: state.RunID, CitationIDs: []string{}}
	for _, citation := range state.ContextCitationRefs {
		provenance.CitationIDs = append(provenance.CitationIDs, citation.ID)
	}
	if !provenance.Valid() {
		return nil, agent.ErrConflict
	}
	return provenance, nil
}
