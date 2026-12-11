package einomodel

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
)

func TestGRSaiProductObservationUsesFinalBoundWireOnlyOnce(t *testing.T) {
	in := chatImageExecutionInput(t)
	in.Operation = aicapability.OperationProductImagePlanning
	in.Prompt = "{\"sourceIds\":[\"one\",\"two\"],\"fields\":{\"rack\":[\"empty\",\"loaded\"]}}"
	cfg := GuardConfig{Adapter: AdapterGRSaiGenerateContent, ProviderID: "grsai", AdapterPolicyVersion: GRSaiProductVisionPolicy,
		Endpoint: grsaiProductVisionEndpoint, ModelID: GRSaiProductVisionModel, MaximumOutputTokens: 2048,
		MaximumRequestBytes: aicapability.MaximumChatImageWire, MaximumResponseBytes: 32 << 10, Timeout: 15 * time.Second,
		BillingUsageVersion: aicapability.ReferenceTextTotalsV1,
		chatImages:          &chatImageRequest{Operation: in.Operation, Images: in.Images, System: in.System, Prompt: in.Prompt}}
	calls := 0
	transport := googleTestTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, "Bearer fixture-credential", req.Header.Get("Authorization"))
		require.Empty(t, req.Header.Get("x-goog-api-key"))
		require.Equal(t, "https://grsaiapi.com/v1beta/models/gemini-3.8-flash:generateContent", req.URL.String())
		raw, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		require.True(t, validGRSaiProductVisionWire(raw, cfg))
		require.Contains(t, string(raw), "data:image/png;base64,")
		require.NotContains(t, string(raw), "\"expected\"")
		var wire any
		require.NoError(t, json.Unmarshal(raw, &wire))
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader("{\"responseId\":\"fixture-id\",\"modelVersion\":\"gemini-3.8-flash\"," +
				"\"candidates\":[{\"finishReason\":\"STOP\",\"content\":{\"parts\":[{\"text\":\"{}\"}]}}]," +
				"\"usageMetadata\":{\"promptTokenCount\":300,\"candidatesTokenCount\":10,\"totalTokenCount\":313}}"))}, nil
	})
	guard, err := NewGuardedClient(cfg, transport, func(context.Context) error { return nil })
	require.NoError(t, err)
	component, err := NewComponent(t.Context(), ComponentConfig{Adapter: cfg.Adapter, ProviderID: cfg.ProviderID,
		AdapterPolicyVersion: cfg.AdapterPolicyVersion, Endpoint: cfg.Endpoint, ModelID: cfg.ModelID, APIKey: "fixture-credential",
		MaximumOutputTokens: cfg.MaximumOutputTokens}, guard)
	require.NoError(t, err)
	out, err := generateChatImages(t.Context(), component, in, guard)
	require.NoError(t, err)
	require.Equal(t, "fixture-id", out.ProviderRequestID)
	require.Equal(t, 13, out.Usage.CompletionTokens)
	_, err = generateChatImages(t.Context(), component, in, guard)
	require.Error(t, err)
	require.Equal(t, 1, calls)
}

