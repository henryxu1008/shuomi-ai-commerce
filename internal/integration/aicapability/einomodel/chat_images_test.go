package einomodel

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
)

func chatImageExecutionInput(t *testing.T) aicapability.TextInputIdentity {
	t.Helper()
	in := singleImageExecutionInput(t)
	in.AgentRunID = ""
	in.Operation = aicapability.OperationAIWorkbenchChatImages
	in.Profile.AdapterPolicyVersion = aicapability.ChatImageAdapterPolicy
	in.Profile.PromptVersion = aicapability.ChatImagePromptVersion
	in.Profile.OutputSchemaVersion = aicapability.ChatImageAnswerVersion
	in.Profile.MaximumInputBytes = aicapability.MaximumChatImageWire
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 3, 3))))
	second := b.Bytes()
	h := sha256.Sum256(second)
	in.Images = []aicapability.SingleImageInput{*in.Image, {
		SelectionDigest: strings.Repeat("b", 64), ContentSHA256: hex.EncodeToString(h[:]), MediaType: "image/png", ByteLength: len(second), Width: 3, Height: 3,
	}}
	in.ImageContents = [][]byte{in.ImageContent, second}
	in.Image, in.ImageContent = nil, nil
	return in
}

func budgetedChatImageExecution(t *testing.T, output int64) (aicapability.TextInputIdentity, aicapability.TextQuote) {
	t.Helper()
	in := chatImageExecutionInput(t)
	whole, err := aicapability.QuoteText(in)
	require.NoError(t, err)
	tokens := whole.MaximumTokens - in.Profile.MaximumCompletionTokens + output
	in.TaskBudget = aicapability.TextTaskBudget{Tokens: tokens, CostMicros: whole.MaximumCostMicros, ModelCalls: 1, Currency: in.Profile.Currency}
	in.Budget = aicapability.TextBudgetRequest{AllocationVersion: aicapability.ChatImageAllocationV1, TokensRemaining: tokens,
		CostMicrosRemaining: whole.MaximumCostMicros, PointsRemaining: 10_000_000, ModelCallsRemaining: 1}
	q, err := aicapability.QuoteText(in)
	require.NoError(t, err)
	require.Equal(t, output, q.EffectiveBudget.OutputTokens)
	return in, q
}

