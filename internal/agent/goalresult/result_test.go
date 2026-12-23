package goalresult

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/stretchr/testify/require"
)

func TestReadDependentAnswerRequiresActualAuditedSource(t *testing.T) {
	ref := commercetool.ToolRef{ID: "test.discovery", Version: "v1.0.0"}
	obs := agent.Observation{Step: 2, CallID: agent.StepCallID("run", 2), Tool: ref, Output: json.RawMessage(`{"items":["x"]}`), AuditStatus: commercetool.AuditStatusRecorded}
	bind, e := agent.NewMessageGoalBinding("11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", "member", "")
	require.NoError(t, e)
	req := agent.Request{Binding: bind, Key: bind.ContextID, PolicyVersion: "test"}
	v := Validator{LocalRefs: func(agent.Observation) ([]string, error) { return []string{"s1"}, nil }}
	check := func(payload string, h []agent.Observation) bool {
		o, e := v.ValidateDomain(context.Background(), req, agent.DomainProposal{Kind: Kind, Payload: json.RawMessage(payload)}, h)
		require.NoError(t, e)
		return o.Valid
	}
	require.True(t, check(`{"text":"What would you like to compare?"}`, nil))
	require.False(t, check(`{"text":"An unsupported conclusion"}`, []agent.Observation{obs}))
	require.True(t, check(`{"text":"Check the saved material","sources":[{"callId":"run:step:2","refs":["s1"]}]}`, []agent.Observation{obs}))
	require.False(t, check(`{"text":"Wrong source","sources":[{"callId":"run:step:2","refs":["s2"]}]}`, []agent.Observation{obs}))
	require.False(t, check(`{"text":"Wrong call","sources":[{"callId":"another:step:2","refs":["s1"]}]}`, []agent.Observation{obs}))
	require.False(t, check(`{"text":"Unattributed","sources":[{"callId":"run:step:2"}]}`, []agent.Observation{obs}))
	require.False(t, check(`{"text":"Test","text":"Not the same"}`, nil))
	require.False(t, check(`{"text":"Use a source","listingSuggested":true,"sources":[{"callId":"run:step:2","refs":["s1"]}]}`, []agent.Observation{obs}))
}
