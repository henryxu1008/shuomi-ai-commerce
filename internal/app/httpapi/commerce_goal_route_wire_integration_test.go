//go:build integration

package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/testing/responsewire"
	"github.com/stretchr/testify/require"
)

// The executor checks the real registered URL. The very last HTTP transport
// is confined to a fresh loopback origin; it cannot reach provider networks.
type goalWire struct {
	upstream  *httptest.Server
	mu        sync.Mutex
	bodies    []json.RawMessage
	responder func(int, http.ResponseWriter, []byte)
}

func newGoalWire(t *testing.T) *goalWire {
	t.Helper()
	g := &goalWire{}
	g.upstream = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.RequestURI() != "/v1/responses" {
			http.Error(w, "unexpected route", 400)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			http.Error(w, "invalid body", 400)
			return
		}
		g.mu.Lock()
		g.bodies = append(g.bodies, body)
		nth := len(g.bodies)
		responder := g.responder
		g.mu.Unlock()
		if responder == nil {
			http.Error(w, "test did not expect a request", 400)
			return
		}
		responder(nth, w, body)
	}))
	t.Cleanup(g.upstream.Close)
	return g
}

func TestGoalWireRejectsTruncatedRequestBeforeRecording(t *testing.T) {
	g := newGoalWire(t)
	// A valid JSON prefix does not make an over-limit request complete.
	body := strings.NewReader("{}" + strings.Repeat(" ", 1<<20))
	req := httptest.NewRequest(http.MethodPost, "/v1/responses", body)
	rec := httptest.NewRecorder()
	g.upstream.Config.Handler.ServeHTTP(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	require.Zero(t, g.count())
}

func (g *goalWire) count() int { g.mu.Lock(); defer g.mu.Unlock(); return len(g.bodies) }
func (g *goalWire) serve(fn func(int, http.ResponseWriter, []byte)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.bodies = nil
	g.responder = fn
}
func (g *goalWire) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.String() != "https://api.openai.com/v1/responses" {
		return nil, fmt.Errorf("test refused unexpected outbound endpoint")
	}
	dest, err := url.Parse(g.upstream.URL)
	if err != nil {
		return nil, err
	}
	target := r.Clone(r.Context())
	target.URL.Host = dest.Host
	target.URL.Scheme = dest.Scheme
	target.Host = dest.Host
	if r.Header.Get("Authorization") == "" {
		return nil, fmt.Errorf("missing synthetic credential")
	}
	return g.upstream.Client().Transport.RoundTrip(target)
}

type goalInputWire struct {
	Model             string `json:"model"`
	Input             string `json:"input"`
	Instructions      string `json:"instructions"`
	ServiceTier       string `json:"service_tier"`
	Store, Background *bool
	MaxTokens         int   `json:"max_output_tokens"`
	Stream            *bool `json:"stream"`
	Text              struct {
		Format struct {
			Type   string
			Strict bool
			Schema json.RawMessage
		}
	}
	Tools []json.RawMessage
}

func goalWireReply(w http.ResponseWriter, n int, model, action string) {
	goalWireUsageReply(w, n, model, action, 80, 14)
}
func goalWireStreamReply(t *testing.T, w http.ResponseWriter, n int, model, action string) {
	t.Helper()
	complete := httptest.NewRecorder()
	goalWireReply(complete, n, model, action)
	w.Header().Set("Content-Type", "text/event-stream")
	require.NoError(t, responsewire.WriteMiniPlainFixtureStream(w, complete.Body.Bytes()))
}
func goalWireUsageReply(w http.ResponseWriter, n int, model, action string, input, output int) {
	encoded, _ := json.Marshal(action)
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"id":"resp_offline%d","object":"response","model":%q,"service_tier":"default","status":"completed","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%s}]}],"usage":{"input_tokens":%d,"input_tokens_details":{"cached_tokens":0},"output_tokens":%d,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":%d}}`, n, model, encoded, input, output, input+output)
}
func requireGoalEnvelope(t *testing.T, g *goalWire, model string, n int) {
	t.Helper()
	g.mu.Lock()
	defer g.mu.Unlock()
	require.Len(t, g.bodies, n)
	for _, b := range g.bodies {
		var v goalInputWire
		require.NoError(t, json.Unmarshal(b, &v))
		require.Equal(t, model, v.Model)
		require.NotEmpty(t, v.Input)
		require.NotEmpty(t, v.Instructions)
		require.Equal(t, "default", v.ServiceTier)
		require.Equal(t, "json_schema", v.Text.Format.Type)
		require.True(t, v.Text.Format.Strict)
		require.NotEmpty(t, v.Text.Format.Schema)
		require.NotNil(t, v.Store)
		require.False(t, *v.Store)
		require.NotNil(t, v.Background)
		require.False(t, *v.Background)
		require.Positive(t, v.MaxTokens)
		require.Nil(t, v.Stream)
		require.Empty(t, v.Tools)
	}
}

const goalReply = "已找到当前研究项目。还需要核实商品资料，不能据此判断销量。"

func chooseFromLocalObservation(t *testing.T, w http.ResponseWriter, n int, body []byte) {
	var wire goalInputWire
	if json.Unmarshal(body, &wire) != nil {
		t.Error("invalid wire JSON")
		w.WriteHeader(400)
		return
	}
	var data struct {
		Goal         string
		Tools        []struct{ ID, Version string }
		Observations []struct {
			CallID string
			Refs   []string
			Output struct{ Status string }
		}
	}
	if json.Unmarshal([]byte(wire.Input), &data) != nil || data.Goal != savedMarketGoal {
		t.Error("wrong message input")
		w.WriteHeader(400)
		return
	}
	var action string
	switch len(data.Observations) {
	case 0:
		for _, v := range data.Tools {
			if v.ID == "product.research.goal_discover" {
				action = fmt.Sprintf(`{"action":{"kind":"tool","tool":{"id":%q,"version":%q},"from":null}}`, v.ID, v.Version)
			}
		}
	case 1:
		v := data.Observations[0]
		if v.Output.Status == "READY" && len(v.Refs) == 1 {
			action = fmt.Sprintf(`{"action":{"kind":"propose","text":%q,"sources":[{"callId":%q,"refs":[%q]}]}}`, goalReply, v.CallID, v.Refs[0])
		}
	}
	if action == "" {
		t.Errorf("no supported observation %+v", data.Observations)
		w.WriteHeader(400)
		return
	}
	if wire.Stream != nil && *wire.Stream {
		goalWireStreamReply(t, w, n, wire.Model, action)
	} else {
		goalWireReply(w, n, wire.Model, action)
	}
}