func TestIntakeProposalOwnedImagesUseExactPurpose(t *testing.T) {
	for _, kind := range []string{"ok", "invalid", "zero", "unknown", "rotated", "wrong-bytes", "strict", "bound", "no-text", "expansion", "expansion-no-text"} {
		t.Run(kind, func(t *testing.T) {
			in := chatImageExecutionInput(t)
			in.Operation = aicapability.OperationOwnProductIntake
			in.AgentRunID = "intake-run"
			in.Profile.BillingMode = aicapability.ModelUsageOnly
			p := &in.Profile
			p.ClientName = aicapability.ScopedCommandID("um-", "test", "org-1", "user-1", "owned")
			p.ConnectionID = aicapability.ScopedCommandID("uc-", "test", "org-1", "user-1", "owned")
			p.Currency, p.CostPricingVersion = "", ""
			p.InputMicrosPerMillion, p.OutputMicrosPerMillion, p.ImagePromptTokenEstimate = 0, 0, 0
			p.OfficialTariff = aicapability.OfficialModelTariff{}
			p.PromptVersion, p.OutputSchemaVersion = "chat-own-intake-evidence-v1", "own-product-intake-proposal-v1"
			expanded := kind == "expansion" || kind == "expansion-no-text"
			bound := kind == "bound" || kind == "no-text" || expanded
			if bound || kind == "strict" {
				p.PromptVersion, p.OutputSchemaVersion = "chat-own-intake-evidence-v2", "own-product-intake-proposal-v2"
				p.MaximumPromptTokens = 32000
			}
			if bound {
				p.OutputSchemaVersion = "own-product-intake-proposal-v2-sources-1"
				in.Prompt = `{"photos":["P1-abcdef123456"],"references":["R1-abcdef123456"],"text":{"N1-abcdef123456":"USD 2.00","A1-abcdef123456":"in stock"},"goal":"","style":""}`
				if expanded {
					p.OutputSchemaVersion = aicapability.IntakeProposalOutputExpansion
				}
				if kind == "no-text" || kind == "expansion-no-text" {
					in.Prompt = strings.Replace(in.Prompt, `"N1-abcdef123456":"USD 2.00","A1-abcdef123456":"in stock"`, "", 1)
				}
			}
			q, e := aicapability.QuoteText(in)
			require.NoError(t, e)
			require.True(t, ValidRouteProfile(*p, in.Operation))
			if kind == "bound" {
				again, err := aicapability.QuoteText(in)
				require.NoError(t, err)
				require.Equal(t, q, again)
				legacy := in
				legacy.Profile.OutputSchemaVersion = aicapability.IntakeProposalOutputV2
				oldQuote, err := aicapability.QuoteText(legacy)
				require.NoError(t, err)
				require.NotEqual(t, q.InputHash, oldQuote.InputHash)
				require.Greater(t, q.MaximumTokens, oldQuote.MaximumTokens)
				capped := in
				capped.Profile.MaximumPromptTokens = oldQuote.MaximumTokens - p.MaximumCompletionTokens
				_, err = aicapability.QuoteText(capped)
				require.Error(t, err)
				for _, malformed := range []string{"N1-deadbeef1234", "R1-abcdef123456", "goal"} {
					modified := in
					modified.Prompt = strings.Replace(in.Prompt, "N1-abcdef123456", malformed, 1)
					_, err = aicapability.QuoteText(modified)
					require.Error(t, err)
				}
			}
			for _, wrong := range []aicapability.Operation{aicapability.OperationAIWorkbenchChatImages, aicapability.OperationProductImagePlanning, aicapability.OperationAIWorkbenchChatPlan} {
				require.False(t, ValidRouteProfile(*p, wrong))
			}
			invalid := in
			invalid.Profile.PromptVersion = aicapability.ChatImagePromptVersion
			_, err := aicapability.QuoteText(invalid)
			require.Error(t, err)
			invalid = in
			invalid.Images = nil
			invalid.ImageContents = nil
			_, err = aicapability.QuoteText(invalid)
			require.Error(t, err)
			current := *p
			ledger := &recordingLedger{}
			sends := 0
			executor := Executor{Ledger: ledger, Admission: NewBoundedAdmission(), Resolve: func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error) {
				return QualifiedRoute{Profile: current, Endpoint: TitlePilotOpenAIEndpoint, APIKey: "synthetic"}, nil
			},
				Authorize: func(context.Context, aicapability.TextInputIdentity) error { return nil },
				AuthorizeInvocation: func(_ context.Context, r aicapability.InvocationRecord) error {
					require.Equal(t, in.Operation, r.Operation)
					if kind == "rotated" {
						current.CredentialVersion = "rotated"
					}
					return nil
				},
				BaseTransport: managedFixtureTransport(func(req *http.Request) (*http.Response, error) {
					sends++
					raw, _ := io.ReadAll(req.Body)
					if bound || kind == "strict" {
						require.Contains(t, string(raw), `"strict":true`)
						schema, err := in.IntakeResponseSchema()
						require.NoError(t, err)
						cfg := GuardConfig{ModelID: p.ModelID, MaximumOutputTokens: int(p.MaximumCompletionTokens), UsageOnly: true, chatImages: &chatImageRequest{Operation: in.Operation, Images: in.Images, System: in.System, Prompt: in.Prompt, proposalSchema: schema}}
						require.True(t, validOpenAIImageWire(raw, cfg))
						if bound {
							require.Contains(t, string(raw), `"enum":["P1-abcdef123456","R1-abcdef123456"]`)
							require.Contains(t, string(raw), `"enum":["P1-abcdef123456"]`)
							if expanded {
								if kind == "expansion" {
									require.Contains(t, string(raw), `"styleText":{"$ref":"#/$defs/sourceText"}`)
								} else {
									require.Contains(t, string(raw), `"expansion":{"type":"null"}`)
								}
							}
							if kind == "bound" || kind == "expansion" {
								require.Contains(t, string(raw), `"enum":["","A1-abcdef123456","N1-abcdef123456"]`)
								require.Contains(t, string(raw), `"enum":["A1-abcdef123456","N1-abcdef123456"]`)
							} else {
								require.Contains(t, string(raw), `"price":{"type":"null"}`)
								require.Contains(t, string(raw), `"stock":{"type":"null"}`)
								require.Contains(t, string(raw), `"enum":[""]`)
							}
							bad := bytes.Replace(raw, []byte(`"enum":["P1-abcdef123456"]`), []byte(`"enum":["R1-abcdef123456"]`), 1)
							require.False(t, validOpenAIImageWire(bad, cfg))
						}
						for _, modified := range []string{`"strict":false`, `"strict":true,"strict":true`, `"strict":true,"bogus":false`} {
							require.False(t, validOpenAIImageWire(bytes.Replace(raw, []byte(`"strict":true`), []byte(modified), 1), cfg))
						}
						cfg.chatImages.proposalSchema = ""
						require.False(t, validOpenAIImageWire(raw, cfg))
					} else {
						require.NotContains(t, string(raw), "response_format")
					}
					first := bytes.Index(raw, []byte(base64.StdEncoding.EncodeToString(in.ImageContents[0])))
					second := bytes.Index(raw, []byte(base64.StdEncoding.EncodeToString(in.ImageContents[1])))
					require.GreaterOrEqual(t, first, 0)
					require.Greater(t, second, first)
					resp := `{"id":"fake","model":"` + p.ModelID + `","choices":[{"index":0,"message":{"role":"assistant","content":"READY"},"finish_reason":"stop"}],"usage":`
					switch kind {
					case "unknown":
						resp += "null}"
					case "zero":
						resp += `{"prompt_tokens":0,"completion_tokens":0,"total_tokens":0,"prompt_tokens_details":{"cached_tokens":0}}}`
					default:
						resp += `{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15,"prompt_tokens_details":{"cached_tokens":0}}}`
					}
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(resp))}, nil
				})}
			if kind == "wrong-bytes" {
				in.ImageContents[0] = in.ImageContents[1]
			}
			_, err = executor.GenerateWithGate(context.Background(), in, q, func(string) error {
				if kind == "invalid" {
					return ErrInvalid
				}
				return nil
			}, func(context.Context) (func(), error) { return nil, nil })
			require.False(t, ledger.reserved)
			if kind == "wrong-bytes" || kind == "rotated" {
				require.ErrorIs(t, err, ErrNotDispatched)
				require.Zero(t, sends)
				return
			}
			require.Equal(t, 1, sends)
			last := ledger.records[len(ledger.records)-1]
			require.False(t, last.EstimatedCostKnown)
			if kind == "unknown" {
				require.ErrorIs(t, err, ErrOutcomeUnknown)
				require.False(t, last.UsageKnown)
				return
			}
			if kind == "invalid" {
				require.ErrorIs(t, err, ErrObservedInvalidSettled)
				require.Equal(t, aicapability.InvocationUsageObservedFailed, last.Outcome)
			} else {
				require.NoError(t, err)
			}
			require.True(t, last.UsageKnown)
			if kind == "zero" {
				require.Zero(t, last.TotalTokens)
			} else {
				require.Equal(t, 15, last.TotalTokens)
			}
		})
	}
}

