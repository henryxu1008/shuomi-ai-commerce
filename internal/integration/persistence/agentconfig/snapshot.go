package agentconfigpersistence

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"gorm.io/gorm"
	strict "sigs.k8s.io/json"
	"time"
)

func validTextConfigurationRequest(id string, request agent.Request) bool {
	if !request.ValidScript() || request.ScriptSelected() && id != agentconfig.ContentAgentID {
		return false
	}
	if id == agentconfig.OwnIntakeAgentID {
		return agentconfig.OwnIntakeRequest(request) || agentconfig.IntakeProposalRequest(request)
	}
	if request.Binding.ContextKind == agent.OwnProductIntakeContextKind {
		return false
	}
	if id == agentconfig.ImageAgentID {
		return agentconfig.ImageAnalysisBinding(request.Binding) && request.ContentSelection.Absent() && request.SkillVersionRef.Absent() &&
			request.ValidContentSelection() && request.PolicyVersion == agentconfig.ImageAnalysisPolicyVersion && request.PromptVersion == agentconfig.ImageAnalysisPromptVersion
	}
	if id != agentconfig.MaterialsAgentID && (request.Binding.ContextKind == agent.CandidateRulesContextKind || request.Binding.CandidateRules != (agent.CandidateRulesRef{})) {
		return false
	}
	if !request.SkillVersionRef.ValidOrAbsent() || !request.SkillVersionRef.Absent() && (id != agentconfig.ContentAgentID || !request.ContentSelection.TitleOnly()) {
		return false
	}
	if id == agentconfig.DiagnosisAgentID {
		return request.Binding.ContextKind == agent.StoreDiagnosisContextKind && request.Binding.Valid() && request.ContentSelection.Absent() && request.PolicyVersion == agentconfig.DiagnosisPolicyVersion && request.PromptVersion == agentconfig.DiagnosisPromptVersion
	}

	if id == agentconfig.ResearchAgentID {
		return request.Binding.ContextKind == agent.ResearchSelectionContextKind && request.Binding.Valid() && request.ContentSelection.Absent() && request.PolicyVersion == agentconfig.ResearchPolicyVersion && request.PromptVersion == agentconfig.ResearchPromptVersion
	}
	if id == agentconfig.SelectionAgentID {
		return request.Binding.ContextKind == agent.SelectionContextKind && request.Binding.Valid() && request.ContentSelection.Absent() && request.PolicyVersion == agentconfig.SelectionPolicyVersion && request.PromptVersion == agentconfig.SelectionPromptVersion
	}
	if request.Binding.ContextKind == agent.ResearchSelectionContextKind || request.Binding.ResearchSelection != (agent.ResearchSelectionRef{}) || request.Binding.ContextKind == agent.StoreDiagnosisContextKind || request.Binding.StoreDiagnosis != (agent.StoreDiagnosisRef{}) || request.Binding.ContextKind == agent.SelectionContextKind || request.Binding.Selection != ([agent.MaxSelectionProducts]agent.SelectionProductRef{}) {
		return false
	}
	if id == agentconfig.MaterialsAgentID {
		return request.ContentSelection.Absent() && request.Binding.Valid() && (request.Binding.ContextKind == "listing-target-record" || request.Binding.ContextKind == agent.CandidateRulesContextKind) && request.Binding.TargetPlatform == "shein" && request.PolicyVersion == agentconfig.MaterialsPolicyVersion && request.PromptVersion == agentconfig.MaterialsPromptVersion
	}
	if id == agentconfig.ContentAgentID {
		if agentconfig.IsNativeTextWorkbenchPrompt(request.PromptVersion) {
			return request.PolicyVersion == reviewproposal.ContentPolicyVersion && agentconfig.NativeTextWorkbenchRequest(request)
		}
		return request.ContentSelection.Valid() && request.PolicyVersion == reviewproposal.ContentPolicyVersion && agentconfig.ValidContentPrompt(request.PromptVersion, request.WorkbenchContextRef) && (request.Binding.TargetPlatform == "product" || agentconfig.Platform(request.Binding.TargetPlatform))
	}
	if id == agentconfig.TitleAgentID && !agentconfig.CurrentTitleRequest(request.PolicyVersion, request.PromptVersion) {
		return false
	}
	return request.ContentSelection.Absent() && request.ValidContentSelection() && agentconfig.Platform(request.Binding.TargetPlatform)
}

