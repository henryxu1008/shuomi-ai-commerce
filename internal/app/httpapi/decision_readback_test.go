package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	runstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agent"
	configstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Exercise the real GET and both stores in the isolated owner fixture. Present
// the retained row as an abandoned run, then restore it for the original journey.
func testDecisionReadback(t *testing.T, db *gorm.DB, server *httptest.Server, path, runID, mayExist string, deniedStatus int, calls *atomic.Int32) {
	t.Helper()
	var saved struct{ Payload []byte }
	row := func() *gorm.DB { return db.Table("product_agent_runs").Where("run_id = ?", runID) }
	require.NoError(t, row().Select("payload").Take(&saved).Error)
	var original agent.Record
	require.NoError(t, json.Unmarshal(saved.Payload, &original))
	write := func(r agent.Record) {
		raw, err := json.Marshal(r)
		require.NoError(t, err)
		res := row().Updates(map[string]any{"phase": r.State.Phase, "revision": r.State.Revision, "payload": raw})
		require.NoError(t, res.Error)
		require.EqualValues(t, 1, res.RowsAffected)
	}
	defer write(original)
	expired := original
	expired.State.Phase = agent.Running
	expired.State.StartedAt = time.Now().UTC().Add(-2 * time.Hour)
	expired.State.Deadline = expired.State.StartedAt.Add(time.Hour)
	write(expired)
	key := expired.State.Request.Key
	get := func(p string, status int) []byte {
		t.Helper()
		code, body, err := acquisitionHTTPRequest(server, "GET", p, "admin", "B", "", "")
		require.NoError(t, err)
		require.Equal(t, status, code, string(body))
		return body
	}
	checkError := func(p, responseKey string, status int, code string) {
		t.Helper()
		want := map[string]any{"code": code, "requestKey": responseKey, "contextId": expired.State.Request.Binding.ContextID, mayExist: true}
		require.JSONEq(t, string(mustSelectionJSON(t, want)), string(get(p, status)))
	}
	audits := func() int64 {
		var count int64
		require.NoError(t, db.Table("product_agent_tool_calls").Count(&count).Error)
		return count
	}
	beforeCalls, beforeTools := calls.Load(), audits()
	defer func() {
		require.Equal(t, beforeCalls, calls.Load())
		require.Equal(t, beforeTools, audits())
	}()
	if deniedStatus != 0 {
		code := "PERMISSION_DENIED"
		if deniedStatus == http.StatusNotFound {
			code = "NOT_FOUND"
		}
		checkError(path, key, deniedStatus, code)
		var retained struct {
			Revision uint64
			Phase    agent.Phase
		}
		require.NoError(t, row().Select("revision", "phase").Take(&retained).Error)
		require.Equal(t, agent.Running, retained.Phase)
		require.Equal(t, expired.State.Revision, retained.Revision, "no finalization before history authorization")
		return
	}

	checkDecisionReadbackScope(t, db, expired)
	wrongKey := uuid.NewString()
	checkError(strings.TrimSuffix(path, key)+wrongKey, wrongKey, http.StatusNotFound, "NOT_FOUND")
	for _, tc := range []struct {
		name   string
		edit   func(*agent.Request)
		status int
		code   string
	}{
		{"different frozen goal", func(r *agent.Request) { r.GoalSummary += " changed" }, 409, "AGENT_CONFLICT"},
		{"different original ref", func(r *agent.Request) { r.ConfigurationSnapshotRef.ID = uuid.NewString() }, 503, "DEPENDENCY_UNAVAILABLE"},
		{"different original digest", func(r *agent.Request) { r.ConfigurationSnapshotRef.Digest = strings.Repeat("0", 64) }, 503, "DEPENDENCY_UNAVAILABLE"},
	} {
		t.Log(tc.name)
		altered := expired
		tc.edit(&altered.State.Request)
		write(altered)
		checkError(path, key, tc.status, tc.code)
	}
	write(expired)
	var result struct {
		RunID      string
		Phase      agent.Phase
		StopReason agent.StopReason
		Revision   string
	}
	first := get(path, http.StatusOK)
	require.NoError(t, json.Unmarshal(first, &result))
	require.Equal(t, runID, result.RunID)
	require.Equal(t, agent.Stopped, result.Phase)
	require.Equal(t, agent.StopExecutionOutcomeUnknown, result.StopReason)
	require.Equal(t, strconv.FormatUint(expired.State.Revision+1, 10), result.Revision)
	require.JSONEq(t, string(first), string(get(path, http.StatusOK)))
}

// Change one trusted identity/definition field at a time. None of these
// requests is allowed far enough to ask the inspector for business records.
func checkDecisionReadbackScope(t *testing.T, db *gorm.DB, run agent.Record) {
	t.Helper()
	ctx := context.Background()
	store, err := runstore.New(db)
	require.NoError(t, err)
	config, err := configstore.New(db)
	require.NoError(t, err)
	request := run.State.Request
	frozen, err := config.LoadSnapshot(ctx, run.State.Scope, request.ConfigurationSnapshotRef)
	require.NoError(t, err)
	id := agent.ExecutionIdentity{OrganizationID: frozen.Scope.OrganizationID, ActorID: frozen.Scope.ActorID, MemberID: frozen.MemberID}
	// A failed lookup or snapshot read is not an authoritative missing run.
	closed := db.Begin()
	require.NoError(t, closed.Error)
	require.NoError(t, closed.Rollback().Error)
	closedRuns, err := runstore.New(closed)
	require.NoError(t, err)
	closedConfig, err := configstore.New(closed)
	require.NoError(t, err)
	for _, field := range []string{"organization", "actor", "kind", "member", "agent", "version", "run store", "config store"} {
		other, kind := id, request.Binding.ContextKind
		runs, snapshots := store, config
		def := commercetool.AgentRef{ID: frozen.AgentID, Version: frozen.AgentVersion}
		want := error(agent.ErrConflict)
		switch field {
		case "organization":
			other.OrganizationID += "-elsewhere"
			want = agentconfig.ErrNotFound
		case "actor":
			other.ActorID += "-elsewhere"
			want = agentconfig.ErrNotFound
		case "kind":
			kind += "-elsewhere"
			want = agentconfig.ErrNotFound
		case "member":
			other.MemberID += "-rejoined"
		case "agent":
			def.ID += "-elsewhere"
		case "version":
			def.Version += "-elsewhere"
		case "run store":
			runs, want = closedRuns, sql.ErrTxDone
		case "config store":
			snapshots, want = closedConfig, sql.ErrTxDone
		}
		_, _, err := readDecisionRun(ctx, request.Binding.ContextID, request.Key, kind, def,
			func(context.Context) (agent.ExecutionIdentity, error) { return other, nil }, runs, snapshots,
			func(context.Context, agent.Binding) (collection.Scope, error) {
				t.Fatalf("%s reached historical authorization", field)
				return collection.Scope{}, nil
			})
		require.ErrorIs(t, err, want, field)
	}
}

func TestDecisionReadbackStrictGraceBoundary(t *testing.T) {
	deadline := time.Unix(1000, 0)
	s := agent.State{Phase: agent.Running, Deadline: deadline}
	require.False(t, decisionReadbackExpired(&s, deadline.Add(30*time.Second)))
	require.True(t, decisionReadbackExpired(&s, deadline.Add(30*time.Second+time.Nanosecond)))
	s.Phase = agent.Stopped
	require.False(t, decisionReadbackExpired(&s, deadline.Add(time.Hour)))
}