func TestChatImagesExecutorSendsBothInOrderOnce(t *testing.T) {
	const output = int64(8)
	in, q := budgetedChatImageExecution(t, output)
	ledger := &recordingLedger{}
	sends := 0
	e := singleImageExecutor(in, ledger, imageFixtureTransport(func(r *http.Request) (*http.Response, error) {
		sends++
		var wire struct {
			MaximumOutput int64 `json:"max_completion_tokens"`
			Messages      []struct{ Content json.RawMessage }
		}
		body, readErr := io.ReadAll(r.Body)
		require.NoError(t, readErr)
		require.NoError(t, json.Unmarshal(body, &wire))
		require.Len(t, wire.Messages, 2)
		require.Equal(t, output, wire.MaximumOutput)
		var parts []struct {
			Text     string
			ImageURL *struct{ URL, Detail string } `json:"image_url"`
		}
		require.NoError(t, json.Unmarshal(wire.Messages[1].Content, &parts))
		require.Len(t, parts, 3)
		require.Equal(t, in.Prompt, parts[0].Text)
		for idx, picture := range in.ImageContents {
			require.Equal(t, "high", parts[idx+1].ImageURL.Detail)
			require.Equal(t, "data:image/png;base64,"+base64.StdEncoding.EncodeToString(picture), parts[idx+1].ImageURL.URL)
		}
		return singleImageResponse(), nil
	}))
	resolve := e.Resolve
	purposePoints := q.EffectiveBudget.MaximumMicropoints - 1
	require.Positive(t, purposePoints)
	e.Resolve = func(ctx context.Context, input aicapability.TextInputIdentity) (QualifiedRoute, error) {
		route, err := resolve(ctx, input)
		route.TextPurposeSpendLimits = aicapability.TextPurposeSpendLimits{MaximumCostMicros: q.MaximumCostMicros, MaximumMicropoints: purposePoints}
		return route, err
	}
	_, err := e.Generate(context.Background(), in, q, nil)
	require.ErrorIs(t, err, ErrNotDispatched)
	require.Empty(t, ledger.records)
	require.Zero(t, sends)
	purposePoints = q.EffectiveBudget.MaximumMicropoints
	changed := in
	changed.ImageContents = [][]byte{in.ImageContents[1], in.ImageContents[0]}
	_, err = e.Generate(context.Background(), changed, q, nil)
	require.ErrorIs(t, err, ErrNotDispatched)
	require.Empty(t, ledger.records)
	require.Zero(t, sends)

	_, err = e.Generate(context.Background(), in, q, nil)
	require.NoError(t, err)
	require.Equal(t, 1, sends)
	require.Len(t, ledger.records, 2)
	require.Equal(t, aicapability.OperationAIWorkbenchChatImages, ledger.records[0].Operation)
	require.EqualValues(t, 30, ledger.records[1].BillableUsage.InputText)
	_, err = e.Generate(context.Background(), in, q, nil)
	require.ErrorIs(t, err, ErrOutcomeUnknown)
	require.Equal(t, 1, sends)
}

