//go:build integration

package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestOneClickPlatformTextModels(t *testing.T) {
	runOneClickPlatformTextModels(t, false, false)
}

func TestAutomaticEnterprisePrices(t *testing.T) {
	runOneClickPlatformTextModels(t, true, false)
}

type revokeAfterLink struct {
	d.Repository
	scope  d.Scope
	staged bool
}

func (w *revokeAfterLink) Publish(ctx context.Context, cmd d.Command, build func(d.CredentialReader, string) (d.Payload, error)) (d.Revision, error) {
	if cmd.Scope != d.PlatformPricesScope() {
		return w.Repository.Publish(ctx, cmd, build)
	}
	cmd.AuthorizeWrite = func(context.Context) error { return d.ErrConflict }
	return w.Repository.Publish(ctx, cmd, func(r d.CredentialReader, id string) (d.Payload, error) {
		v, e := build(r, id)
		if e == nil && v.PlatformPrices != nil && len(v.PlatformPrices.Automatic) == 1 {
			a := v.PlatformPrices.Automatic[0]
			scope := w.scope
			if scope == (d.Scope{}) {
				scope = d.PlatformRegisteredTextScope(a.ConnectionID)
			}
			saved, err := r.(d.CurrentReader).Current(ctx, scope)
			w.staged = err == nil && saved.Payload.PlatformChannel.TextModels[0].PriceID == a.PriceID
		}
		return v, e
	})
}

func TestAutomaticPriceRollback(t *testing.T) {
	runOneClickPlatformTextModels(t, true, true)
}

