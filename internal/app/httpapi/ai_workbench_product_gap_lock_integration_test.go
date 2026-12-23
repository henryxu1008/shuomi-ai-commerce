package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
)

// The admission path also reads the saved product. Arm our owner only after
// that admission has returned, otherwise this would pass with the old T0 lock.
type afterGapAdmission struct {
	aiworkbench.PlanningPort
	armed *atomic.Bool
}

func (p afterGapAdmission) Admission(ctx context.Context, scope aiworkbench.Scope, chat string, in aiworkbench.MessageInput) (aiworkbench.PlanPreparer, error) {
	prepare, err := p.PlanningPort.Admission(ctx, scope, chat, in)
	if in.CompleteMissing && err == nil {
		p.armed.Store(true)
	}
	return prepare, err
}

type slowGapProductReader struct {
	ownProductReader
	armed            atomic.Bool
	item             string
	entered, release chan struct{}
}

func (p *slowGapProductReader) ReadItem(ctx context.Context, item string) (collection.ItemDetail, error) {
	if item == p.item && p.armed.CompareAndSwap(true, false) {
		close(p.entered)
		select {
		case <-p.release:
		case <-ctx.Done():
			return collection.ItemDetail{}, ctx.Err()
		}
	}
	return p.ownProductReader.ReadItem(ctx, item)
}

func checkSlowGapOwnerAllowsOrdinaryMessage(t *testing.T, app *aiWorkbenchApplication, server *httptest.Server, selected aiworkbench.TaskSelection) {
	t.Helper()
	create := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
	status, raw, err := acquisitionHTTPRequest(server, "POST", workbenchChatBase, "admin", "B", uuid.NewString(), create)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, status, string(raw))
	var chat struct{ Conversation aiworkbench.Conversation }
	require.NoError(t, json.Unmarshal(raw, &chat))
	require.NotEmpty(t, chat.Conversation.ID)
	selected.Parameters = proposal.ContentSelection{TargetLanguage: "en-US", SellingPoints: true}
	count := 2
	body := workbenchMessageBody{Content: directContentFixtureMessage, TaskSelection: &selected, RequestedSellingPointsCount: &count, CompleteMissing: true}
	gap, err := json.Marshal(body)
	require.NoError(t, err)
	body.CompleteMissing = false // the existing ordinary same-product optimization
	ordinary, err := json.Marshal(body)
	require.NoError(t, err)
	slow := &slowGapProductReader{ownProductReader: app.agent.ownProducts, item: selected.Subject.ID, entered: make(chan struct{}), release: make(chan struct{})}
	planner := app.service.Plan
	app.agent.ownProducts = slow
	app.service.Plan = afterGapAdmission{planner, &slow.armed}
	defer func() { app.agent.ownProducts = slow.ownProductReader; app.service.Plan = planner }()
	type reply struct {
		status int
		raw    []byte
		err    error
	}
	post := func(body []byte) <-chan reply {
		ch := make(chan reply, 1)
		go func() {
			status, raw, err := acquisitionHTTPRequest(server, "POST", workbenchChatBase+"/"+chat.Conversation.ID+"/messages", "admin", "B", uuid.NewString(), string(body))
			ch <- reply{status, raw, err}
		}()
		return ch
	}
	original := post(gap)
	select {
	case <-slow.entered:
	case <-time.After(10 * time.Second):
		close(slow.release)
		<-original
		t.Fatal("gap request never reached Product owner after its real planning admission")
	}
	next := post(ordinary)
	// If Product was called under the Workbench conversation lock, even an
	// unrelated key cannot commit until it is released. Always unblock both
	// requests before inspecting results or restoring fixture dependencies.
	var other reply
	completed := false
	select {
	case other = <-next:
		completed = true
	case <-time.After(5 * time.Second):
	}
	close(slow.release)
	if !completed {
		other = <-next
	}
	first := <-original
	require.True(t, completed, "ordinary message waited for the slow post-admission Product owner on this conversation")
	require.NoError(t, other.err)
	require.Equal(t, http.StatusOK, other.status, string(other.raw))
	var ordinaryPlan struct{ ProposalID string }
	require.NoError(t, json.Unmarshal(other.raw, &ordinaryPlan))
	require.NotEmpty(t, ordinaryPlan.ProposalID)
	require.NoError(t, first.err)
	require.Equal(t, http.StatusConflict, first.status, string(first.raw)) // ordinary turn prepared this field first
}