func validProjectSellingPointsConfiguration(id string, request agent.Request, profile aicapability.ModelProfile, baseID string, template *agentconfig.TemplateRef) bool {
	if agentconfig.IsNativeTextWorkbenchPrompt(request.PromptVersion) {
		return id == agentconfig.ContentAgentID && baseID == "" && template == nil &&
			agentconfig.NativeContentWorkbenchConfiguration(request, profile)
	}
	if aicapability.IsWorkbenchDirectContentBudget(request.BudgetVersion) {
		return id == agentconfig.ContentAgentID && agentconfig.DirectWorkbenchContent(request) &&
			!profile.HasProjectSellingPointsVersion() && profile.PromptVersion == request.PromptVersion &&
			(profile.OutputSchemaVersion == agentconfig.ContentActionVersion ||
				agentconfig.ContentSellingPointFactsProfile(profile) && request.ContentSelection.SellingPointsCount > 0) &&
			baseID == "" && template == nil
	}
	if agentconfig.SellingPointFactsAction(profile.OutputSchemaVersion) {
		return false
	}
	if request.ContentSelection.SellingPointsCount == 0 && !aicapability.IsProjectSellingPointsContentPrompt(request.PromptVersion) &&
		!profile.HasProjectSellingPointsVersion() {
		return true
	}
	return id == agentconfig.ContentAgentID && agentconfig.SharedProjectSellingPoints(request) &&
		profile.ProjectSellingPointsOperation() == aicapability.OperationProductContentDecision &&
		profile.PromptVersion == request.PromptVersion && baseID == "" && template == nil
}

func snapshotQuery(db *gorm.DB, s agent.Scope, r agent.Request, agentID string) *gorm.DB {
	if agentID == agentconfig.MaterialsAgentID || agentID == agentconfig.ImageAgentID && r.PolicyVersion == agentconfig.ImageAnalysisPolicyVersion {
		// Prepare holds this Agent's existing row lock. Purpose and base are
		// immutable intent in the fingerprint, not alternate command namespaces.
		query := db.Where("organization_id=? AND actor_id=? AND agent_id=? AND request_key=?", s.OrganizationID, s.ActorID, agentID, r.Key)
		if agentID == agentconfig.ImageAgentID {
			// Only this finite parent-image snapshot class represents analysis.
			// Query all its source contexts together, never namespace by the new
			// context supplied on retry. Generation retains its separate class.
			query = query.Where("context_kind IN ?", []string{"acquisition", "own_product", "collection"})
		}
		return query
	}
	return db.Where("organization_id=? AND actor_id=? AND context_kind=? AND context_id=? AND request_key=?", s.OrganizationID, s.ActorID, r.Binding.ContextKind, r.Binding.ContextID, r.Key)
}
func snapshotView(row snapshotRow) (agentconfig.Snapshot, error) {
	return snapshotViewWithTextCheck(row, validStoredTextConfiguration)
}

func snapshotViewWithTextCheck(row snapshotRow, checkText func(agentconfig.Snapshot) bool) (agentconfig.Snapshot, error) {
	var v agentconfig.Snapshot
	if len(row.Payload) > 8192 || digest(row.Payload) != row.Digest || json.Unmarshal(row.Payload, &v) != nil {
		return v, agentconfig.ErrUnavailable
	}
	if v.ExecutionModelProfile == (aicapability.ModelProfile{}) {
		var payload struct{ ExecutionModelProfile json.RawMessage }
		if json.Unmarshal(row.Payload, &payload) != nil {
			return v, agentconfig.ErrUnavailable
		}
		model, err := aicapability.DecodeTextProfileSnapshot(payload.ExecutionModelProfile)
		if err != nil {
			return v, agentconfig.ErrUnavailable
		}
		if model.AllocationVersion == aicapability.MiniTextAllocationV1 {
			if !validMiniTextAllocation(v.AgentID, v.Request, model.Profile) || v.Template != nil || v.KnowledgeBaseID != "" {
				return v, agentconfig.ErrUnavailable
			}
		} else if !model.Capacity.Valid() || !validDynamicContentConfiguration(v.AgentID, v.Request, model.Capacity) {
			return v, agentconfig.ErrUnavailable
		}
		if model.AllocationVersion != "" && model.EstimateApproval != v.Request.EstimatedTextApproval {
			return v, agentconfig.ErrUnavailable
		}
		v.ExecutionModelProfile, v.DynamicTextCapacity = model.Profile, model.Capacity
		v.TextAllocationVersion, v.FrozenTextBudget = model.AllocationVersion, model.FrozenExecutionBudget
	}
	if v.ImageAnalysis != nil {
		violations, err := strict.UnmarshalStrict(row.Payload, &v, strict.DisallowDuplicateFields, strict.DisallowUnknownFields)
		if err != nil || len(violations) != 0 {
			return v, agentconfig.ErrUnavailable
		}
	}
	if v.ID != row.ID || v.Scope.OrganizationID != row.OrganizationID || v.Scope.ActorID != row.ActorID || v.AgentID != row.AgentID || v.AgentVersion != row.AgentVersion || v.Epoch != decimal(row.ActivationEpoch) || v.AgentRevision != decimal(row.AgentRevision) || v.Request.Binding.ContextKind != row.ContextKind || v.Request.Binding.ContextID != row.ContextID || v.Request.Key != row.RequestKey || !checkText(v) || !v.Request.ValidExecutionLimits() || !agent.ValidGoalSummary(v.Request.GoalSummary) || v.ExecutionModelProfile.Validate() != nil {
		return v, agentconfig.ErrUnavailable
	}
	v.Digest = row.Digest
	return v, nil
}

