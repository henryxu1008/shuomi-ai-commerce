package einomodel

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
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
			got := verifyBailianResponse(context.Background(), "https://llm-abc123.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", "fixture", true, false, transport, func(context.Context) error { return nil })
			if got.Passed != tc.complete || !got.Sent || tc.complete && (got.InputTokens != 77 || got.OutputTokens != 32) {
				t.Fatalf("result = %+v", got)
			}
		})
	}
}

func TestBailianShortTaskWireIsDistinctFromStandardVerification(t *testing.T) {
	cfg := GuardConfig{Adapter: AdapterBailianResponses, ModelID: "qwen4-max", MaximumOutputTokens: 300,
		AdapterPolicyVersion: BailianShortTaskVerificationPolicy}
	wire := func(effort string) []byte {
		return []byte(fmt.Sprintf(`{"model":"qwen4-max","input":"fixture","instructions":"fixture","max_output_tokens":300,"store":false,"background":false,"reasoning":{"effort":%q}}`, effort))
	}
	if !validResponsesTextWire(wire("none"), cfg) || validResponsesTextWire(wire("medium"), cfg) {
		t.Fatal("short-task verification must admit only none")
	}
	cfg.AdapterPolicyVersion = BailianResponsesPolicy
	if validResponsesTextWire(wire("none"), cfg) || !validResponsesTextWire(wire("medium"), cfg) {
		t.Fatal("the standard policy must admit only medium")
	}
}

