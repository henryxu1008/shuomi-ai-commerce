package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/stretchr/testify/require"
)

func TestOriginalOrdinaryMessageLimitDoesNotChangeOtherGoals(t *testing.T) {
	long := "  " + strings.Repeat("a", 8190)
	require.True(t, ValidMessageGoalText(long))
	require.False(t, ValidGoalSummary(long))
	for _, s := range []string{long + "b", "\x00", "  ", string([]byte{0xff})} {
		require.False(t, ValidMessageGoalText(s))
	}
}
func TestMessageGoalIsNotAProductAndIsBoundToOriginalMessage(t *testing.T) {
	const conv = "11111111-1111-4111-8111-111111111111"
	const msg = "22222222-2222-4222-8222-222222222222"
	b, e := NewMessageGoalBinding(conv, msg, "member", "")
	require.NoError(t, e)
	require.True(t, b.Valid())
	require.Equal(t, msg, b.ContextID)
	for _, mutate := range []func(*Binding){func(x *Binding) { x.ProductKey = "fabricated" }, func(x *Binding) { x.MessageGoal.MemberID = "" }, func(x *Binding) { x.MessageGoal.ProjectID = "invented" }, func(x *Binding) { x.ContextKind = "acquisition" }, func(x *Binding) { x.Selection[0].ItemID = msg }} {
		x := b
		mutate(&x)
		require.False(t, x.Valid())
	}
	raw, e := json.Marshal(Binding{ContextKind: "acquisition"})
	require.NoError(t, e)
	require.NotContains(t, string(raw), "MessageGoal")
}

func TestObservationReferenceRejectsOtherRunAndUnauditedSources(t *testing.T) {
	good := Observation{Step: 2, CallID: StepCallID("run", 2), Tool: commercetool.ToolRef{ID: "source.read", Version: "v1.0.0"}, Output: json.RawMessage(`{"items":[]}`), AuditStatus: commercetool.AuditStatusRecorded}
	in := ObservationInput{CallID: good.CallID, Refs: []string{"s1", "s19"}}
	_, ok := in.Previous("run", []Observation{good})
	require.True(t, ok)
	for _, refs := range [][]string{nil, {"s0"}, {"s01"}, {"s21"}, {"s1", "s1"}, {"next", "s1"}, {"lookup://private"}, {"org-id"}} {
		x := in
		x.Refs = refs
		_, ok = x.Previous("run", []Observation{good})
		require.False(t, ok)
	}
	_, ok = in.Previous("other", []Observation{good})
	require.False(t, ok)
	_, ok = in.Previous("run", []Observation{good, good})
	require.False(t, ok)
	missing := good
	missing.AuditStatus = ""
	_, ok = in.Previous("run", []Observation{missing})
	require.False(t, ok)
}