func validDynamicContentConfiguration(id string, request agent.Request, capacity aicapability.TextCapacityEvidence) bool {
	if aicapability.IsWorkbenchDirectContentBudget(request.BudgetVersion) && !capacity.Valid() {
		return false
	}
	if capacity.UsesEstimate() {
		if len(request.EstimatedTextApproval) != 64 || !request.ManualReviewOnly || request.Limits.ModelCalls != 1 {
			return false
		}
	} else if request.EstimatedTextApproval != "" {
		return false
	}
	return capacity == (aicapability.TextCapacityEvidence{}) || capacity.Valid() && id == agentconfig.ContentAgentID &&
		request.WorkbenchContextRef.Valid() && request.SkillVersionRef.Absent() && request.ScheduledSource.Absent() &&
		(request.ContentSelection.DescriptionOnly() ||
			request.ContentSelection.TitleOnly() && (!capacity.UsesEstimate() || request.BudgetVersion == aicapability.AuthorizedTextBudgetVersion) ||
			request.ContentSelection.SellingPointsOnly() && agentconfig.SharedProjectSellingPoints(request) ||
			agentconfig.DirectWorkbenchContent(request))
}

func validMiniTextAllocation(agentID string, request agent.Request, profile aicapability.ModelProfile) bool {
	return agentID == agentconfig.ContentAgentID && profile.SupportsBoundedTextAllocation() &&
		request.BudgetVersion == aicapability.WorkbenchTaskBudgetVersion && request.WorkbenchContextRef.Valid() &&
		request.Binding.ContextKind == "own_product" && request.SkillVersionRef.Absent() && request.ScheduledSource.Absent() &&
		request.EstimatedTextApproval == "" && (request.ContentSelection.TitleOnly() || request.ContentSelection.DescriptionOnly())
}