func TestGRSaiPublicProductPlanUsesFinalBoundWireOnlyOnce(t *testing.T) {
	in := chatImageExecutionInput(t)
	in.Operation = aicapability.OperationProductImagePlanning
	in.Prompt = `{"basis":{"originals":[{"id":"one"},{"id":"two"}],"goals":[{"id":"detail"}]}}`
	cfg := GuardConfig{Adapter: AdapterGRSaiGenerateContent, ProviderID: "grsai", AdapterPolicyVersion: aicapability.GRSaiPublicProductImageAdapterPolicy,
		Endpoint: grsaiProductVisionEndpoint, ModelID: GRSaiProductVisionModel, MaximumOutputTokens: 2048,
		MaximumRequestBytes: aicapability.MaximumChatImageWire, MaximumResponseBytes: 32 << 10, Timeout: 15 * time.Second,
		BillingUsageVersion: aicapability.ReferenceTextTotalsV1,
		chatImages:          &chatImageRequest{Operation: in.Operation, Images: in.Images, System: in.System, Prompt: in.Prompt}}
	calls := 0
	transport := googleTestTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		require.Equal(t, "Bearer fixture-credential", req.Header.Get("Authorization"))
		require.Empty(t, req.Header.Get("x-goog-api-key"))
		require.Equal(t, "https://grsaiapi.com/v1beta/models/gemini-3.8-flash:generateContent", req.URL.String())
		raw, err := io.ReadAll(req.Body)
		require.NoError(t, err)
		require.True(t, validGRSaiProductVisionWire(raw, cfg))
		require.Contains(t, string(raw), "data:image/png;base64,")
		require.Contains(t, string(raw), aicapability.ProductImageEvidenceSchemaVersion)
		var wire any
		require.NoError(t, json.Unmarshal(raw, &wire))
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader("{\"responseId\":\"fixture-id\",\"modelVersion\":\"gemini-3.8-flash\"," +
				"\"candidates\":[{\"finishReason\":\"STOP\",\"content\":{\"parts\":[{\"text\":\"{}\"}]}}]," +
				"\"usageMetadata\":{\"promptTokenCount\":300,\"candidatesTokenCount\":10,\"totalTokenCount\":313}}"))}, nil
	})
	guard, err := NewGuardedClient(cfg, transport, func(context.Context) error { return nil })
	require.NoError(t, err)
	component, err := NewComponent(t.Context(), ComponentConfig{Adapter: cfg.Adapter, ProviderID: cfg.ProviderID,
		AdapterPolicyVersion: cfg.AdapterPolicyVersion, Endpoint: cfg.Endpoint, ModelID: cfg.ModelID, APIKey: "fixture-credential",
		MaximumOutputTokens: cfg.MaximumOutputTokens}, guard)
	require.NoError(t, err)
	out, err := generateChatImages(t.Context(), component, in, guard)
	require.NoError(t, err)
	require.Equal(t, "fixture-id", out.ProviderRequestID)
	require.Equal(t, 13, out.Usage.CompletionTokens)
	_, err = generateChatImages(t.Context(), component, in, guard)
	require.Error(t, err)
	require.Equal(t, 1, calls)
}

func TestGRSaiProductObservationRejectsUnqualifiedRoute(t *testing.T) {
	in := chatImageExecutionInput(t)
	cfg := GuardConfig{Adapter: AdapterGRSaiGenerateContent, ProviderID: "grsai", AdapterPolicyVersion: GRSaiProductVisionPolicy,
		Endpoint: "https://example.invalid", ModelID: GRSaiProductVisionModel, MaximumOutputTokens: 2048,
		MaximumRequestBytes: aicapability.MaximumChatImageWire, MaximumResponseBytes: 32 << 10,
		Timeout: 15 * time.Second, BillingUsageVersion: aicapability.ReferenceTextTotalsV1,
		chatImages: &chatImageRequest{Operation: aicapability.OperationProductImagePlanning, Images: in.Images, System: in.System, Prompt: in.Prompt}}
	_, err := NewGuardedClient(cfg, nil, func(context.Context) error { return nil })
	require.ErrorIs(t, err, ErrInvalid)
}

type grsaiTrialLedger struct {
	recordingLedger
	approved        string
	loseTerminalACK bool
}

func (l *grsaiTrialLedger) RecordInvocation(ctx context.Context, record aicapability.InvocationRecord) error {
	err := l.recordingLedger.RecordInvocation(ctx, record)
	if err == nil && l.loseTerminalACK && record.Outcome == aicapability.InvocationSucceeded {
		l.loseTerminalACK = false
		return io.ErrUnexpectedEOF
	}
	return err
}

