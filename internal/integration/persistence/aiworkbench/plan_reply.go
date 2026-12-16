package aiworkbenchpersistence

import (
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"gorm.io/gorm"
)

func validPlanTerminal(terminal aiworkbench.PlanTerminal) bool {
	if len(terminal.AssistantText) == 0 || len(terminal.AssistantText) > 16384 ||
		!utf8.ValidString(terminal.AssistantText) || (terminal.Mode != aiworkbench.PlanClarify && terminal.Mode != aiworkbench.PlanReady) ||
		len(terminal.GoalSummary) > 512 ||
		(terminal.Mode == aiworkbench.PlanReady && (!validProposal(terminal.Proposal) || terminal.Proposal.GoalSummary != terminal.GoalSummary)) ||
		(terminal.Mode == aiworkbench.PlanClarify && (terminal.Proposal != nil || terminal.GoalSummary != "")) {
		return false
	}
	return true
}

func writePlanReply(tx *gorm.DB, receipt *commandRow, sequence uint64, terminal aiworkbench.PlanTerminal, terminalDigest string, now time.Time) error {
	assistantID := uuid.NewString()
	assistant := messageRow{ID: assistantID, OrganizationID: receipt.OrganizationID, OwnerUserID: receipt.ActorID,
		ConversationID: receipt.ConversationID, Sequence: sequence,
		AuthorKind: string(aiworkbench.AuthorAssistant), Content: terminal.AssistantText, CreatedAt: now}
	if err := tx.Create(&assistant).Error; err != nil {
		return err
	}
	var proposalID *string
	if terminal.Proposal != nil {
		p := terminal.Proposal
		if !proposalMatchesSelection(p, receipt.WorkScopeJSON) {
			return aiworkbench.ErrInvalid
		}
		id := uuid.NewString()
		if _, err := insertReplyProposal(tx, *receipt, assistantID, id, *p, now); err != nil {
			return err
		}
		proposalID = &id
	}
	receipt.State = string(aiworkbench.PlanningComplete)
	receipt.AssistantMessageID = &assistantID
	receipt.ProposalID = proposalID
	receipt.TerminalDigest = &terminalDigest
	mode := string(terminal.Mode)
	receipt.Mode = &mode
	receipt.CommittedAt = &now
	return nil
}

func insertReplyProposal(tx *gorm.DB, receipt commandRow, assistantID, id string, p aiworkbench.ExecutionProposal, now time.Time) (proposalRow, error) {
	proposed := proposalRow{ID: id, OrganizationID: receipt.OrganizationID, OwnerUserID: receipt.ActorID,
		ConversationID: receipt.ConversationID, SourceUserMessageID: *receipt.UserMessageID,
		AssistantMessageID: assistantID, SourceSequence: *receipt.SourceSequence,
		Kind: p.Kind, GoalSummary: p.GoalSummary, OperationID: p.OperationID,
		ProductKey: p.ProductKey, CatalogVersion: p.CatalogVersion, PublicationID: p.PublicationID,
		TargetPlatform: p.TargetPlatform, AgentID: p.AgentID, AgentVersion: p.AgentVersion,
		ObservedAgentRevision: p.ObservedAgentRevision, ObservedActivationEpoch: p.ObservedActivationEpoch,
		ObservedModeRevision: p.ObservedModeRevision,
		TemplateID:           p.TemplateID, TemplateRevision: p.TemplateRevision, KnowledgeBaseID: p.KnowledgeBaseID,
		KnowledgeRevisionSetDigest: p.KnowledgeRevisionSetDigest,
		ExecutionModelProfile:      append([]byte(nil), p.ExecutionModelProfile...), CreatedAt: now}
	if len(receipt.FrozenScopeJSON) != 0 {
		ref := command(receipt).ScopeRef()
		if !ref.Valid() || p.WorkbenchContextRef != ref {
			return proposalRow{}, aiworkbench.ErrInvalid
		}
		proposed.WorkbenchContextRef = &ref
	} else if !p.WorkbenchContextRef.Absent() {
		return proposalRow{}, aiworkbench.ErrInvalid
	}
	if p.Kind == aiworkbench.ContentTaskKind {
		proposed.ContextKind = &p.ContextKind
		proposed.ContentSelection = &p.ContentSelection
		proposed.ExecutionLimits = &p.ExecutionLimits
	}
	proposed.Digest = proposalDigest(proposed)
	return proposed, tx.Create(&proposed).Error
}

func checkedMessageCommand(row commandRow) (aiworkbench.PlanningCommand, error) {
	c := command(row)
	if c.WorkScope.PlainReply != "" && !c.PlainReplyCommand() {
		return aiworkbench.PlanningCommand{}, aiworkbench.ErrUnavailable
	}
	if (c.WorkScope.DirectContentVersion != "" || row.PlannerInvocationID == nil) && !isDirectContentReceipt(row) {
		return aiworkbench.PlanningCommand{}, aiworkbench.ErrUnavailable
	}
	return c, nil
}

func isDirectContentReceipt(row commandRow) bool {
	return row.RouteCommitDeadline == nil && row.RouteResult == nil &&
		row.PlannerStartedAt == nil && row.PlannerDeadline == nil &&
		row.PlannerInvocationID == nil && row.PlannerInputHash == nil && len(row.PlannerModelProfile) == 0 &&
		command(row).DirectContentAccepted()
}