// Only the storage reader accepts the finite historical material tuples. The
// normalized copy reuses existing structural checks, never leaves this helper
// and cannot become an executable request or rewrite a stored snapshot.
func validStoredTextConfiguration(v agentconfig.Snapshot) bool {
	switch v.Request.RuntimeVersion {
	case "":
	case agent.RuntimeADKV1:
		if v.AgentID != agentconfig.ContentAgentID || !agentconfig.ProjectContentADKEligible(v.Request) {
			return false
		}
	case agent.RuntimeADKNativeTitleV1, agent.RuntimeADKNativeContentV1:
		if v.AgentID != agentconfig.ContentAgentID || v.AgentVersion != agentconfig.ContentAgentVersion ||
			v.ImageAnalysis != nil || v.Template != nil || v.KnowledgeBaseID != "" || v.TextAllocationVersion != "" ||
			!agentconfig.NativeContentWorkbenchConfiguration(v.Request, v.ExecutionModelProfile) {
			return false
		}
	case agent.RuntimeADKV2:
		if !unifiedADKConfiguration(v.AgentID, v.AgentVersion, v.ImageAnalysis) {
			return false
		}
	case agent.RuntimeADKFixedReadV1, agent.RuntimeADKFixedReadV2:
		if v.AgentID != agentconfig.ContentAgentID || v.AgentVersion != agentconfig.ContentAgentVersion ||
			v.ImageAnalysis != nil || v.Template != nil || v.KnowledgeBaseID != "" ||
			v.Request.Limits.ModelCalls != 1 || !agentconfig.DirectOwnTitleADKEligible(v.Request) {
			return false
		}
	default:
		return false
	}
	if v.ImageAnalysis != nil {
		return v.ImageAnalysis.Valid(agentconfig.StartCommand{Scope: v.Scope, MemberID: v.MemberID, ExpectedModeRevision: v.ExpectedModeRevision, AgentID: v.AgentID, AgentVersion: v.AgentVersion, KnowledgeBaseID: v.KnowledgeBaseID, Template: v.Template, Request: v.Request, ExecutionModelProfile: v.ExecutionModelProfile})
	}
	if v.AgentID == agentconfig.ImageAgentID {
		return false
	}
	if v.AgentID == agentconfig.TitleAgentID {
		if !agentconfig.StoredTitleVersion(v.AgentVersion, v.Request.PolicyVersion, v.Request.PromptVersion) {
			return false
		}
		request := v.Request
		request.PromptVersion = agentconfig.TitlePromptVersion
		return validTextConfigurationRequest(v.AgentID, request)
	}
	if v.AgentID == agentconfig.OwnIntakeAgentID && (v.Request.PromptVersion != v.ExecutionModelProfile.PromptVersion || v.Template != nil || v.ImageAnalysis != nil) {
		return false
	}
	if !validProjectSellingPointsConfiguration(v.AgentID, v.Request, v.ExecutionModelProfile, v.KnowledgeBaseID, v.Template) {
		return false
	}
	if v.AgentID != agentconfig.MaterialsAgentID {
		return validTextConfigurationRequest(v.AgentID, v.Request) && validMaterialsTextConfiguration(v.AgentID, v.AgentVersion, v.KnowledgeBaseID, v.ExecutionModelProfile)
	}
	if !agentconfig.MaterialsStoredVersion(v.AgentVersion, v.Request.PolicyVersion, v.Request.PromptVersion) || v.KnowledgeBaseID != "" || v.ExecutionModelProfile.PromptVersion != v.Request.PromptVersion || v.ExecutionModelProfile.OutputSchemaVersion != agentconfig.MaterialsStoredActionVersion(v.Request.PolicyVersion, v.Request.PromptVersion) {
		return false
	}
	if v.AgentVersion != agentconfig.MaterialsAgentVersion && v.Request.Binding.ContextKind != "listing-target-record" {
		return false
	}
	request := v.Request
	request.PolicyVersion, request.PromptVersion = agentconfig.MaterialsPolicyVersion, agentconfig.MaterialsPromptVersion
	return validTextConfigurationRequest(v.AgentID, request)
}
func (s *Store) Prepare(ctx context.Context, c agentconfig.StartCommand) (agentconfig.Snapshot, error) {
	if c.AgentID == agentconfig.OwnIntakeAgentID && (c.ImageAnalysis != nil || c.Template != nil || c.Request.PromptVersion != c.ExecutionModelProfile.PromptVersion || !validOwnIntakeConfiguration(c.AgentVersion, c.KnowledgeBaseID, c.ExecutionModelProfile)) {
		return agentconfig.Snapshot{}, agentconfig.ErrInvalid
	}
	if c.ImageAnalysis != nil {
		frozen := *c.ImageAnalysis
		c.ImageAnalysis = &frozen
		if frozen.Schema != agentconfig.ImageAnalysisAuthorizedSchema || !frozen.Valid(c) {
			return agentconfig.Snapshot{}, agentconfig.ErrInvalid
		}
	}
	if c.AgentID == agentconfig.TitleAgentID && c.AgentVersion != agentconfig.TitleAgentVersion {
		return agentconfig.Snapshot{}, agentconfig.ErrInvalid
	}
	identity := agent.ExecutionIdentity{OrganizationID: c.Scope.OrganizationID, ActorID: c.Scope.ActorID, MemberID: c.MemberID}
	modeRevision, modeErr := agentconfig.ParseModeRevision(c.ExpectedModeRevision)
	nativeTitle := c.Request.RuntimeVersion.UsesNativeContentADK()
	if !identity.Valid() || modeErr != nil || !c.Request.ModeSnapshotRef.Absent() || c.Request.RuntimeVersion != "" && !nativeTitle {
		return agentconfig.Snapshot{}, agentconfig.ErrInvalid
	}
	var nativeTitleContext agent.WorkbenchContextRef
	var nativeTitleLimits agent.Limits
	var nativeContentRuntime agent.RuntimeVersion
	if nativeTitle {
		if c.AgentID != agentconfig.ContentAgentID || c.ImageAnalysis != nil || c.Template != nil || c.KnowledgeBaseID != "" ||
			c.TextAllocationVersion != "" || c.DynamicTextCapacity != (aicapability.TextCapacityEvidence{}) ||
			c.FrozenTextBudget != (aicapability.TextBudgetRequest{}) || !agentconfig.NativeContentWorkbenchConfiguration(c.Request, c.ExecutionModelProfile) {
			return agentconfig.Snapshot{}, agentconfig.ErrInvalid
		}
		nativeTitleContext = c.Request.WorkbenchContextRef
		nativeTitleLimits = c.Request.Limits
		if c.Request.RuntimeVersion == agent.RuntimeADKNativeContentV1 {
			nativeContentRuntime = c.Request.RuntimeVersion
		}
	}
	if !unifiedADKConfiguration(c.AgentID, c.AgentVersion, c.ImageAnalysis) {
		return agentconfig.Snapshot{}, agentconfig.ErrInvalid
	}
	if c.AgentID == agentconfig.DiagnosisAgentID && (c.AgentVersion != agentconfig.DiagnosisAgentVersion || c.Template != nil || c.KnowledgeBaseID != "" || !validDiagnosisTextProfile(c.ExecutionModelProfile)) {
		return agentconfig.Snapshot{}, agentconfig.ErrInvalid
	}

	if c.AgentID == agentconfig.ResearchAgentID && (c.Request.Limits.ModelCalls != 2 || c.AgentVersion != agentconfig.ResearchAgentVersion || c.Template != nil || c.KnowledgeBaseID != "" || !validResearchTextProfile(c.ExecutionModelProfile)) {
		return agentconfig.Snapshot{}, agentconfig.ErrInvalid
	}
	if c.AgentID == agentconfig.SelectionAgentID && (c.AgentVersion != agentconfig.SelectionAgentVersion || c.Template != nil || c.KnowledgeBaseID != "" || !validSelectionTextProfile(c.ExecutionModelProfile)) {
		return agentconfig.Snapshot{}, agentconfig.ErrInvalid
	}
	if !scopeOK(c.Scope) || !agentconfig.UUID(c.Request.Key) || !c.Request.Binding.Valid() || !validTextConfigurationRequest(c.AgentID, c.Request) || !agent.ValidID(c.AgentID) || !agent.ValidID(c.AgentVersion) || !c.Request.ValidExecutionLimits() || !agent.ValidGoalSummary(c.Request.GoalSummary) || !agent.ValidID(c.Request.PolicyVersion) || !agent.ValidID(c.Request.PromptVersion) || !c.Request.ContextSnapshotRef.Absent() || !c.Request.ConfigurationSnapshotRef.Absent() || c.ExecutionModelProfile.Validate() != nil || (c.KnowledgeBaseID != "" && !agentconfig.UUID(c.KnowledgeBaseID)) {
		return agentconfig.Snapshot{}, agentconfig.ErrInvalid
	}
	if !validProjectSellingPointsConfiguration(c.AgentID, c.Request, c.ExecutionModelProfile, c.KnowledgeBaseID, c.Template) ||
		!validDynamicContentConfiguration(c.AgentID, c.Request, c.DynamicTextCapacity) ||
		(c.DynamicTextCapacity != (aicapability.TextCapacityEvidence{})) != (c.TextAllocationVersion == aicapability.QualifiedTextAllocationV1) ||
		c.DynamicTextCapacity.UsesEstimate() && !c.FrozenTextBudget.FitsRemaining(c.Request.Limits.Tokens, c.Request.Limits.CostMicros, c.Request.Limits.ModelCalls) ||
		c.TextAllocationVersion == aicapability.MiniTextAllocationV1 &&
			(!validMiniTextAllocation(c.AgentID, c.Request, c.ExecutionModelProfile) || c.Template != nil || c.KnowledgeBaseID != "") ||
		c.TextAllocationVersion != "" && c.TextAllocationVersion != aicapability.MiniTextAllocationV1 &&
			c.TextAllocationVersion != aicapability.QualifiedTextAllocationV1 {
		return agentconfig.Snapshot{}, agentconfig.ErrInvalid
	}
	if c.AgentID == agentconfig.ContentAgentID {
		if err := VerifyContentConfigurationSchema(ctx, s.db); err != nil {
			return agentconfig.Snapshot{}, err
		}
	}
	if c.AgentID == agentconfig.MaterialsAgentID {
		if !validMaterialsTextConfiguration(c.AgentID, c.AgentVersion, c.KnowledgeBaseID, c.ExecutionModelProfile) {
			return agentconfig.Snapshot{}, agentconfig.ErrInvalid
		}
		if err := VerifyMaterialsConfigurationSchema(ctx, s.db); err != nil {
			return agentconfig.Snapshot{}, err
		}
	}
	if c.Template != nil {
		if !agentconfig.UUID(c.Template.TemplateID) {
			return agentconfig.Snapshot{}, agentconfig.ErrInvalid
		}
		if _, e := version(c.Template.Revision); e != nil {
			return agentconfig.Snapshot{}, e
		}
	}
	// Deployment limits/prompt versions are frozen output, not public retry input.
	fp, e := hash(struct {
		AgentID, AgentVersion          string
		Binding                        agent.Binding
		GoalSummary                    string
		Template                       *agentconfig.TemplateRef
		KnowledgeBaseID                string
		ExecutionModelProfile          aicapability.ModelProfile
		DynamicTextCapacity            aicapability.TextCapacityEvidence `json:",omitzero"`
		TextAllocationVersion          string                            `json:",omitempty"`
		FrozenTextBudget               aicapability.TextBudgetRequest    `json:",omitzero"`
		EstimatedTextApproval          string                            `json:",omitempty"`
		NativeTitleContext             agent.WorkbenchContextRef         `json:",omitzero"`
		NativeTitleLimits              agent.Limits                      `json:",omitzero"`
		NativeContentRuntime           agent.RuntimeVersion              `json:",omitempty"`
		MemberID, ExpectedModeRevision string
		ContentSelection               reviewproposal.ContentSelection         `json:",omitzero"`
		SkillVersionRef                agent.SkillVersionRef                   `json:",omitzero"`
		ScriptDescriptor               agent.ScriptDescriptor                  `json:",omitzero"`
		ImageAnalysis                  *agentconfig.ImageAnalysisConfiguration `json:",omitempty"`
	}{c.AgentID, c.AgentVersion, c.Request.Binding, c.Request.GoalSummary, c.Template, c.KnowledgeBaseID, c.ExecutionModelProfile, c.DynamicTextCapacity, c.TextAllocationVersion, c.FrozenTextBudget, c.Request.EstimatedTextApproval, nativeTitleContext, nativeTitleLimits, nativeContentRuntime, c.MemberID, c.ExpectedModeRevision, c.Request.ContentSelection, c.Request.SkillVersionRef, c.Request.ScriptDescriptor, c.ImageAnalysis})
	if e != nil {
		return agentconfig.Snapshot{}, e
	}
	var result agentconfig.Snapshot
	e = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var a agentRow
		var ae error
		if c.ImageAnalysis != nil {
			a, ae = lockVisualConfigurationAgent(tx, c.Scope.OrganizationID, productImageProfile)
		} else {
			a, ae = findAgent(tx, c.Scope.OrganizationID, c.AgentID, true)
		}
		expected := c.ExpectedActivation
		var old snapshotRow
		e := snapshotQuery(tx, c.Scope, c.Request, c.AgentID).Take(&old).Error
		prepared := e == nil
		if prepared {
			if old.Fingerprint != fp {
				return agentconfig.ErrConflict
			}
			matched, err := snapshotView(old)
			if err != nil {
				return err
			}
			if matched.Request.RuntimeVersion == "" {
				return agentconfig.ErrUnavailable
			}
			result = matched
			if expected == nil {
				return nil
			}
			// Prepare can commit before task creation. A pending confirmation
			// must still match both the snapshot and the current locked configuration.
			if expected.Epoch != matched.Epoch || expected.Revision != matched.AgentRevision {
				return agentconfig.ErrChanged
			}
		} else if !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		if errors.Is(ae, agentconfig.ErrNotFound) || ae == nil && a.Activation != "ENABLED" {
			if expected != nil {
				return agentconfig.ErrChanged
			}
			return agentconfig.ErrNotEnabled
		}
		if ae != nil {
			return ae
		}
		if expected != nil && (expected.Epoch != decimal(a.ActivationEpoch) || expected.Revision != decimal(a.Revision)) {
			return agentconfig.ErrChanged
		}
		if c.Template != nil {
			t, e := findTemplate(tx, c.Scope.OrganizationID, c.AgentID, c.Template.TemplateID, true)
			if e != nil {
				return e
			}
			if t.Lifecycle != "ACTIVE" {
				if expected != nil {
					return agentconfig.ErrChanged
				}
				return agentconfig.ErrArchived
			}
			v, _ := version(c.Template.Revision)
			if _, e := templateView(tx, t, v); e != nil {
				return e
			}
		}
		if prepared {
			mode, err := loadModeSnapshot(tx, identity, result.Request.ModeSnapshotRef)
			if err != nil {
				return err
			}
			return checkModeInTransaction(tx, mode)
		}
		mode, err := prepareModeInTransaction(tx, agentconfig.ModeStartCommand{Identity: identity,
			Subject: agentconfig.ResolvedModeSubject{Subject: agentconfig.ModeSubject{Kind: agentconfig.RegisteredAgentSubject, ID: c.AgentID}, Definition: commercetool.AgentRef{ID: c.AgentID, Version: c.AgentVersion}},
			Binding: agentconfig.ModeBinding{ContextKind: c.Request.Binding.ContextKind, ContextID: c.Request.Binding.ContextID, RequestKey: c.Request.Key, IntentDigest: fp}, ExpectedRevision: modeRevision})
		if err != nil {
			return err
		}
		if c.AgentID == agentconfig.OwnIntakeAgentID && mode.Mode != agent.ModeDefault && mode.Mode != agent.ModeReadOnly {
			return agentconfig.ErrInvalid
		}
		if c.Request.ScriptSelected() && mode.Mode != agent.ModeDefault && mode.Mode != agent.ModeReadOnly {
			return agent.ErrManualReviewRequired
		}
		request := c.Request
		request.ModeSnapshotRef = mode.Ref()
		if nativeTitle {
			if mode.Mode != agent.ModeDefault {
				return agent.ErrManualReviewRequired
			}
		} else {
			request.RuntimeVersion = agent.RuntimeADKV2
		}
		if !nativeTitle && c.AgentID == agentconfig.ContentAgentID && mode.Mode == agent.ModeDefault &&
			c.Template == nil && c.KnowledgeBaseID == "" && agentconfig.DirectOwnTitleADKEligible(request) {
			request.RuntimeVersion = agent.RuntimeADKFixedReadV2
			request.Limits.ModelCalls = 1
		}
		result = agentconfig.Snapshot{ID: uuid.NewString(), Scope: c.Scope, MemberID: c.MemberID, ExpectedModeRevision: c.ExpectedModeRevision, AgentID: c.AgentID, AgentVersion: c.AgentVersion, KnowledgeBaseID: c.KnowledgeBaseID, Epoch: decimal(a.ActivationEpoch), AgentRevision: decimal(a.Revision), Template: c.Template, Request: request, ExecutionModelProfile: c.ExecutionModelProfile, DynamicTextCapacity: c.DynamicTextCapacity,
			TextAllocationVersion: c.TextAllocationVersion, FrozenTextBudget: c.FrozenTextBudget, ImageAnalysis: c.ImageAnalysis}
		var snapshotPayload any = result
		if c.TextAllocationVersion != "" {
			model, err := (aicapability.TextProfileSnapshot{
				Version: request.BudgetVersion, Profile: c.ExecutionModelProfile, Capacity: c.DynamicTextCapacity,
				AllocationVersion: c.TextAllocationVersion, FrozenExecutionBudget: c.FrozenTextBudget,
				EstimateApproval: request.EstimatedTextApproval,
			}).Encode()
			if err != nil {
				return err
			}
			snapshotPayload = struct {
				agentconfig.Snapshot
				ExecutionModelProfile json.RawMessage
			}{result, model}
		}
		raw, e := json.Marshal(snapshotPayload)
		if e != nil || len(raw) > 8192 {
			return agentconfig.ErrInvalid
		}
		row := snapshotRow{ID: result.ID, OrganizationID: c.Scope.OrganizationID, ActorID: c.Scope.ActorID, ContextKind: c.Request.Binding.ContextKind, ContextID: c.Request.Binding.ContextID, RequestKey: c.Request.Key, AgentID: c.AgentID, AgentVersion: c.AgentVersion, Fingerprint: fp, Payload: raw, Digest: digest(raw), ActivationEpoch: a.ActivationEpoch, AgentRevision: a.Revision, CreatedAt: time.Now().UTC()}
		if c.Template != nil {
			v, _ := version(c.Template.Revision)
			row.TemplateID = &c.Template.TemplateID
			row.TemplateRevision = &v
		}
		if e := tx.Create(&row).Error; e != nil {
			return e
		}
		result.Digest = row.Digest
		return nil
	})
	if e != nil {
		return agentconfig.Snapshot{}, e
	}
	return result, nil
}

