package httpapi

import (
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
)

func TestTaskChatOriginRequiresExactStoredTaskAndProposal(t *testing.T) {
	const conversation = "550e8400-e29b-41d4-a716-446655440001"
	const proposalID = "550e8400-e29b-41d4-a716-446655440002"
	const message = "550e8400-e29b-41d4-a716-446655440003"
	const different = "550e8400-e29b-41d4-a716-446655440004"
	scope := aiworkbench.Scope{OrganizationID: "organization", ActorID: "owner"}
	task := aiworkbench.BusinessTask{Scope: scope, ConversationID: conversation, ProposalID: proposalID,
		ProposalDigest: "digest", SourceMessageID: message}
	proposal := aiworkbench.ExecutionProposal{Scope: scope, ID: proposalID, Digest: "digest",
		ConversationID: conversation, SourceUserMessageID: message, SourceSequence: 61}
	if origin := taskChatOrigin(task, proposal); origin == nil || origin.MessageID != message || origin.Before != 62 {
		t.Fatalf("incorrect origin: %+v", origin)
	}
	for name, change := range map[string]func(*aiworkbench.BusinessTask, *aiworkbench.ExecutionProposal){
		"different source":       func(_ *aiworkbench.BusinessTask, p *aiworkbench.ExecutionProposal) { p.SourceUserMessageID = different },
		"different scope":        func(_ *aiworkbench.BusinessTask, p *aiworkbench.ExecutionProposal) { p.Scope.ActorID = "another" },
		"different conversation": func(_ *aiworkbench.BusinessTask, p *aiworkbench.ExecutionProposal) { p.ConversationID = different },
		"different proposal":     func(_ *aiworkbench.BusinessTask, p *aiworkbench.ExecutionProposal) { p.ID = different },
		"missing digest": func(task *aiworkbench.BusinessTask, p *aiworkbench.ExecutionProposal) {
			task.ProposalDigest = ""
			p.Digest = ""
		},
		"legacy missing source": func(task *aiworkbench.BusinessTask, _ *aiworkbench.ExecutionProposal) { task.SourceMessageID = "" },
		"scheduled run": func(task *aiworkbench.BusinessTask, _ *aiworkbench.ExecutionProposal) {
			task.ScheduledOccurrenceID = different
		},
		"missing sequence":            func(_ *aiworkbench.BusinessTask, p *aiworkbench.ExecutionProposal) { p.SourceSequence = 0 },
		"cursor exceeds safe integer": func(_ *aiworkbench.BusinessTask, p *aiworkbench.ExecutionProposal) { p.SourceSequence = (1 << 53) - 1 },
	} {
		t.Run(name, func(t *testing.T) {
			c, p := task, proposal
			change(&c, &p)
			if got := taskChatOrigin(c, p); got != nil {
				t.Fatalf("unexpected origin: %+v", got)
			}
		})
	}
}