func (l *grsaiTrialLedger) AuthorizeEstimatedTextSend(_ context.Context, fact aicapability.InvocationRecord) error {
	if l.reserved && fact.InputHash == l.approved && fact.TextEstimate.AllowsInvocation(fact) {
		return nil
	}
	return ErrNotDispatched
}

func TestGRSaiTrialExecutorDistinguishesKnownNoSendFromUnknownAndCharged(t *testing.T) {
	for _, tc := range []struct {
		imageCount, promptTokens int
		reject, insufficient     bool
		public                   bool
	}{
		{imageCount: 0, reject: true},
		{imageCount: 1, promptTokens: 1200},
		{imageCount: 2, promptTokens: 2400},
		{imageCount: 3, promptTokens: 3500},
		{imageCount: 1, insufficient: true},
		{imageCount: 5, promptTokens: 6000},
		{imageCount: 6, promptTokens: 6000, public: true},
		{imageCount: 6, promptTokens: -2, public: true},
		{imageCount: 7, promptTokens: -2},
		{imageCount: 7, promptTokens: -1},
		{imageCount: 7, promptTokens: 8069},
		{imageCount: 7, promptTokens: 25000},
		{imageCount: 8, reject: true},
	} {
		t.Run(fmt.Sprintf("%d originals; %d prompt tokens", tc.imageCount, tc.promptTokens), func(t *testing.T) {
			promptTokens := tc.promptTokens
			in := chatImageExecutionInput(t)
			in.Operation, in.BusinessTaskID = aicapability.OperationProductImagePlanning, "trial-task"
			in.TaskBinding = strings.Repeat("a", 64)
			images, contents := in.Images, in.ImageContents
			in.Images, in.ImageContents = nil, nil
			sourceIDs := make([]string, 0, tc.imageCount)
			for i := range tc.imageCount {
				sourceIDs = append(sourceIDs, fmt.Sprintf("original-%d", i+1))
				in.Images = append(in.Images, images[i%len(images)])
				in.ImageContents = append(in.ImageContents, contents[i%len(contents)])
			}
			prompt, err := json.Marshal(grsaiObservationVocabulary{
				SourceIDs: sourceIDs, Fields: map[string][]string{"rack": {"empty", "loaded"}},
			})
			require.NoError(t, err)
			in.Prompt = string(prompt)
			p := testTextProfile(aicapability.GRSaiProductVisionEndpoint)
			p.ProviderID, p.ModelID, p.AdapterKind, p.AdapterPolicyVersion = "grsai", aicapability.GRSaiProductVisionModel,
				aicapability.GRSaiProductVisionAdapter, aicapability.GRSaiProductVisionPolicy
			p.PromptVersion, p.OutputSchemaVersion = aicapability.ProductImageObservationPrompt, aicapability.ProductImageObservationSchema
			p.UsageMappingVersion, p.BillingMode = aicapability.ReferenceTextTotalsV1, aicapability.ModelPlatformPoints
			p.MaximumPromptTokens, p.MaximumCompletionTokens = 16384, 2048
			p.MaximumInputBytes, p.MaximumOutputBytes = aicapability.MaximumChatImageWire, 32<<10
			p.Currency, p.InputMicrosPerMillion, p.OutputMicrosPerMillion = "CNY", 600000, 3500000
			p.OfficialTariff = aicapability.OfficialModelTariff{UnitVersion: aicapability.AIPointMicrounitV1,
				PriceVersion: "trial-test-price", FXVersion: "identity", Currency: "CNY", CNYMicrosPerCurrencyUnit: 1_000_000,
				Model: p.ModelID, Channel: "grsai-gemini-product-vision-trial", UsageVersion: aicapability.ReferenceTextTotalsV1,
				Rates: aicapability.OfficialModelRates{InputText: p.InputMicrosPerMillion, OutputText: p.OutputMicrosPerMillion}}
			in.Profile = p
			capacity := aicapability.ProductImageTrialCapacity(p, in.OrganizationID, in.BusinessTaskID, time.Now().Add(time.Minute).Unix())
			in.TaskBudget = aicapability.TextTaskBudget{Tokens: 20000, CostMicros: 50000, ModelCalls: 1, Currency: "CNY"}
			in.Budget = aicapability.TextBudgetRequest{AllocationVersion: aicapability.ProductImageTrialAllocationV1, Capacity: capacity,
				TokensRemaining: 20000, CostMicrosRemaining: 50000, PointsRemaining: 5_000_000, ModelCallsRemaining: 1}
			if tc.public {
				originals := make([]map[string]string, 0, len(sourceIDs))
				for _, id := range sourceIDs {
					originals = append(originals, map[string]string{"id": id})
				}
				raw, err := json.Marshal(map[string]any{"basis": map[string]any{
					"originals": originals, "goals": []map[string]string{{"id": "lifestyle"}},
				}})
				require.NoError(t, err)
				in.Prompt = string(raw)
				p.AdapterPolicyVersion, p.PromptVersion, p.OutputSchemaVersion = aicapability.GRSaiPublicProductImageAdapterPolicy,
					aicapability.GRSaiPublicProductImagePromptVersion, aicapability.ProductImageEvidenceSchemaVersion
				p.OfficialTariff.Channel, p.CostPricingVersion = aicapability.GRSaiPublicProductImagePriceChannel, p.OfficialTariff.PriceVersion
				in.Profile = p
				policy := aicapability.TextEstimatePolicy{Version: "fixture", Scope: aicapability.GRSaiPublicProductImageRiskScope,
					HoldMicropoints: 1_000_000, InputMarginBPS: 10_000, InputUsageMatchesCapacity: true}
				capacity = aicapability.GRSaiPublicProductImageCapacity(p, policy, capacity.ValidUntil)
				in.Budget.Capacity, in.Budget.AllocationVersion = capacity, aicapability.GRSaiPublicProductImageAllocationV1
			}
			quote, err := aicapability.QuoteText(in)
			if tc.reject {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, int64(18432), quote.MaximumTokens)
			in.EstimateApproval = quote.ApprovalDigest
			ledger := &grsaiTrialLedger{approved: quote.InputHash, loseTerminalACK: promptTokens == 8069}
			if tc.insufficient {
				ledger.reserveErr = aicapability.NewError(aicapability.ErrorOrganizationPointBalance, "reserve_model_points", nil)
			}
			sends, validations := 0, 0
			executor := Executor{Ledger: ledger, Admission: NewBoundedAdmission(), Authorize: func(context.Context, aicapability.TextInputIdentity) error { return nil },
				Resolve: func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error) {
					return QualifiedRoute{Profile: p, Endpoint: aicapability.GRSaiProductVisionEndpoint, APIKey: "fixture-key", CredentialOwner: credential.PlatformOwner,
						TextCapacity: capacity, TextPurposeSpendLimits: aicapability.TextPurposeSpendLimits{MaximumCostMicros: 50000, MaximumMicropoints: 5_000_000}}, nil
				},
				BaseTransport: googleTestTransport(func(req *http.Request) (*http.Response, error) {
					sends++
					raw, err := io.ReadAll(req.Body)
					require.NoError(t, err)
					require.True(t, validGRSaiProductVisionWire(raw, GuardConfig{
						MaximumOutputTokens: 2048, AdapterPolicyVersion: p.AdapterPolicyVersion,
						chatImages: &chatImageRequest{Operation: in.Operation, Images: in.Images, System: in.System, Prompt: in.Prompt},
					}))
					switch promptTokens {
					case -1:
						return nil, errRegisteredAddressBlocked
					case -2:
						return nil, io.ErrUnexpectedEOF
					}
					response := fmt.Sprintf("{\"responseId\":\"fixture-id\",\"modelVersion\":\"gemini-3.8-flash\",\"candidates\":[{\"finishReason\":\"STOP\",\"content\":{\"parts\":[{\"text\":\"{}\"}]}}],\"usageMetadata\":{\"promptTokenCount\":%d,\"candidatesTokenCount\":215,\"totalTokenCount\":%d}}", promptTokens, promptTokens+215)
					return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(response))}, nil
				})}
			_, err = executor.GenerateWithGates(t.Context(), in, quote,
				func(string) error { validations++; return nil },
				func(context.Context) error { return nil }, func(context.Context) (func(), error) { return nil, nil })
			if tc.insufficient {
				require.ErrorIs(t, err, ErrNoDispatchReleased)
				require.Zero(t, sends)
				require.Zero(t, validations)
				require.Len(t, ledger.records, 2)
				final := ledger.records[1]
				require.True(t, final.NotSent())
				require.Equal(t, aicapability.ErrorOrganizationPointBalance, final.ErrorCategory)
				return
			}
			require.Equal(t, 1, sends, "executor error: %v", err)
			if promptTokens == -2 {
				require.ErrorIs(t, err, ErrOutcomeUnknown)
				require.Len(t, ledger.records, 1)
				require.Zero(t, validations)
				return
			}
			if promptTokens == 8069 {
				require.Len(t, ledger.records, 3)
				require.Equal(t, ledger.records[1], ledger.records[2], "no second model call after terminal ACK loss")
			} else {
				require.Len(t, ledger.records, 2)
			}
			require.Equal(t, ledger.records[0].InvocationID, ledger.records[1].InvocationID)
			got := ledger.records[1]
			if promptTokens == -1 {
				require.ErrorIs(t, err, ErrNoDispatchReleased)
				require.True(t, got.NotSent())
				require.True(t, got.UsageKnown)
				require.Empty(t, got.ProviderRequestID)
				require.Zero(t, validations)
				return
			}
			require.Equal(t, promptTokens, got.PromptTokens)
			require.Equal(t, "fixture-id", got.ProviderRequestID)
			if promptTokens > 16384 {
				require.Error(t, err)
				require.Equal(t, 0, validations)
				require.Equal(t, aicapability.InvocationUsageObservedFailed, got.Outcome)
				require.Equal(t, aicapability.TextEstimatedUsageExceededCode, got.ErrorCode)
			} else {
				require.NoError(t, err)
				require.Equal(t, 1, validations)
				require.Equal(t, aicapability.InvocationSucceeded, got.Outcome)
			}
		})
	}
}

