//go:build integration

package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/testing/httpfixture"
	"github.com/stretchr/testify/require"
)

func runPlatformBailianPlainChatVerification(t *testing.T, f responsesFixture, module modelRoutePricingModule,
	viewer authidentity.AuthenticatedIdentity, ledger *aistore.GormInvocationRecorder,
	hit func(authidentity.AuthenticatedIdentity, string, string, string, any) *httptest.ResponseRecorder) {
	t.Helper()
	ctx := t.Context()
	const firstBase = "https://bailian-plain-lab.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"
	const boundBase = "https://bailian-bound-lab.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"
	const firstKey = "isolated-bailian-key-a"
	const boundKey = "isolated-bailian-key-b"
	create := func(name, base, key string) credential.ManagedConnection {
		c, err := f.management.CreateRegistration(ctx, credential.PlatformOwner, "fixture-operator", uuid.NewString(), credential.RegistrationInput{
			Template: credential.BailianResponsesTemplate, Name: name, BaseURL: base, APIKey: key})
		require.NoError(t, err)
		return c.Connection
	}
	first, bound := create("百炼北京验收账号", firstBase, firstKey), create("百炼独立预算验收账号", boundBase, boundKey)
	const good = "fixture-bailian-registered-a"
	const wrong = "fixture-bailian-registered-wrong"
	const held = "fixture-bailian-registered-hold"
	const over = "fixture-bailian-registered-over"
	const overNext = "fixture-bailian-registered-over-next"
	const missing = "fixture-bailian-registered-missing-usage"
	const missingBase = "https://bailian-meter-lab.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"
	const missingKey = "isolated-bailian-key-c"
	meter := create("百炼用量缺失验收账号", missingBase, missingKey)
	targets := []struct {
		model   string
		account credential.ManagedConnection
	}{{good, first}, {wrong, first}, {held, first}, {over, bound}, {overNext, bound}, {missing, meter}}
	const docs = "https://help.aliyun.com/zh/model-studio/model-pricing"
	revisions := map[string]string{}
	now := time.Now().UTC()
	pi := d.PlatformPricesInput{ExpectedRevision: d.NoRevision}
	for _, target := range targets {
		c := target.account
		prev := revisions[c.ConnectionID]
		if prev == "" {
			prev = d.NoRevision
		}
		r, err := f.platform.PublishModel(ctx, "fixture-operator", uuid.NewString(), qualified.PlatformPublishInput{
			ExpectedRevision: prev, Channel: d.PlatformChannel{ConnectionID: c.ConnectionID}, ExpectedConnectionRevision: c.Revision,
			ModelAction: "register", CapabilityProfile: credential.BailianResponsesTemplate,
			TextModel: &d.PlatformTextModelInput{Model: target.model, Organizations: []string{}},
		}, func(context.Context) bool { return true })
		require.NoError(t, err)
		revisions[c.ConnectionID] = r.ID
		pi.Prices = append(pi.Prices, d.PublishedModelPrice{ID: "test-" + target.model, Model: target.model,
			PlatformConnectionID: c.ConnectionID, Provider: "qwen", Channel: aicapability.BailianPlainChatVerificationPriceChannel,
			Region: credential.BailianResponsesRegion, ServiceType: "ordinary-chat-verification", Currency: "CNY", UsageVersion: aicapability.ReferenceTextTotalsV1,
			Rates: aicapability.OfficialModelRates{InputText: 1_000_000, OutputText: 2_000_000}, SourceURL: docs, VerifiedAt: now, EffectiveFrom: now.Add(-time.Minute), EffectiveUntil: now.Add(time.Hour)})
	}
	r, err := f.prices.Publish(ctx, "fixture-pricer", uuid.NewString(), pi)
	require.NoError(t, err)
	p := make(map[string]aicapability.SharedPlatformSendPolicy)
	for i, acc := range []credential.ManagedConnection{first, bound, meter} {
		p[acc.ConnectionID] = aicapability.SharedPlatformSendPolicy{Account: fmt.Sprintf("same-fixture-bailian-payer-%d", i), Window: time.Hour, ActualLimitMicropoints: 1_000_000, MaxInFlight: 1}
	}
	var sends, reads atomic.Int64
	sim := httptest.NewTLSServer(httpfixture.AfterUpload(func(w http.ResponseWriter, req *http.Request) {
		sends.Add(1)
		var body struct {
			Model    string                           `json:"model"`
			Messages []aicapability.PlainReplyMessage `json:"messages"`
			Maximum  int                              `json:"max_completion_tokens"`
			Thinking *bool                            `json:"enable_thinking"`
		}
		dec := json.NewDecoder(req.Body)
		dec.DisallowUnknownFields()
		err := dec.Decode(&body)
		key := firstKey
		if body.Model == over {
			key = boundKey
		}
		if body.Model == missing {
			key = missingKey
		}
		if err != nil || req.Method != "POST" || req.URL.Path != "/compatible-mode/v1/chat/completions" ||
			len(body.Messages) != 2 || body.Messages[0].Role != "system" || body.Messages[1].Role != "user" || body.Messages[1].Content != "Reply only with OK." ||
			body.Maximum != 32 || body.Thinking == nil || *body.Thinking || req.Header.Get("Authorization") != "Bearer "+key {
			t.Error("unexpected Bailian ordinary Chat wire")
			w.WriteHeader(400)
			return
		}
		model, out := body.Model, 2
		switch body.Model {
		case good, missing:
		case wrong:
			model = "fixture-different-returned-model"
		case over:
			out = 43
		default:
			t.Error("blocked model reached the provider substitute")
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Request-Id", "isolated-bailian-chat")
		result := map[string]any{"id": "fixture-bailian", "object": "chat.completion", "model": model,
			"choices": []any{map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": "OK"}}}}
		if body.Model != missing {
			result["usage"] = map[string]any{"prompt_tokens": 24, "completion_tokens": out, "total_tokens": 24 + out}
		}
		_ = json.NewEncoder(w).Encode(result)
	}))
	defer sim.Close()
	stub, _ := url.Parse(sim.URL)
	v := &qualified.PlatformBailianPlainChatVerification{Ledger: ledger, Secrets: countOpenAIProbeSecret{inner: f.channels, refs: &reads},
		ResolvePayer: func(_ context.Context, connection, reference string) (aicapability.SharedPlatformSendPolicy, error) {
			value, ok := p[connection]
			if !ok || reference == "" {
				return value, d.ErrUnavailable
			}
			return value, nil
		},
		Transport: platformProbeRoundTrip(func(req *http.Request) (*http.Response, error) {
			if req.URL.String() != firstBase+"/chat/completions" && req.URL.String() != boundBase+"/chat/completions" && req.URL.String() != missingBase+"/chat/completions" {
				t.Error("wrong Bailian workspace/scheme/path")
				return nil, context.Canceled
			}
			s := req.Clone(req.Context())
			s.URL.Scheme, s.URL.Host, s.Host = stub.Scheme, stub.Host, stub.Host
			return sim.Client().Transport.RoundTrip(s)
		})}
	for _, target := range targets {
		line := r.Payload.PlatformPrices.Prices[0]
		for _, candidate := range r.Payload.PlatformPrices.Prices {
			if candidate.Model == target.model {
				line = candidate
				break
			}
		}
		require.Equal(t, target.model, line.Model)
		wire, ok := governed.NewBailianPlainChatVerificationWire(target.account.BaseURL, target.model, 32)
		require.True(t, ok)
		v.Approvals = append(v.Approvals, qualified.BailianPlainChatApproval{
			ConnectionID: target.account.ConnectionID, Model: target.model, Endpoint: target.account.BaseURL,
			PriceID: line.ID, PriceVersion: line.Version, WireSHA: wire.Digest(), ContractEvidence: "synthetic-beijing-plain-bounded-output-v1",
			CredentialRevision: target.account.Revision, NotBefore: now.Add(-time.Second), NotAfter: now.Add(time.Hour),
			MaximumInput: 128, MaximumRequestedOutput: 32, Policy: p[target.account.ConnectionID],
		})
	}
	f.platform.BailianResponsesRegistration = true // the registered Beijing template is installed in this isolated database
	f.platform.BailianPlainChatVerification = v
	path := func(c credential.ManagedConnection) string {
		return "/platform-channels/" + c.ConnectionID + "/bailian-plain-chat-verification"
	}
	read := func(c credential.ManagedConnection, model string) qualified.PlatformOpenAITextProbeView {
		rr := hit(viewer, "GET", path(c)+"?model="+model, "", nil)
		require.Equal(t, 200, rr.Code, rr.Body.String())
		var result struct {
			Result qualified.PlatformOpenAITextProbeView
		}
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &result))
		return result.Result
	}
	cmd := func(c credential.ManagedConnection, model string) any {
		out := read(c, model)
		require.Equal(t, "ready", out.Status)
		require.Equal(t, "ordinary-chat", out.Purpose)
		require.Equal(t, "bailian", out.Provider)
		require.NotNil(t, out.Offer)
		require.EqualValues(t, 212, out.Offer.WorstCaseCNYMicros, "128 input plus 32 requested + 10 provider output tolerance")
		require.Zero(t, out.Offer.WorstCaseUSDMicros)
		return struct {
			qualified.PlatformOpenAITextProbeInput
			ExpectedMemberID string `json:"expectedMemberId"`
		}{
			qualified.PlatformOpenAITextProbeInput{Model: model, ModelVersion: out.ModelVersion, CredentialRevision: out.CredentialRevision, OfferID: out.Offer.ID},
			viewer.EffectiveMemberID,
		}
	}

	inspection := f.platform.InspectPlatformChatTarget(ctx, "bailian", first.ConnectionID, good)
	require.Equal(t, "registered", inspection.Registration)
	require.Equal(t, "published", inspection.ReferencePrice)
	enabled := f.platform.BailianPlainChatVerification
	f.platform.BailianPlainChatVerification = nil
	require.Equal(t, 404, hit(viewer, "GET", path(first)+"?model="+good, "", nil).Code)
	f.platform.BailianPlainChatVerification = enabled
	goodCmd := cmd(first, good)
	f.platform.BailianPlainChatVerification = nil
	require.Equal(t, 404, hit(viewer, "POST", path(first), uuid.NewString(), goodCmd).Code)
	require.Zero(t, reads.Load())
	require.Zero(t, sends.Load())
	f.platform.BailianPlainChatVerification = enabled
	require.NoError(t, f.db.Exec("REVOKE EXECUTE ON FUNCTION public.lock_platform_verification_price_head_v1() FROM product_agent_runtime").Error)
	disabledFence := hit(viewer, "POST", path(first), uuid.NewString(), goodCmd)
	require.Equal(t, 200, disabledFence.Code, disabledFence.Body.String())
	require.NotContains(t, disabledFence.Body.String(), `"status":"verified"`)
	require.Zero(t, reads.Load(), "a prepared quote is not permission to bypass the missing fence")
	require.Zero(t, sends.Load())
	var withoutFence int64
	require.NoError(t, f.db.Table("public.ai_invocations").Count(&withoutFence).Error)
	require.Zero(t, withoutFence, "no durable dispatch or spend without the price fence")
	require.NoError(t, f.db.Exec("GRANT EXECUTE ON FUNCTION public.lock_platform_verification_price_head_v1() TO product_agent_runtime").Error)
	denied := viewer
	denied.TenantID, denied.EffectiveOrganizationID = "org-b", "org-b"
	require.Equal(t, 403, hit(denied, "POST", path(first), uuid.NewString(), goodCmd).Code)
	require.Zero(t, sends.Load())
	require.Zero(t, reads.Load())

	browser := gin.New()
	browser.Use(func(c *gin.Context) {
		if c.GetHeader("Authorization") != "Bearer synthetic-fixture" {
			c.AbortWithStatus(401)
			return
		}
		c.Request = c.Request.WithContext(authidentity.WithAuthenticatedIdentity(c.Request.Context(), viewer))
	})
	for _, r := range module.routes() {
		browser.Handle(r.Method, r.Path, r.Handler)
	}
	b := httptest.NewServer(browser)
	defer b.Close()
	runModelSettingsBrowserFixture(t, b.URL, "platform-registered-models.fixture.config.ts", "PLATFORM_MODELS",
		"PLATFORM_MODELS_FIXTURE_PLAIN_CHAT=1", "PLATFORM_MODELS_FIXTURE_PLAIN_CHAT_VENDOR=bailian", "PLATFORM_MODELS_FIXTURE_CONNECTION="+first.ConnectionID,
		"PLATFORM_MODELS_FIXTURE_MODEL_A="+good, "PLATFORM_MODELS_FIXTURE_MODEL_B="+wrong, "PLATFORM_MODELS_FIXTURE_MODEL_C="+held)
	require.EqualValues(t, 2, sends.Load())
	require.EqualValues(t, 2, reads.Load())
	replay := hit(viewer, "POST", path(first), uuid.NewString(), goodCmd)
	require.Equal(t, 200, replay.Code, replay.Body.String())
	require.Contains(t, replay.Body.String(), `"status":"verified"`)
	require.EqualValues(t, 2, sends.Load())
	rr := hit(viewer, "POST", path(bound), uuid.NewString(), cmd(bound, over))
	require.Equal(t, 200, rr.Code, rr.Body.String())
	require.Contains(t, rr.Body.String(), "probe_usage_bound_exceeded")
	require.Equal(t, "failed", read(bound, over).Status)
	rr = hit(viewer, "POST", path(bound), uuid.NewString(), cmd(bound, overNext))
	require.Equal(t, 200, rr.Code, rr.Body.String())
	require.Contains(t, rr.Body.String(), "prior-test-awaits-verification")
	require.EqualValues(t, 3, sends.Load())
	rr = hit(viewer, "POST", path(meter), uuid.NewString(), cmd(meter, missing))
	require.Equal(t, 200, rr.Code, rr.Body.String())
	require.Contains(t, rr.Body.String(), "probe_usage_unverified")
	require.Equal(t, "unknown", read(meter, missing).Status)
	require.EqualValues(t, 4, sends.Load())
	require.EqualValues(t, 4, reads.Load())
	var observed, billed int64
	require.NoError(t, f.db.Table("ai_invocations").Where("billing_mode=? AND currency=? AND prompt_version=?", aicapability.ModelPlatformVerification, "CNY", aicapability.BailianPlainChatVerificationVersion).Count(&observed).Error)
	require.NoError(t, f.db.Table("ai_invocations").Where("billing_mode=?", aicapability.ModelPlatformPoints).Count(&billed).Error)
	require.EqualValues(t, 4, observed)
	require.Zero(t, billed)
}