func TestBailianShortTaskVerificationRetainsUsageWithoutAcceptingReasoning(t *testing.T) {
	for _, tc := range []struct {
		name, output, details string
		capped, passed        bool
	}{
		{"normal", `[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"SHUOMI-OK"}]}]`, `,"output_tokens_details":{"reasoning_tokens":0}`, false, true},
		{"capped", `[]`, "", true, true},
		{"unexpected reasoning item", `[{"type":"reasoning","summary":[]}]`, "", true, false},
		{"unexpected reasoning tokens", `[]`, `,"output_tokens_details":{"reasoning_tokens":8}`, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			transport := bailianVerificationRoundTrip(func(r *http.Request) (*http.Response, error) {
				calls++
				limit, completion := BailianShortTaskNormalCap, 4
				outcome := `"status":"completed"`
				if tc.capped {
					limit, completion = BailianVerificationShortCap, 32
					outcome = `"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}`
				}
				var req struct {
					Reasoning struct{ Effort string }
					Limit     int `json:"max_output_tokens"`
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Limit != limit || req.Reasoning.Effort != "none" {
					t.Errorf("unexpected request mode and cap: %+v, %v", req, err)
				}
				body := fmt.Sprintf(`{"id":"resp_fixture","model":"qwen4-max","store":false,"background":false,"service_tier":"default",%s,"output":%s,"usage":{"input_tokens":77,"output_tokens":%d,"total_tokens":%d%s}}`,
					outcome, tc.output, completion, 77+completion, tc.details)
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			got := verifyBailianResponse(context.Background(), "https://llm-abc123.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", "fixture", tc.capped, true, transport, func(context.Context) error { return nil })
			if calls != 1 || got.Passed != tc.passed || !got.Sent || !got.UsageKnown || got.InputTokens != 77 {
				t.Fatalf("result = %+v, calls = %d", got, calls)
			}
		})
	}
}

type bailianVerificationRoundTrip func(*http.Request) (*http.Response, error)

func (f bailianVerificationRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestBailianProductPlanningVerificationUsesExactWireAndChecksTerminalEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, text, tier    string
		wantUsage, wantPass bool
	}{
		{"valid", "{ \"text\": \"SHUOMI-OK\", \"mode\": \"READY\" }", "default", true, true},
		{"extra field", "{\"mode\":\"READY\",\"text\":\"SHUOMI-OK\",\"extra\":true}", "default", true, false},
		{"duplicate field", "{\"mode\":\"READY\",\"mode\":\"READY\",\"text\":\"SHUOMI-OK\"}", "default", true, false},
		{"missing field", "{\"mode\":\"READY\"}", "default", true, false},
		{"wrong field type", "{\"mode\":\"READY\",\"text\":1}", "default", true, false},
		{"wrong tier", "{\"mode\":\"READY\",\"text\":\"SHUOMI-OK\"}", "priority", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sends := 0
			transport := bailianVerificationRoundTrip(func(r *http.Request) (*http.Response, error) {
				sends++
				wire, err := io.ReadAll(r.Body)
				if err != nil || len(wire) > 512 || !strings.Contains(string(wire), aicapability.ProductPlanningTextFormat) ||
					strings.Contains(string(wire), "service_tier") || !strings.Contains(string(wire), "\"effort\":\"none\"") {
					t.Fatalf("unexpected guarded request: %s, %v", wire, err)
				}
				body := fmt.Sprintf("{\"id\":\"resp_fixture\",\"model\":\"qwen4-max\",\"service_tier\":%q,\"store\":false,\"background\":false,\"status\":\"completed\",\"output\":[{\"type\":\"message\",\"role\":\"assistant\",\"status\":\"completed\",\"content\":[{\"type\":\"output_text\",\"text\":%q}]}],\"usage\":{\"input_tokens\":84,\"output_tokens\":13,\"total_tokens\":97}}", tc.tier, tc.text)
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			got := verifyBailianProductPlanningResponse(context.Background(), "https://llm-abc123.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", "fixture", transport, func(context.Context) error { return nil })
			if sends != 1 || !got.Sent || got.RequestID != "resp_fixture" || got.UsageKnown != tc.wantUsage || got.Passed != tc.wantPass {
				t.Fatalf("result = %+v, sends = %d", got, sends)
			}
		})
	}
}

func TestSharedBailianMetersTrustedCappedOverrunWithoutPassing(t *testing.T) {
	transport := bailianVerificationRoundTrip(func(*http.Request) (*http.Response, error) {
		raw := `{"id":"overrun","model":"qwen4-max","store":false,"background":false,"service_tier":"default","status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"output":[],"usage":{"input_tokens":77,"output_tokens":60,"total_tokens":137}}`
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(raw))}, nil
	})
	endpoint := "https://llm-abc123.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"
	handoffs := 0
	probe := VerifySharedBailian(t.Context(), endpoint, "fixture", false, false, true, "", transport, func(_ context.Context, wire string) error {
		handoffs++
		if len(wire) != 64 {
			t.Fatalf("wire digest length %d", len(wire))
		}
		return nil
	})
	if !probe.Sent || probe.Passed || !probe.Metered.Known || probe.Metered.CompletionTokens != 60 || handoffs != 1 {
		t.Fatalf("shared capped overrun evidence: %+v, handoffs %d", probe, handoffs)
	}
	legacy := verifyBailianResponse(t.Context(), endpoint, "fixture", true, false, transport, func(context.Context) error { return nil })
	if !legacy.Sent || legacy.Passed || legacy.UsageKnown || legacy.Metered.Known {
		t.Fatalf("legacy cap behavior changed: %+v", legacy)
	}
}

func TestSharedBailianWithoutClaimNeverReachesTransport(t *testing.T) {
	calls := 0
	transport := bailianVerificationRoundTrip(func(*http.Request) (*http.Response, error) {
		calls++
		return nil, fmt.Errorf("test handoff")
	})
	probe := VerifySharedBailian(t.Context(), "https://llm-abc123.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", "fixture",
		false, false, false, "", transport, nil)
	claim := func(context.Context, string) error {
		t.Fatal("an incomplete shared probe must stop before claiming")
		return nil
	}
	withoutTransport := VerifySharedBailian(t.Context(), "https://llm-abc123.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", "fixture",
		false, false, false, "", nil, claim)
	withoutContext := VerifySharedBailian(nil, "https://llm-abc123.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", "fixture",
		false, false, false, "", transport, claim)
	if withoutTransport.Sent || withoutContext.Sent {
		t.Fatal("an incomplete shared probe reached the transport")
	}
	if calls != 0 || probe.Sent {
		t.Fatalf("missing claim caused %d handoffs: %+v", calls, probe)
	}
}
