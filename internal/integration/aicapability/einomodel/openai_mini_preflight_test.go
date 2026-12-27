package einomodel

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

type miniCountStub func(*http.Request) (*http.Response, error)

func (f miniCountStub) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMiniPreflight(t *testing.T) {
	wire, ok := NewFixedMiniTextProbeWire(aicapability.OpenAIFixedMiniResponsesVersion)
	require.True(t, ok)
	t.Log("serializer", wire.Digest())
	for _, tc := range []struct {
		status int
		raw    string
		n      int64
		reason string
	}{
		{200, `{"object":"response.input_tokens","input_tokens":128}`, 128, ""},
		{200, `{"object":"response.input_tokens","input_tokens":129}`, 0, "input-count-exceeded"},
		{200, `{"object":"response.input_tokens","input_tokens":1,"input_tokens":2}`, 0, "input-count-failed"},
		{401, "never reflect", 0, "input-count-authentication"},
		{403, "never reflect", 0, "input-count-permission"},
		{429, "never reflect", 0, "input-count-rate-limit"},
		{307, "never follow", 0, "input-count-rejected"},
	} {
		sent := 0
		transport := miniCountStub(func(r *http.Request) (*http.Response, error) {
			deadline, ok := r.Context().Deadline()
			require.True(t, ok)
			require.WithinDuration(t, time.Now().Add(6*time.Second), deadline, time.Second)
			sent++
			require.Equal(t, "https://api.openai.com/v1/responses/input_tokens", r.URL.String())
			require.Equal(t, "Bearer fixture", r.Header.Get("Authorization"))
			require.Equal(t, "POST", r.Method)
			require.Nil(t, r.GetBody)
			raw, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			require.JSONEq(t, fmt.Sprintf(`{"model":%q,"input":"Reply only with OK.","instructions":"Reply with plain text. Do not use tools."}`, aicapability.OpenAIFixedMiniDiagnosticModel), string(raw))
			return &http.Response{StatusCode: tc.status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(tc.raw))}, nil
		})
		for _, allow := range []bool{false, true} {
			n, reason := CountFixedMiniInput(t.Context(), wire, "fixture", func(context.Context) bool { return allow }, transport)
			if !allow {
				require.Zero(t, sent)
				require.NotEmpty(t, reason)
				continue
			}
			require.Equal(t, tc.n, n)
			require.Equal(t, tc.reason, reason)
			require.Equal(t, 1, sent)
		}
	}
}
