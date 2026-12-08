package aiworkbench

import (
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"strconv"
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
func (m MessageInput) ValidSelection() bool {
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

func (p ExecutionProposal) validCapability(readingRecordedTask bool) bool {
	switch p.Kind {
	case ContentTaskKind:
		return p.ContentSelection.Valid() && p.Selection().Valid() && p.TargetPlatform == "product" && p.AgentID == agentconfig.ContentAgentID && (p.AgentVersion == agentconfig.ContentAgentVersion || readingRecordedTask && p.AgentVersion == agentconfig.ContentAgentVersionV1) && p.ExecutionLimits.Valid()
	case TitleTaskKind:
		return p.AgentID == agentconfig.TitleAgentID && (p.AgentVersion == "v1.0.0" || p.AgentVersion == agentconfig.TitleAgentVersion) && p.ContextKind == "" && p.ContentSelection.Absent() && p.ExecutionLimits == (agent.Limits{}) && (p.TargetPlatform == "shein" || p.TargetPlatform == "temu" || p.TargetPlatform == "amazon")
	}
	return false
}
func (p ExecutionProposal) MatchesRequest(r agent.Request) bool {
	return p.matchesRequest(r, false)
}

// MatchesRecordedRequest also recognizes the original content agent version
// when reading an already saved task and its immutable execution request.
func (p ExecutionProposal) MatchesRecordedRequest(r agent.Request) bool {
	return p.matchesRequest(r, true)
}

func (p ExecutionProposal) matchesRequest(r agent.Request, readingRecordedTask bool) bool {
	if !p.validCapability(readingRecordedTask) {
		return false
	}
	if p.Kind == ContentTaskKind {
		return r.Binding.ContextKind == p.ContextKind && r.ContentSelection == p.ContentSelection && r.Limits == p.ExecutionLimits && r.PolicyVersion == reviewproposal.ContentPolicyVersion && agentconfig.ValidContentPrompt(r.PromptVersion, r.WorkbenchContextRef)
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
