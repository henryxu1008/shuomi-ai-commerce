//go:build integration

package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
	"gorm.io/gorm"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	routestore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"github.com/stretchr/testify/require"
)

func fixedMiniPurposeDefinitions(org string) []qualified.Definition {
	chat, content, research, selection := ai.OperationAIWorkbenchChatPlan, ai.OperationProductContentDecision, ai.OperationProductResearchDecision, ai.OperationProductSelectionDecision
	var defs []qualified.Definition
	for _, spec := range []struct {
		op             ai.Operation
		prompt, schema string
	}{
		{chat, "ai-workbench-chat-plan-v4", "ai-workbench-plan-decision-v1"},
		{content, "product-content-agent-v1", "product-content-action-v1"},
		{selection, "product-selection-prompt-v1", "product-selection-action-v1"},
		{research, "market-research-prompt-v1", "market-research-action-v1"},
	} {
		profile := ai.ModelProfile{ClientName: "fixture-" + string(spec.op), ProviderID: "openai", ModelID: ai.SingleImageMiniModel,
			AdapterKind: "openai-compatible", RoutingPolicyVersion: "route", AdapterPolicyVersion: ai.OpenAIMiniTextPolicy, UsageMappingVersion: "openai-text-v1", PromptVersion: spec.prompt, OutputSchemaVersion: spec.schema,
			MaximumPromptTokens: 16384, MaximumCompletionTokens: 4096, MaximumInputBytes: 65536, MaximumOutputBytes: 16384, DeadlineBound: 30 * time.Second}
		if spec.op == research || spec.op == selection {
			profile.BillingMode = ai.ModelUsageOnly
			profile.AdapterPolicyVersion = governed.OwnedDecisionPolicy
		} else {
			profile.Currency, profile.CostPricingVersion = "USD", "mini-usd"
			profile.InputMicrosPerMillion, profile.OutputMicrosPerMillion = 750000, 4500000
		}
		defs = append(defs, qualified.Definition{Scope: d.Scope{OrganizationID: org, Capability: string(spec.op)}, Text: &governed.RoutePolicy{Profile: profile, AdmittedEndpointIdentityDigest: governed.EndpointIdentityDigest(cred.OfficialOpenAIBaseURL)}, MaximumCostMicros: 61440})
	}
	return defs
}

func fixedMiniPriceBook(now time.Time, price, conn string) d.PlatformPricesInput {
	return d.PlatformPricesInput{ExpectedRevision: d.NoRevision, Prices: []d.PublishedModelPrice{{
		ID: price, PlatformConnectionID: conn, Provider: "openai", Model: ai.SingleImageMiniModel, Channel: cred.OfficialOpenAIChannel, Region: "global", ServiceType: "standard-sync", Currency: "USD", UsageVersion: "openai-text-v1", Rates: ai.OfficialModelRates{InputText: 750000, CachedInputText: 75000, OutputText: 4500000}, SourceURL: "https://developers.openai.com/api/docs/models/gpt-5.4-mini", VerifiedAt: now, EffectiveFrom: now.Add(-time.Minute), EffectiveUntil: now.Add(time.Hour),
	}}, FX: []d.PublishedFXRate{{Currency: "USD", CNYMicrosPerCurrencyUnit: 6706000, SourceURL: "https://www.chinamoney.com.cn/", RateDate: now.Format("2006-01-02"), VerifiedAt: now, EffectiveFrom: now.Add(-time.Minute), EffectiveUntil: now.Add(time.Hour)}}}
}

// Start with only the content title enabled. Opening the second consumer must
// preserve the original pin and receipt until the member explicitly unifies it.
func selectProductTitleHTTP(t *testing.T, service *d.SharedModelService, org string, ref d.ModelBindingReference) {
	t.Helper()
	const base = "/enterprise/model-purposes"
	live := &imagePurposeLiveResolver{}
	request := newPurposeHTTPClient(t, service, live)
	pin := func(purpose string) string {
		t.Helper()
		res := request("GET", base+"/options/"+purpose, org, "", "")
		require.Equal(t, 200, res.Code, res.Body.String())
		var out struct{ View d.ModelPurposeView }
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &out))
		require.Len(t, out.View.Rows, 1)
		require.Equal(t, purpose, out.View.Rows[0].Purpose)
		if purpose == d.ProductTitlePurpose {
			require.NotNil(t, out.View.Rows[0].SeparateTitleSettings)
			require.Nil(t, out.View.Rows[0].Current)
		}
		for _, opt := range out.View.Options {
			if opt.Reference == ref {
				b, err := json.Marshal(struct {
					d.ModelPurposeInput
					ExpectedMemberID string `json:"expectedMemberId"`
				}{d.ModelPurposeInput{Purpose: purpose, ExpectedRevision: out.View.Revision, Reference: &ref, Quote: opt.Quote}, "member-a"})
				require.NoError(t, err)
				return string(b)
			}
		}
		t.Fatalf("missing title candidate for %s", purpose)
		return ""
	}
	post := func(key, body string, status int) string {
		t.Helper()
		res := request("POST", base+"/select", org, key, body)
		require.Equal(t, status, res.Code, res.Body.String())
		return res.Body.String()
	}
	catalog := service.Catalog.(*qualified.SharedCatalog)
	enabled := catalog.PurposeEnabled
	catalog.PurposeEnabled = func(o string, op ai.Operation) bool { return op != ai.OperationProductAgentDecision && enabled(o, op) }
	legacy := post("content-only", pin(ai.ContentTitle), 200)
	catalog.PurposeEnabled = enabled
	q, _, err := service.ReadModelPurpose(t.Context(), org, ai.OperationProductAgentDecision, "")
	require.NoError(t, err)
	require.NotEqual(t, ref, q.Reference)
	require.Equal(t, ai.ModelUsageOnly, q.TextProfiles[string(ai.OperationProductAgentDecision)].BillingMode)
	q, _, err = service.ReadModelPurpose(t.Context(), org, ai.OperationProductContentDecision, ai.ContentTitle)
	require.NoError(t, err)
	require.Equal(t, ref, q.Reference)
	choice := pin(d.ProductTitlePurpose)
	for _, purpose := range []string{ai.ContentTitle, string(ai.OperationProductAgentDecision)} {
		post("split-"+purpose, strings.Replace(choice, d.ProductTitlePurpose, purpose, 1), 404)
	}
	live.revoked = true
	post("revoked", choice, 403)
	live.revoked = false
	saved := post("unified", choice, 200)
	var receipt struct {
		Purpose   string
		Reference d.ModelBindingReference
	}
	require.NoError(t, json.Unmarshal([]byte(saved), &receipt))
	require.Equal(t, d.ProductTitlePurpose, receipt.Purpose)
	require.Equal(t, ref, receipt.Reference)
	require.JSONEq(t, saved, post("unified", choice, 200))
	require.JSONEq(t, saved, request("GET", base+"/receipts/unified", org, "", "").Body.String())
	require.JSONEq(t, legacy, request("GET", base+"/receipts/content-only", org, "", "").Body.String())
	require.Equal(t, 404, request("GET", base+"/receipts/unified", "other", "", "").Code)
}

