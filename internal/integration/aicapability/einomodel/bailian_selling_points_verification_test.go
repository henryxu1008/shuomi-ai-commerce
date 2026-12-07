package einomodel

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestBailianProjectSellingPointsVerificationChecksBothWires(t *testing.T) {
	const endpoint = "https://fixture.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"
	for _, stage := range []struct {
		op    aicapability.Operation
		reply string
	}{
		{aicapability.OperationAIWorkbenchChatPlan, `{"mode":"READY","text":"SHUOMI-OK","count":2}`},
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
					raw := fmt.Sprintf(`{"id":"test-seller-response","model":"qwen4-max","status":"completed","store":false,"background":false,"service_tier":"default","output":[{"type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":35,"output_tokens":28,"total_tokens":63}}`, reply)
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(raw))}, nil
				})
				value := verifyBailianSellingPointsResponse(context.Background(), endpoint, "synthetic", stage.op, transport, func(context.Context) error { return nil })
				require.Equal(t, 1, sent)
				require.True(t, value.Sent)
				require.True(t, value.UsageKnown)
				require.Equal(t, !extra, value.Passed)
			}
		})
	}
}
