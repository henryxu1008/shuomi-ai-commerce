// NON-FORMAL SPIKE #1987. Never merge this module or use it in production.
// No credentials, actual provider calls, production dependency or ledger changes.
package decisionspoc

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	openai "github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
)

type fakeTransport func(*http.Request) (*http.Response, error)

func (f fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

var choices = []string{"STORE_OVERVIEW_ACTIVE", "STORE_OVERVIEW_ALL_NON_DELETED", "PRODUCT_TASK", "CLARIFY"}

const success = `{"model":"gpt-6-luna","answers":[{"name":"intent","type":"choice","choice":"PRODUCT_TASK","confidence":0.9,"probabilities":[{"value":"STORE_OVERVIEW_ACTIVE","probability":0.02},{"value":"STORE_OVERVIEW_ALL_NON_DELETED","probability":0.03},{"value":"PRODUCT_TASK","probability":0.9},{"value":"CLARIFY","probability":0.05}]}],"usage":{"input_tokens":120,"input_tokens_details":{"cache_write_tokens":20,"cached_tokens":10},"output_tokens":6,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":126}}`

func TestOfficialChoiceWireAndUsage(t *testing.T) {
	// Every call is intercepted in-memory. Even a wrong destination cannot dial.
	for _, tc := range []struct {
		name string
		status int
		body string
	}{
		{"choice", 200, success},
		{"missing_usage", 200, strings.Replace(success, `"cache_write_tokens":20,`, "", 1)},
		{"refusal", 200, `{"model":"gpt-6-luna","answers":[{"name":"intent","type":"refusal","refusal":"synthetic refusal"}],"usage":{"input_tokens":12,"input_tokens_details":{"cache_write_tokens":0,"cached_tokens":0},"output_tokens":0,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":12}}`},
		{"rate_limit_no_retry", 429, `{"error":{"message":"synthetic limit","type":"rate_limit_error","code":"rate_limit_exceeded"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sends := 0
			httpClient := &http.Client{Transport: fakeTransport(func(r *http.Request) (*http.Response, error) {
				sends++
				if r.Method != http.MethodPost || r.URL.String() != "https://decisions.invalid/v1/decisions" {
					return nil, fmt.Errorf("unexpected destination %s %s", r.Method, r.URL)
				}
				if r.Header.Get("Authorization") != "Bearer synthetic-only" { return nil, fmt.Errorf("unexpected authorization") }
				var wire struct {
					Model string `json:"model"`
					Input string `json:"input"`
					Questions []struct {
						Name string `json:"name"`
						Type string `json:"type"`
						Instructions string `json:"instructions"`
						Choices []struct { Value string `json:"value"` } `json:"choices"`
					} `json:"questions"`
				}
				if err := json.NewDecoder(r.Body).Decode(&wire); err != nil { return nil, err }
				if wire.Model != "gpt-6-luna" || wire.Input != "synthetic product request" || len(wire.Questions) != 1 { return nil, fmt.Errorf("unexpected request") }
				q := wire.Questions[0]
				if q.Name != "intent" || q.Type != "choice" || q.Instructions != "Classify only; choose CLARIFY if uncertain." || len(q.Choices) != len(choices) { return nil, fmt.Errorf("unexpected question") }
				for i, c := range q.Choices { if c.Value != choices[i] { return nil, fmt.Errorf("unexpected choice at %d", i) } }
				return &http.Response{StatusCode: tc.status, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(tc.body)), Request: r}, nil
			}), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			client := openai.NewClient(option.WithAPIKey("synthetic-only"), option.WithBaseURL("https://decisions.invalid/v1/"), option.WithHTTPClient(httpClient), option.WithMaxRetries(0))
			options := make([]openai.DecisionNewParamsQuestionChoiceChoice, 0, len(choices))
			for _, value := range choices {
				options = append(options, openai.DecisionNewParamsQuestionChoiceChoice{Value: openai.DecisionNewParamsQuestionChoiceChoiceValueUnion{OfString: openai.String(value)}})
			}
			out, err := client.Decisions.New(context.Background(), openai.DecisionNewParams{
				Model: "gpt-6-luna",
				Input: openai.DecisionNewParamsInputUnion{OfString: openai.String("synthetic product request")},
				Questions: []openai.DecisionNewParamsQuestionUnion{{OfChoice: &openai.DecisionNewParamsQuestionChoice{Choices: options, Instructions: "Classify only; choose CLARIFY if uncertain.", Name: openai.String("intent")}}},
			})
			if sends != 1 { t.Fatalf("expected exactly one intercepted send, got %d", sends) }
			if tc.status == 429 { if err == nil { t.Fatal("expected rate-limit failure") }; return }
			if err != nil { t.Fatal(err) }
			if len(out.Answers) != 1 || out.Model != "gpt-6-luna" { t.Fatal("invalid SDK response") }
			u := out.Usage
			if !out.JSON.Usage.Valid() || !u.JSON.InputTokens.Valid() || !u.JSON.OutputTokens.Valid() || !u.JSON.TotalTokens.Valid() || !u.InputTokensDetails.JSON.CachedTokens.Valid() || !u.OutputTokensDetails.JSON.ReasoningTokens.Valid() { t.Fatal("missing required usage") }
			if tc.name == "missing_usage" {
				if u.InputTokensDetails.JSON.CacheWriteTokens.Valid() { t.Fatal("missing counter normalized to observed zero") }
				return
			}
			if !u.InputTokensDetails.JSON.CacheWriteTokens.Valid() { t.Fatal("missing cache write") }
			if tc.name == "refusal" {
				if string(out.Answers[0].Type) != "refusal" || u.TotalTokens != 12 { t.Fatal("refusal is not a successful decision or free call") }
				return
			}
			answer := out.Answers[0].AsChoice()
			if string(out.Answers[0].Type) != "choice" || answer.Name != "intent" || answer.Choice.AsString() != "PRODUCT_TASK" || len(answer.Probabilities) != 4 { t.Fatalf("unexpected choice: %s", out.RawJSON()) }
			if u.InputTokens != 120 || u.InputTokensDetails.CachedTokens != 10 || u.InputTokensDetails.CacheWriteTokens != 20 || u.OutputTokens != 6 || u.TotalTokens != 126 { t.Fatal("SDK usage mapping changed") }
		})
	}
}