// The same original platform registration, public observations and durable
// billing ledger back both the authorization test and the business fixture.
func verifyPlatformCommerceFixture(t *testing.T, f responsesFixture, cfg qualified.TextTestConfig, ledger *aistore.GormInvocationRecorder, model, snapshot, conn, token string, docs http.RoundTripper) {
	t.Helper()
	ctx, op := t.Context(), cfg.Operator
	auth := func(context.Context) bool { return true }
	answer := `{"action":{"kind":"prepare","operation":{"id":"collection.create_own_product","version":"v1.0.0"},"args":{"title":"Fixture bin","description":"","brand":null,"attributes":[],"questions":[],"variants":[{"attributes":[{"name":"Color","value":"Red"}],"evidence":"Red R stock 0","sku":"R","priceSuggestion":null,"stockSuggestion":{"quantity":0,"evidence":"stock 0"}},{"attributes":[{"name":"Color","value":"Blue"}],"evidence":"Blue B","sku":"B","priceSuggestion":null,"stockSuggestion":null}]}}}`
	channel, expectedReads, expectedCost := cred.OfficialOpenAIChannel, 1, 35
	if cfg.Accounts[0].Provider == "bailian" {
		channel, expectedReads, expectedCost = providerpreset.PlatformBailianTextSetup, 0, 36
	}
	reads, generated := 0, 0
	probe := platformProbeRoundTrip(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, "Bearer "+token, req.Header.Get("Authorization"))
		if channel == providerpreset.PlatformBailianTextSetup {
			require.Equal(t, "/compatible-mode/v1/chat/completions", req.URL.Path)
			generated++
			body := fmt.Sprintf(`{"object":"chat.completion","model":%q,"choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":%q}}],"usage":{"prompt_tokens":24,"completion_tokens":6,"total_tokens":30}}`, model, answer)
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		}
		require.Equal(t, "api.openai.com", req.URL.Host)
		var wire map[string]json.RawMessage
		require.NoError(t, json.NewDecoder(req.Body).Decode(&wire))
		require.JSONEq(t, ai.CommerceDecisionFormatV2, string(wire["text"]))
		require.NotContains(t, wire, "tools")
		var body string
		switch req.URL.Path {
		case "/v1/responses/input_tokens":
			reads++
			body = `{"object":"response.input_tokens","input_tokens":24}`
		case "/v1/responses":
			generated++
			require.Equal(t, "256", string(wire["max_output_tokens"]))
			pending, found, err := ledger.FindPlatformVerificationInvocation(ctx, op.Organization, op.Member, req.Header.Get("X-Client-Request-Id"), "")
			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, ai.ModelPlatformVerification, pending.BillingMode)
			require.EqualValues(t, 24, pending.PlatformVerification.TextTest.InputCount)
			require.Nil(t, pending.PlatformVerification.TextTest.Owned)
			require.NotNil(t, pending.PlatformVerification.TextTest.PlatformCommerce)

			body = fmt.Sprintf(`{"id":"resp_fixture","object":"response","model":%q,"status":"completed","service_tier":"default","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":24,"input_tokens_details":{"cached_tokens":2},"output_tokens":6,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":30}}`, snapshot, answer)
		default:
			t.Fatalf("unexpected test destination %s", req.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	public := platformProbeRoundTrip(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() == "https://help.aliyun.com/zh/model-studio/text-generation-model.md" {
			require.Empty(t, req.Header.Get("Authorization"))
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/markdown"}}, Body: io.NopCloser(strings.NewReader("## 文本生成\n"))}, nil
		}
		response, err := docs.RoundTrip(req)
		require.NoError(t, err)
		raw, err := io.ReadAll(response.Body)
		require.NoError(t, err)
		require.NoError(t, response.Body.Close())
		body := string(raw)
		if strings.HasSuffix(req.URL.Path, "/"+model+".md") {
			body = strings.Replace(body, "- Output modalities: text\n", "- Output modalities: text\n- 400,000 context window\n- Maximum input tokens: 272,000\n- 128,000 max output tokens\n", 1) + "\n## Supported features\n\n- structured_outputs\n"
		}
		response.Body = io.NopCloser(strings.NewReader(body))
		return response, nil
	})
	restart := func() {
		var err error
		f.platform.TextTests, err = qualified.NewTextTests(cfg, ledger, f.channels, probe, public)
		require.NoError(t, err)
		require.NoError(t, f.platform.TextTests.EnableOwnedCommerceActionTests(op.Project))
	}
	restart()
	detail, err := f.platform.AccountAbilities(ctx, op, conn, model, false, auth)
	require.NoError(t, err)
	require.True(t, detail.TextVerified)
	require.True(t, detail.CommerceActionTestEnabled)
	require.False(t, detail.CommerceActionCurrent)
	const action = ai.CommerceActionTestAbilityV2
	offer := func(key string) *qualified.FixedMiniInput {
		v, err := f.platform.TestAccountAbility(ctx, op, conn, model, key, action, false, nil, auth, false)
		require.NoError(t, err)
		require.NotNil(t, v.Offer, "%+v", v)
		require.Equal(t, detail.ModelVersion, v.ModelVersion)
		return &qualified.FixedMiniInput{PlatformOpenAITextProbeInput: qualified.PlatformOpenAITextProbeInput{Model: model, ModelVersion: v.ModelVersion, CredentialRevision: v.CredentialRevision, OfferID: v.Offer.ID}, QuoteToken: v.Offer.QuoteToken}
	}
	key1, key2 := uuid.NewString(), uuid.NewString()
	cmd, duplicate := offer(key1), offer(key2)
	_, err = f.platform.TestAccountAbility(ctx, op, conn, model, key1, action, false, cmd, func(context.Context) bool { return false }, false)
	require.ErrorIs(t, err, qualified.ErrModelQueryForbidden)
	require.Zero(t, reads)
	v, err := f.platform.TestAccountAbility(ctx, op, conn, model, key1, action, false, cmd, auth, false)
	require.NoError(t, err)
	require.Equal(t, "verified", v.Status, "%+v", v)
	require.EqualValues(t, expectedCost, v.CostMicros)
	skipped, err := f.platform.TestAccountAbility(ctx, op, conn, model, key2, action, false, duplicate, auth, false)
	require.NoError(t, err)
	require.Equal(t, "already-verified", skipped.Reason)
	restart()
	replay, err := f.platform.TestAccountAbility(ctx, op, conn, model, key1, action, true, nil, auth, false)
	require.NoError(t, err)
	require.Equal(t, v, replay)
	skipped, err = f.platform.TestAccountAbility(ctx, op, conn, model, uuid.NewString(), action, false, nil, auth, false)
	require.NoError(t, err)
	require.Equal(t, "already-verified", skipped.Reason)
	detail, err = f.platform.AccountAbilities(ctx, op, conn, model, false, auth)
	require.NoError(t, err)
	require.True(t, detail.TextVerified)
	require.True(t, detail.CommerceActionCurrent)
	require.Equal(t, expectedReads, reads)
	require.Equal(t, 1, generated)
	f.platform.Catalog.RefreshCommerceDocuments(ctx, channel, model, auth)
}

