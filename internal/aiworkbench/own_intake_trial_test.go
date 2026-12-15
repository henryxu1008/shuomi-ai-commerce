package aiworkbench

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestEnterpriseProductAnalysisAcceptsFreshCards(t *testing.T) {
	const org = "merchant"
	cfg := OwnProductAnalysis{Organization: org, Connection: aicapability.ScopedCommandID("uc-", "test", org, "admin", "openai"), Credential: "channel-credential-v1:fixture"}
	require.True(t, cfg.Valid())
	scope := Scope{OrganizationID: org, ActorID: "actor"}
	for _, material := range []string{strings.Repeat("a", 64), strings.Repeat("b", 64)} {
		c, m := uuid.NewString(), uuid.NewString()
		a := OwnAnalysis{Protocol: OwnProposalV2, Material: material, Confirmed: true}
		require.True(t, cfg.AllowsAnalysis(scope, "member", c, m, a))
		require.False(t, cfg.AllowsAnalysis(Scope{OrganizationID: "other", ActorID: "actor"}, "member", c, m, a))
	}

	c, m := uuid.NewString(), uuid.NewString()
	first := OwnAnalysis{Protocol: OwnProposalV2, Material: strings.Repeat("a", 64), Confirmed: true}
	for _, invalid := range []OwnAnalysis{
		{Protocol: first.Protocol, Material: first.Material},
		{Confirmed: true, Material: first.Material},
		{Protocol: first.Protocol, Confirmed: true, Material: "bad"},
		{Protocol: first.Protocol, Confirmed: true, Material: first.Material, ManualRetry: true},
		{Protocol: first.Protocol, Confirmed: true, Material: first.Material, Previous: uuid.NewString()},
	} {
		require.False(t, cfg.AllowsAnalysis(scope, "member", c, m, invalid))
	}
	require.False(t, cfg.AllowsAnalysis(scope, "", c, m, first))
	require.False(t, cfg.AllowsAnalysis(scope, "member", c, "", first))
	retry := first
	retry.ManualRetry = true
	retry.Previous = uuid.NewString()
	require.True(t, cfg.AllowsAnalysis(scope, "member", c, m, retry))
	got, err := ParseOwnAnalysis(retry.Receipt(), retry.Hash())
	require.NoError(t, err)
	require.Equal(t, &retry, got)
	retry.Run, retry.Invocation = "original-run", "original-invocation"
	require.False(t, cfg.AllowsAnalysis(scope, "member", c, m, retry))
	_, err = ParseOwnAnalysis(retry.Receipt(), retry.Hash())
	require.Error(t, err)
}
