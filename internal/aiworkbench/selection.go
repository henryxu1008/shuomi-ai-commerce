package aiworkbench

import (
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"strconv"
	"strings"
)

const TitleTaskKind = "product.title.optimize"
const ContentTaskKind = "product.content.localize"

// Subject preserves the selected owner's identity and effective version. Source
// provenance belongs to that owner; it is not an alternative subject identity.
type Subject struct {
	Kind           string `json:"kind"`
	ID             string `json:"id"`
	CatalogVersion string `json:"catalogVersion"`
	PublicationID  string `json:"publicationId"`
}
type TaskSelection struct {
	Subject    Subject                         `json:"subject"`
	Capability string                          `json:"capability"`
	Parameters reviewproposal.ContentSelection `json:"parameters"`
}

func (s TaskSelection) Valid() bool {
	id, err := uuid.Parse(s.Subject.ID)
	version, ve := strconv.ParseUint(s.Subject.CatalogVersion, 10, 63)
	return err == nil && id.String() == s.Subject.ID && ve == nil && version > 0 && strconv.FormatUint(version, 10) == s.Subject.CatalogVersion &&
		(s.Subject.Kind == "own_product" || s.Subject.Kind == "acquisition") && agent.ValidID(s.Subject.PublicationID) &&
		s.Capability == ContentTaskKind && s.Parameters.SellingPointsCount == 0 && s.Parameters.Valid()
}

const DirectContentVersion = "saved-product-content-v1"
const DirectTitleVersion = "saved-product-title-v2"

// DirectSelection applies the explicit user count while preserving the original
// public TaskSelection, which carries no execution-only constraints.
func (w WorkScope) DirectSelection() (reviewproposal.ContentSelection, bool) {
	s := w.TaskSelection
	if s == nil || !s.Valid() ||
		s.Subject.Kind != "own_product" && (s.Subject.Kind != "acquisition" || !s.Parameters.TitleOnly() || s.Parameters.TargetLanguage != "en-US") ||
		w.OperationID != "" || w.TargetPlatform != "" || w.TemplateID != "" ||
		w.TemplateRevision != "" || w.KnowledgeBaseID != "" ||
		w.ShortDescriptionPilot || w.TextSkill != nil || len(w.ChatImages) != 0 {
		return reviewproposal.ContentSelection{}, false
	}
	parameters := s.Parameters
	parameters.SellingPointsCount = w.RequestedSellingPointsCount
	parameters.SellingPointPosition = w.RequestedSellingPointPosition
	return parameters, parameters.ReadyForDirectGeneration()
}

// DirectCopySelection limits revisions to one explicit field set, including
// the requested quantity that is deliberately absent from TaskSelection.
func (w WorkScope) DirectCopySelection(scope BusinessScope) bool {
	selection, ok := w.DirectSelection()
	return ok && w.TaskSelection.Subject.Kind == "own_product" && scope.Kind == "general" && !scope.TrialQuoteOnly &&
		(w.StoreChoice == nil || w.StoreChoice.Kind == "none") && w.PlainReply == "" &&
		(selection.SellingPointsOnly() || len(selection.Fields()) > 1)
}

func (c PlanningCommand) HasDirectCopyHistory() bool {
	return c.FrozenScope != nil && c.FrozenScope.DirectCopyHistoryV1 != ""
}

// DirectContentAccepted proves that this is the completed, server-frozen
// branch of a message command. The proposal must still be matched by its owner.
func (c PlanningCommand) DirectContentAccepted() bool {
	_, valid := c.WorkScope.DirectSelection()
	return valid && c.validDirectHistory() &&
		c.Operation == "chat_message_plan" && c.State == PlanningComplete && c.Mode == PlanReady &&
		c.ScopeRef().Valid() && c.WorkScope.ProductTaskContext &&
		c.SourceSequence != 0 &&
		c.UserMessageID != "" && c.AssistantMessageID != "" && c.ProposalID != "" &&
		len(c.RequestFingerprint) == 64 && len(c.TerminalDigest) == 64 && c.CommittedAt != nil &&
		c.PlannerInvocationID == "" && c.InputHash == "" && len(c.ModelProfile) == 0 &&
		c.StartedAt.IsZero() && c.Deadline.IsZero()
}