type grsaiPlanningWriteLedger struct {
	recordingLedger
	attempts []aicapability.InvocationRecord
}

func (l *grsaiPlanningWriteLedger) RecordInvocation(ctx context.Context, record aicapability.InvocationRecord) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	l.attempts = append(l.attempts, record)
	if len(l.attempts) == 1 {
		return io.ErrUnexpectedEOF
	}
	return nil
}

func TestGRSaiPlanningReplaysOnlyTheObservedTerminalWrite(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	fact := aicapability.InvocationRecord{InvocationID: "original-call", Operation: aicapability.OperationProductImagePlanning,
		Outcome: aicapability.InvocationSucceeded, UsageKnown: true, FinishedAt: time.Now().UTC(), ProviderRequestID: "original-receipt",
		TextEstimate: aicapability.TextEstimate{AllocationVersion: aicapability.ProductImageTrialAllocationV1}}
	ledger := &grsaiPlanningWriteLedger{}
	e := Executor{Ledger: ledger}
	require.NoError(t, e.terminal(ctx, fact))
	require.Equal(t, []aicapability.InvocationRecord{fact, fact}, ledger.attempts)

	ledger = &grsaiPlanningWriteLedger{}
	e.Ledger = ledger
	fact.UsageKnown = false
	require.ErrorIs(t, e.terminal(ctx, fact), io.ErrUnexpectedEOF)
	require.Equal(t, []aicapability.InvocationRecord{fact}, ledger.attempts)
}