func unifiedADKConfiguration(id, version string, analysis *agentconfig.ImageAnalysisConfiguration) bool {
	switch id {
	case agentconfig.TitleAgentID:
		return version == agentconfig.TitleAgentVersion
	case agentconfig.ContentAgentID:
		return version == agentconfig.ContentAgentVersion
	case agentconfig.MaterialsAgentID:
		return version == agentconfig.MaterialsAgentVersion
	case agentconfig.ResearchAgentID:
		return version == agentconfig.ResearchAgentVersion
	case agentconfig.SelectionAgentID:
		return version == agentconfig.SelectionAgentVersion
	case agentconfig.DiagnosisAgentID:
		return version == agentconfig.DiagnosisAgentVersion
	case agentconfig.OwnIntakeAgentID:
		return version == agentconfig.OwnIntakeAgentVersion
	case agentconfig.ImageAgentID:
		return version == agentconfig.ImageAgentVersion && analysis != nil
	default:
		return false
	}
}

func validMaterialsTextConfiguration(id, version, knowledge string, profile aicapability.ModelProfile) bool {
	if id == agentconfig.OwnIntakeAgentID {
		return validOwnIntakeConfiguration(version, knowledge, profile)
	}
	if id == agentconfig.DiagnosisAgentID {
		return version == agentconfig.DiagnosisAgentVersion && knowledge == "" && validDiagnosisTextProfile(profile)
	}

	if id == agentconfig.ResearchAgentID {
		return version == agentconfig.ResearchAgentVersion && knowledge == "" && validResearchTextProfile(profile)
	}
	if id == agentconfig.SelectionAgentID {
		return version == agentconfig.SelectionAgentVersion && knowledge == "" && validSelectionTextProfile(profile)
	}
	return id != agentconfig.MaterialsAgentID || version == agentconfig.MaterialsAgentVersion && knowledge == "" && profile.PromptVersion == agentconfig.MaterialsPromptVersion && profile.OutputSchemaVersion == agentconfig.MaterialsActionVersion
}