func (c PlanningCommand) validDirectHistory() bool {
	if c.FrozenScope == nil || c.FrozenScope.HasOwnFieldHistory() {
		return false
	}
	start := c.WorkScope.HistoryStartSequence
	if c.HasDirectCopyHistory() {
		f := c.FrozenScope
		return c.WorkScope.DirectContentVersion == DirectContentVersion && c.WorkScope.DirectCopySelection(f.Scope) &&
			f.StoreChoice.Matches(c.WorkScope.StoreChoice) && f.TitleHistoryDigest == "" && len(f.DirectCopyHistoryV1) == 64 &&
			start > 0 && start <= c.SourceSequence && (c.SourceSequence-start)%2 == 0 && c.SourceSequence-start < 50
	}
	switch c.WorkScope.DirectContentVersion {
	case DirectContentVersion:
		return start == c.SourceSequence && c.FrozenScope.TitleHistoryDigest == ""
	case DirectTitleVersion:
		// DirectSelection already restricts acquisition to en-US title only.
		f := c.FrozenScope
		return c.WorkScope.TaskSelection.Subject.Kind == "acquisition" &&
			f.Scope.Kind == "general" && !f.Scope.TrialQuoteOnly &&
			(f.StoreChoice == nil || f.StoreChoice.Kind == "none") &&
			len(f.TitleHistoryDigest) == 64 && start > 0 && start <= c.SourceSequence &&
			(c.SourceSequence-start)%2 == 0 && c.SourceSequence-start < 50
	default:
		return false
	}
}

func (c PlanningCommand) MatchesDirectContentProposal(p ExecutionProposal) bool {
	selection, _ := c.WorkScope.DirectSelection()
	selected := p.Selection()
	return c.DirectContentAccepted() && p.ValidCapability() && c.ScopeRef() == p.WorkbenchContextRef &&
		c.Scope == p.Scope && c.ConversationID == p.ConversationID && c.ProposalID == p.ID &&
		c.UserMessageID == p.SourceUserMessageID && c.AssistantMessageID == p.AssistantMessageID &&
		c.SourceSequence == p.SourceSequence && selected != nil && *selected == *c.WorkScope.TaskSelection &&
		selection == p.ContentSelection
}

func (m MessageInput) WantsDirectContent() bool {
	return m.PrepareProductContent || m.RequestedSellingPointsCount != nil
}

// PlannedOwnTitle is the ordinary saved-product title action, without extra
// resources. It cannot grant a model route or turn a plan into a direct request.
func (m MessageInput) PlannedOwnTitle(scope *BusinessScope) bool {
	return !m.WantsDirectContent() && !m.UseRecentProjectHistory && m.RecentProductHistory == nil &&
		m.TaskSelection != nil && m.TaskSelection.Parameters.TitleOnly() && m.WorkScope().plannedOwnField(scope)
}

// OwnDescriptionSelection is a candidate only. Admission selects the actual
// route, including native sends that use this same request shape.
func (m MessageInput) OwnDescriptionSelection(scope *BusinessScope) bool {
	return !m.WantsDirectContent() && !m.UseRecentProjectHistory && m.TaskSelection != nil &&
		m.TaskSelection.Parameters.DescriptionOnly() && m.WorkScope().plannedOwnField(scope)
}

func (w WorkScope) plannedOwnField(scope *BusinessScope) bool {
	s := w.TaskSelection
	return scope != nil && scope.Kind == "general" && !scope.TrialQuoteOnly &&
		w.DirectContentVersion == "" && w.PlainReply == "" && w.RequestedSellingPointsCount == 0 && w.RequestedSellingPointPosition == 0 && w.RevisionTaskID == "" &&
		s != nil && s.Valid() && s.Subject.Kind == "own_product" && s.Parameters.TargetLanguage == "en-US" &&
		!w.ShortDescriptionPilot && w.OperationID == "" && w.TargetPlatform == "" && len(w.ChatImages) == 0 &&
		w.TextSkill == nil && w.TemplateID == "" && w.TemplateRevision == "" && w.KnowledgeBaseID == "" &&
		(w.StoreChoice == nil || w.StoreChoice.Kind == "none")
}