func TestChatImagesExecutorRechecksDeploymentSpendAfterWorkbenchPermit(t *testing.T) {
	in, quote := budgetedChatImageExecution(t, 8)
	ledger := &recordingLedger{}
	sends := 0
	executor := singleImageExecutor(in, ledger, imageFixtureTransport(func(*http.Request) (*http.Response, error) {
		sends++
		return singleImageResponse(), nil
	}))
	points := quote.EffectiveBudget.MaximumMicropoints
	resolve := executor.Resolve
	executor.Resolve = func(ctx context.Context, input aicapability.TextInputIdentity) (QualifiedRoute, error) {
		route, err := resolve(ctx, input)
		require.Empty(t, route.CredentialOwner)
		route.TextPurposeSpendLimits = aicapability.TextPurposeSpendLimits{MaximumCostMicros: quote.MaximumCostMicros, MaximumMicropoints: points}
		return route, err
	}
	_, err := executor.GenerateWithGate(context.Background(), in, quote, nil, func(context.Context) (func(), error) {
		points--
		return nil, nil
	})
	require.ErrorIs(t, err, ErrNoDispatchReleased)
	require.Zero(t, sends)
	require.Len(t, ledger.records, 2)
	require.True(t, ledger.records[1].NotSent())
}

func TestProductImagePlanningKeepsSevenReferencesAndOwnPurpose(t *testing.T) {
	in := chatImageExecutionInput(t)
	in.Operation = aicapability.OperationProductImagePlanning
	in.Profile.BillingMode = aicapability.ModelPlatformPoints
	in.BusinessTaskID = "0aa2f89e-1261-4db0-9221-c522a4893dc0"
	in.Profile.PromptVersion = aicapability.ProductImagePlanningPromptVersion
	in.Profile.OutputSchemaVersion = aicapability.ProductImagePlanningSchemaVersion
	in.Profile.MaximumPromptTokens = 48000
	in.Profile.Currency = "CNY"
	in.Profile.InputMicrosPerMillion, in.Profile.OutputMicrosPerMillion, _ = in.Profile.OfficialTariff.NativeCNYTextRates()
	require.True(t, in.Profile.CNYRatesCoverUSDTariff())
	for index := 2; index < 7; index++ {
		var b bytes.Buffer
		side := index + 2
		require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, side, side))))
		data := b.Bytes()
		h := sha256.Sum256(data)
		in.Images = append(in.Images, aicapability.SingleImageInput{
			SelectionDigest: hex.EncodeToString(h[:]), ContentSHA256: hex.EncodeToString(h[:]),
			MediaType: "image/png", ByteLength: len(data), Width: side, Height: side,
		})
		in.ImageContents = append(in.ImageContents, data)
	}
	in.TaskBudget = aicapability.TextTaskBudget{Tokens: 48_500, CostMicros: 5_000_000, ModelCalls: 1, Currency: in.Profile.Currency}
	in.Budget = aicapability.TextBudgetRequest{AllocationVersion: aicapability.ProductImagePlanningAllocationV1,
		TokensRemaining: in.TaskBudget.Tokens, CostMicrosRemaining: in.TaskBudget.CostMicros, PointsRemaining: 10_000_000, ModelCallsRemaining: 1}
	q, err := aicapability.QuoteText(in)
	require.NoError(t, err)
	ledger := &recordingLedger{}
	sends := 0
	executor := singleImageExecutor(in, ledger, imageFixtureTransport(func(r *http.Request) (*http.Response, error) {
		sends++
		var wire struct {
			Messages []struct{ Content json.RawMessage }
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&wire))
		require.Len(t, wire.Messages, 2)
		var parts []struct {
			ImageURL struct{ URL string } `json:"image_url"`
		}
		require.NoError(t, json.Unmarshal(wire.Messages[1].Content, &parts))
		require.Len(t, parts, 8)
		for index, raw := range in.ImageContents {
			require.Equal(t, "data:image/png;base64,"+base64.StdEncoding.EncodeToString(raw), parts[index+1].ImageURL.URL)
		}
		return singleImageResponse(), nil
	}))
	resolve := executor.Resolve
	executor.Resolve = func(ctx context.Context, input aicapability.TextInputIdentity) (QualifiedRoute, error) {
		route, err := resolve(ctx, input)
		route.CredentialOwner = credential.PlatformOwner
		route.TextPurposeSpendLimits = aicapability.TextPurposeSpendLimits{
			MaximumCostMicros: q.MaximumCostMicros, MaximumMicropoints: q.EffectiveBudget.MaximumMicropoints}
		return route, err
	}
	underpriced := in
	underpriced.Profile.InputMicrosPerMillion--
	_, err = aicapability.QuoteText(underpriced)
	require.ErrorIs(t, err, aicapability.ErrTextEnvelope)
	changed := in
	changed.Images = append([]aicapability.SingleImageInput(nil), in.Images...)
	changed.Images[5], changed.Images[6] = changed.Images[6], changed.Images[5]
	validate := func(string) error { return nil }
	beforeReserve := func(context.Context) error { return nil }
	beforeSend := func(context.Context) (func(), error) { return func() {}, nil }
	_, err = executor.GenerateWithGates(context.Background(), changed, q, validate, beforeReserve, beforeSend)
	require.ErrorIs(t, err, ErrNotDispatched)
	_, err = executor.Generate(context.Background(), in, q, validate)
	require.ErrorIs(t, err, ErrNotDispatched)
	_, err = executor.GenerateWithGates(context.Background(), in, q, validate, nil, beforeSend)
	require.ErrorIs(t, err, ErrNotDispatched)
	_, err = executor.GenerateWithGates(context.Background(), in, q, validate, beforeReserve, nil)
	require.ErrorIs(t, err, ErrNotDispatched)
	require.Zero(t, sends)
	require.Empty(t, ledger.records)
	_, err = executor.GenerateWithGates(context.Background(), in, q, validate, beforeReserve, beforeSend)
	require.NoError(t, err)
	require.Equal(t, 1, sends)
	require.Len(t, ledger.records, 2)
	require.Equal(t, aicapability.OperationProductImagePlanning, ledger.records[0].Operation)
	require.Equal(t, in.BusinessTaskID, ledger.records[0].BusinessTaskID)

	chat := in
	chat.Operation = aicapability.OperationAIWorkbenchChatImages
	chat.BusinessTaskID = ""
	_, err = aicapability.QuoteText(chat)
	require.Error(t, err)
}
