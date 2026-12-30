package aiworkbenchpersistence

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
)

func TestProductDependenciesRepeatedTitleRevisions(t *testing.T) {
	selection := aiworkbench.TaskSelection{
		Subject:    aiworkbench.Subject{Kind: "acquisition", ID: "11111111-1111-4111-8111-111111111111", CatalogVersion: "1", PublicationID: "publication-1"},
		Capability: aiworkbench.ContentTaskKind,
		Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true},
	}
	work, err := json.Marshal(aiworkbench.WorkScope{
		DirectContentVersion: aiworkbench.DirectTitleVersion, ProductTaskContext: true,
		HistoryStartSequence: 1, TaskSelection: &selection,
	})
	require.NoError(t, err)
	var messages []messageRow
	var rows []commandRow
	for i := range 11 {
		id, user, proposal := fmt.Sprintf("assistant-%d", i), fmt.Sprintf("user-%d", i), fmt.Sprintf("proposal-%d", i)
		seq := uint64(2*i + 1)
		frozen := aiworkbench.FrozenScope{
			Owner: aiworkbench.Scope{OrganizationID: "org", ActorID: "actor"}, ConversationID: "chat", MemberID: "member",
			Scope:              aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"},
			TitleHistoryDigest: fmt.Sprintf("%064x", i+1),
		}
		raw, err := json.Marshal(frozen)
		require.NoError(t, err)
		digest, mode, now := frozen.Digest(), string(aiworkbench.PlanReady), time.Unix(int64(i+1), 0)
		messages = append(messages, messageRow{ID: id, AuthorKind: "ASSISTANT", Sequence: seq + 1, Content: proposal})
		rows = append(rows, commandRow{
			OrganizationID: frozen.Owner.OrganizationID, ActorID: frozen.Owner.ActorID, ConversationID: frozen.ConversationID,
			MemberID: &frozen.MemberID, IdempotencyKey: user, Operation: messageOperation, State: string(aiworkbench.PlanningComplete),
			UserMessageID: &user, AssistantMessageID: &id, ProposalID: &proposal, Mode: &mode, SourceSequence: &seq,
			RequestFingerprint: digest, TerminalDigest: &digest, CommittedAt: &now,
			FrozenScopeJSON: raw, ScopeDigest: &digest, WorkScopeJSON: work,
		})
	}
	t.Run("one per check", func(t *testing.T) {
		for range 2 {
			got, err := planningProductDependencies(messages, rows)
			require.NoError(t, err)
			require.Len(t, got, 1)
			require.Equal(t, selection, *got[0])
		}
	})
	for name, damage := range map[string]func(*commandRow){
		"missing owner": func(r *commandRow) { r.AssistantMessageID = nil },
		"bad digest":    func(r *commandRow) { r.ScopeDigest = nil },
		"wrong capability": func(r *commandRow) {
			r.WorkScopeJSON = []byte(strings.Replace(string(work), aiworkbench.ContentTaskKind, aiworkbench.TitleTaskKind, 1))
		},
		"partial scope": func(r *commandRow) {
			r.WorkScopeJSON = []byte(strings.TrimSuffix(string(work), "}") + `,"requested_selling_points_count":"invalid"}`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			damaged := slices.Clone(rows)
			damage(&damaged[len(damaged)-1])
			got, err := planningProductDependencies(messages, damaged)
			require.ErrorIs(t, err, aiworkbench.ErrUnavailable)
			require.Nil(t, got)
		})
	}
}

func TestProductDependenciesKeepDistinctSelectionsInMessageOrder(t *testing.T) {
	base := aiworkbench.TaskSelection{
		Subject:    aiworkbench.Subject{Kind: "own_product", ID: "11111111-1111-4111-8111-111111111111", CatalogVersion: "1", PublicationID: "publication-1"},
		Capability: aiworkbench.ContentTaskKind,
		Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true},
	}
	version, publication, source, product, language, fields := base, base, base, base, base, base
	version.Subject.CatalogVersion = "2"
	publication.Subject.PublicationID = "publication-2"
	source.Subject.Kind = "acquisition"
	product.Subject.ID = "22222222-2222-4222-8222-222222222222"
	language.Parameters.TargetLanguage = "de-DE"
	fields.Parameters.Description = true
	var messages []messageRow
	var rows []commandRow
	for i, selection := range []aiworkbench.TaskSelection{base, version, base, publication, source, product, language, fields, version} {
		id, invocation := fmt.Sprintf("assistant-%d", i), fmt.Sprintf("planner-%d", i)
		work, err := json.Marshal(aiworkbench.WorkScope{TaskSelection: &selection})
		require.NoError(t, err)
		messages = append(messages, messageRow{ID: id, AuthorKind: "ASSISTANT", Sequence: uint64(2*i + 2)})
		rows = append(rows, commandRow{
			Operation: messageOperation, AssistantMessageID: &id, PlannerInvocationID: &invocation,
			WorkScopeJSON: work, PlannerModelProfile: json.RawMessage(`{"PromptVersion":"ai-workbench-chat-plan-v4"}`),
		})
	}
	slices.Reverse(rows)
	got, err := planningProductDependencies(messages, rows)
	require.NoError(t, err)
	require.Equal(t, []*aiworkbench.TaskSelection{&base, &version, &publication, &source, &product, &language, &fields}, got)
	rows[0].PlannerModelProfile = json.RawMessage(`{}`)
	got, err = planningProductDependencies(messages, rows)
	require.ErrorIs(t, err, aiworkbench.ErrUnavailable)
	require.Nil(t, got)
}

func TestProductDependenciesRejectMissingOrAmbiguousMessageOwners(t *testing.T) {
	selection := &aiworkbench.TaskSelection{Subject: aiworkbench.Subject{Kind: "own_product", ID: "11111111-1111-4111-8111-111111111111", CatalogVersion: "1", PublicationID: "publication-1"}, Capability: aiworkbench.ContentTaskKind, Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true}}
	work, err := json.Marshal(aiworkbench.WorkScope{TaskSelection: selection})
	require.NoError(t, err)
	id := "assistant-1"
	invocation := "original-planner"
	messages := []messageRow{{ID: id, AuthorKind: "ASSISTANT", Sequence: 2}}
	cmd := commandRow{Operation: messageOperation, AssistantMessageID: &id, PlannerInvocationID: &invocation, WorkScopeJSON: work, PlannerModelProfile: json.RawMessage(`{"PromptVersion":"ai-workbench-chat-plan-v4"}`)}
	result, err := planningProductDependencies(messages, []commandRow{cmd})
	require.NoError(t, err)
	require.Equal(t, []*aiworkbench.TaskSelection{selection}, result)
	_, err = planningProductDependencies(messages, []commandRow{cmd, cmd})
	require.Error(t, err)
	_, err = planningProductDependencies(append(messages, messageRow{ID: "missing", AuthorKind: "ASSISTANT", Sequence: 3}), []commandRow{cmd})
	require.Error(t, err)
	cmd.WorkScopeJSON = json.RawMessage(`{}`)
	_, err = planningProductDependencies(messages, []commandRow{cmd})
	require.Error(t, err)
}