func (f *FrozenScope) HasOwnFieldHistory() bool {
	return f != nil && (f.OwnTitleHistoryV1 != "" || f.OwnDescriptionHistoryV1 != "")
}

// OwnFieldDigest only accepts a single seal matching the selected field.
func (f *FrozenScope) OwnFieldDigest(s *TaskSelection) string {
	if f == nil || s == nil || f.TitleHistoryDigest != "" || f.DirectCopyHistoryV1 != "" {
		return ""
	}
	switch {
	case s.Parameters.TitleOnly() && f.OwnDescriptionHistoryV1 == "":
		return f.OwnTitleHistoryV1
	case s.Parameters.DescriptionOnly() && f.OwnTitleHistoryV1 == "":
		return f.OwnDescriptionHistoryV1
	default:
		return ""
	}
}

// PlannedOwnTitle gates title-specific consumers such as task resumption.
func (c PlanningCommand) PlannedOwnTitle() bool {
	return c.FrozenScope != nil && c.FrozenScope.OwnTitleHistoryV1 != "" && c.PlannedOwnField()
}

// This proof also applies while the current planner is waiting for its first
// reply. Completed predecessor replies are checked separately in the store.
func (c PlanningCommand) PlannedOwnField() bool {
	f, w := c.FrozenScope, c.WorkScope
	return len(f.OwnFieldDigest(w.TaskSelection)) == 64 && w.plannedOwnField(&f.Scope) &&
		w.ProductTaskContext && f.StoreChoice.Matches(w.StoreChoice) &&
		c.Operation == "chat_message_plan" && c.PlannerInvocationID != "" && !c.ScopeRef().Absent() &&
		w.HistoryStartSequence > 0 && w.HistoryStartSequence <= c.SourceSequence &&
		(c.SourceSequence-w.HistoryStartSequence)%2 == 0 && c.SourceSequence-w.HistoryStartSequence < 50
}

// NativeTitleRequest identifies the plain page request for an explicitly
// selected acquisition title. Route and permissions are chosen by the server.
func (m MessageInput) NativeTitleRequest() bool {
	_, eligible := m.WorkScope().DirectSelection()
	return eligible && m.TaskSelection.Subject.Kind == "acquisition" && !m.WantsDirectContent() &&
		!m.UseRecentProjectHistory && m.RecentProductHistory == nil &&
		(m.StoreChoice == nil || m.StoreChoice.Kind == "none") &&
		(m.BudgetVersion == "" || m.BudgetVersion == aicapability.AuthorizedTextBudgetVersion)
}

// NativeDescriptionRequest identifies both ordinary page actions for an
// explicit description of a saved own product.
func (m MessageInput) NativeDescriptionRequest() bool {
	selection, eligible := m.WorkScope().DirectSelection()
	return eligible && m.TaskSelection.Subject.Kind == "own_product" && selection.DescriptionOnly() &&
		!m.UseRecentProjectHistory && m.RecentProductHistory == nil &&
		(m.StoreChoice == nil || m.StoreChoice.Kind == "none") &&
		(m.BudgetVersion == "" || m.BudgetVersion == aicapability.AuthorizedTextBudgetVersion)
}

func (w WorkScope) OnlyPlainReply() bool {
	return (w.CommerceGoalApproval == "" || ValidCommerceDigest(w.CommerceGoalApproval)) &&
		(w.CommerceGoalRouteRevision == "" || w.CommerceGoalApproval == "" && ValidCommerceDigest(w.CommerceGoalRouteRevision)) && w.PlainReply == PlainReplyVersion && w.DirectContentVersion == "" && w.RequestedSellingPointsCount == 0 && w.RequestedSellingPointPosition == 0 && w.RevisionTaskID == "" &&
		!w.ProductTaskContext && w.HistoryStartSequence == 0 && !w.ShortDescriptionPilot && w.ChatImages == nil &&
		w.TextSkill == nil && w.OperationID == "" && w.TargetPlatform == "" && w.TaskSelection == nil && w.TemplateID == "" &&
		w.TemplateRevision == "" && w.KnowledgeBaseID == "" && w.StoreChoice == nil
}