func TestFirstTextPriceRecovery(t *testing.T) {
	for _, tc := range []struct {
		template, profile, model string
	}{
		{providerpreset.PlatformBailianTextSetup, qualified.BailianPlainChatDraftProfile, "future-bailian"},
		{cred.OfficialMiniTemplate, cred.OpenAIResponsesTemplate, "future-openai"},
		{"minimax-cn-chat-v1", providerpreset.PresetTextPolicy, "Future-X4"},
	} {
		t.Run(tc.template, func(t *testing.T) {
			ctx := t.Context()
			f := newResponsesFixture(t)
			ledger := fixturePlatformTestLedger(t, &f)
			op := qualified.PlatformOpenAITextProbeOperator{Organization: "fixture-maintainer-org", Project: "fixture-maintainer-project", Member: "fixture-maintainer-member", Actor: "fixture-maintainer-user"}
			f.platform.MaintainerOrganization, f.platform.ProjectID = op.Organization, op.Project
			auth := func(context.Context) bool { return true }
			bailian, preset := tc.template == providerpreset.PlatformBailianTextSetup, tc.profile == providerpreset.PresetTextPolicy
			reg := cred.RegistrationInput{Template: tc.template, Name: "Synthetic", APIKey: "synthetic-for-unit-tests"}
			active := f.management
			if bailian || preset {
				require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error {
					if err := tx.Exec("SET LOCAL ROLE product_agent_owner").Error; err != nil {
						return err
					}
					if bailian {
						_, err := channelstore.EnablePlatformTextSetupRegistration(ctx, tx)
						return err
					}
					_, err := channelstore.EnableProviderPresetRegistration(ctx, tx)
					return err
				}))
				var err error
				if bailian {
					reg.BaseURL = "https://workspace-example.cn-beijing.maas.aliyuncs.com/"
					active, err = active.WithPlatformTextSetupScopes(true, providerpreset.PlatformTextSetupTemplates())
				} else {
					active, err = active.WithPresetRegistrationScopes(true, []cred.PresetRegistrationScope{{OrganizationID: cred.PlatformOwner, Template: tc.template}})
				}
				require.NoError(t, err)
				f.platform.Management = active
			}
			acc, err := active.CreateRegistration(ctx, cred.PlatformOwner, op.Actor, uuid.NewString(), reg)
			require.NoError(t, err)
			conn, rev := acc.Connection.ConnectionID, acc.Connection.Revision
			anchor := "uc-92ff6319-fdb7-8c55-9fa6-c7c16c0048d1"
			if !bailian && !preset {
				anchor = conn
			}
			f.platform.FixedMiniPurposes = &qualified.FixedMiniPurposes{ConnectionID: anchor, CredentialRevision: 1, OrganizationID: "trial", PriceID: "mini-price"}
			now := time.Now().UTC()
			cfg := qualified.TextTestConfig{Operator: op, Version: "price-recovery", From: now.Add(-time.Minute), Until: now.Add(time.Hour), Source: "official-public-v1", EnterpriseRates: true,
				OpenAIEnterpriseText: !bailian, UnifiedText: preset, BailianEnterpriseText: preset,
				Accounts: []qualified.TextTestAccount{{ConnectionID: conn, Provider: acc.Connection.Provider, CredentialRevision: rev}}}
			sends, reads := 0, 0
			send := platformProbeRoundTrip(func(r *http.Request) (*http.Response, error) {
				sends++
				require.Equal(t, "Bearer synthetic-for-unit-tests", r.Header.Get("Authorization"))
				reply := `{"reply":"OK"}`
				if bailian && !cfg.BailianEnterpriseText {
					reply = "OK"
				}
				var body string
				switch r.URL.Path {
				case "/v1/responses/input_tokens":
					body = `{"object":"response.input_tokens","input_tokens":24}`
				case "/v1/responses":
					body = fmt.Sprintf(`{"id":"resp_fixture","object":"response","model":%q,"status":"completed","service_tier":"default","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":24,"input_tokens_details":{"cached_tokens":0},"output_tokens":2,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":26}}`, tc.model, reply)
				case "/compatible-mode/v1/chat/completions", "/v1/chat/completions":
					body = fmt.Sprintf(`{"object":"chat.completion","model":%q,"choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":%q}}],"usage":{"prompt_tokens":24,"completion_tokens":2,"total_tokens":26}}`, tc.model, reply)
				default:
					t.Fatalf("unexpected model path %s", r.URL.Path)
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			docs := platformProbeRoundTrip(func(r *http.Request) (*http.Response, error) {
				reads++
				require.Equal(t, http.MethodGet, r.Method)
				require.Empty(t, r.Header.Get("Authorization"))
				var body string
				if preset {
					require.Equal(t, providerpreset.OfficialTextPriceURL("minimax"), r.URL.String())
					body = "## 语言模型\n\n### 官方模型\n\n| **模型** | **输入价格**  元/百万 tokens | **输出价格**  元/百万 tokens | **缓存读取**  元/百万 tokens |\n| :- | :-: | :-: | :-: |\n| **Future-X4** | 1.80 | 4.2 | 0.30 |\n"
				} else {
					body = strings.Replace(officialPricingFixture(t, r), "- Default snapshot: `future-openai`\n", "", 1)
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/markdown"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			restart := func() {
				f.platform.TextTests, err = qualified.NewTextTests(cfg, ledger, f.channels, send, docs)
				require.NoError(t, err)
			}
			restart()
			registered, err := f.platform.PublishModel(ctx, op.Actor, uuid.NewString(), qualified.PlatformPublishInput{
				ExpectedRevision: d.NoRevision, ExpectedConnectionRevision: rev, RegisteredText: !bailian, CapabilityProfile: tc.profile,
				ModelAction: "register", Channel: d.PlatformChannel{ConnectionID: conn, Organizations: []string{}}, TextModel: &d.PlatformTextModelInput{Model: tc.model, Organizations: []string{}},
			}, auth)
			require.NoError(t, err)
			in := qualified.PendingTextPrice{Model: tc.model, ModelVersion: registered.ID}
			submit := func(want string) string {
				t.Helper()
				key := uuid.NewString()
				v, e := f.platform.PlatformTextTest(ctx, op, conn, tc.model, key, false, nil, auth)
				require.NoError(t, e)
				require.NotNil(t, v.Offer, "%+v", v)
				cmd := &qualified.FixedMiniInput{PlatformOpenAITextProbeInput: qualified.PlatformOpenAITextProbeInput{Model: tc.model, ModelVersion: registered.ID, CredentialRevision: rev, OfferID: v.Offer.ID}, QuoteToken: v.Offer.QuoteToken}
				v, e = f.platform.PlatformTextTest(ctx, op, conn, tc.model, key, false, cmd, auth)
				require.NoError(t, e)
				require.Equal(t, "verified", v.Status)
				require.Equal(t, want, v.EnterprisePrice)
				return key
			}
			pending := func() []qualified.PendingTextPrice {
				t.Helper()
				rows, e := f.platform.List(ctx)
				require.NoError(t, e)
				require.Len(t, rows, 1)
				f.platform.ProjectPendingTextPrices(ctx, op, rows)
				return rows[0].PendingTextPrices
			}
			scope := d.PlatformRegisteredTextScope(conn)
			if bailian {
				scope = d.PlatformChannelScope(conn)
				submit("draft")
				cfg.BailianEnterpriseText = true
				restart()
				require.Empty(t, pending(), "a plain test cannot promote a draft")
			}
			writer := &revokeAfterLink{Repository: f.platform.Writer, scope: scope}
			f.platform.Writer = writer
			key := submit("pending")
			require.True(t, writer.staged)
			f.platform.Writer = writer.Repository
			restart()
			before, public := sends, reads
			require.Equal(t, []qualified.PendingTextPrice{in}, pending())
			require.Equal(t, public, reads)
			require.NoError(t, f.platform.RefreshEnterprisePrices(ctx))
			require.Equal(t, []qualified.PendingTextPrice{in}, pending(), "background maintenance must not enroll a price")
			v, err := f.platform.RecoverTextPrice(ctx, op, conn, in, rev, auth)
			require.NoError(t, err)
			require.Equal(t, "linked", v.Status)
			require.Greater(t, reads, public)
			require.Empty(t, pending())
			book, err := f.prices.Current(ctx)
			require.NoError(t, err)
			require.Equal(t, "auto-rate-"+key, book.Key)
			require.Len(t, book.Payload.PlatformPrices.Automatic, 1)
			a := book.Payload.PlatformPrices.Automatic[0]
			require.Nil(t, a.Draft)
			require.NotEmpty(t, a.PriceID)
			head, err := f.platform.Reader.Current(ctx, scope)
			require.NoError(t, err)
			require.Equal(t, book.Key, head.Key)
			require.Equal(t, book.Fingerprint, head.Fingerprint)
			row := head.Payload.PlatformChannel.TextModels[0]
			require.Equal(t, a.PriceID, row.PriceID)
			require.Empty(t, row.Organizations)
			restart()
			v, err = f.platform.RecoverTextPrice(ctx, op, conn, in, rev, auth)
			require.NoError(t, err)
			require.Equal(t, "linked", v.Status)
			skip, err := f.platform.PlatformTextTest(ctx, op, conn, tc.model, uuid.NewString(), false, nil, auth)
			require.NoError(t, err)
			require.Equal(t, "already-verified", skip.Reason)
			require.Nil(t, skip.Offer)
			require.Equal(t, before, sends)
		})
	}
}

func runOneClickPlatformTextModels(t *testing.T, automatic, rollback bool) {
	ctx := t.Context()
	f := newResponsesFixture(t)
	const org, project, member, user = "fixture-maintainer-org", "fixture-maintainer-project", "fixture-maintainer-member", "fixture-maintainer-user"
	f.platform.MaintainerOrganization, f.platform.ProjectID = org, project
	ledger := fixturePlatformTestLedger(t, &f)
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL ROLE product_agent_owner").Error; err != nil {
			return err
		}
		_, err := channelstore.EnablePlatformTextSetupRegistration(ctx, tx)
		return err
	}))
	active, err := f.management.WithPlatformTextSetupScopes(true, providerpreset.PlatformTextSetupTemplates())
	require.NoError(t, err)
	f.platform.Management = active
	allow := func(context.Context) bool { return true }
	now := time.Now().UTC().Truncate(time.Second)
	deployment := qualified.TextTestConfig{Version: "test-prices-1", From: now.Add(-time.Minute), Until: now.Add(time.Hour)}
	deployment.Operator = qualified.PlatformOpenAITextProbeOperator{Organization: org, Project: project, Member: member, Actor: user}
	var calls atomic.Int32
	var duringCount func()
	var changedTable, newSnapshot atomic.Bool
	var malformed atomic.Bool
	transport := platformProbeRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		require.Equal(t, "Bearer synthetic-for-unit-tests", r.Header.Get("Authorization"))
		var in struct {
			Model string `json:"model"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&in))
		var raw string
		switch r.URL.Path {
		case "/v1/responses/input_tokens":
			if duringCount != nil {
				duringCount()
			}
			raw = `{"object":"response.input_tokens","input_tokens":24}`
		case "/v1/responses":
			// The generation handoff must see the count in the original
			// durable row even if the process never receives the reply.
			pending, found, e := ledger.FindPlatformVerificationInvocation(ctx, org, member, r.Header.Get("X-Client-Request-Id"), "")
			require.NoError(t, e)
			require.True(t, found)
			require.Equal(t, ai.InvocationDispatched, pending.Outcome)
			require.EqualValues(t, 24, pending.PlatformVerification.TextTest.InputCount)
			require.False(t, pending.PlatformVerification.Sent)
			raw = fmt.Sprintf(`{"id":"resp_fixture","object":"response","model":%q,"status":"completed","service_tier":"default","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"OK"}]}],"usage":{"input_tokens":24,"output_tokens":2,"total_tokens":26}}`, in.Model)
			if rollback {
				raw = strings.Replace(raw, `"input_tokens":24,`, `"input_tokens":24,"input_tokens_details":{"cached_tokens":0},"output_tokens_details":{"reasoning_tokens":0},`, 1)
				raw = strings.Replace(raw, `"text":"OK"`, `"text":"{\"reply\":\"OK\"}"`, 1)
			}
		case "/compatible-mode/v1/chat/completions":
			raw = fmt.Sprintf(`{"object":"chat.completion","model":%q,"choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":"OK"}}],"usage":{"prompt_tokens":24,"completion_tokens":2,"total_tokens":26}}`, in.Model)
		default:
			t.Fatal("unexpected path")
		}
		if malformed.Load() && strings.HasSuffix(r.URL.Path, "/responses") {
			raw = "{}"
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(raw))}, nil
	})
	var connA, connB string
	for _, provider := range []string{"openai", "bailian"} {
		reg := cred.RegistrationInput{Template: cred.OfficialMiniTemplate, Name: "synthetic " + provider, APIKey: "synthetic-for-unit-tests"}
		profile := cred.OpenAIResponsesTemplate
		if provider == "bailian" {
			reg.Template = providerpreset.PlatformBailianTextSetup
			reg.BaseURL = "https://workspace-example.cn-beijing.maas.aliyuncs.com/"
			profile = qualified.BailianPlainChatDraftProfile
		}
		r, err := active.CreateRegistration(ctx, cred.PlatformOwner, user, uuid.NewString(), reg)
		require.NoError(t, err)
		c := r.Connection.ConnectionID
		if provider == "openai" {
			connA = c
		} else {
			connB = c
		}
		model := "future-" + provider
		_, err = f.platform.PublishModel(ctx, user, uuid.NewString(), qualified.PlatformPublishInput{ExpectedRevision: d.NoRevision, ExpectedConnectionRevision: r.Connection.Revision, RegisteredText: provider == "openai", CapabilityProfile: profile, ModelAction: "register", Channel: d.PlatformChannel{ConnectionID: c, Organizations: []string{}}, TextModel: &d.PlatformTextModelInput{Model: model, Organizations: []string{}}}, allow)
		require.NoError(t, err)
		deployment.Accounts = append(deployment.Accounts, qualified.TextTestAccount{ConnectionID: c, Provider: provider, CredentialRevision: 1})
	}
	// Public reads are independent of model requests. Neither transport may see
	// the other's authorization. These are new IDs absent from deployment data.
	var lookups atomic.Int32
	var offline atomic.Bool
	docs := platformProbeRoundTrip(func(r *http.Request) (*http.Response, error) {
		lookups.Add(1)
		require.Empty(t, r.Header.Get("Authorization"))
		require.Empty(t, r.Header.Get("Cookie"))
		require.Equal(t, http.MethodGet, r.Method)
		if offline.Load() {
			return nil, context.DeadlineExceeded
		}
		body := officialPricingFixture(t, r)
		if rollback && strings.HasSuffix(r.URL.Path, "/future-openai.md") {
			if newSnapshot.Load() {
				body = strings.Replace(body, "Default snapshot: `future-openai`", "Default snapshot: `future-openai-2026-01-01`", 1)
			}
			body = strings.Replace(body, "- Output modalities: text\n", "- Output modalities: text\n- 400,000 context window\n- Maximum input tokens: 272,000\n- 128,000 max output tokens\n", 1) + "\n## Supported features\n\n- structured_outputs\n"
		}
		if changedTable.Load() && r.URL.Path == "/api/docs/pricing.md" {
			body = strings.Replace(body, "| other | $2 |", "| other | $3 |", 1)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/markdown; charset=UTF-8"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	deployment.Source = "official-public-v1"
	deployment.EnterpriseRates = automatic
	if rollback {
		deployment.OpenAIEnterpriseText = true
		f.platform.FixedMiniPurposes = &qualified.FixedMiniPurposes{OrganizationID: "trial", ConnectionID: connA, CredentialRevision: 1, PriceID: "mini-price"}
	}
	f.platform.TextTests, err = qualified.NewTextTests(deployment, ledger, f.channels, transport, docs)
	require.NoError(t, err)
	auth, e := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, e)
	grant := authidentity.OrganizationGrant{AuthorizationID: member, OrganizationID: org, ProjectID: project, Roles: []string{"platform_admin"}}
	loader := &mountedGrantLoader{grants: []authidentity.OrganizationGrant{grant}}
	m := modelRoutePricingModule{authorizer: auth, organizationResolver: workbenchcontext.NewResolver(loader, project, "v1", nil), services: ModelRoutePricingDependencies{Shared: f.service, Prices: f.prices, PlatformChannels: &PlatformModelChannels{Service: f.platform, MaintainerOrganization: org, ProjectID: project}}}
	viewer := authidentity.AuthenticatedIdentity{UserID: user, TenantID: org, HomeOrganizationID: org, EffectiveOrganizationID: org, EffectiveMemberID: member, Roles: grant.Roles, OrganizationGrants: []authidentity.OrganizationGrant{grant}, TokenExpiresAt: now.Add(time.Hour)}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if c.GetHeader("Authorization") != "Bearer synthetic-fixture" {
			c.AbortWithStatus(401)
			return
		}
		c.Request = c.Request.WithContext(authidentity.WithAuthenticatedIdentity(c.Request.Context(), viewer))
	})
	for _, r := range m.routes() {
		router.Handle(r.Method, r.Path, r.Handler)
	}
	hit := func(callCtx context.Context, method, part, key string, input any) (int, qualified.TextTestView) {
		var body []byte
		if input != nil {
			body, _ = json.Marshal(input)
		}
		req := httptest.NewRequest(method, modelRouteBase+part, bytes.NewReader(body)).WithContext(callCtx)
		req.Header.Set("Authorization", "Bearer synthetic-fixture")
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
			req.Header.Set("Content-Type", "application/json")
		}
		req.Header.Set("X-Expected-Member-ID", member)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		var result struct {
			Result qualified.TextTestView
		}
		if rr.Code == 200 {
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &result))
		}
		return rr.Code, result.Result
	}

	act := func(conn, model, key string, in *qualified.FixedMiniInput, receipt bool) (int, qualified.TextTestView) {
		path := "/platform-channels/" + conn + "/text-test"
		if in == nil {
			param := "offerKey"
			if receipt {
				param = "requestKey"
			}
			return hit(ctx, "GET", path+"?model="+model+"&"+param+"="+key, "", nil)
		}
		return hit(ctx, "POST", path, key, struct {
			*qualified.FixedMiniInput
			Member string `json:"expectedMemberId"`
		}{in, member})
	}
	start := func(c, model string) string {
		key := uuid.NewString()
		before := calls.Load()
		code, v := act(c, model, key, nil, false)
		require.Equal(t, 200, code)
		require.Equal(t, "ready", v.Status, "%+v", v)
		require.NotNil(t, v.Offer)
		require.Equal(t, before, calls.Load())
		cmd := &qualified.FixedMiniInput{PlatformOpenAITextProbeInput: qualified.PlatformOpenAITextProbeInput{Model: model, ModelVersion: v.ModelVersion, CredentialRevision: v.CredentialRevision, OfferID: v.Offer.ID}, QuoteToken: v.Offer.QuoteToken}
		firstReads := lookups.Load()
		badCode, mismatch := act(c, model, uuid.NewString(), cmd, false)
		require.Equal(t, 200, badCode)
		require.Equal(t, "price-expired", mismatch.Reason)
		expired := *cmd
		expired.QuoteToken = "no-longer-current"
		badCode, unsent := act(c, model, key, &expired, false)
		require.Equal(t, 200, badCode)
		require.Equal(t, "unavailable", unsent.Status)
		require.Equal(t, "account-changed", unsent.Reason)
		require.Equal(t, before, calls.Load())
		code, v = act(c, model, key, cmd, false)
		require.Equal(t, 200, code)
		if malformed.Load() {
			require.Equal(t, "unknown", v.Status, "%+v", v)
		} else {
			require.Equal(t, "verified", v.Status, "%+v", v)
			require.NotNil(t, v.Usage)
			require.Equal(t, 26, v.Usage.Total)
			require.Equal(t, "OK", v.Response)
			require.Positive(t, v.CostMicros)
			if automatic {
				want := "automatic"
				if c == connB {
					want = "draft"
				}
				if rollback {
					want = "pending"
				}
				require.Equal(t, want, v.EnterprisePrice, "%+v", v)
				if want == "automatic" {
					require.NotEmpty(t, v.NextModelVersion)
					require.NotEqual(t, v.ModelVersion, v.NextModelVersion)
				} else {
					require.Empty(t, v.NextModelVersion)
				}
				v.NextModelVersion = "" // A replay is never a continuation grant.
				v.EnterprisePrice = ""  // the original receipt does not run price maintenance
			}
		}
		after := calls.Load()
		require.Greater(t, after, before)
		code, read := act(c, model, key, nil, true)
		require.Equal(t, 200, code)
		require.Equal(t, v, read)
		code, read = act(c, model, key, cmd, false)
		require.Equal(t, 200, code)
		require.Equal(t, v, read)
		require.Equal(t, after, calls.Load())
		require.Equal(t, firstReads, lookups.Load(), "POST or receipt read performed a public lookup")
		return key
	}
	require.Zero(t, lookups.Load())
	offline.Store(true)
	_, missing := act(connA, "future-openai", uuid.NewString(), nil, false)
	require.Equal(t, "price-unavailable", missing.Reason)
	require.Nil(t, missing.Offer)
	require.Zero(t, calls.Load())
	offline.Store(false)
	// A process restart must not reprice a previously issued offer on POST.
	lostKey := uuid.NewString()
	_, beforeRestart := act(connA, "future-openai", lostKey, nil, false)
	require.NotNil(t, beforeRestart.Offer)
	priorReads := lookups.Load()
	f.platform.TextTests, err = qualified.NewTextTests(deployment, ledger, f.channels, transport, docs)
	require.NoError(t, err)
	_, gone := act(connA, "future-openai", lostKey, &qualified.FixedMiniInput{PlatformOpenAITextProbeInput: qualified.PlatformOpenAITextProbeInput{Model: beforeRestart.Model, ModelVersion: beforeRestart.ModelVersion, CredentialRevision: beforeRestart.CredentialRevision, OfferID: beforeRestart.Offer.ID}, QuoteToken: beforeRestart.Offer.QuoteToken}, false)
	require.Equal(t, "price-expired", gone.Reason)
	require.Equal(t, priorReads, lookups.Load())
	require.Zero(t, calls.Load())
	// A new public price document may arrive while the count is in flight.
	// The payer must be released only for a known non-dispatch.
	staleKey := uuid.NewString()
	_, oldQuote := act(connA, "future-openai", staleKey, nil, false)
	require.NotNil(t, oldQuote.Offer)
	duringCount = func() {
		// Loss of authorization inside the transaction rolls back only the
		// count update. A stale counter cannot clear a newer generation.
		invocationID := ai.TextTestInvocationID(staleKey)
		pending, found, err := ledger.FindPlatformVerificationInvocation(ctx, org, member, invocationID, "")
		require.NoError(t, err)
		require.True(t, found)
		err = ledger.CommitTextTestCount(ctx, pending, 24, func(context.Context) bool { return false })
		require.ErrorIs(t, err, store.ErrTextTestCountRejected)
		rolledBack, found, err := ledger.FindPlatformVerificationInvocation(ctx, org, member, invocationID, "")
		require.NoError(t, err)
		require.True(t, found)
		require.Zero(t, rolledBack.PlatformVerification.TextTest.InputCount)
		changedTable.Store(true)
		_, updated := act(connA, ai.OpenAIFixedMiniDiagnosticModel, uuid.NewString(), nil, false)
		require.NotNil(t, updated.Offer)
	}
	staleCommand := &qualified.FixedMiniInput{PlatformOpenAITextProbeInput: qualified.PlatformOpenAITextProbeInput{Model: oldQuote.Model, ModelVersion: oldQuote.ModelVersion, CredentialRevision: oldQuote.CredentialRevision, OfferID: oldQuote.Offer.ID}, QuoteToken: oldQuote.Offer.QuoteToken}
	_, aborted := act(connA, "future-openai", staleKey, staleCommand, false)
	duringCount = nil
	require.EqualValues(t, 1, calls.Load(), "must not generate")
	require.Equal(t, "failed", aborted.Status)
	require.Equal(t, "rejected_before_dispatch", aborted.Reason)
	_, replayed := act(connA, "future-openai", staleKey, staleCommand, false)
	require.Equal(t, aborted, replayed)
	require.EqualValues(t, 1, calls.Load())
	if rollback {
		writer := &revokeAfterLink{Repository: f.platform.Writer}
		f.platform.Writer = writer
		originalKey := start(connA, "future-openai")
		require.True(t, writer.staged)
		_, err := f.prices.Current(ctx)
		require.ErrorIs(t, err, d.ErrNotFound)
		original, e := f.platform.Reader.Current(ctx, d.PlatformRegisteredTextScope(connA))
		require.NoError(t, e)
		require.Empty(t, original.Payload.PlatformChannel.TextModels[0].PriceID)
		before := calls.Load()
		saved := original.Payload.PlatformChannel.TextModels[0]
		version := saved.Version
		recoverPrice := func() (int, qualified.TextTestView) {
			return hit(ctx, "POST", "/platform-channels/"+connA+"/recover-text-price", uuid.NewString(), map[string]any{"expectedMemberId": member, "model": saved.Model, "modelVersion": version, "credentialRevision": "1"})
		}
		// No price can be published without current live write authority.
		loader.grants = nil
		code, _ := recoverPrice()
		require.Equal(t, http.StatusForbidden, code)
		loader.grants = []authidentity.OrganizationGrant{grant}
		f.platform.Writer = writer.Repository
		restart := func() {
			f.platform.TextTests, err = qualified.NewTextTests(deployment, ledger, f.channels, transport, docs)
			require.NoError(t, err)
		}
		restart()
		offline.Store(true)
		checkPending := func(want int) {
			reads := lookups.Load()
			req := httptest.NewRequest("GET", modelRouteBase+"/platform-channels", nil)
			req.Header.Set("Authorization", "Bearer synthetic-fixture")
			rr := httptest.NewRecorder()
			router.ServeHTTP(rr, req)
			require.Equal(t, 200, rr.Code)
			var data struct {
				Channels []struct {
					Pending []qualified.PendingTextPrice `json:"pendingTextPrices"`
				}
			}
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &data))
			total := 0
			for _, ch := range data.Channels {
				for _, item := range ch.Pending {
					require.Equal(t, saved.Model, item.Model)
					require.Equal(t, saved.Version, item.ModelVersion)
					total++
				}
			}
			require.Equal(t, want, total)
			require.NotContains(t, rr.Body.String(), originalKey)
			require.Equal(t, reads, lookups.Load())
		}
		// A legitimate text test does not authorize a different ability,
		// even when the caller knows the current versions.
		path := "/platform-channels/" + connA + "/abilities?model=" + saved.Model + "&credentialRevision=1&modelVersion=" + version
		reads := lookups.Load()
		for _, suffix := range []string{"&recover=text", "&recover=vision&recover=generation", "&recover=editing&unexpected=1", ""} {
			status, _ := hit(ctx, "GET", path+suffix, "", nil)
			require.Equal(t, http.StatusBadRequest, status, suffix)
		}
		req := httptest.NewRequest("GET", modelRouteBase+path+"&recover=vision", nil)
		req.Header.Set("Authorization", "Bearer synthetic-fixture")
		req.Header.Set("X-Expected-Member-ID", member)
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, req)
		require.Equal(t, http.StatusOK, rr.Code)
		var result struct{ Status, Ability, Model, ModelVersion, CredentialRevision, ConnectionID, MemberID string }
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &result))
		require.Equal(t, []string{"changed", "vision", saved.Model, version, "1", connA, member}, []string{result.Status, result.Ability, result.Model, result.ModelVersion, result.CredentialRevision, result.ConnectionID, result.MemberID})
		require.Equal(t, reads, lookups.Load())
		require.Equal(t, before, calls.Load())
		checkPending(1)
		code, pending := recoverPrice()
		require.Equal(t, 200, code)
		require.Equal(t, "pending", pending.Status)
		offline.Store(false)
		restart()
		version = "stale"
		code, stale := recoverPrice()
		require.Equal(t, 200, code)
		require.Equal(t, "changed", stale.Status)
		version = saved.Version
		newSnapshot.Store(true)
		_, different := recoverPrice()
		require.Equal(t, "changed", different.Status)
		checkPending(0)
		newSnapshot.Store(false)
		restart()
		checkPending(1)
		_, err = f.prices.Current(ctx)
		require.ErrorIs(t, err, d.ErrNotFound)
		results := make(chan string, 2)
		for range 2 {
			go func() {
				code, recovered := recoverPrice()
				if code != 200 {
					results <- "failed"
					return
				}
				results <- recovered.Status
			}()
		}
		first, second := <-results, <-results
		require.Contains(t, []string{first, second}, "linked")
		require.Subset(t, []string{"linked", "pending"}, []string{first, second})
		checkPending(0)
		price, err := f.prices.Current(ctx)
		require.NoError(t, err)
		require.Len(t, price.Payload.PlatformPrices.Automatic, 1)
		a := price.Payload.PlatformPrices.Automatic[0]
		require.Equal(t, ai.PlatformOpenAITextPolicy, a.OpenAIProtocol)
		require.Equal(t, "auto-rate-"+originalKey, price.Key)
		current, err := f.platform.Reader.Current(ctx, d.PlatformRegisteredTextScope(connA))
		require.NoError(t, err)
		require.Equal(t, price.Key, current.Key)
		require.Equal(t, price.Fingerprint, current.Fingerprint)
		require.Equal(t, a.PriceID, current.Payload.PlatformChannel.TextModels[0].PriceID)
		require.Empty(t, current.Payload.PlatformChannel.TextModels[0].Organizations)
		restart()
		_, again := recoverPrice()
		require.Equal(t, "linked", again.Status)
		head, err := f.prices.Current(ctx)
		require.NoError(t, err)
		require.Equal(t, price.ID, head.ID)
		_, skip := act(connA, saved.Model, uuid.NewString(), nil, false)
		require.Equal(t, "already-verified", skip.Reason)
		require.Nil(t, skip.Offer)
		require.Equal(t, before, calls.Load())
		return
	}
	first := start(connA, "future-openai")
	if automatic {
		current, err := f.prices.Current(ctx)
		require.NoError(t, err)
		s := current.Payload.PlatformPrices
		require.Len(t, s.Automatic, 1)
		a := s.Automatic[0]
		require.Equal(t, "future-openai", a.Model)
		require.NotEmpty(t, a.PriceID)
		require.Equal(t, connA, a.ConnectionID)
		r, e := f.platform.Reader.Current(ctx, d.PlatformRegisteredTextScope(connA))
		require.NoError(t, e)
		m := r.Payload.PlatformChannel.TextModels[0]
		require.Empty(t, m.Organizations)
		require.Equal(t, m.PriceID, a.PriceID)
		require.Equal(t, m.Version, a.ModelVersion)
	}
	f.platform.TextTests, err = qualified.NewTextTests(deployment, ledger, f.channels, transport, docs)
	require.NoError(t, err)
	offline.Store(true)
	_, old := act(connA, "future-openai", first, nil, true)
	require.Equal(t, "verified", old.Status)
	require.EqualValues(t, 28, old.CostMicros)
	offline.Store(false)
	_, skipped := act(connA, "future-openai", uuid.NewString(), nil, false)
	require.Equal(t, "already-verified", skipped.Reason)
	require.Nil(t, skipped.Offer)
	require.Nil(t, skipped.Usage)
	require.Zero(t, skipped.CostMicros)
	info, err := f.platform.AccountAbilities(ctx, deployment.Operator, connA, "future-openai", false, allow)
	require.NoError(t, err)
	require.True(t, info.TextVerified, "current successful receipt with no enterprise grant")
	start(connB, "future-bailian")
	start(connA, ai.OpenAIFixedMiniDiagnosticModel)
	if automatic {
		before, err := f.prices.Current(ctx)
		require.NoError(t, err)
		require.Len(t, before.Payload.PlatformPrices.Automatic, 3)
		require.NotNil(t, before.Payload.PlatformPrices.Automatic[1].Draft)
		require.Equal(t, connB, before.Payload.PlatformPrices.Automatic[1].ConnectionID)
		require.NoError(t, f.platform.RefreshEnterprisePrices(ctx))
		after, err := f.prices.Current(ctx)
		require.NoError(t, err)
		require.Equal(t, before.ID, after.ID)
	}
	legacyCode, _ := hit(ctx, "POST", "/platform-channels/"+connA+"/openai-fixed-mini-diagnostic", uuid.NewString(), map[string]string{"expectedMemberId": member})
	require.Equal(t, http.StatusConflict, legacyCode)
	require.EqualValues(t, 6, calls.Load())
	// A new policy invalidates the old proof. Preserve separate coverage
	// of a paid malformed reply and the same-payer budget guard.
	deployment.Version = "test-prices-2"
	f.platform.TextTests, err = qualified.NewTextTests(deployment, ledger, f.channels, transport, docs)
	require.NoError(t, err)
	malformed.Store(true)
	start(connA, "future-openai")
	require.EqualValues(t, 8, calls.Load())
	key := uuid.NewString()
	_, v := act(connA, "future-openai", key, nil, false)
	require.NotNil(t, v.Offer)
	_, v = act(connA, "future-openai", key, &qualified.FixedMiniInput{PlatformOpenAITextProbeInput: qualified.PlatformOpenAITextProbeInput{Model: v.Model, ModelVersion: v.ModelVersion, CredentialRevision: v.CredentialRevision, OfferID: v.Offer.ID}, QuoteToken: v.Offer.QuoteToken}, false)
	require.Equal(t, "prior-test-awaits-verification", v.Reason)
	require.EqualValues(t, 8, calls.Load())
	loader.grants = nil
	code, _ := act(connA, "future-openai", uuid.NewString(), nil, false)
	require.NotEqual(t, 200, code)
	require.EqualValues(t, 8, calls.Load())
}

