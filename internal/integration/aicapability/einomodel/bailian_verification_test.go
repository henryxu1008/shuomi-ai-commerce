package einomodel

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestBailianVerificationRequiresExplicitStorageAndCappedUsage(t *testing.T) {
	for _, tc := range []struct {
		name, fields string
		complete     bool
	}{
		{"valid cap", `"store":false,"background":false,"service_tier":"default","status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}`, true},
		{"storage unspecified", `"background":false,"service_tier":"default","status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}`, false},
		{"wrong reason", `"store":false,"background":false,"service_tier":"default","status":"incomplete","incomplete_details":{"reason":"content_filter"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			transport := bailianVerificationRoundTrip(func(r *http.Request) (*http.Response, error) {
				if r.Method != http.MethodPost || r.URL.Path != "/compatible-mode/v1/responses" || r.Header.Get("Authorization") != "Bearer fixture" {
					t.Fatalf("unexpected wire: %s %s", r.Method, r.URL)
				}
				body := fmt.Sprintf(`{"id":"resp_fixture","model":"qwen4-max",%s,"output":[{"type":"reasoning","summary":[]}],"usage":{"input_tokens":77,"output_tokens":32,"total_tokens":109}}`, tc.fields)
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			got := verifyBailianResponse(context.Background(), "https://llm-abc123.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", "fixture", true, transport, func(context.Context) error { return nil })
			if got.Passed != tc.complete || !got.Sent || tc.complete && (got.InputTokens != 77 || got.OutputTokens != 32) {
				t.Fatalf("result = %+v", got)
			}
		})
	}
}

type bailianVerificationRoundTrip func(*http.Request) (*http.Response, error)

func (f bailianVerificationRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