func (c PlanningCommand) PlainReplyCommand() bool {
	w := c.WorkScope
	switch w.PlainReply {
	case OriginalPlainReplyVersion:
		if w.HistoryStartSequence != 0 {
			return false
		}
		w.PlainReply = PlainReplyVersion
	case PlainReplyVersion:
		if w.HistoryStartSequence == 0 || w.HistoryStartSequence > c.SourceSequence {
			return false
		}
		w.HistoryStartSequence = 0
	default:
		return false
	}
	return w.OnlyPlainReply() && c.ScopeRef().Valid() && c.FrozenScope.Scope.Kind == "general" &&
		!c.FrozenScope.Scope.TrialQuoteOnly && c.FrozenScope.StoreChoice == nil && c.ProposalID == "" && c.SourceSequence > 0 &&
		c.PlannerInvocationID != "" && c.UserMessageID != "" && (c.State != PlanningComplete || c.Mode == PlanClarify && c.AssistantMessageID != "")
}

// A missing-field request carries one exact saved subject and no revision,
// history, or additional scope. The original content route still owns planning.
func (m MessageInput) validMissingField() bool {
	s := m.TaskSelection
	return s != nil && s.Valid() && s.Subject.Kind == "own_product" && s.Parameters.TargetLanguage == "en-US" &&
		(s.Parameters.TitleOnly() || s.Parameters.DescriptionOnly() || s.Parameters.SellingPointsOnly()) &&
		(m.RequestedSellingPointsCount != nil) == s.Parameters.SellingPoints &&
		m.PlainReply == "" && m.RevisionTaskID == "" && m.RequestedSellingPointPosition == nil &&
		m.RecentProductHistory == nil && !m.UseRecentProjectHistory && !m.ShortDescriptionPilot &&
		m.ChatImages == nil && m.TextSkill == nil && m.OperationID == "" && m.TargetPlatform == "" &&
		m.TemplateID == "" && m.TemplateRevision == "" && m.KnowledgeBaseID == "" &&
		(m.StoreChoice == nil || m.StoreChoice.Kind == "none") &&
		(m.BudgetVersion == "" || m.BudgetVersion == aicapability.AuthorizedTextBudgetVersion)
}

func (m MessageInput) ValidSelection() bool {
	if m.CommerceGoalApproval != "" && (m.PlainReply != PlainReplyVersion || !ValidCommerceDigest(m.CommerceGoalApproval)) ||
		m.CommerceGoalRouteRevision != "" && (m.PlainReply != PlainReplyVersion || m.CommerceGoalApproval != "" || !ValidCommerceDigest(m.CommerceGoalRouteRevision)) {
		return false
	}
	if m.ListingGoalMessageID != "" {
		id, err := uuid.Parse(m.ListingGoalMessageID)
		if !m.CompleteMissing || err != nil || id.String() != m.ListingGoalMessageID {
			return false
		}
	}
	if m.CompleteMissing && !m.validMissingField() {
		return false
	}
	if m.RevisionTaskID != "" {
		id, err := uuid.Parse(m.RevisionTaskID)
		if err != nil || id.String() != m.RevisionTaskID || !m.WantsDirectContent() || m.PlainReply != "" || m.StoreChoice != nil && m.StoreChoice.Kind != "none" {
			return false
		}
	} else if m.RequestedSellingPointPosition != nil {
		return false
	}
	if m.RequestedSellingPointPosition != nil && (*m.RequestedSellingPointPosition <= 0 || m.RequestedSellingPointsCount == nil || m.PrepareProductContent || m.PlainReply != "" || m.StoreChoice != nil && m.StoreChoice.Kind != "none") {
		return false
	}
	if m.PlainReply != "" {
		return m.WorkScope().OnlyPlainReply() && m.RequestedSellingPointsCount == nil && !m.PrepareProductContent && m.BudgetVersion == "" &&
			m.RecentProductHistory == nil && !m.UseRecentProjectHistory && strings.TrimSpace(m.Content) != ""
	}
	if m.WantsDirectContent() {
		_, valid := m.WorkScope().DirectSelection()
		if !valid || m.TaskSelection.Subject.Kind != "own_product" || m.RecentProductHistory != nil || m.UseRecentProjectHistory ||
			m.RequestedSellingPointsCount != nil && (*m.RequestedSellingPointsCount <= 0 || !m.TaskSelection.Parameters.SellingPoints) {
			return false
		}
	}
	if recent := m.RecentProductHistory; recent != nil &&
		(!recent.Valid() || m.TaskSelection == nil || m.UseRecentProjectHistory || m.ShortDescriptionPilot || m.ChatImages != nil || m.TextSkill != nil) {
		return false
	}
	if m.UseRecentProjectHistory && (m.TaskSelection == nil || m.ShortDescriptionPilot || m.ChatImages != nil || m.TextSkill != nil) {
		return false
	}
	if m.ShortDescriptionPilot && !m.WorkScope().ValidShortDescriptionPilot() {
		return false
	}
	if !m.StoreChoice.Valid() {
		return false
	}
	if m.ChatImages != nil {
		return ValidChatImageSelection(m.ChatImages) && m.TextSkill == nil && m.TaskSelection == nil &&
			m.StoreChoice == nil && m.OperationID == "" && m.TargetPlatform == "" &&
			m.TemplateID == "" && m.TemplateRevision == "" && m.KnowledgeBaseID == ""
	}
	if m.TextSkill != nil {
		return agent.ValidID(m.TextSkill.ID) && m.TextSkill.Version > 0 && m.TextSkill.Version < 1<<63 && len(m.TextSkill.Digest) == 64 &&
			m.TaskSelection == nil && m.OperationID == "" && m.TargetPlatform == "" && m.TemplateID == "" && m.TemplateRevision == "" &&
			m.KnowledgeBaseID == "" && m.StoreChoice == nil
	}
	if m.TaskSelection != nil {
		return m.OperationID == "" && m.TargetPlatform == "" && m.TaskSelection.Valid()
	}
	return agent.ValidID(m.OperationID) && (m.TargetPlatform == "shein" || m.TargetPlatform == "temu" || m.TargetPlatform == "amazon")
}

