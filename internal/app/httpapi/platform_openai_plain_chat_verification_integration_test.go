//go:build integration

package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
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

func runPlatformPlainChatVerification(t *testing.T, f responsesFixture, module modelRoutePricingModule,
	viewer authidentity.AuthenticatedIdentity, ledger *aistore.GormInvocationRecorder,
	first, second credential.ManagedConnection, originals []string, originalKey string,
	hit func(authidentity.AuthenticatedIdentity, string, string, string, any) *httptest.ResponseRecorder) {
	t.Helper()
	ctx := t.Context()
	good, wrong, rotate, held := originals[0], originals[1], originals[2], "fixture-plain-chat-held"
	targets := []struct {
		account credential.ManagedConnection
		model   string
	}{{first, good}, {first, wrong}, {second, rotate}, {first, held}}
	path := func(account credential.ManagedConnection) string {
		return "/platform-channels/" + account.ConnectionID + "/openai-plain-chat-verification"
	}
	read := func(account credential.ManagedConnection, model string) qualified.PlatformOpenAITextProbeView {
		rec := hit(viewer, http.MethodGet, path(account)+"?model="+model, "", nil)
		require.Equal(t, 200, rec.Code, rec.Body.String())
		var body struct {
			Result qualified.PlatformOpenAITextProbeView
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		require.Equal(t, aicapability.OpenAIPlainChatVerificationPurpose, body.Result.Purpose)
		return body.Result
	}
	rejectClosed := hit(viewer, "GET", path(first)+"?model="+good, "", nil)
	require.Equal(t, 404, rejectClosed.Code)
	now := time.Now().UTC()
	pi := d.PlatformPricesInput{ExpectedRevision: d.NoRevision}
	for i, target := range targets {
		pi.Prices = append(pi.Prices, d.PublishedModelPrice{ID: "plain-reference-" + target.model, Model: target.model, PlatformConnectionID: target.account.ConnectionID, Provider: "openai", Channel: credential.OfficialOpenAIChannel, Region: "global",
			ServiceType: "standard-sync", Currency: "USD", UsageVersion: aicapability.ReferenceTextTotalsV1,
			Rates: aicapability.OfficialModelRates{InputText: 1_000_000, OutputText: 2_000_000 + int64(i)}, SourceURL: "https://developers.openai.com/api/docs/pricing",
			VerifiedAt: now, EffectiveFrom: now.Add(-time.Minute), EffectiveUntil: now.Add(time.Hour)})
	}
	revision, err := f.prices.Publish(ctx, "fixture-pricer", uuid.NewString(), pi)
	require.NoError(t, err)
	for _, target := range targets {
		prior, err := f.platform.Reader.Current(ctx, d.PlatformRegisteredTextScope(target.account.ConnectionID))
		require.NoError(t, err)
		if target.model == held {
			prior, err = f.platform.PublishModel(ctx, "fixture-operator", uuid.NewString(), qualified.PlatformPublishInput{
				ExpectedRevision: prior.ID, RegisteredText: true, ModelAction: "register", CapabilityProfile: credential.OpenAIResponsesTemplate,
				ExpectedConnectionRevision: target.account.Revision, Channel: d.PlatformChannel{ConnectionID: target.account.ConnectionID},
				TextModel: &d.PlatformTextModelInput{Model: target.model, Organizations: []string{}},
			}, func(context.Context) bool { return true })
			require.NoError(t, err)
		}
		_, err = f.platform.PublishRegisteredText(ctx, "fixture-operator", uuid.NewString(), qualified.PlatformPublishInput{
			ExpectedRevision: prior.ID, RegisteredText: true,
			ExpectedConnectionRevision: target.account.Revision, Channel: d.PlatformChannel{ConnectionID: target.account.ConnectionID},
			TextModel: &d.PlatformTextModelInput{Model: target.model, PriceID: "plain-reference-" + target.model, Organizations: []string{}},
		}, func(context.Context) bool { return true })
		require.NoError(t, err)
	}
	var sends, secretReads atomic.Int64
	sim := httptest.NewTLSServer(httpfixture.AfterUpload(func(w http.ResponseWriter, r *http.Request) {
		sends.Add(1)
		var p struct {
			Model         string                           `json:"model"`
			Messages      []aicapability.PlainReplyMessage `json:"messages"`
			MaxCompletion int                              `json:"max_completion_tokens"`
			Store         *bool                            `json:"store"`
		}
		dec := json.NewDecoder(r.Body)
		dec.DisallowUnknownFields()
		if err := dec.Decode(&p); err != nil || r.Method != "POST" || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer "+originalKey ||
			len(p.Messages) != 2 || p.Messages[0].Role != "system" || p.Messages[1].Role != "user" || p.Messages[1].Content != "Reply only with OK." ||
			p.MaxCompletion != 32 || p.Store == nil || *p.Store || (p.Model != good && p.Model != wrong) {
			t.Error("invalid ordinary Chat wire")
			w.WriteHeader(400)
			return
		}
		answerModel := p.Model
		if p.Model == wrong {
			answerModel = "not-the-selected-model"
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Request-Id", "synthetic-ordinary-chat")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "synthetic-ordinary-chat", "object": "chat.completion", "model": answerModel, "service_tier": "default",
			"choices": []any{map[string]any{"index": 0, "finish_reason": "stop", "message": map[string]any{"role": "assistant", "content": "OK"}}},
			"usage":   map[string]any{"prompt_tokens": 24, "completion_tokens": 2, "total_tokens": 26},
		})
	}))
	defer sim.Close()
	stub, _ := url.Parse(sim.URL)
	grant := qualified.PlatformOpenAITextProbeGrant{Purpose: aicapability.OpenAIPlainChatVerificationPurpose, Version: "isolated-ordinary-chat-ceiling",
		ValidFrom: now.Add(-time.Second), ValidUntil: now.Add(30 * time.Minute), LimitUSDMicros: 2_000}
	attach := func(prices d.Revision) {
		grant.Targets = nil
		for i, target := range targets {
			line := prices.Payload.PlatformPrices.Prices[0]
			for _, candidate := range prices.Payload.PlatformPrices.Prices {
				if candidate.Model == target.model {
					line = candidate
					break
				}
			}
			require.Equal(t, target.model, line.Model)
			wire, ok := governed.NewOpenAIPlainChatVerificationWire(target.model, 32)
			require.True(t, ok)
			grant.Targets = append(grant.Targets, qualified.PlatformOpenAITextProbeTarget{ConnectionID: target.account.ConnectionID, CredentialRevision: target.account.Revision,
				Model: target.model, MaximumInputTokens: 128, MaximumOutputTokens: 32, BoundsProofVersion: "fixture-fixed-plain-" + string(rune('a'+i)), WireSHA: wire.Digest(),
				Price: aicapability.OpenAITextProbePrice{Reference: line.ID, Version: line.Version, Model: line.Model, ServiceTier: "default", Source: line.SourceURL,
					ValidFrom: line.EffectiveFrom, ValidUntil: line.EffectiveUntil, InputUSDMicros: line.Rates.InputText, OutputUSDMicros: line.Rates.OutputText}})
		}
		require.True(t, grant.Validate())
		f.platform.OpenAIPlainChatVerification = &qualified.PlatformOpenAITextProbe{Grant: grant, Prices: f.prices, Ledger: ledger,
			Secrets: countOpenAIProbeSecret{inner: f.channels, refs: &secretReads}, Transport: platformProbeRoundTrip(func(req *http.Request) (*http.Response, error) {
				if req.URL.String() != credential.OfficialOpenAIBaseURL+"/chat/completions" {
					t.Error("fixture denied wrong URL")
					return nil, context.Canceled
				}
				safe := req.Clone(req.Context())
				safe.URL.Scheme, safe.URL.Host, safe.Host = stub.Scheme, stub.Host, stub.Host
				return sim.Client().Transport.RoundTrip(safe)
			})}
	}
	attach(revision)
	command := func(v qualified.PlatformOpenAITextProbeView) any {
		require.Equal(t, "ready", v.Status)
		require.NotNil(t, v.Offer)
		return struct {
			qualified.PlatformOpenAITextProbeInput
			ExpectedMemberID string `json:"expectedMemberId"`
		}{qualified.PlatformOpenAITextProbeInput{Model: v.Model, ModelVersion: v.ModelVersion, CredentialRevision: v.CredentialRevision, OfferID: v.Offer.ID}, viewer.EffectiveMemberID}
	}

	inspection := f.platform.InspectPlatformChatTarget(ctx, "openai", first.ConnectionID, good)
	require.Equal(t, "registered", inspection.Registration)
	require.Equal(t, "published", inspection.ReferencePrice)
	enabled := f.platform.OpenAIPlainChatVerification
	f.platform.OpenAIPlainChatVerification = nil
	require.Equal(t, 404, hit(viewer, "GET", path(first)+"?model="+good, "", nil).Code)
	f.platform.OpenAIPlainChatVerification = enabled
	staleOffer := command(read(first, good))
	f.platform.OpenAIPlainChatVerification = nil
	require.Equal(t, 404, hit(viewer, "POST", path(first), uuid.NewString(), staleOffer).Code)
	require.Zero(t, secretReads.Load())
	require.Zero(t, sends.Load())
	f.platform.OpenAIPlainChatVerification = enabled
	require.NoError(t, f.db.Exec("REVOKE EXECUTE ON FUNCTION public.lock_platform_verification_price_head_v1() FROM product_agent_runtime").Error)
	disabledFence := hit(viewer, "POST", path(first), uuid.NewString(), staleOffer)
	require.Equal(t, 200, disabledFence.Code, disabledFence.Body.String())
	require.NotContains(t, disabledFence.Body.String(), `"status":"verified"`)
	require.Zero(t, secretReads.Load(), "a prepared quote is not permission to bypass the missing fence")
	require.Zero(t, sends.Load())
	var withoutFence int64
	require.NoError(t, f.db.Table("public.ai_invocations").Count(&withoutFence).Error)
	require.Zero(t, withoutFence, "no durable dispatch or spend without the price fence")
	require.NoError(t, f.db.Exec("GRANT EXECUTE ON FUNCTION public.lock_platform_verification_price_head_v1() TO product_agent_runtime").Error)
	outsider := viewer
	outsider.EffectiveOrganizationID = "org-b"
	outsider.TenantID = "org-b"
	rec := hit(outsider, "POST", path(first), uuid.NewString(), staleOffer)
	require.Equal(t, 403, rec.Code)
	pi.ExpectedRevision = revision.ID
	pi.Prices[len(pi.Prices)-1].Rates.OutputText++
	revision, err = f.prices.Publish(ctx, "fixture-pricer", uuid.NewString(), pi)
	require.NoError(t, err)
	require.Equal(t, 409, hit(viewer, "POST", path(first), uuid.NewString(), staleOffer).Code, "changed price head invalidates the grant offer")
	attach(revision)
	rotateOffer := command(read(second, rotate))
	_, err = f.management.Publish(ctx, credential.PlatformOwner, "fixture-operator", second.ConnectionID, uuid.NewString(),
		credential.ManagementInput{Action: "set-key", ExpectedRevision: second.Revision, APIKey: "fixture-only-rotated"})
	require.NoError(t, err)
	require.Equal(t, 409, hit(viewer, "POST", path(second), uuid.NewString(), rotateOffer).Code)
	require.Zero(t, secretReads.Load())
	require.Zero(t, sends.Load())

	goodCommand := command(read(first, good))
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
		"PLATFORM_MODELS_FIXTURE_PLAIN_CHAT=1", "PLATFORM_MODELS_FIXTURE_CONNECTION="+first.ConnectionID,
		"PLATFORM_MODELS_FIXTURE_MODEL_A="+good, "PLATFORM_MODELS_FIXTURE_MODEL_B="+wrong, "PLATFORM_MODELS_FIXTURE_MODEL_C="+held)
	require.EqualValues(t, 2, sends.Load())
	require.EqualValues(t, 2, secretReads.Load())
	for range 2 {
		replay := hit(viewer, "POST", path(first), uuid.NewString(), goodCommand)
		require.Equal(t, 200, replay.Code, replay.Body.String())
		require.Contains(t, replay.Body.String(), `"status":"verified"`)
	}
	// A distinct model and even the older Responses route share UNKNOWN stop.
	require.EqualValues(t, 2, sends.Load())
	require.EqualValues(t, 2, secretReads.Load())
	legacy := hit(viewer, "GET", "/platform-channels/"+first.ConnectionID+"/openai-text-probe?model="+good, "", nil)
	require.Equal(t, 200, legacy.Code)
	require.NotContains(t, legacy.Body.String(), `"status":"verified"`)
	require.NotContains(t, legacy.Body.String(), aicapability.OpenAIPlainChatVerificationPurpose)
	var old struct {
		Result qualified.PlatformOpenAITextProbeView
	}
	require.NoError(t, json.Unmarshal(legacy.Body.Bytes(), &old))
	legacyAttempt := hit(viewer, "POST", "/platform-channels/"+first.ConnectionID+"/openai-text-probe", uuid.NewString(), command(old.Result))
	require.Equal(t, 200, legacyAttempt.Code, legacyAttempt.Body.String())
	require.Contains(t, legacyAttempt.Body.String(), "prior-test-awaits-verification")
	var rows []struct{ Outcome, OfficialTariffJSON string }
	require.NoError(t, f.db.Table("ai_invocations").Where("billing_mode = ?", aicapability.ModelPlatformVerification).
		Order("started_at").Select("outcome, official_tariff_json").Scan(&rows).Error)
	require.Len(t, rows, 2)
	require.Equal(t, "succeeded", rows[0].Outcome)
	require.Equal(t, "dispatched", rows[1].Outcome)
	for _, row := range rows {
		require.Contains(t, row.OfficialTariffJSON, aicapability.OpenAIPlainChatVerificationPurpose)
		require.NotContains(t, row.OfficialTariffJSON, originalKey)
		require.False(t, strings.Contains(row.OfficialTariffJSON, "Reply only"))
	}
	for _, org := range []string{"org-a", "org-b"} {
		choice, err := f.service.TextChoices(ctx, org)
		require.NoError(t, err)
		require.Empty(t, choice.Options)
	}
}
