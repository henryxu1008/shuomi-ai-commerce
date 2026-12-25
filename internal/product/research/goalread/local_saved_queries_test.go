package goalread

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research"
	"github.com/stretchr/testify/require"
)

type savedQueryFixture struct {
	value SavedQueryInventory
	calls int
	err   error
	scope collection.Scope
}

func (f *savedQueryFixture) ReadSavedQueries(_ context.Context, scope collection.Scope) (SavedQueryInventory, error) {
	f.calls++
	if scope != f.scope {
		return SavedQueryInventory{}, research.ErrForbidden
	}
	return f.value, f.err
}

func TestLocalSavedQueryDiscoveryPreservesOriginalProjectContract(t *testing.T) {
	r := setup(t, 0)
	projects := r.projects.Projects
	r.projects.Projects = nil
	f := &savedQueryFixture{scope: r.s, value: SavedQueryInventory{Queries: []SavedQuery{{
		JobID: uuid.NewString(), BatchID: uuid.NewString(), BatchRevision: 1, QueryDigest: strings.Repeat("a", 64), WitnessDigest: strings.Repeat("b", 64),
		Site: "us", Mode: "keyword", Label: "private saved keyword", CreatedAt: "2026-12-25T01:00:00Z", State: "PARTIAL", Limit: 5, Saved: 2, Failed: 1,
	}}}}
	r.g.savedQueries = f

	// An old Discover is not retroactively enriched or reinterpreted.
	r.ok(DiscoverRef(), 0)
	old := r.observations[0]
	require.Zero(t, f.calls)
	require.NoError(t, r.g.AuthorizeReadback(r.ctx, r.b, []agent.Observation{old}))
	require.Zero(t, f.calls)
	before, err := DescribeLocalDiscovery(old)
	require.NoError(t, err)
	require.NotContains(t, before, "private saved keyword")

	m := commercetool.CallMetadata{AgentID: "commerce.chat", AgentVersion: version, AgentRunID: "run", BusinessTaskID: "task", CallID: agent.StepCallID("run", 2)}
	res, err := r.g.InvokeLocalDiscovery(r.ctx, DiscoverRef(), m, r.b)
	require.NoError(t, err)
	obs := agent.Observation{Step: 2, CallID: m.CallID, Tool: DiscoverRef(), AuditStatus: commercetool.AuditStatusRecorded, Output: res.Output}
	require.Equal(t, 1, f.calls)
	out, err := parse(obs)
	require.NoError(t, err)
	require.Empty(t, out.Rows)
	require.Equal(t, "NO_VISIBLE_PROJECTS", out.Status)
	refs, err := ModelRefs(obs)
	require.NoError(t, err)
	require.Empty(t, refs, "saved queries never become selectable project references")
	wire, err := ModelOutput(obs)
	require.NoError(t, err)
	require.NotContains(t, string(wire), "private saved keyword")
	require.NotContains(t, string(wire), f.value.Queries[0].JobID)
	require.NoError(t, r.g.AuthorizeReadback(r.ctx, r.b, []agent.Observation{obs}))
	text, err := DescribeLocalDiscovery(obs)
	require.NoError(t, err)
	require.Contains(t, text, "private saved keyword")
	require.Contains(t, text, "最近已保存")
	require.Contains(t, text, "不代表与本次关键词匹配")
	require.Contains(t, text, "从已保存的查询选择样本")
	require.NotContains(t, text, f.value.Queries[0].JobID)
	require.NotContains(t, text, f.value.Queries[0].WitnessDigest)
	require.Len(t, r.audits, 2)

	// Changed inventory and authorization invalidate, never replay work.
	f.value.Queries[0].WitnessDigest = strings.Repeat("c", 64)
	require.Error(t, r.g.AuthorizeReadback(r.ctx, r.b, []agent.Observation{obs}))
	f.err = research.ErrForbidden
	require.ErrorIs(t, r.g.AuthorizeReadback(r.ctx, r.b, []agent.Observation{obs}), research.ErrForbidden)
	require.Len(t, r.audits, 2)
	f.err = nil

	// A visible project wins, regardless of saved data.
	r.projects.Projects = projects
	calls := f.calls
	m.CallID = agent.StepCallID("run", 3)
	res, err = r.g.InvokeLocalDiscovery(r.ctx, DiscoverRef(), m, r.b)
	require.NoError(t, err)
	require.Equal(t, calls, f.calls)
	var got output
	require.NoError(t, json.Unmarshal(res.Output, &got))
	require.Nil(t, got.Proof.SavedQueries)
	require.Len(t, got.Rows, 1)
}

func TestSavedQueryLabelUsesOriginalUnicodeBound(t *testing.T) {
	require.True(t, CanDisplaySavedQueryLabel(strings.Repeat("测", 200)))
	require.True(t, CanDisplaySavedQueryLabel(strings.Repeat("𐍈", 200)))
	require.False(t, CanDisplaySavedQueryLabel(strings.Repeat("𐍈", 201)))
	require.False(t, CanDisplaySavedQueryLabel(strings.Repeat("a", 201)))
	require.False(t, CanDisplaySavedQueryLabel("https://fixture.invalid/query"))
	require.False(t, CanDisplaySavedQueryLabel("fixture\tkeyword"))
	require.True(t, SavedQuery{Mode: "keyword", Label: "desk", CategoryNode: "123456789"}.validCategory())
	require.True(t, SavedQuery{Mode: "category", Label: "123456789", CategoryNode: "123456789"}.validCategory())
	require.False(t, SavedQuery{Mode: "category", Label: "123456789", CategoryNode: "123"}.validCategory())
}
