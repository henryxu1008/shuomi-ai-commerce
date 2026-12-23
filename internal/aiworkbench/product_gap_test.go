package aiworkbench

import (
	"context"
	"testing"

	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
)

func TestMissingFieldRequiresExplicitSingleSavedSelection(t *testing.T) {
	product := TaskSelection{Subject: Subject{Kind: "own_product", ID: "fa5a9456-c8cb-43bf-ad1c-57a3e9f5199a", CatalogVersion: "3", PublicationID: "p3"}, Capability: ContentTaskKind, Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true}}
	n := 2
	for _, field := range []string{"title", "description", "selling_points"} {
		s := product
		p, err := reviewproposal.NewContentSelection("en-US", []string{field})
		require.NoError(t, err)
		s.Parameters = p
		m := MessageInput{Content: "Complete", CompleteMissing: true, TaskSelection: &s}
		if p.SellingPoints {
			require.False(t, m.ValidSelection())
			m.RequestedSellingPointsCount = &n
		}
		require.True(t, m.ValidSelection())
	}
	for _, tc := range []struct {
		name   string
		change func(*MessageInput)
	}{
		{"empty selection", func(m *MessageInput) { m.TaskSelection = nil }},
		{"additional field", func(m *MessageInput) { m.TaskSelection.Parameters.Title = true }},
		{"SEO only", func(m *MessageInput) { p := &m.TaskSelection.Parameters; p.Description = false; p.SEOKeywords = true }},
		{"acquisition", func(m *MessageInput) { m.TaskSelection.Subject.Kind = "acquisition" }},
		{"language", func(m *MessageInput) { m.TaskSelection.Parameters.TargetLanguage = "fr-FR" }},
		{"count on description", func(m *MessageInput) { m.RequestedSellingPointsCount = &n }},
		{"implicit point count", func(m *MessageInput) { p := &m.TaskSelection.Parameters; p.Description = false; p.SellingPoints = true }},
		{"zero point count", func(m *MessageInput) {
			p := &m.TaskSelection.Parameters
			p.Description = false
			p.SellingPoints = true
			z := 0
			m.RequestedSellingPointsCount = &z
		}},
		{"selected store", func(m *MessageInput) { m.StoreChoice = &StoreChoiceInput{Kind: "store", StoreID: "store"} }},
		{"revision", func(m *MessageInput) { m.RevisionTaskID = m.TaskSelection.Subject.ID; m.PrepareProductContent = true }},
		{"template", func(m *MessageInput) { m.TemplateID = "template"; m.TemplateRevision = "1" }},
		{"knowledge", func(m *MessageInput) { m.KnowledgeBaseID = "knowledge" }},
		{"history", func(m *MessageInput) { m.RecentProductHistory = &ProductHistoryRange{Start: 1, End: 3} }},
		{"unknown budget", func(m *MessageInput) { m.BudgetVersion = "other" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := product
			m := MessageInput{Content: "Complete", CompleteMissing: true, TaskSelection: &s}
			tc.change(&m)
			require.False(t, m.ValidSelection())
		})
	}
}

func TestMissingFieldTerminalReplayDoesNotRunPlannerAgain(t *testing.T) {
	for _, state := range []PlanningState{PlanningUnknown, PlanningComplete} {
		t.Run(string(state), func(t *testing.T) {
			repo := &messageRepository{command: PlanningCommand{State: state}}
			plan := &messagePlanner{}
			s := Service{Store: repo, Plan: plan}
			got, err := s.Message(context.Background(), Scope{OrganizationID: "org", ActorID: "actor"}, "chat", "key", MessageInput{CompleteMissing: true})
			require.NoError(t, err)
			require.Equal(t, state, got.State)
			require.Zero(t, plan.decideCalls)
			require.Zero(t, repo.appendCalls)
		})
	}
}

type missingFieldRecoveryPlanner struct {
	messagePlanner
	decisions []PlanningCommand
}

func (p *missingFieldRecoveryPlanner) Decide(_ context.Context, c PlanningCommand, _ []Message) (PlanTerminal, error) {
	p.decisions = append(p.decisions, c)
	return PlanTerminal{Mode: PlanClarify, AssistantText: "What audience?"}, nil
}

// Simulate loss immediately after T0 and before the first call to Decide.
// The existing invocation owner, not another append or fresh admission, gets
// the frozen command. This is not a general guarantee about remote deliveries.
func TestMissingFieldReadyReplayRecoversOriginalInvocation(t *testing.T) {
	c := PlanningCommand{Scope: Scope{OrganizationID: "org", ActorID: "actor"}, State: PlanningReadyToDispatch, ConversationID: "chat", IdempotencyKey: "original", RequestFingerprint: "original-wire", PlannerInvocationID: "original-invocation", InputHash: "original-input"}
	repo := &messageRepository{command: c}
	plan := &missingFieldRecoveryPlanner{}
	service := Service{Store: repo, Plan: plan}
	input := MessageInput{CompleteMissing: true}
	got, err := service.Message(context.Background(), c.Scope, c.ConversationID, c.IdempotencyKey, input)
	require.NoError(t, err)
	require.Equal(t, PlanningComplete, got.State)
	require.Equal(t, []PlanningCommand{c}, plan.decisions)
	_, err = service.Message(context.Background(), c.Scope, c.ConversationID, c.IdempotencyKey, input)
	require.NoError(t, err)
	require.Len(t, plan.decisions, 1)
	require.Zero(t, repo.appendCalls)
	require.Zero(t, plan.admissionCalls)
}