func (w WorkScope) ValidShortDescriptionPilot() bool {
	s := w.TaskSelection
	return w.ShortDescriptionPilot && s != nil && s.Valid() && s.Subject.Kind == "own_product" &&
		s.Parameters.DescriptionOnly() && w.ChatImages == nil && w.TextSkill == nil &&
		w.StoreChoice == nil && w.OperationID == "" && w.TargetPlatform == "" &&
		w.TemplateID == "" && w.TemplateRevision == "" && w.KnowledgeBaseID == ""
}
func (w WorkScope) Target() string {
	if w.TaskSelection != nil {
		return "product"
	}
	return w.TargetPlatform
}
func (p ExecutionProposal) Selection() *TaskSelection {
	if p.Kind != ContentTaskKind {
		return nil
	}
	selection := p.ContentSelection.WithoutExecutionConstraints()
	return &TaskSelection{Subject: Subject{Kind: p.ContextKind, ID: p.OperationID, CatalogVersion: p.CatalogVersion, PublicationID: p.PublicationID}, Capability: p.Kind, Parameters: selection}
}

// ValidCapability prevents interpreting a stored title receipt as a content run.
func (p ExecutionProposal) ValidCapability() bool {
	return p.validCapability(false)
}

func (p ExecutionProposal) nativeContentRequest(prompt string) agent.Request {
	if p.Kind != ContentTaskKind || p.AgentID != agentconfig.ContentAgentID || p.AgentVersion != agentconfig.ContentAgentVersion ||
		p.WorkbenchContextRef.ConversationID != p.ConversationID {
		return agent.Request{}
	}
	return agent.Request{
		Binding: agent.Binding{ContextKind: p.ContextKind, ContextID: p.OperationID, ProductKey: p.ProductKey,
			CatalogVersion: p.CatalogVersion, PublicationID: p.PublicationID, TargetPlatform: p.TargetPlatform},
		PolicyVersion: reviewproposal.ContentPolicyVersion, PromptVersion: prompt,
		RuntimeVersion: agent.RuntimeADKNativeContentV1, ManualReviewOnly: true,
		ContentSelection: p.ContentSelection, WorkbenchContextRef: p.WorkbenchContextRef, Limits: p.ExecutionLimits,
	}
}

