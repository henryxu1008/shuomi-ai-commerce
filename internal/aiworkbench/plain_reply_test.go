package aiworkbench

import (
	"context"
	"encoding/json"
	"testing"
)

func TestPlainReplyAcceptsOnlyCurrentText(t *testing.T) {
	var input MessageInput
	if err := json.Unmarshal([]byte(`{"Content":"hello","PlainReply":"chat-plain-reply-v2"}`), &input); err != nil || !input.ValidSelection() {
		t.Fatalf("ordinary text was rejected: %v", err)
	}
	for _, mutate := range []func(*MessageInput){
		func(m *MessageInput) { m.TextSkill = &TextSkillSelection{} },
		func(m *MessageInput) { m.ChatImages = []ChatImage{} },
		func(m *MessageInput) { m.StoreChoice = &StoreChoiceInput{Kind: "none"} },
		func(m *MessageInput) { m.TaskSelection = &TaskSelection{} },
		func(m *MessageInput) { m.TemplateID = "one" },
		func(m *MessageInput) { m.KnowledgeBaseID = "kb" },
		func(m *MessageInput) { m.UseRecentProjectHistory = true },
		func(m *MessageInput) { m.PrepareProductContent = true },
		func(m *MessageInput) { m.OperationID = "action"; m.TargetPlatform = "amazon" },
		func(m *MessageInput) { m.Content = "  " },
	} {
		m := input
		mutate(&m)
		if m.ValidSelection() {
			t.Fatalf("mixed input: %+v", m)
		}
	}
}

type concurrentReplay struct{ *messageRepository }

func (r concurrentReplay) ReplayCommand(context.Context, Scope, string, string, MessageInput) (PlanningCommand, bool, error) {
	return PlanningCommand{}, false, nil
}
func TestPlainReplyReplayNeverDispatches(t *testing.T) {
	var work WorkScope
	if err := json.Unmarshal([]byte(`{"plain_reply":"chat-plain-reply-v2"}`), &work); err != nil {
		t.Fatal(err)
	}
	repo := &messageRepository{command: PlanningCommand{State: PlanningReadyToDispatch, ConversationID: "chat", WorkScope: work}}
	for _, storage := range []Repository{repo, concurrentReplay{repo}} {
		plan := &messagePlanner{readyTerminal: true}
		s := Service{Store: storage, Plan: plan}
		got, err := s.Message(context.Background(), Scope{OrganizationID: "org", ActorID: "user"}, "chat", "key", MessageInput{Content: "hello"})
		if err != nil || got.State != PlanningReadyToDispatch || plan.decideCalls != 0 {
			t.Fatalf("replayed %d dispatches: %v", plan.decideCalls, err)
		}
	}
}
