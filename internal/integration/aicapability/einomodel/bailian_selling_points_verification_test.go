package einomodel

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestBailianProjectSellingPointsVerificationChecksBothWires(t *testing.T) {
	const endpoint = "https://fixture.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"
	for _, stage := range []struct {
		op    aicapability.Operation
		reply string
	}{
		{aicapability.OperationAIWorkbenchChatPlan, `{"decision":{"mode":"READY","count":"ONE"}}`},
		{aicapability.OperationProductContentDecision, `{"mode":"PROPOSE","selling_points":["600 mL capacity","Stainless steel"],"evidence_ids":["S1"],"unresolved":[]}`},
	} {
		t.Run(string(stage.op), func(t *testing.T) {
			for _, extra := range []bool{false, true} {
				reply := stage.reply
				if extra {
					reply = strings.TrimSuffix(reply, "}") + `,"extra":true}`
				}
				sent := 0
				transport := imageFixtureTransport(func(request *http.Request) (*http.Response, error) {
					sent++
					wire, err := io.ReadAll(request.Body)
					require.NoError(t, err)
					require.Greater(t, len(wire), 512)
					require.LessOrEqual(t, len(wire), 1536)
					require.Contains(t, string(wire), aicapability.ProjectSellingPointsFormat(stage.op))
					require.Contains(t, string(wire), `"effort":"none"`)
					if stage.op == aicapability.OperationAIWorkbenchChatPlan {
						require.Contains(t, string(wire), aicapability.ProjectSellingPointsPlanSystemPrompt)
						require.Contains(t, string(wire), `"max_output_tokens":64`)
						require.Contains(t, string(wire), `\"USER\",\"Write exactly one English selling point`)
					}
					raw := fmt.Sprintf(`{"id":"test-seller-response","model":"qwen4-max","status":"completed","store":false,"background":false,"service_tier":"default","output":[{"type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":35,"output_tokens":28,"total_tokens":63}}`, reply)
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(raw))}, nil
				})
				value := verifyBailianSellingPointsResponse(context.Background(), endpoint, "synthetic", stage.op, false, transport, func(context.Context) error { return nil })
				require.Equal(t, 1, sent)
				require.True(t, value.Sent)
				require.True(t, value.UsageKnown)
				require.Equal(t, !extra, value.Passed)
			}
		})
	}
}

func TestBailianSellingPointsFollowUpTimeoutAtTransport(t *testing.T) {
	const endpoint = "https://fixture.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"
	const reply = `{"mode":"PROPOSE","selling_points":["600 mL capacity","Stainless steel"],"evidence_ids":["S1"],"unresolved":[]}`
	raw := fmt.Sprintf(`{"id":"test-seller-response","model":"qwen4-max","status":"completed","store":false,"background":false,"service_tier":"default","output":[{"type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":35,"output_tokens":28,"total_tokens":63}}`, reply)
	for _, scenario := range []struct {
		name       string
		operation  aicapability.Operation
		followUp   bool
		latency    time.Duration
		wantWindow time.Duration
		wantPass   bool
	}{
		{"original generation", aicapability.OperationProductContentDecision, false, 11 * time.Second, 10 * time.Second, false},
		{"follow-up generation", aicapability.OperationProductContentDecision, true, 11 * time.Second, 18 * time.Second, true},
		{"follow-up still times out", aicapability.OperationProductContentDecision, true, 21 * time.Second, 18 * time.Second, false},
		{"planning keeps original limit", aicapability.OperationAIWorkbenchChatPlan, true, 11 * time.Second, 10 * time.Second, false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 22*time.Second)
				defer cancel()
				sends := 0
				transport := imageFixtureTransport(func(request *http.Request) (*http.Response, error) {
					sends++
					deadline, ok := request.Context().Deadline()
					require.True(t, ok)
					require.Equal(t, scenario.wantWindow, time.Until(deadline))
					timer := time.NewTimer(scenario.latency)
					defer timer.Stop()
					select {
					case <-request.Context().Done():
						return nil, request.Context().Err()
					case <-timer.C:
						return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}},
							Body: io.NopCloser(strings.NewReader(raw))}, nil
					}
				})
				value := verifyBailianSellingPointsResponse(ctx, endpoint, "synthetic", scenario.operation, scenario.followUp, transport, func(context.Context) error { return nil })
				require.Equal(t, 1, sends)
				require.True(t, value.Sent)
				require.Equal(t, scenario.wantPass, value.Passed)
				require.Equal(t, scenario.wantPass, value.UsageKnown)
			})
		})
	}
}