func validOwnIntakeConfiguration(version, knowledge string, profile aicapability.ModelProfile) bool {
	return version == agentconfig.OwnIntakeAgentVersion && knowledge == "" && (agentconfig.OwnIntakeProfile(profile) || profile.IntakeProposalProfile())
}

func validSelectionTextProfile(p aicapability.ModelProfile) bool {
	return p.PromptVersion == agentconfig.SelectionPromptVersion && p.OutputSchemaVersion == agentconfig.SelectionActionVersion
}
func (s *Store) LoadSnapshot(ctx context.Context, scope agent.Scope, ref agent.ConfigurationSnapshotRef) (agentconfig.Snapshot, error) {
	row, err := s.loadSnapshotRow(ctx, scope, ref)
	if err != nil {
		return agentconfig.Snapshot{}, err
	}
	return snapshotView(row)
}

func (s *Store) loadSnapshotRow(ctx context.Context, scope agent.Scope, ref agent.ConfigurationSnapshotRef) (snapshotRow, error) {
	if !scopeOK(scope) || ref.Absent() || !ref.ValidOrAbsent() {
		return snapshotRow{}, agentconfig.ErrInvalid
	}
	var row snapshotRow
	err := s.db.WithContext(ctx).Where("id=? AND organization_id=? AND actor_id=?", ref.ID, scope.OrganizationID, scope.ActorID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return snapshotRow{}, agentconfig.ErrUnavailable
	}
	if err != nil {
		return snapshotRow{}, err
	}
	if row.Digest != ref.Digest {
		return snapshotRow{}, agentconfig.ErrUnavailable
	}
	return row, nil
}