func TestFixedMiniEnterprisePurposes(t *testing.T) {
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Second)
	f := newResponsesFixture(t)
	const org = "B"
	const price = "mini-account-price"
	chat, content, research, selection := ai.OperationAIWorkbenchChatPlan, ai.OperationProductContentDecision, ai.OperationProductResearchDecision, ai.OperationProductSelectionDecision
	defs := fixedMiniPurposeDefinitions(org)
	c, err := qualified.NewCatalog(defs)
	require.NoError(t, err)
	repo := f.platform.Writer.(*routestore.Store)
	local, err := f.management.CreateRegistration(ctx, org, "admin", uuid.NewString(), cred.RegistrationInput{Name: "Owned", Template: cred.OfficialMiniTemplate, APIKey: "synthetic-owned"})
	require.NoError(t, err)
	owned, err := repo.WriteManagedBinding(ctx, d.ManagedBindingCommand{OrganizationID: org, ActorID: "admin", ConnectionID: local.Connection.ConnectionID, RequestKey: uuid.NewString(), Input: d.ManagedBindingInput{Action: "attach", ExpectedRevision: local.Connection.Revision}}, func(string) error { return nil })
	require.NoError(t, err)
	catalog := f.platform.Catalog
	catalog.Managed.Catalog, catalog.Catalog = c, c
	catalog.PurposeEnabled = func(string, ai.Operation) bool { return true }
	catalog.ExplicitTitleOrganizations = []string{org}
	catalog.TitleMaximumTokens, catalog.TitleMaximumCostMicros, catalog.TitleCurrency = 40960, 61440, "USD"
	choices, err := f.service.TextChoices(ctx, org)
	require.NoError(t, err)
	require.Len(t, choices.Options, 1)
	_, err = f.service.ChooseText(ctx, org, "admin", uuid.NewString(), d.TextChoiceInput{ExpectedRevision: choices.Revision, Reference: owned.Reference(), Quote: choices.Options[0].Quote})
	require.NoError(t, err)
	reg, err := f.management.CreateRegistration(ctx, cred.PlatformOwner, "platform", uuid.NewString(), cred.RegistrationInput{Name: "Platform Mini", Template: cred.OfficialMiniTemplate, APIKey: "fixture-platform-key"})
	require.NoError(t, err)
	conn := reg.Connection.ConnectionID
	book := fixedMiniPriceBook(now, price, conn)
	_, err = f.prices.Publish(ctx, "platform", uuid.NewString(), book)
	require.NoError(t, err)
	pub := d.PlatformChannel{ConnectionID: conn, PriceID: price, Organizations: []string{}}
	publish := func(rev string) (d.Revision, error) {
		return f.platform.Publish(ctx, "platform", uuid.NewString(), qualified.PlatformPublishInput{ExpectedRevision: rev, Channel: pub})
	}
	staged, err := publish(d.NoRevision)
	require.NoError(t, err)
	pub.Organizations = []string{org}
	_, err = publish(staged.ID)
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	f.platform.FixedMiniPurposes = &qualified.FixedMiniPurposes{OrganizationID: org, ConnectionID: conn, CredentialRevision: reg.Connection.Revision, PriceID: price}
	for _, tc := range []struct {
		name   string
		change func(*qualified.Definition)
	}{
		{"cost", func(d *qualified.Definition) { d.MaximumCostMicros = 30719 }},
		{"points", func(d *qualified.Definition) { d.MaximumMicropoints = 1 }},
		{"rate", func(d *qualified.Definition) { d.Text.Profile.InputMicrosPerMillion-- }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := append([]qualified.Definition(nil), defs...)
			copyPolicy := *bad[1].Text
			bad[1].Text = &copyPolicy
			tc.change(&bad[1])
			other, e := qualified.NewCatalog(bad)
			require.NoError(t, e)
			catalog.Catalog, catalog.Managed.Catalog = other, other
			defer func() { catalog.Catalog, catalog.Managed.Catalog = c, c }()
			_, e = publish(staged.ID)
			require.ErrorIs(t, e, d.ErrNeedsConfiguration)
		})
	}
	catalog.Now = func() time.Time { return now.Add(2 * time.Hour) }
	_, err = publish(staged.ID)
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	catalog.Now = nil
	pub.Organizations = []string{org, "unlisted"}
	_, err = publish(staged.ID)
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	pub.Organizations = []string{org}
	published, err := publish(staged.ID)
	require.NoError(t, err)
	require.Equal(t, pub.Organizations, published.Payload.PlatformChannel.Organizations)
	ref := pub.Reference()
	allow := func(context.Context) error { return nil }
	choices, err = f.service.TextChoices(ctx, org)
	require.NoError(t, err)
	_, err = f.service.ChooseText(ctx, org, "admin", uuid.NewString(), d.TextChoiceInput{ExpectedRevision: choices.Revision, Reference: ref, Quote: "forged"})
	require.ErrorIs(t, err, d.ErrConflict)
	setDefault := func(ref d.ModelBindingReference) {
		t.Helper()
		view, e := f.service.TextChoices(ctx, org)
		require.NoError(t, e)
		for _, option := range view.Options {
			if option.Reference == ref {
				require.True(t, option.Ready)
				require.NotEmpty(t, option.Quote)
				_, e = f.service.ChooseText(ctx, org, "admin", uuid.NewString(), d.TextChoiceInput{ExpectedRevision: view.Revision, Reference: ref, Quote: option.Quote})
				require.NoError(t, e)
				current, e := f.service.TextChoices(ctx, org)
				require.NoError(t, e)
				require.NotNil(t, current.Current)
				require.Equal(t, option, *current.Current)
				return
			}
		}
		t.Fatal("missing eligible default")
	}
	setDefault(ref)
	for _, op := range []ai.Operation{chat, content, ai.OperationProductAgentDecision, selection, research} {
		purpose := ""
		if op == content {
			purpose = ai.ContentTitle
		}
		q, _, e := f.service.ReadModelPurpose(ctx, org, op, purpose)
		if op == selection || op == research {
			require.ErrorIs(t, e, d.ErrNeedsConfiguration)
			continue
		}
		require.NoError(t, e)
		require.Equal(t, ref, q.Reference)
		require.Equal(t, cred.PlatformOwner, q.CredentialOwner)
	}
	_, _, err = f.service.ReadCategory(ctx, org, d.ModelCategoryText)
	require.ErrorIs(t, err, d.ErrNeedsConfiguration, "a purpose is still required at execution")
	setDefault(owned.Reference())
	choose := func(purpose string) {
		t.Helper()
		view, e := f.service.ModelPurposes(ctx, org, purpose)
		require.NoError(t, e)
		for _, opt := range view.Options {
			if opt.Reference == ref {
				require.Equal(t, purpose == string(chat), opt.PlainChatReady)
				require.NotEmpty(t, opt.Quote)
				_, e = f.service.ChooseModelPurpose(ctx, org, "admin", uuid.NewString(), d.ModelPurposeInput{Purpose: purpose, ExpectedRevision: view.Revision, Reference: &ref, Quote: opt.Quote}, allow)
				require.NoError(t, e)
				return
			}
		}
		t.Fatalf("missing fixed Mini for %s", purpose)
	}
	choose(string(chat))
	selectProductTitleHTTP(t, f.service, org, ref)
	all, err := f.service.ModelPurposes(ctx, org, "")
	require.NoError(t, err)
	for _, row := range all.Rows {
		require.NotNil(t, row.Default)
		require.Equal(t, owned.Reference(), row.Default.Reference)
		require.NotEqual(t, ai.ContentTitle, row.Purpose)
		require.NotEqual(t, string(ai.OperationProductAgentDecision), row.Purpose)
		if row.Purpose == string(chat) || row.Purpose == d.ProductTitlePurpose {
			require.True(t, row.Current.Ready)
			require.Equal(t, row.Purpose == string(chat), row.Current.PlainChatReady)
			if row.Purpose == string(chat) {
				require.True(t, row.Default.PlainChatReady)
			}
			require.Equal(t, ref, row.Current.Reference)
		} else {
			require.Equal(t, owned.Reference(), row.Current.Reference)
		}
	}
	choices, err = f.service.TextChoices(ctx, org)
	require.NoError(t, err)
	require.Len(t, choices.Options, 2)
	require.Equal(t, owned.Reference(), choices.Current.Reference)
	for _, op := range []ai.Operation{research, selection} {
		view, e := f.service.ModelPurposes(ctx, org, string(op))
		require.NoError(t, e)
		require.Len(t, view.Options, 1)
		require.Equal(t, owned.Reference(), view.Options[0].Reference)
		_, e = f.service.ChooseModelPurpose(ctx, org, "admin", uuid.NewString(), d.ModelPurposeInput{Purpose: string(op), ExpectedRevision: view.Revision, Reference: &ref, Quote: "forged"}, allow)
		require.ErrorIs(t, e, d.ErrNeedsConfiguration)
	}
	resolver, err := governed.NewManagedOrganizationRouteResolver(f.channels, qualified.SharedTextReader{Service: f.service})
	require.NoError(t, err)
	resolver = resolver.WithPlainReplyMetadata(f.channels)
	storeResolver := resolver.WithChatStoreIntent(org)
	storeInput := ai.TextInputIdentity{OrganizationID: org, Operation: ai.OperationAIWorkbenchStoreRoute}
	checkStoreIntent := func(t *testing.T) {
		t.Helper()
		require.Equal(t, governed.RouteAvailable, storeResolver.Readiness(ctx, storeInput))
		plain, e := resolver.Resolve(ctx, plainReplyRoute(org))
		require.NoError(t, e)
		route, e := storeResolver.Resolve(ctx, storeInput)
		require.NoError(t, e)
		require.Equal(t, plain.CredentialOwner, route.CredentialOwner)
		require.Equal(t, plain.TextPurposeSpendLimits, route.TextPurposeSpendLimits)
		if plain.CredentialOwner == cred.PlatformOwner {
			require.Positive(t, route.TextPurposeSpendLimits.MaximumCostMicros)
		}
		plain.Profile.PromptVersion, plain.Profile.OutputSchemaVersion = ai.StoreIntentPrompt, ai.StoreIntentSchema
		require.Equal(t, plain.Profile, route.Profile)
	}
	checkStoreIntent(t)
	var selected []ai.ModelProfile
	for _, op := range []ai.Operation{chat, content} {
		input := ai.TextInputIdentity{OrganizationID: org, Operation: op}
		if op == content {
			input.ModelPurpose = ai.ContentTitle
		}
		route, e := resolver.Resolve(ctx, input)
		require.NoError(t, e)
		require.Equal(t, cred.PlatformOwner, route.CredentialOwner)
		p := route.Profile
		require.True(t, governed.ValidRouteProfile(p, op))
		cost, e := p.MaximumCost()
		require.NoError(t, e)
		require.EqualValues(t, 30720, cost)
		require.EqualValues(t, 6706000, p.OfficialTariff.CNYMicrosPerCurrencyUnit)
		selected = append(selected, p)
	}
	require.True(t, sameMiniTextAllocationRoute(selected[0], selected[1]))
	const title = ai.OperationProductAgentDecision
	titleInput := ai.TextInputIdentity{OrganizationID: org, Operation: title, AgentRunID: "title-run"}
	checkTitle := func(want d.ModelBindingReference, specified bool) {
		t.Helper()
		view, e := f.service.ModelPurposes(ctx, org, d.ProductTitlePurpose)
		require.NoError(t, e)
		require.Len(t, view.Rows, 1)
		row := view.Rows[0]
		require.Equal(t, specified, row.Specified)
		require.Nil(t, row.SeparateTitleSettings)
		require.NotNil(t, row.Default)
		require.Equal(t, owned.Reference(), row.Default.Reference)
		require.NotNil(t, row.Current)
		require.True(t, row.Current.Ready, row.Current.Reason)
		require.Equal(t, want, row.Current.Reference)
		route, e := resolver.Resolve(ctx, titleInput)
		require.NoError(t, e)
		require.True(t, route.Profile.IsSharedProductTitle())
		require.Equal(t, want.ID, route.Profile.ClientName)
		copyTitle, e := resolver.Resolve(ctx, ai.TextInputIdentity{OrganizationID: org, Operation: content, ModelPurpose: ai.ContentTitle})
		require.NoError(t, e)
		require.Equal(t, want.ID, copyTitle.Profile.ClientName)
		require.Equal(t, route.Profile.ConnectionID, copyTitle.Profile.ConnectionID)
		require.Equal(t, route.Profile.BillingMode, copyTitle.Profile.BillingMode)
		require.NotEqual(t, route.Profile.PromptVersion, copyTitle.Profile.PromptVersion)
		for purpose, expected := range map[string]d.ModelBindingReference{ai.ContentTitle: want, ai.ContentCombined: owned.Reference()} {
			actual, err := d.ReadEnterprisePurposeChoice(ctx, repo, f.service.Catalog, org, purpose)
			require.NoError(t, err)
			require.Equal(t, expected, actual)
		}
		if specified {
			require.Equal(t, cred.PlatformOwner, route.CredentialOwner)
			require.True(t, route.Profile.PlatformMiniUSD())
			require.Equal(t, conn, route.Profile.ConnectionID)
		} else {
			require.Empty(t, route.CredentialOwner)
			require.Equal(t, ai.ModelUsageOnly, route.Profile.BillingMode)
			require.Equal(t, local.Connection.ConnectionID, route.Profile.ConnectionID)
		}
	}
	checkTitle(ref, true)
	plain, e := resolver.Resolve(ctx, plainReplyRoute(org))
	require.NoError(t, e)
	require.True(t, plain.Profile.AcceptsPlainReplyHistory(plain.Profile))
	prior := plain.Profile
	prior.CredentialVersion = "another-generation"
	require.False(t, plain.Profile.AcceptsPlainReplyHistory(prior))
	prior.BillingMode = ai.ModelUsageOnly
	require.False(t, prior.AcceptsPlainReplyHistory(plain.Profile))
	require.False(t, plain.Profile.AcceptsPlainReplyHistory(prior))
	t.Run("plain-reply", func(t *testing.T) { exercisePlainReplyHTTP(t, resolver) })
	ledger := fixturePlatformTestLedger(t, &f)
	t.Run("official-price-following", func(t *testing.T) {
		read := func() d.Revision {
			got, e := f.prices.Current(ctx)
			require.NoError(t, e)
			return got
		}
		head := read()
		book.ExpectedRevision = head.ID
		book.Prices[0].EffectiveUntil = now.Add(6 * 24 * time.Hour)
		head, e = f.prices.Publish(ctx, "platform", uuid.NewString(), book)
		require.NoError(t, e)
		old := head.Payload.PlatformPrices
		seed := old.Prices[0].Version
		cfg := qualified.TextTestConfig{From: now.Add(-time.Minute), Until: now.Add(30 * 24 * time.Hour), Version: "price-follow-test", Source: "official-public-v1", EnterpriseRates: true,
			Accounts: []qualified.TextTestAccount{{ConnectionID: conn, Provider: "openai", CredentialRevision: reg.Connection.Revision}},
			Operator: qualified.PlatformOpenAITextProbeOperator{Actor: "admin", Organization: "admin-org", Project: "project", Member: "member"}}
		refresh := func(rate string) error {
			docs := platformProbeRoundTrip(func(req *http.Request) (*http.Response, error) {
				require.Empty(t, req.Header.Get("Authorization"))
				body := strings.ReplaceAll(officialPricingFixture(t, req), "$0.75", "$"+rate)
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/markdown"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			noSend := platformProbeRoundTrip(func(req *http.Request) (*http.Response, error) {
				t.Fatal("price refresh sent a generation")
				return nil, nil
			})
			tests, err := qualified.NewTextTests(cfg, ledger, f.channels, noSend, docs)
			require.NoError(t, err)
			f.platform.TextTests = tests
			return f.platform.RefreshEnterprisePrices(ctx)
		}
		require.NoError(t, refresh("0.75"))
		require.Equal(t, head.ID, read().ID)
		cfg.AdoptPriceVersion = seed
		require.Error(t, refresh("0.80"))
		require.Equal(t, head.ID, read().ID)
		require.NoError(t, refresh("0.75"))
		adopted := read()
		require.NotEqual(t, head.ID, adopted.ID)
		require.Equal(t, old.Prices, adopted.Payload.PlatformPrices.Prices)
		require.Len(t, adopted.Payload.PlatformPrices.Automatic, 1)
		require.NoError(t, refresh("0.75"))
		require.Equal(t, adopted.ID, read().ID)
		require.NoError(t, refresh("0.80"))
		next := read()
		updated := next.Payload.PlatformPrices.Prices[0]
		require.Equal(t, price, updated.ID)
		require.NotEqual(t, seed, updated.Version)
		require.EqualValues(t, 800000, updated.Rates.InputText)
		require.EqualValues(t, 75000, updated.Rates.CachedInputText)
		require.Equal(t, old.FX, next.Payload.PlatformPrices.FX)
		original, err := f.prices.Repository.Revision(ctx, d.PlatformPricesScope(), head.ID)
		require.NoError(t, err)
		require.Equal(t, old, original.Payload.PlatformPrices)
		for _, op := range []ai.Operation{chat, content, title} {
			input := ai.TextInputIdentity{OrganizationID: org, Operation: op}
			if op == content {
				input.ModelPurpose = ai.ContentTitle
			}
			live, err := resolver.Resolve(ctx, input)
			require.NoError(t, err)
			require.EqualValues(t, 800000, live.Profile.InputMicrosPerMillion)
			require.Equal(t, updated.Version, live.Profile.CostPricingVersion)
		}
		live, err := resolver.Resolve(ctx, plainReplyRoute(org))
		require.NoError(t, err)
		require.True(t, live.Profile.PlatformMiniUSD())
		require.EqualValues(t, 750000, plain.Profile.OfficialTariff.Rates.InputText)
		// Restoring a manual price creates a different version. The original
		// authorization must never pick it back up, even at the same amount.
		book.ExpectedRevision = next.ID
		manual, err := f.prices.Publish(ctx, "platform", uuid.NewString(), book)
		require.NoError(t, err)
		require.Empty(t, manual.Payload.PlatformPrices.Automatic)
		require.NoError(t, refresh("0.75"))
		require.Equal(t, manual.ID, read().ID)
	})
	other, e := catalog.QualifyModel(ctx, "unlisted", d.ModelCategoryText, ref)
	require.NoError(t, e)
	require.False(t, other.Ready)
	f.platform.FixedMiniPurposes.CredentialRevision++
	_, _, err = f.service.ReadModelPurpose(ctx, org, chat, "")
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	_, _, err = f.service.ReadModelPurpose(ctx, org, title, "")
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	f.platform.FixedMiniPurposes.CredentialRevision--
	pub.Organizations = []string{}
	_, err = publish(published.ID)
	require.NoError(t, err)
	_, _, err = f.service.ReadModelPurpose(ctx, org, chat, "")
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	_, err = storeResolver.Resolve(ctx, storeInput)
	require.ErrorIs(t, err, governed.ErrNotDispatched, "withdrawn Chat grant must not borrow the owned default")
	// A revoked pin remains visible and blocks the Agent until an explicit reset.
	_, err = resolver.Resolve(ctx, titleInput)
	require.ErrorIs(t, err, governed.ErrNotDispatched)
	_, _, err = f.service.ReadModelPurpose(ctx, org, content, ai.ContentTitle)
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	revoked, err := f.service.ModelPurposes(ctx, org, d.ProductTitlePurpose)
	require.NoError(t, err)
	require.Len(t, revoked.Rows, 1)
	require.True(t, revoked.Rows[0].Specified)
	require.NotNil(t, revoked.Rows[0].Current)
	require.False(t, revoked.Rows[0].Current.Ready)
	require.Equal(t, ref, revoked.Rows[0].Current.Reference)
	_, err = f.service.ChooseModelPurpose(ctx, org, "admin", uuid.NewString(), d.ModelPurposeInput{Purpose: d.ProductTitlePurpose, ExpectedRevision: revoked.Revision, Clear: true}, allow)
	require.NoError(t, err)
	checkTitle(owned.Reference(), false)
	_, _, err = f.service.ReadModelPurpose(ctx, org, chat, "")
	require.ErrorIs(t, err, d.ErrNeedsConfiguration, "resetting titles must not reset Chat")
	q, _, err := f.service.ReadModelPurpose(ctx, org, research, "")
	require.NoError(t, err)
	require.Equal(t, owned.Reference(), q.Reference)
	decisionLimits := agent.Limits{Currency: "USD", Tokens: 40960, CostMicros: 61440, Steps: 8, ModelCalls: 3, Runtime: 110 * time.Second}
	t.Run("bailian", func(t *testing.T) {
		const model = "future-bailian"
		require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error {
			if err := tx.Exec("SET LOCAL ROLE product_agent_owner").Error; err != nil {
				return err
			}
			_, err := channelstore.EnablePlatformTextSetupRegistration(ctx, tx)
			return err
		}))
		active, e := f.management.WithPlatformTextSetupScopes(true, providerpreset.PlatformTextSetupTemplates())
		require.NoError(t, e)
		f.platform.Management = active
		op := qualified.PlatformOpenAITextProbeOperator{Organization: "fixture-maintainer-org", Project: "fixture-maintainer-project", Member: "fixture-maintainer-member", Actor: "fixture-maintainer-user"}
		f.platform.MaintainerOrganization, f.platform.ProjectID = op.Organization, op.Project
		acc, e := active.CreateRegistration(ctx, cred.PlatformOwner, op.Actor, uuid.NewString(), cred.RegistrationInput{Name: "Platform Bailian", Template: providerpreset.PlatformBailianTextSetup, APIKey: "synthetic-for-unit-tests", BaseURL: "https://workspace-example.cn-beijing.maas.aliyuncs.com/"})
		require.NoError(t, e)
		bid := acc.Connection.ConnectionID
		auth := func(context.Context) bool { return true }
		in := qualified.PlatformPublishInput{ExpectedRevision: d.NoRevision, ExpectedConnectionRevision: 1, ModelAction: "register", CapabilityProfile: qualified.BailianPlainChatDraftProfile, Channel: d.PlatformChannel{ConnectionID: bid, Organizations: []string{}}, TextModel: &d.PlatformTextModelInput{Model: model, Organizations: []string{}}}
		draft, e := f.platform.PublishModel(ctx, op.Actor, uuid.NewString(), in, auth)
		require.NoError(t, e)
		cfg := qualified.TextTestConfig{Operator: op, From: now.Add(-time.Minute), Until: now.Add(7 * 24 * time.Hour), Version: "test-bailian", Source: "official-public-v1", EnterpriseRates: true, Accounts: []qualified.TextTestAccount{{ConnectionID: bid, Provider: "bailian", CredentialRevision: 1}}}
		docs := platformProbeRoundTrip(func(req *http.Request) (*http.Response, error) {
			require.Empty(t, req.Header.Get("Authorization"))
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/markdown"}}, Body: io.NopCloser(strings.NewReader(officialPricingFixture(t, req)))}, nil
		})
		sends := 0
		send := platformProbeRoundTrip(func(req *http.Request) (*http.Response, error) {
			sends++
			require.Equal(t, "/compatible-mode/v1/chat/completions", req.URL.Path)
			if cfg.UnifiedText {
				require.Equal(t, "Bearer synthetic-rotated-bailian", req.Header.Get("Authorization"))
			}
			b, e := io.ReadAll(req.Body)
			require.NoError(t, e)
			reply := "OK"
			if cfg.BailianEnterpriseText {
				require.Contains(t, string(b), "json_object")
				reply = `{"reply":"OK"}`
			}
			body := fmt.Sprintf(`{"object":"chat.completion","model":%q,"choices":[{"index":0,"finish_reason":"stop","message":{"role":"assistant","content":%q}}],"usage":{"prompt_tokens":24,"completion_tokens":2,"total_tokens":26}}`, model, reply)
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		setup := func() {
			f.platform.TextTests, e = qualified.NewTextTests(cfg, ledger, f.channels, send, docs)
			require.NoError(t, e)
		}
		test := func(want string) {
			key := uuid.NewString()
			v, e := f.platform.PlatformTextTest(ctx, op, bid, model, key, false, nil, auth)
			require.NoError(t, e)
			require.NotNil(t, v.Offer, "%+v", v)
			require.Equal(t, draft.ID, v.ModelVersion)
			cmd := &qualified.FixedMiniInput{PlatformOpenAITextProbeInput: qualified.PlatformOpenAITextProbeInput{Model: model, ModelVersion: v.ModelVersion, CredentialRevision: v.CredentialRevision, OfferID: v.Offer.ID}, QuoteToken: v.Offer.QuoteToken}
			v, e = f.platform.PlatformTextTest(ctx, op, bid, model, key, false, cmd, auth)
			require.NoError(t, e)
			require.Equal(t, "verified", v.Status, "%+v", v)
			require.Equal(t, want, v.EnterprisePrice, "%+v", v)
		}
		setup()
		test("draft")
		cfg.BailianEnterpriseText = true
		setup()
		require.NoError(t, f.platform.RefreshEnterprisePrices(ctx))
		_, e = repo.Current(ctx, d.PlatformChannelScope(bid))
		require.ErrorIs(t, e, d.ErrNotFound)
		// Keep a second tab's valid offer for the later key-rotation check.
		oldKey := uuid.NewString()
		old, err := f.platform.PlatformTextTest(ctx, op, bid, model, oldKey, false, nil, auth)
		require.NoError(t, err)
		require.NotNil(t, old.Offer)
		test("automatic")
		get := func() d.Revision {
			r, e := repo.Current(ctx, d.PlatformChannelScope(bid))
			require.NoError(t, e)
			return r
		}
		head := get()
		m := head.Payload.PlatformChannel.TextModels[0]
		require.Empty(t, m.Organizations)
		require.NotEmpty(t, m.PriceID)
		ref = m.Reference(bid)
		in.ExpectedRevision, in.ModelAction, in.CapabilityProfile = head.ID, "", ""
		in.TextModel.PriceID = m.PriceID
		grant := func(orgs ...string) (d.Revision, error) {
			in.TextModel.Organizations = append([]string{}, orgs...)
			return f.platform.PublishBailianEnterprise(ctx, op.Actor, uuid.NewString(), in, auth)
		}
		_, e = grant("unlisted")
		require.Error(t, e)
		listed, e := f.platform.List(ctx)
		require.NoError(t, e)
		for _, row := range listed {
			if row.Connection.ConnectionID == bid {
				require.True(t, row.BailianEnterpriseText)
				require.Contains(t, row.VerifiedTextModels, model)
				require.Contains(t, row.VerifiedPurposes, qualified.VerifiedPlatformPurpose{Model: model, PlainChatReady: true, Purposes: []ai.Operation{chat, content}})
			}
		}
		granted, e := grant(org)
		require.NoError(t, e)
		again, err := f.platform.PlatformTextTest(ctx, op, bid, model, uuid.NewString(), false, nil, auth)
		require.NoError(t, err)
		require.Equal(t, "already-verified", again.Reason)
		require.Nil(t, again.Offer)
		require.Equal(t, granted.ID, get().ID)
		require.Equal(t, 2, sends)
		t.Run("native price reserves both decision purposes without a point setting", func(t *testing.T) {
			catalog.DecisionLimits = decisionLimits
			defer func() { catalog.DecisionLimits = agent.Limits{} }()
			setDefault(ref)
			defer setDefault(owned.Reference())
			for _, op := range []ai.Operation{selection, research} {
				q, _, err := f.service.ReadModelPurpose(ctx, org, op, "")
				require.NoError(t, err, q.Reason)
				require.Equal(t, ref, q.Reference)
				require.Equal(t, cred.PlatformOwner, q.CredentialOwner)
				require.True(t, q.Price.IsReferenceEstimate())
				live, err := resolver.Resolve(ctx, ai.TextInputIdentity{OrganizationID: org, Operation: op})
				require.NoError(t, err)
				p := live.Profile
				require.True(t, p.PlatformBailianText())
				require.Equal(t, ai.ModelPlatformPoints, p.BillingMode)
				require.Equal(t, "CNY", p.OfficialTariff.Currency)
				require.Equal(t, "USD", p.Currency)
				full, err := p.OfficialTariff.ReserveTextMicropoints(p.MaximumPromptTokens, p.MaximumCompletionTokens)
				require.NoError(t, err)
				require.Positive(t, full)
				require.Equal(t, full, live.TextPurposeSpendLimits.MaximumMicropoints)
				require.Equal(t, decisionLimits.CostMicros/2, live.TextPurposeSpendLimits.MaximumCostMicros)
				unit, err := p.MaximumCost()
				require.NoError(t, err)
				catalog.DecisionLimits.CostMicros = 2*unit - 1
				_, _, err = f.service.ReadModelPurpose(ctx, org, op, "")
				require.ErrorIs(t, err, d.ErrNeedsConfiguration)
				catalog.DecisionLimits = decisionLimits
			}
			require.Equal(t, 2, sends, "selection and budget checks must not probe again")
		})
		choose(string(chat))
		choose(d.ProductTitlePurpose)
		checkStoreIntent(t)
		var profiles []ai.ModelProfile
		for _, key := range []ai.TextInputIdentity{{OrganizationID: org, Operation: chat}, {OrganizationID: org, Operation: content, ModelPurpose: ai.ContentTitle}, plainReplyRoute(org), titleInput} {
			route, e := resolver.Resolve(ctx, key)
			require.NoError(t, e, "operation %v plain %v", key.Operation, key.ChatPlainReply)
			require.True(t, route.Profile.PlatformBailianText())
			require.Equal(t, model, route.Profile.ModelID)
			require.EqualValues(t, 149121, route.Profile.InputMicrosPerMillion)
			require.EqualValues(t, 1000000, route.Profile.OfficialTariff.Rates.InputText)
			profiles = append(profiles, route.Profile)
		}
		require.True(t, sameMiniTextAllocationRoute(profiles[0], profiles[1]))
		t.Run("plain ledger", func(t *testing.T) { exercisePlainProvider(t, resolver, model, nil) })
		for _, op := range []ai.Operation{research, selection} {
			q, _, e := f.service.ReadModelPurpose(ctx, org, op, "")
			require.NoError(t, e)
			require.Equal(t, owned.Reference(), q.Reference)
		}
		// Keep the automatic evidence immutable through the ordinary editor.
		rates, e := f.prices.Current(ctx)
		require.NoError(t, e)
		snapshot := rates.Payload.PlatformPrices
		require.Len(t, snapshot.Automatic, 1)
		require.Equal(t, draft.ID, snapshot.Automatic[0].ModelVersion)
		manual := d.PlatformPricesInput{ExpectedRevision: rates.ID, Prices: append([]d.PublishedModelPrice(nil), snapshot.Prices...), FX: append([]d.PublishedFXRate(nil), snapshot.FX...)}
		for i := range manual.Prices {
			manual.Prices[i].Version = ""
		}
		manual.FX[0].Version = ""
		manual.FX[0].CNYMicrosPerCurrencyUnit = 7000000
		last := len(manual.Prices) - 1
		require.Equal(t, m.PriceID, manual.Prices[last].ID)
		manual.Prices[last].Rates.InputText++
		_, e = f.prices.Publish(ctx, "platform", uuid.NewString(), manual)
		require.Error(t, e)
		manual.Prices[last].Rates.InputText--
		changed, e := f.prices.Publish(ctx, "platform", uuid.NewString(), manual)
		require.NoError(t, e)
		require.Equal(t, snapshot.Automatic, changed.Payload.PlatformPrices.Automatic)
		fresh, e := resolver.Resolve(ctx, plainReplyRoute(org))
		require.NoError(t, e)
		require.EqualValues(t, 142858, fresh.Profile.InputMicrosPerMillion)
		require.NotEqual(t, profiles[2].CostPricingVersion, fresh.Profile.CostPricingVersion)
		require.Equal(t, profiles[2].OfficialTariff, fresh.Profile.OfficialTariff)
		t.Run("rotate", func(t *testing.T) {
			rotated, err := active.Publish(ctx, cred.PlatformOwner, op.Actor, bid, uuid.NewString(), cred.ManagementInput{Action: "set-key", ExpectedRevision: old.CredentialRevision, APIKey: "synthetic-rotated-bailian"})
			require.NoError(t, err)
			in.ExpectedConnectionRevision = rotated.Connection.Revision
			require.Greater(t, in.ExpectedConnectionRevision, old.CredentialRevision)
			_, err = f.platform.PlatformTextTest(ctx, op, bid, model, uuid.NewString(), false, nil, auth)
			require.ErrorIs(t, err, d.ErrConflict, "the legacy draft still requires the original credential")

			cfg.UnifiedText, cfg.OpenAIEnterpriseText = true, true
			setup()
			require.NoError(t, f.platform.RefreshEnterprisePrices(ctx))
			_, err = resolver.Resolve(ctx, plainReplyRoute(org))
			require.Error(t, err, "automatic refresh must not authorize another key")
			key := uuid.NewString()
			next, err := f.platform.PlatformTextTest(ctx, op, bid, model, key, false, nil, auth)
			require.NoError(t, err)
			require.NotNil(t, next.Offer)
			require.Equal(t, draft.ID, next.ModelVersion)
			require.Equal(t, in.ExpectedConnectionRevision, next.CredentialRevision)
			submit := func(key string, v qualified.TextTestView) qualified.TextTestView {
				t.Helper()
				cmd := &qualified.FixedMiniInput{PlatformOpenAITextProbeInput: qualified.PlatformOpenAITextProbeInput{Model: model, ModelVersion: v.ModelVersion, CredentialRevision: v.CredentialRevision, OfferID: v.Offer.ID}, QuoteToken: v.Offer.QuoteToken}
				res, err := f.platform.PlatformTextTest(ctx, op, bid, model, key, false, cmd, auth)
				require.NoError(t, err)
				return res
			}
			require.Equal(t, "account-changed", submit(oldKey, old).Reason)
			require.Equal(t, 2, sends)
			_, err = resolver.Resolve(ctx, plainReplyRoute(org))
			require.Error(t, err, "a quote alone must not reauthorize enterprise usage")
			res := submit(key, next)
			require.Equal(t, "verified", res.Status)
			require.Equal(t, "automatic", res.EnterprisePrice)
			require.Equal(t, "verified", submit(key, next).Status)
			require.Equal(t, 3, sends)
			rates, err := f.prices.Current(ctx)
			require.NoError(t, err)
			row := rates.Payload.PlatformPrices.Automatic[0]
			require.Equal(t, draft.ID, row.ModelVersion)
			require.Equal(t, in.ExpectedConnectionRevision, row.CredentialRevision)
			require.Equal(t, m.PriceID, row.PriceID)
			require.Equal(t, granted.ID, get().ID, "retesting must not change the enterprise grants")
			nowReady, err := resolver.Resolve(ctx, plainReplyRoute(org))
			require.NoError(t, err)
			require.NotEqual(t, fresh.Profile.CredentialVersion, nowReady.Profile.CredentialVersion)
			original := f.platform.TextTests
			defer func() { f.platform.TextTests = original }()
			verifyPlatformCommerceFixture(t, f, cfg, ledger, model, "", bid, "synthetic-rotated-bailian", docs)
			choose(string(ai.OperationCommerceGoalDecision))
			purpose := string(ai.OperationCommerceGoalDecision)
			route, _, err := f.service.CommerceDecisionRoute(ctx, org)
			require.NoError(t, err, "%+v", route)
			require.True(t, route.Text.BoundedCommerceAction())
			require.Equal(t, nowReady.Profile.OfficialTariff, route.Text.OfficialTariff)
			require.EqualValues(t, 7000000, route.Text.CommerceUSDExchange())
			require.EqualValues(t, 142858, route.Text.InputMicrosPerMillion)
			policy, err := (qualified.SharedTextReader{Service: f.service}).ReadPolicy(ctx, governed.RouteKey{OrganizationID: org, Operation: ai.OperationCommerceGoalDecision})
			require.NoError(t, err)
			require.Equal(t, *route.Text, policy.Profile)
			view, err := f.service.ModelPurposes(ctx, org, purpose)
			require.NoError(t, err)
			_, err = f.service.ChooseModelPurpose(ctx, org, "admin", uuid.NewString(), d.ModelPurposeInput{Purpose: purpose, ExpectedRevision: view.Revision, Clear: true}, allow)
			require.NoError(t, err)
		})
		catalog.Now = func() time.Time { return now.Add(2 * time.Hour) }
		_, e = resolver.Resolve(ctx, plainReplyRoute(org))
		require.Error(t, e)
		in.ExpectedRevision = granted.ID
		_, e = grant()
		require.NoError(t, e)
		catalog.Now = nil
		_, e = resolver.Resolve(ctx, plainReplyRoute(org))
		require.Error(t, e)
	})
	t.Run("openai registered", func(t *testing.T) {
		model := "future-openai"
		snapshot := model + "-2026-10-02"
		op := qualified.PlatformOpenAITextProbeOperator{Organization: "fixture-maintainer-org", Project: "fixture-maintainer-project", Member: "fixture-maintainer-member", Actor: "fixture-maintainer-user"}
		f.platform.MaintainerOrganization, f.platform.ProjectID = op.Organization, op.Project
		auth := func(context.Context) bool { return true }
		in := qualified.PlatformPublishInput{ExpectedRevision: d.NoRevision, ExpectedConnectionRevision: reg.Connection.Revision, RegisteredText: true, ModelAction: "register", CapabilityProfile: cred.OpenAIResponsesTemplate, Channel: d.PlatformChannel{ConnectionID: conn, Organizations: []string{}}, TextModel: &d.PlatformTextModelInput{Model: model, Organizations: []string{}}}
		_, e := f.platform.PublishModel(ctx, op.Actor, uuid.NewString(), in, auth)
		require.NoError(t, e)
		cfg := qualified.TextTestConfig{Operator: op, From: now.Add(-time.Minute), Until: now.Add(7 * 24 * time.Hour), Version: "test-openai", Source: "official-public-v1", EnterpriseRates: true, Accounts: []qualified.TextTestAccount{{ConnectionID: conn, Provider: "openai", CredentialRevision: reg.Connection.Revision}}}
		docs := platformProbeRoundTrip(func(req *http.Request) (*http.Response, error) {
			require.Empty(t, req.Header.Get("Authorization"))
			fixture := req.Clone(req.Context())
			fixture.URL.Path = strings.ReplaceAll(req.URL.Path, "/models/"+model+".md", "/models/future-openai.md")
			doc := strings.ReplaceAll(officialPricingFixture(t, fixture), "future-openai", model)
			body := strings.ReplaceAll(doc, "Default snapshot: \x60"+model, "Default snapshot: \x60"+snapshot)
			if snapshot == "" {
				body = strings.Replace(doc, "- Default snapshot: `"+model+"`\n", "", 1)
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/markdown"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		counts, sends := 0, 0
		send := platformProbeRoundTrip(func(req *http.Request) (*http.Response, error) {
			b, e := io.ReadAll(req.Body)
			require.NoError(t, e)
			require.Equal(t, cfg.OpenAIEnterpriseText, strings.Contains(string(b), "json_object"))
			var body string
			switch req.URL.Path {
			case "/v1/responses/input_tokens":
				counts++
				body = `{"object":"response.input_tokens","input_tokens":24}`
			case "/v1/responses":
				sends++
				reply := "OK"
				if cfg.OpenAIEnterpriseText {
					reply = `{"reply":"OK"}`
				}
				body = fmt.Sprintf(`{"id":"resp_fixture","object":"response","model":%q,"status":"completed","service_tier":"default","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":24,"input_tokens_details":{"cached_tokens":2},"output_tokens":6,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":30}}`, snapshot, reply)
			default:
				t.Fatal("unexpected path")
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		setup := func() {
			f.platform.TextTests, e = qualified.NewTextTests(cfg, ledger, f.channels, send, docs)
			require.NoError(t, e)
		}
		test := func() {
			t.Helper()
			key := uuid.NewString()
			v, e := f.platform.PlatformTextTest(ctx, op, conn, model, key, false, nil, auth)
			require.NoError(t, e)
			require.NotNil(t, v.Offer, "%+v", v)
			cmd := &qualified.FixedMiniInput{PlatformOpenAITextProbeInput: qualified.PlatformOpenAITextProbeInput{Model: model, ModelVersion: v.ModelVersion, CredentialRevision: v.CredentialRevision, OfferID: v.Offer.ID}, QuoteToken: v.Offer.QuoteToken}
			v, e = f.platform.PlatformTextTest(ctx, op, conn, model, key, false, cmd, auth)
			require.NoError(t, e)
			require.Equal(t, "verified", v.Status, "%+v", v)
			require.Equal(t, "automatic", v.EnterprisePrice, "%+v", v)
			receipt, e := f.platform.PlatformTextTest(ctx, op, conn, model, key, true, nil, auth)
			require.NoError(t, e)
			require.Equal(t, "verified", receipt.Status)
		}
		get := func() d.Revision {
			head, e := repo.Current(ctx, d.PlatformRegisteredTextScope(conn))
			require.NoError(t, e)
			return head
		}
		setup()
		test()
		head := get()
		m := head.Payload.PlatformChannel.TextModels[0]
		require.Empty(t, m.Organizations)
		require.NotEmpty(t, m.PriceID)
		in.ExpectedRevision, in.ModelAction, in.CapabilityProfile = head.ID, "", ""
		in.TextModel.PriceID = m.PriceID
		grant := func(orgs ...string) (d.Revision, error) {
			in.TextModel.Organizations = append([]string{}, orgs...)
			return f.platform.PublishRegisteredText(ctx, op.Actor, uuid.NewString(), in, auth)
		}
		cfg.OpenAIEnterpriseText = true
		setup()
		require.NoError(t, f.platform.RefreshEnterprisePrices(ctx))
		_, e = grant(org)
		require.Error(t, e, "old short response or price-only refresh granted access")
		test()
		require.Equal(t, head.ID, get().ID)
		_, e = grant("unlisted")
		require.Error(t, e)
		listed, e := f.platform.List(ctx)
		require.NoError(t, e)
		found := false
		for _, row := range listed {
			if row.Connection.ConnectionID == conn {
				found = true
				require.Contains(t, row.VerifiedTextModels, model)
				require.Contains(t, row.VerifiedPurposes, qualified.VerifiedPlatformPurpose{Model: model, PlainChatReady: true, Purposes: []ai.Operation{chat, content}})
				require.NotNil(t, row.RegisteredText.EnterpriseOrganizations)
				require.Equal(t, []string{org}, *row.RegisteredText.EnterpriseOrganizations)
			}
		}
		require.True(t, found)
		granted, e := grant(org)
		require.NoError(t, e)
		ref = m.Reference(conn)
		choose(string(chat))
		choose(d.ProductTitlePurpose)
		checkStoreIntent(t)
		var profiles []ai.ModelProfile
		for _, key := range []ai.TextInputIdentity{{OrganizationID: org, Operation: chat}, {OrganizationID: org, Operation: content, ModelPurpose: ai.ContentTitle}, plainReplyRoute(org), titleInput} {
			route, e := resolver.Resolve(ctx, key)
			require.NoError(t, e, "op=%s plain=%v", key.Operation, key.ChatPlainReply)
			require.True(t, route.Profile.PlatformOpenAIText())
			require.Equal(t, model, route.Profile.ModelID)
			require.Equal(t, snapshot, route.Profile.OfficialTariff.Model)
			require.EqualValues(t, 100000, route.Profile.OfficialTariff.Rates.CachedInputText)
			profiles = append(profiles, route.Profile)
		}
		require.True(t, sameMiniTextAllocationRoute(profiles[0], profiles[1]))
		t.Run("platform commerce receipt and selected route", func(t *testing.T) {
			original := f.platform.TextTests
			defer func() { f.platform.TextTests = original }()
			verifyPlatformCommerceFixture(t, f, cfg, ledger, model, snapshot, conn, "fixture-platform-key", docs)
			require.Equal(t, granted.ID, get().ID)
			// The independently pinned plain chat takes precedence. Clearing
			// it exposes the same approved platform route, never a new payer.
			setDefault(ref)
			t.Run("partitioned usage keeps original decision limits", func(t *testing.T) {
				catalog.DecisionLimits = decisionLimits
				defer func() { catalog.DecisionLimits = agent.Limits{} }()
				for _, op := range []ai.Operation{selection, research} {
					q, _, err := f.service.ReadModelPurpose(ctx, org, op, "")
					require.NoError(t, err, q.Reason)
					require.Equal(t, ref, q.Reference)
					require.Equal(t, cred.PlatformOwner, q.CredentialOwner)
					live, err := resolver.Resolve(ctx, ai.TextInputIdentity{OrganizationID: org, Operation: op})
					require.NoError(t, err)
					p := live.Profile
					points, err := p.OfficialTariff.ReserveTextMicropoints(p.MaximumPromptTokens, p.MaximumCompletionTokens)
					require.NoError(t, err)
					require.Equal(t, ai.ModelPlatformPoints, p.BillingMode)
					require.Equal(t, points, live.TextPurposeSpendLimits.MaximumMicropoints)
					require.Equal(t, decisionLimits.CostMicros/2, live.TextPurposeSpendLimits.MaximumCostMicros)
				}
			})
			inherits, err := f.service.CommerceDecisionSelection(ctx, org)
			require.NoError(t, err)
			require.False(t, inherits)
			chatMenu, err := f.service.ModelPurposes(ctx, org, string(chat))
			require.NoError(t, err)
			_, err = f.service.ChooseModelPurpose(ctx, org, "admin", uuid.NewString(), d.ModelPurposeInput{ExpectedRevision: chatMenu.Revision, Purpose: string(chat), Clear: true}, allow)
			require.NoError(t, err)
			inherits, err = f.service.CommerceDecisionSelection(ctx, org)
			require.NoError(t, err)
			require.True(t, inherits)
			inherited, _, err := f.service.CommerceDecisionRoute(ctx, org)
			require.NoError(t, err)
			require.Equal(t, ref, inherited.Reference)
			require.Equal(t, cred.PlatformOwner, inherited.CredentialOwner)
			require.Equal(t, ai.ModelPlatformPoints, inherited.Text.BillingMode)
			require.Equal(t, profiles[0].OfficialTariff, inherited.Text.OfficialTariff)
			require.Empty(t, chatMenu.Options)
			// The historical pin can be cleared but not recreated while unified Chat is enabled.
			skill, e := (qualified.SharedTextReader{Service: f.service}).ReadPolicy(qualified.WithWorkbenchPlanningSource(ctx, string(ai.OperationCommerceGoalDecision)), governed.RouteKey{OrganizationID: org, Operation: chat})
			require.NoError(t, e)
			require.True(t, skill.ChatTextSkillReady)
			require.Equal(t, ref.ID, skill.Profile.ClientName)
			require.Equal(t, cred.PlatformOwner, skill.CredentialOwner)
			setDefault(owned.Reference())
			choose(string(ai.OperationCommerceGoalDecision))
			route, version, err := f.service.CommerceDecisionRoute(ctx, org)
			require.NoError(t, err, "%+v", route)
			require.Equal(t, ref, route.Reference)
			require.Equal(t, cred.PlatformOwner, route.CredentialOwner)
			require.Equal(t, profiles[0].OfficialTariff, route.Text.OfficialTariff)
			require.Equal(t, profiles[0].PlatformTextLimits, route.Text.PlatformTextLimits)
			require.Equal(t, model, route.Text.ModelID)
			require.Equal(t, snapshot, route.Text.OfficialTariff.Model)
			require.Equal(t, snapshot, route.Text.OwnedCommerceAction.Capacity.Snapshot)
			require.Equal(t, ref.Version, route.Text.OwnedCommerceAction.ModelVersion)
			require.True(t, route.Text.CountedCommerceAction())
			policy, err := (qualified.SharedTextReader{Service: f.service}).ReadPolicy(ctx, governed.RouteKey{OrganizationID: org, Operation: ai.OperationCommerceGoalDecision})
			require.NoError(t, err)
			require.Equal(t, version, policy.Profile.RoutingPolicyVersion)
			require.Equal(t, ai.ModelPlatformPoints, policy.Profile.BillingMode)
			require.Equal(t, org, policy.PlatformTextOrganization)
			require.Equal(t, cred.PlatformOwner, policy.CredentialOwner)
			view, err := f.service.ModelPurposes(ctx, org, string(ai.OperationCommerceGoalDecision))
			require.NoError(t, err)
			_, err = f.service.ChooseModelPurpose(ctx, org, "admin", uuid.NewString(), d.ModelPurposeInput{Purpose: string(ai.OperationCommerceGoalDecision), ExpectedRevision: view.Revision, Clear: true}, allow)
			require.NoError(t, err)
		})
		choose(string(chat))
		t.Run("cached ledger", func(t *testing.T) {
			// Isolate the existing ordinary probes without changing the model,
			// the automatic price, or the underlying purpose authorization.
			current := *f.platform
			next := cfg
			next.Version = "new-probe-policy"
			check := func(records *aistore.GormInvocationRecorder, verified bool) {
				t.Helper()
				tests, err := qualified.NewTextTests(next, records, f.channels, send, docs)
				require.NoError(t, err)
				current.TextTests = tests
				detail, err := current.AccountAbilities(ctx, op, conn, model, false, auth)
				require.NoError(t, err)
				require.True(t, detail.Text)
				require.Equal(t, verified, detail.TextVerified)
				quote, err := current.PlatformTextTest(ctx, op, conn, model, uuid.NewString(), false, nil, auth)
				require.NoError(t, err)
				if verified {
					require.Nil(t, quote.Offer)
					require.Equal(t, "already-verified", quote.Reason)
				} else {
					require.NotNil(t, quote.Offer)
				}
			}
			check(ledger, false)
			exercisePlainProvider(t, resolver, model, func(db *gorm.DB, usage ai.InvocationRecord) {
				// The HTTP fixture uses a separate disposable ledger. Query that
				// exact row, without copying a reply or manufacturing a test.
				require.NoError(t, db.Exec("ALTER TABLE ai_invocations ADD COLUMN settlement_due_at timestamptz, ADD COLUMN shared_dispatch_account text, ADD COLUMN shared_usage_observed_at timestamptz").Error)
				require.Contains(t, []ai.CacheStatus{ai.CacheStatusNotApplicable, ai.CacheStatusMiss}, usage.CacheStatus)
				check(aistore.NewGormInvocationRecorder(db), true)
			})
			require.Equal(t, 2, sends)
		})
		for _, op := range []ai.Operation{research, selection} {
			q, _, e := f.service.ReadModelPurpose(ctx, org, op, "")
			require.NoError(t, e)
			require.Equal(t, owned.Reference(), q.Reference)
		}
		// Missing alias information is not evidence that the provider changed
		// a snapshot. It must not revoke the protocol or renew the old rate.
		prior, err := f.prices.Current(ctx)
		require.NoError(t, err)
		snapshot = ""
		setup()
		require.NoError(t, f.platform.RefreshEnterprisePrices(ctx))
		unchanged, err := f.prices.Current(ctx)
		require.NoError(t, err)
		require.Equal(t, prior.ID, unchanged.ID)
		skip, err := f.platform.PlatformTextTest(ctx, op, conn, model, uuid.NewString(), false, nil, auth)
		require.NoError(t, err)
		require.Equal(t, "already-verified", skip.Reason)
		require.Nil(t, skip.Offer)
		require.Equal(t, 2, sends)

		snapshot = model + "-2026-11-03"
		setup()
		require.NoError(t, f.platform.RefreshEnterprisePrices(ctx))
		_, e = resolver.Resolve(ctx, plainReplyRoute(org))
		require.Error(t, e, "a new alias target needs a new successful test")
		require.Equal(t, 2, sends)
		test()
		require.Equal(t, granted.ID, get().ID)
		latest, e := resolver.Resolve(ctx, plainReplyRoute(org))
		require.NoError(t, e)
		require.Equal(t, snapshot, latest.Profile.OfficialTariff.Model)
		in.ExpectedRevision = granted.ID
		_, e = grant()
		require.NoError(t, e)
		_, e = resolver.Resolve(ctx, plainReplyRoute(org))
		require.Error(t, e)
		require.Equal(t, 3, sends)
		require.Equal(t, 3, counts)

		// A brand new name needs exactly one test. The price link itself
		// revises the model and must not invalidate its original receipt.
		model = "new-openai-model"
		snapshot = model
		in.ExpectedRevision, in.ModelAction, in.CapabilityProfile = get().ID, "register", cred.OpenAIResponsesTemplate
		in.TextModel = &d.PlatformTextModelInput{Model: model, Organizations: []string{}}
		_, e = f.platform.PublishModel(ctx, op.Actor, uuid.NewString(), in, auth)
		require.NoError(t, e)
		setup()
		test()
		head = get()
		in.ExpectedRevision, in.ModelAction, in.CapabilityProfile = head.ID, "", ""
		for _, row := range head.Payload.PlatformChannel.TextModels {
			if row.Model == model {
				require.Empty(t, row.Organizations)
				in.TextModel.PriceID = row.PriceID
			}
		}
		require.NotEmpty(t, in.TextModel.PriceID)
		granted, e = grant(org)
		require.NoError(t, e)
		require.Equal(t, 4, sends)
		require.Equal(t, 4, counts)
		in.ExpectedRevision = granted.ID
		cfg.OpenAIEnterpriseText = false
		setup()
		_, e = grant()
		require.NoError(t, e, "switch off must not block revocation")
		in.ExpectedRevision = get().ID
		_, e = grant(org)
		require.Error(t, e)
	})
	t.Run("preset", func(t *testing.T) { exercisePlatformPresetPurposes(t, f, ledger, resolver, org, owned.Reference()) })
	t.Run("owned unified", func(t *testing.T) {
		// Reuse the established fixture and its default Mini, without a platform
		// publication or a tariff for the additional self-paid model.
		model := "future-openai"
		snapshot := model + "-2026-10-02"
		owner := qualified.PlatformOpenAITextProbeOperator{Organization: org, Project: "fixture-maintainer-project", Member: "owned-member", Actor: "admin"}

		cfg := qualified.TextTestConfig{Operator: qualified.PlatformOpenAITextProbeOperator{Organization: "fixture-maintainer-org", Actor: "admin", Member: "member", Project: owner.Project}, From: now.Add(-time.Minute), Until: now.Add(time.Hour), Version: "owned-roundtrip", Source: "official-public-v1", EnterpriseRates: true, OwnedText: true, UnifiedText: true, OpenAIEnterpriseText: true, BailianEnterpriseText: true, Accounts: []qualified.TextTestAccount{{ConnectionID: conn, Provider: "openai", CredentialRevision: reg.Connection.Revision}}}
		docs := platformProbeRoundTrip(func(req *http.Request) (*http.Response, error) {
			require.Empty(t, req.Header.Get("Authorization"))
			fixture := req.Clone(req.Context())
			fixture.URL.Path = strings.ReplaceAll(req.URL.Path, "/models/"+model+".md", "/models/future-openai.md")
			doc := strings.ReplaceAll(officialPricingFixture(t, fixture), "future-openai", model)
			body := strings.ReplaceAll(doc, "Default snapshot: \x60"+model, "Default snapshot: \x60"+snapshot)
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/markdown"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		counts, sends := 0, 0
		send := platformProbeRoundTrip(func(req *http.Request) (*http.Response, error) {
			require.Equal(t, "Bearer synthetic-owned", req.Header.Get("Authorization"))
			if req.Method == "GET" && req.URL.Path == "/v1/models" {
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"data":[{"id":"future-openai","object":"model"}]}`))}, nil
			}
			b, e := io.ReadAll(req.Body)
			require.NoError(t, e)
			require.Equal(t, cfg.OpenAIEnterpriseText, strings.Contains(string(b), "json_object"))
			var body string
			switch req.URL.Path {
			case "/v1/responses/input_tokens":
				counts++
				body = `{"object":"response.input_tokens","input_tokens":24}`
			case "/v1/responses":
				sends++
				reply := "OK"
				if cfg.OpenAIEnterpriseText {
					reply = `{"reply":"OK"}`
				}
				body = fmt.Sprintf(`{"id":"resp_fixture","object":"response","model":%q,"status":"completed","service_tier":"default","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":24,"input_tokens_details":{"cached_tokens":2},"output_tokens":6,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":30}}`, snapshot, reply)
			default:
				t.Fatal("unexpected path")
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})

		prev := *f.platform
		t.Cleanup(func() { *f.platform = prev })
		f.platform.ProjectID, f.platform.Management = owner.Project, f.management
		f.platform.FixedMiniPurposes = &qualified.FixedMiniPurposes{OrganizationID: org, ConnectionID: conn, CredentialRevision: reg.Connection.Revision, PriceID: price}
		var e error
		f.platform.TextTests, e = qualified.NewTextTests(cfg, ledger, f.channels, send, docs)
		require.NoError(t, e)
		connection := local.Connection.ConnectionID
		in := &qualified.EnterpriseBailianDraftInput{ExpectedRevision: d.NoRevision, ExpectedCredentialRevision: local.Connection.Revision, Model: model}
		_, e = f.platform.OwnedTextDraft(ctx, org, owner.Actor, owner.Member, connection, uuid.NewString(), in, allow, func() bool { return false })
		require.ErrorIs(t, e, d.ErrNeedsConfiguration)
		request := newOwnedTextHTTPClient(t, f, owner, true)
		path := "/" + connection
		directory := map[string]any{"expectedMemberId": owner.Member, "expectedRevision": "1"}
		request(403, "B-other", "POST", path+"/text-directory", "", directory)
		result := request(200, org, "POST", path+"/text-directory", "", directory)
		require.Contains(t, result, "future-openai")
		require.Contains(t, result, "inputText")
		saveKey := uuid.NewString()
		saved := request(200, org, "POST", path+"/text-drafts", saveKey, map[string]any{"expectedMemberId": owner.Member, "expectedCredentialRevision": "1", "expectedRevision": d.NoRevision, "model": model})
		require.JSONEq(t, saved, request(200, org, "GET", path+"/text-drafts/receipts/"+saveKey, "", nil))
		revoked := newOwnedTextHTTPClient(t, f, owner, false)
		revoked(403, org, "GET", path+"/text-drafts/receipts/"+saveKey, "", nil)
		revoked(403, org, "GET", path+"/bailian-drafts/receipts/"+saveKey, "", nil)
		require.Zero(t, sends)
		rows, e := f.management.RegisteredConnections(ctx, org)
		require.NoError(t, e)
		check := func(ready bool) {
			t.Helper()
			v, e := f.platform.OwnedTextProviders(ctx, org, rows)
			require.NoError(t, e)
			require.Len(t, v[connection].Models, 1)
			require.Equal(t, ready, v[connection].Models[0].Ready)
		}
		check(false)
		key := uuid.NewString()
		var response struct {
			Result qualified.TextTestView `json:"result"`
		}
		testPath := path + "/text-test"
		require.NoError(t, json.Unmarshal([]byte(request(200, org, "GET", testPath+"?offerKey="+key+"&model="+model, "", nil)), &response))
		offer := response.Result
		require.NotNil(t, offer.Offer, "%+v", offer)
		submit := map[string]any{"model": model, "modelVersion": offer.ModelVersion, "credentialRevision": "1", "offerId": offer.Offer.ID, "quoteToken": offer.Offer.QuoteToken, "expectedMemberId": owner.Member}
		request(403, "B-other", "POST", testPath, key, submit)
		raw := request(200, org, "POST", testPath, key, submit)
		require.NoError(t, json.Unmarshal([]byte(raw), &response))
		require.Equal(t, "verified", response.Result.Status, "%s", raw)
		require.Empty(t, response.Result.EnterprisePrice)
		require.Contains(t, request(200, org, "GET", testPath+"?requestKey="+key+"&model="+model, "", nil), "verified")
		require.Contains(t, request(200, org, "GET", "", "", nil), "textProviders")
		require.Equal(t, 1, sends)
		require.Equal(t, 1, counts)
		check(true)
		text, e := f.service.TextChoices(ctx, org)
		require.NoError(t, e)
		var self d.ModelBindingReference
		for _, o := range text.Options {
			if d.OwnedTextConnection(o.Reference) == connection && o.Model == model {
				self = o.Reference
				require.Equal(t, ai.ModelUsageOnly, o.BillingMode)
				require.Nil(t, o.Price)
			}
		}
		require.NotEmpty(t, self.ID)
		setDefault(self)
		defaultContent, _, e := f.service.ReadModelPurpose(ctx, org, content, ai.ContentCombined)
		require.NoError(t, e)
		require.Equal(t, self, defaultContent.Reference)
		require.Empty(t, defaultContent.CredentialOwner)
		_, _, e = f.service.ReadModelPurpose(ctx, org, selection, "")
		require.ErrorIs(t, e, d.ErrNeedsConfiguration)
		catalog.DecisionLimits = decisionLimits
		for _, op := range []ai.Operation{selection, research} {
			q, _, err := f.service.ReadModelPurpose(ctx, org, op, "")
			require.NoError(t, err, q.Reason)
			require.Equal(t, self, q.Reference)
			require.Empty(t, q.CredentialOwner)
			require.True(t, q.Text.IsSharedDecision(op))
			require.Equal(t, ai.ModelUsageOnly, q.Text.BillingMode)
			live, err := resolver.Resolve(ctx, ai.TextInputIdentity{OrganizationID: org, Operation: op})
			require.NoError(t, err)
			require.Equal(t, connection, live.Profile.ConnectionID)
		}
		setDefault(owned.Reference())
		sharedOptions, e := f.service.Catalog.Options(ctx, org)
		require.NoError(t, e)
		for _, option := range sharedOptions {
			require.Empty(t, d.OwnedTextConnection(option.Reference), "purpose-only models must not appear in the shared image editor")
		}
		for _, purpose := range []string{string(chat), d.ProductTitlePurpose} {
			view, e := f.service.ModelPurposes(ctx, org, purpose)
			require.NoError(t, e)
			var candidate d.ModelOption
			for _, o := range view.Options {
				if o.Model == model && o.Source == "enterprise" {
					candidate = o
					break
				}
			}
			require.True(t, candidate.Ready, "missing self-paid choice for %s", purpose)
			require.Equal(t, ai.ModelUsageOnly, candidate.BillingMode)
			require.Nil(t, candidate.Price)
			require.Equal(t, purpose == string(chat), candidate.PlainChatReady)
			_, e = f.service.ChooseModelPurpose(ctx, org, "admin", uuid.NewString(), d.ModelPurposeInput{Purpose: purpose, ExpectedRevision: view.Revision, Reference: &candidate.Reference, Quote: candidate.Quote}, allow)
			require.NoError(t, e)
		}
		checkStoreIntent(t)
		for _, in := range []ai.TextInputIdentity{{OrganizationID: org, Operation: chat}, {OrganizationID: org, Operation: content, ModelPurpose: ai.ContentTitle}, plainReplyRoute(org), titleInput} {
			rt, e := resolver.Resolve(ctx, in)
			require.NoError(t, e, "op %s", in.Operation)
			require.True(t, rt.Profile.OwnedEnterpriseText())
			require.Empty(t, rt.CredentialOwner)
			require.Equal(t, connection, rt.Profile.ConnectionID)
		}
		for _, purpose := range []string{string(research), string(selection)} {
			view, e := f.service.ModelPurposes(ctx, org, purpose)
			require.NoError(t, e)
			var available bool
			for _, o := range view.Options {
				if o.Reference == self && o.Ready && o.BillingMode == ai.ModelUsageOnly && o.Quote != "" {
					available = true
				}
			}
			require.True(t, available)
		}
		require.Equal(t, 1, sends)
	})

}