func (p ExecutionProposal) usesNativeTitleLimits() bool {
	return agentconfig.NativeTitleWorkbenchRequest(p.nativeContentRequest(agentconfig.ScopedContentPromptVersion))
}

func (p ExecutionProposal) usesNativeTextLimits(prompt string) bool {
	return agentconfig.NativeTextWorkbenchRequest(p.nativeContentRequest(prompt))
}

func (p ExecutionProposal) hasNativeTextLimits() bool {
	return p.usesNativeTextLimits(agentconfig.NativeSellingPointsPromptVersion) ||
		p.usesNativeTextLimits(agentconfig.NativeDescriptionPromptVersion)
}

// UsesNativeTitleExecution derives the execution contract from the frozen
// execution-only limits and qualified profile carried by a Workbench proposal.
func (p ExecutionProposal) UsesNativeTitleExecution() bool {
	if !p.usesNativeTitleLimits() || p.TemplateID != "" || p.TemplateRevision != "" ||
		p.KnowledgeBaseID != "" || p.KnowledgeRevisionSetDigest != "" {
		return false
	}
	snapshot, err := aicapability.DecodeTextProfileSnapshot(p.ExecutionModelProfile)
	return err == nil && snapshot == (aicapability.TextProfileSnapshot{Profile: snapshot.Profile}) &&
		agentconfig.NativeTitleProfile(snapshot.Profile)
}

func (p ExecutionProposal) UsesNativeSellingPointsExecution() bool {
	return p.usesNativeTextExecution(agentconfig.NativeSellingPointsPromptVersion)
}

func (p ExecutionProposal) UsesNativeDescriptionExecution() bool {
	return p.usesNativeTextExecution(agentconfig.NativeDescriptionPromptVersion)
}

func (p ExecutionProposal) usesNativeTextExecution(prompt string) bool {
	if !p.usesNativeTextLimits(prompt) || p.TemplateID != "" || p.TemplateRevision != "" ||
		p.KnowledgeBaseID != "" || p.KnowledgeRevisionSetDigest != "" {
		return false
	}
	snapshot, err := aicapability.DecodeTextProfileSnapshot(p.ExecutionModelProfile)
	return err == nil && snapshot == (aicapability.TextProfileSnapshot{Profile: snapshot.Profile}) &&
		snapshot.Profile.PromptVersion == prompt && agentconfig.NativeTextWorkbenchProfile(snapshot.Profile)
}

func (p ExecutionProposal) UsesNativeContentExecution() bool {
	return p.UsesNativeTitleExecution() || p.UsesNativeSellingPointsExecution() || p.UsesNativeDescriptionExecution()
}

func (p ExecutionProposal) validCapability(readingRecordedTask bool) bool {
	switch p.Kind {
	case ContentTaskKind:
		return p.ContentSelection.Valid() && p.Selection().Valid() && p.TargetPlatform == "product" && p.AgentID == agentconfig.ContentAgentID && (p.AgentVersion == agentconfig.ContentAgentVersion || readingRecordedTask && p.AgentVersion == agentconfig.ContentAgentVersionV1) && (p.ExecutionLimits.Valid() || p.UsesNativeContentExecution())
	case TitleTaskKind:
		return p.AgentID == agentconfig.TitleAgentID && (p.AgentVersion == "v1.0.0" || p.AgentVersion == agentconfig.TitleAgentVersion) && p.ContextKind == "" && p.ContentSelection.Absent() && p.ExecutionLimits == (agent.Limits{}) && (p.TargetPlatform == "shein" || p.TargetPlatform == "temu" || p.TargetPlatform == "amazon")
	}
	return false
}
func (p ExecutionProposal) MatchesRequest(r agent.Request) bool {
	return p.matchesRequest(r, false, false)
}

// MatchesTaskRequest receives the domain fields projected from an immutable
// task row. Proposal admission has already bounded the stored request.
func (p ExecutionProposal) MatchesTaskRequest(r agent.Request, historical bool) bool {
	return p.matchesRequest(r, historical, true)
}