func officialPricingFixture(t *testing.T, r *http.Request) string {
	var body string
	switch r.URL.String() {
	case "https://developers.openai.com/api/docs/pricing.md":
		body = `# Pricing

    Prices per 1M tokens.

Standard

### Standard pricing data

| Model | Short context input | Short context output | Short context cached input | Short context 30m write | Short context 12h write | Long context input | Long context output | Long context cached input | Long context 30m write | Long context 12h write |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| other | $2 | $10 | $0.10 | $2.5 | $5 | $4 | $15 | $0.2 | $5 | $10 |

| Model | Input | Output | Cached input |
| --- | --- | --- | --- |
| future-openai | $1 | $2 | $0.1 |
| gpt-5.4-mini | $0.75 | $4.50 | $0.075 |
`
	case "https://developers.openai.com/api/docs/models/future-openai.md", "https://developers.openai.com/api/docs/models/gpt-5.4-mini.md":
		slug, input, output, cached, snapshot := "future-openai", "1", "2", "0.1", "future-openai"
		if strings.HasSuffix(r.URL.Path, "/gpt-5.4-mini.md") {
			slug, input, output, cached, snapshot = "gpt-5.4-mini", "0.75", "4.5", "0.075", ai.OpenAIFixedMiniDiagnosticModel
		}
		body = fmt.Sprintf("Model ID: `%s`\n\n## Model details\n\n- Default snapshot: `%s`\n- Input modalities: text\n- Output modalities: text\n\n"+
			"## Pricing\n\n### Text tokens\n\n| Metric | Price | Unit |\n| --- | ---: | --- |\n| Input | $%s | 1M tokens |\n| Cached input | $%s | 1M tokens |\n| Output | $%s | 1M tokens |\n\n"+
			"## Endpoints\n\n| Endpoint | Route | Support |\n| --- | --- | --- |\n| Responses | `v1/responses` | Supported |\n", slug, snapshot, input, cached, output)
	case "https://help.aliyun.com/zh/model-studio/model-pricing.md":
		body = `## 文本生成-千问
### 新模型
<Tabs><Tab title="华北2（北京）">
<table><thead><tr><th>模型 ID（Model ID）</th><th>输入单价（每百万Token）</th><th>输出单价（每百万Token）</th></tr></thead>
<tbody><tr><td>future-bailian</td><td>1元</td><td>2元</td></tr></tbody></table></Tab></Tabs>`
	default:
		t.Fatal("invalid document address")
	}
	return body
}
