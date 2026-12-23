package goalresult

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/stretchr/testify/require"
)

func TestDisplayCitesOwnerSourceNotTheModelsAttribution(t *testing.T) {
	b, e := agent.NewMessageGoalBinding("11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", "member", "")
	require.NoError(t, e)
	req := agent.Request{Binding: b, Key: b.ContextID, PolicyVersion: "goal-v1"}
	o := agent.Observation{Step: 2, CallID: agent.StepCallID("run", 2), Tool: commercetool.ToolRef{ID: "test.read", Version: "v1.0.0"}, Output: json.RawMessage(`["s1"]`), AuditStatus: commercetool.AuditStatusRecorded}
	p := &agent.DomainProposal{Kind: Kind, Payload: json.RawMessage(`{"text":"Check pack quantity.","sources":[{"callId":"run:step:2","refs":["s1"]}]}`)}
	v, e := (Validator{LocalRefs: func(agent.Observation) ([]string, error) { return []string{"s1"}, nil }}).ValidateDomain(context.Background(), req, *p, []agent.Observation{o})
	require.NoError(t, e)
	require.True(t, v.Valid)
	raw, _ := json.Marshal(p)
	sum := sha256.Sum256(raw)
	v.CandidateHash = hex.EncodeToString(sum[:])
	rec := agent.Record{State: agent.State{RunID: "run", Request: req, History: []agent.Observation{o}, DomainProposal: p, Validation: &v, Phase: agent.HumanReviewRequired}}
	text, e := DisplayText(rec, func(got agent.Observation, r string) (string, error) {
		require.Equal(t, o.CallID, got.CallID)
		require.Equal(t, "s1", r)
		return "Saved sample A (2026-12-22): USD 7.00 per pack", nil
	})
	require.NoError(t, e)
	require.Contains(t, text, "Check pack quantity.")
	require.Contains(t, text, "Saved sample A")
	text, e = DisplayText(rec, func(agent.Observation, string) (string, error) {
		return "", errors.New("permission no longer available")
	})
	require.Error(t, e)
	require.Empty(t, text)
	p.Payload = json.RawMessage(strings.ReplaceAll(string(p.Payload), "Check pack quantity.", "Unverified replacement."))
	text, e = DisplayText(rec, nil)
	require.Error(t, e)
	require.Empty(t, text)
}