// Match checks the normalized public selection against a retained receipt.
func (s *Store) Match(ctx context.Context, c agentconfig.StartCommand, ref agent.ConfigurationSnapshotRef) (agentconfig.Snapshot, error) {
	snap, e := s.LoadSnapshot(ctx, c.Scope, ref)
	if e != nil {
		return snap, e
	}
	a, _ := hash(struct {
		Binding          agent.Binding
		GoalSummary      string
		Template         *agentconfig.TemplateRef
		Base             string
		ContentSelection reviewproposal.ContentSelection         `json:",omitzero"`
		SkillVersionRef  agent.SkillVersionRef                   `json:",omitzero"`
		ScriptDescriptor agent.ScriptDescriptor                  `json:",omitzero"`
		ImageAnalysis    *agentconfig.ImageAnalysisConfiguration `json:",omitempty"`
	}{snap.Request.Binding, snap.Request.GoalSummary, snap.Template, snap.KnowledgeBaseID, snap.Request.ContentSelection, snap.Request.SkillVersionRef, snap.Request.ScriptDescriptor, snap.ImageAnalysis})
	b, _ := hash(struct {
		Binding          agent.Binding
		GoalSummary      string
		Template         *agentconfig.TemplateRef
		Base             string
		ContentSelection reviewproposal.ContentSelection         `json:",omitzero"`
		SkillVersionRef  agent.SkillVersionRef                   `json:",omitzero"`
		ScriptDescriptor agent.ScriptDescriptor                  `json:",omitzero"`
		ImageAnalysis    *agentconfig.ImageAnalysisConfiguration `json:",omitempty"`
	}{c.Request.Binding, c.Request.GoalSummary, c.Template, c.KnowledgeBaseID, c.Request.ContentSelection, c.Request.SkillVersionRef, c.Request.ScriptDescriptor, c.ImageAnalysis})
	storedNativeTitle := snap.Request.RuntimeVersion.UsesNativeContentADK()
	requestedNativeTitle := c.Request.RuntimeVersion.UsesNativeContentADK()
	if storedNativeTitle != requestedNativeTitle || storedNativeTitle &&
		(snap.Request.RuntimeVersion != c.Request.RuntimeVersion || snap.Request.WorkbenchContextRef != c.Request.WorkbenchContextRef || snap.ExecutionModelProfile != c.ExecutionModelProfile ||
			snap.Request.ManualReviewOnly != c.Request.ManualReviewOnly || snap.Request.Limits != c.Request.Limits) {
		return snap, agentconfig.ErrConflict
	}
	if a != b || snap.AgentID != c.AgentID || snap.AgentVersion != c.AgentVersion || snap.Request.Key != c.Request.Key || snap.MemberID != c.MemberID || snap.ExpectedModeRevision != c.ExpectedModeRevision || snap.DynamicTextCapacity != c.DynamicTextCapacity ||
		snap.TextAllocationVersion != c.TextAllocationVersion || snap.FrozenTextBudget != c.FrozenTextBudget ||
		snap.Request.EstimatedTextApproval != c.Request.EstimatedTextApproval || !snap.Request.ModeSnapshotRef.Valid() {
		return snap, agentconfig.ErrConflict
	}
	return snap, nil
}

func validDiagnosisTextProfile(p aicapability.ModelProfile) bool {
	return p.PromptVersion == agentconfig.DiagnosisPromptVersion && p.OutputSchemaVersion == agentconfig.DiagnosisActionVersion
}

func validResearchTextProfile(p aicapability.ModelProfile) bool {
	return p.PromptVersion == agentconfig.ResearchPromptVersion && p.OutputSchemaVersion == agentconfig.ResearchActionVersion
}