func (p ExecutionProposal) matchesRequest(r agent.Request, readingRecordedTask, taskFields bool) bool {
	if r.RuntimeVersion.UsesNativeContentADK() {
		title, text := p.UsesNativeTitleExecution(), p.usesNativeTextExecution(r.PromptVersion)
		if taskFields {
			// A task row stores the already validated, digested request.
			title, text = p.usesNativeTitleLimits(), p.usesNativeTextLimits(r.PromptVersion)
		}
		admitted := title && agentconfig.NativeTitleWorkbenchRequest(r) ||
			text && agentconfig.NativeTextWorkbenchRequest(r)
		return admitted && r.WorkbenchContextRef == p.WorkbenchContextRef && r.Binding.ContextKind == p.ContextKind &&
			r.ContentSelection == p.ContentSelection && r.Limits == p.ExecutionLimits
	}
	if !p.validCapability(readingRecordedTask) || p.usesNativeTitleLimits() || p.hasNativeTextLimits() {
		return false
	}
	if p.Kind == ContentTaskKind {
		matchesLimits := p.ExecutionLimits == r.Limits
		if aicapability.IsWorkbenchDirectContentBudget(r.BudgetVersion) {
			if !agentconfig.DirectWorkbenchContent(r) {
				return false
			}
			if !taskFields {
				matchesLimits = r.WorkbenchContextRef == p.WorkbenchContextRef && p.MatchesExecutionLimits(r.Limits, r.BudgetVersion)
			}
		}
		if r.BudgetVersion == aicapability.WorkbenchTaskBudgetVersion {
			if !r.ScheduledSource.Absent() || !r.WorkbenchContextRef.Valid() {
				return false
			}
			if !taskFields {
				matchesLimits = r.WorkbenchContextRef == p.WorkbenchContextRef && p.MatchesExecutionLimits(r.Limits, r.BudgetVersion)
			}
		}
		return r.Binding.ContextKind == p.ContextKind && r.ContentSelection == p.ContentSelection &&
			matchesLimits &&
			r.PolicyVersion == reviewproposal.ContentPolicyVersion && agentconfig.ValidContentPrompt(r.PromptVersion, r.WorkbenchContextRef)
	}
	prompt := "product-title-agent-v1"
	if !r.ContextSnapshotRef.Absent() {
		prompt = "product-title-agent-knowledge-v1"
	}
	if p.AgentVersion == agentconfig.TitleAgentVersion {
		prompt = agentconfig.TitlePromptVersion
		if !r.ContextSnapshotRef.Absent() {
			prompt = agentconfig.TitleKnowledgePromptVersion
		}
	}
	return r.Binding.ContextKind == "acquisition" && r.ContentSelection.Absent() && r.PolicyVersion == "title-review-v1" && r.PromptVersion == prompt
}

func (p ExecutionProposal) MatchesExecutionLimits(limits agent.Limits, budgetVersion string) bool {
	if budgetVersion != aicapability.WorkbenchTaskBudgetVersion && !aicapability.IsWorkbenchDirectContentBudget(budgetVersion) {
		return p.ExecutionLimits == limits
	}
	baseline := p.ExecutionLimits
	callsAllowed := limits.ModelCalls < baseline.ModelCalls
	if aicapability.IsWorkbenchDirectContentBudget(budgetVersion) {
		callsAllowed = limits.ModelCalls == 1 && limits.ModelCalls <= baseline.ModelCalls
	}
	return p.WorkbenchContextRef.Valid() && limits.Valid() && limits.Currency == baseline.Currency &&
		limits.Steps <= baseline.Steps && limits.Runtime <= baseline.Runtime &&
		callsAllowed && limits.Tokens <= baseline.Tokens &&
		limits.CostMicros <= baseline.CostMicros
}

func reviewableFields(r agent.Request, c reviewproposal.Candidate) bool {
	if r.PolicyVersion != reviewproposal.ContentPolicyVersion {
		return r.ContentSelection.Absent() && len(c.Changes) == 1
	}
	if !r.ContentSelection.Valid() || len(c.Warnings) != 0 || len(c.Rejections) != 0 {
		return false
	}
	fields := r.ContentSelection.Fields()
	if len(fields) != len(c.Changes) {
		return false
	}
	seen := map[string]bool{}
	for _, change := range c.Changes {
		seen[change.Field] = true
	}
	for _, field := range fields {
		if !seen[field] {
			return false
		}
	}
	return len(seen) == len(fields)
}
