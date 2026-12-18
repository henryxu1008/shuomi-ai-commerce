package routeconfig

import (
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestRegisteredOfficialResponsesModelEvidenceIsSnapshotSpecific(t *testing.T) {
	a := RegisteredOfficialResponsesModel{Model: "provider-configured-test-2026-03-17", TextOnly: true, Streaming: true, Reasoning: aicapability.RegisteredResponsesReasoningNone, EvidenceRevision: "fixture-1"}
	b := a
	b.Model = "another-configured-test-2026-03-05"
	b.Reasoning = aicapability.RegisteredResponsesReasoningOmit
	require.True(t, ValidRegisteredOfficialResponsesModels(nil), "empty authority is valid but admits no model")
	require.True(t, ValidRegisteredOfficialResponsesModels([]RegisteredOfficialResponsesModel{a, b}))
	require.NotEqual(t, a.digest(), b.digest())
	require.False(t, ValidRegisteredOfficialResponsesModels([]RegisteredOfficialResponsesModel{a, a}))
	for _, bad := range []func(*RegisteredOfficialResponsesModel){
		func(c *RegisteredOfficialResponsesModel) { c.Model = "floating-alias" },
		func(c *RegisteredOfficialResponsesModel) { c.Model = "invalid-date-2026-02-31" },
		func(c *RegisteredOfficialResponsesModel) { c.TextOnly = false },
		func(c *RegisteredOfficialResponsesModel) { c.Streaming = false },
		func(c *RegisteredOfficialResponsesModel) { c.Reasoning = "auto" },
		func(c *RegisteredOfficialResponsesModel) { c.EvidenceRevision = "" },
	} {
		m := a
		bad(&m)
		require.False(t, ValidRegisteredOfficialResponsesModels([]RegisteredOfficialResponsesModel{m}))
		require.Empty(t, m.digest())
	}
	b = a
	b.EvidenceRevision = "fixture-2"
	require.NotEqual(t, a.digest(), b.digest())
}
