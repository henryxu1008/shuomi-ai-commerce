package httpapi

import (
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

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
)

type descriptionPilotFixture struct {
	credential.SecretReader
	d.Repository
	meta      credential.Metadata
	revisions map[d.Scope]d.Revision
}

func (f *descriptionPilotFixture) Current(_ context.Context, scope d.Scope) (d.Revision, error) {
	r, ok := f.revisions[scope]
	if !ok {
		return d.Revision{}, d.ErrNotFound
	}
	return r, nil
}

func (f *descriptionPilotFixture) Registration(_ context.Context, org, id string) (credential.Registration, error) {
	if org != f.meta.OrganizationID || id != f.meta.ConnectionID {
		return credential.Registration{}, credential.ErrNotFound
	}
	return credential.Registration{OrganizationID: org, ConnectionID: id, Template: credential.BailianResponsesTemplate}, nil
}

func (f *descriptionPilotFixture) Registrations(ctx context.Context, org string) ([]credential.Registration, error) {
	r, err := f.Registration(ctx, org, f.meta.ConnectionID)
	if err != nil {
		return nil, err
	}
	return []credential.Registration{r}, nil
}

func (f *descriptionPilotFixture) Metadata(_ context.Context, org, id string) (credential.Metadata, error) {
	if org != f.meta.OrganizationID || id != f.meta.ConnectionID {
		return credential.Metadata{}, credential.ErrNotFound
	}
	return f.meta, nil
}

func (f *descriptionPilotFixture) Resolve(ctx context.Context, org, id, version string) (credential.Secret, error) {
	if org == f.meta.OrganizationID && id == f.meta.ConnectionID && version == f.meta.Reference {
		return credential.Secret{Metadata: f.meta, APIKey: "pilot-fixture-key"}, nil
	}
	return f.SecretReader.Resolve(ctx, org, id, version)
}

func newBailianWorkbenchFixture(t *testing.T, secrets credential.SecretReader) *descriptionPilotFixture {
	t.Helper()
	now := time.Now().UTC()
	const endpoint = "https://fixture.cn-beijing.maas.aliyuncs.com"
	id := aicapability.ScopedCommandID("uc-", "trial", credential.PlatformOwner, "operator", "fixture")
	meta := (credential.Metadata{OrganizationID: credential.PlatformOwner, ConnectionID: id, BaseURL: endpoint + "/compatible-mode/v1",
		Provider: credential.BailianResponsesProvider, Channel: credential.BailianResponsesChannel, Region: credential.BailianResponsesRegion,
		Revision: 1, Enabled: true, KeyPresent: true}).WithIdentity()
	if usesFormalAcquisitionTitleFixture(t) {
		meta.Account = nativeTitleFixturePayer
		meta = meta.WithIdentity()
	}
	price, err := d.FreezePlatformPrices(d.PlatformPricesInput{Prices: []d.PublishedModelPrice{{
		ID: "fixture-price", PlatformConnectionID: id, Provider: "qwen", Model: credential.BailianResponsesModel,
		Channel: meta.Channel, Region: meta.Region, ServiceType: "standard-sync", Currency: "CNY", UsageVersion: aicapability.ReferenceTextTotalsV1,
		Rates: aicapability.OfficialModelRates{InputText: 10_000_000, OutputText: 30_000_000}, SourceURL: "https://help.aliyun.com/zh/model-studio/qwen4-max",
		VerifiedAt: now, EffectiveFrom: now.Add(-time.Minute), EffectiveUntil: now.Add(time.Hour),
	}}}, "pilot-price", nil, now)
	require.NoError(t, err)
	tariff, err := price.Resolve("fixture-price", credential.BailianResponsesModel, meta.Channel, now)
	require.NoError(t, err)
	release := d.PlatformChannel{ConnectionID: id}
	require.NoError(t, release.SetTextModel(d.PlatformTextModelInput{Model: credential.BailianResponsesModel, PriceID: "fixture-price"}, "pilot-draft"))
	channelScope := d.PlatformChannelScope(id)
	receiptScope := d.BailianVerificationScope(id, meta.Reference)
	sample := &d.BailianVerificationSample{Sent: true, Passed: true, UsageKnown: true}
	return &descriptionPilotFixture{SecretReader: secrets, meta: meta, revisions: map[d.Scope]d.Revision{
		d.PlatformPricesScope(): {ID: "pilot-price", Scope: d.PlatformPricesScope(), SchemaVersion: 1, Payload: d.Payload{PlatformPrices: &price}},
		channelScope:            {ID: "pilot-draft", Scope: channelScope, SchemaVersion: 1, Payload: d.Payload{PlatformChannel: &release}},
		receiptScope: {ID: "pilot-verification", Scope: receiptScope, SchemaVersion: 1, Payload: d.Payload{BailianVerification: &d.BailianVerification{
			ConnectionID: id, CredentialReference: meta.Reference, EndpointDigest: meta.EndpointDigest, Model: credential.BailianResponsesModel,
			PriceID: "fixture-price", PriceVersion: tariff.PriceVersion, Status: "verified", Normal: sample, Capped: sample,
		}}},
	}}
}

func configureDescriptionPilotFixture(t *testing.T, settings *ProductAgentDependencies, calls *atomic.Int32, insufficient bool) {
	t.Helper()
	now := time.Now().UTC()
	f := newBailianWorkbenchFixture(t, settings.ChannelCredentials)
	meta, id := f.meta, f.meta.ConnectionID
	standard := f.revisions[d.BailianVerificationScope(id, meta.Reference)]
	shortReceipt := *standard.Payload.BailianVerification
	shortReceipt.Mode = d.BailianShortTaskVerificationMode
	const verificationRevision = "pilot-short-verification"
	shortScope := d.BailianShortTaskVerificationScope(id, meta.Reference)
	f.revisions[shortScope] = d.Revision{ID: verificationRevision, Scope: shortScope, SchemaVersion: 1,
		Payload: d.Payload{BailianVerification: &shortReceipt}}
	content := settings.ContentTextPolicies["B"]
	planning := content
	planning.Profile.PromptVersion, planning.Profile.OutputSchemaVersion = "ai-workbench-chat-plan-v4", "ai-workbench-plan-decision-v1"
	planning.Profile.MaximumPromptTokens, planning.Profile.MaximumCompletionTokens = 4096, 512
	content.Profile.MaximumPromptTokens, content.Profile.MaximumCompletionTokens = 16000, 512
	catalog, err := qualified.NewCatalog([]qualified.Definition{
		{Scope: d.Scope{OrganizationID: "B", Capability: string(aicapability.OperationAIWorkbenchChatPlan)}, Text: &planning, MaximumCostMicros: 100000, MaximumMicropoints: 3_612_189},
		{Scope: d.Scope{OrganizationID: "B", Capability: string(aicapability.OperationProductContentDecision)}, Text: &content, MaximumCostMicros: 100000, MaximumMicropoints: 9_611_001},
	})
	require.NoError(t, err)
	settings.PlatformChannels = &qualified.PlatformChannels{Reader: f, BailianResponsesRegistration: true, VerificationSecrets: f,
		Catalog: &qualified.SharedCatalog{Managed: &qualified.ManagedDefinitions{Catalog: catalog, Metadata: f, Registrations: f}, Prices: &d.PlatformPricesService{Repository: f}},
		DescriptionPilot: &qualified.BailianDescriptionPilot{ConnectionID: id, CredentialReference: meta.Reference, EndpointDigest: meta.EndpointDigest,
			VerificationRevision: verificationRevision, StartsAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Minute),
		},
	}
	settings.ChannelCredentials = f
	settings.TextTransport = acquisitionHTTPTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "POST" || r.URL.String() != meta.BaseURL+"/responses" || r.Header.Get("Authorization") != "Bearer pilot-fixture-key" {
			return nil, fmt.Errorf("unexpected trial route %s %s", r.Method, r.URL)
		}
		var wire struct {
			Input        string
			Instructions string
			Maximum      int `json:"max_output_tokens"`
			Store        *bool
			Background   *bool
			Reasoning    struct {
				Effort string
			}
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&wire))
		require.Equal(t, 300, wire.Maximum)
		require.NotNil(t, wire.Store)
		require.False(t, *wire.Store)
		require.NotNil(t, wire.Background)
		require.False(t, *wire.Background)
		require.Equal(t, "none", wire.Reasoning.Effort)
		n := calls.Add(1)
		var answer string
		switch n {
		case 1:
			require.Contains(t, wire.Input, "Saved own product description")
			require.Contains(t, wire.Instructions, `{"goal":"..."}`)
			require.Contains(t, wire.Instructions, `{"question":"..."}`)
			require.NotContains(t, wire.Instructions, "assistant_text")
			answer = `{"goal":"整理简短的英文商品描述"}`
		case 2:
			require.Contains(t, wire.Input, "Saved own product description")
			require.Contains(t, wire.Input, "black-m")
			require.Contains(t, wire.Input, "white-m")
			require.Contains(t, wire.Input, "black-l")
			require.NotContains(t, wire.Input, "images.example.org")
			require.NotContains(t, wire.Input, "pilot-fixture-1")
			body, err := json.Marshal(map[string]any{"messages": []map[string]string{{"content": wire.Input}}})
			require.NoError(t, err)
			if insufficient {
				answer = `{"Kind":"interrupt","Unresolved":["Fabric composition is unavailable."]}`
			} else {
				answer = ownContentFixtureProposal(t, &http.Request{Body: io.NopCloser(strings.NewReader(string(body)))}, "description")
			}
		default:
			return nil, fmt.Errorf("unexpected trial dispatch %d", n)
		}
		data := fmt.Sprintf(`{"id":"pilot-fixture-%d","model":"qwen4-max","service_tier":"default","store":false,"background":false,"status":"completed","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":500,"output_tokens":100,"total_tokens":600}}`, n, answer)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(data))}, nil
	})
}

func testDescriptionPilotViaWorkbench(t *testing.T, server *httptest.Server, app *aiWorkbenchApplication, selected aiworkbench.TaskSelection, calls *atomic.Int32, pilotScenario string) {
	t.Helper()
	create := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
	var conversation struct{ Conversation aiworkbench.Conversation }
	request := func(method, path, key, body string, expected int) []byte {
		code, raw, err := acquisitionHTTPRequest(server, method, path, "admin", "B", key, body)
		require.NoError(t, err)
		require.Equal(t, expected, code, string(raw))
		return raw
	}
	require.NoError(t, json.Unmarshal(request("POST", workbenchChatBase, uuid.NewString(), create, 200), &conversation))
	const member = "member-B-admin"
	pilot := app.agent.config.PlatformChannels.DescriptionPilot
	pilot.Scope = qualified.BailianDescriptionPilotScope{OrganizationID: "B", MemberID: member, ConversationID: conversation.Conversation.ID, CommandKey: uuid.NewString()}
	base := workbenchChatBase + "/" + pilot.Scope.ConversationID
	var page struct{ ShortDescriptionPilot *descriptionPilotOffer }
	require.NoError(t, json.Unmarshal(request("GET", base, "", "", 200), &page))
	require.NotNil(t, page.ShortDescriptionPilot)
	require.EqualValues(t, 11_000_000, page.ShortDescriptionPilot.MaximumPoints)
	require.Equal(t, pilot.Scope.CommandKey, page.ShortDescriptionPilot.CommandKey)

	selected.Parameters = reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true}
	body, err := json.Marshal(map[string]any{"content": "请根据已知资料写简短的英文商品描述", "taskSelection": selected, "shortDescriptionPilot": true})
	require.NoError(t, err)
	status, raw, err := acquisitionHTTPRequest(server, "POST", base+"/messages", "admin", "B", uuid.NewString(), string(body))
	require.NoError(t, err)
	require.GreaterOrEqual(t, status, 400, string(raw))
	require.Zero(t, calls.Load())
	wrongFields := selected
	wrongFields.Parameters.Title = true
	wrongBody, err := json.Marshal(map[string]any{"content": "请写简短商品描述", "taskSelection": wrongFields, "shortDescriptionPilot": true})
	require.NoError(t, err)
	status, raw, err = acquisitionHTTPRequest(server, "POST", base+"/messages", "admin", "B", pilot.Scope.CommandKey, string(wrongBody))
	require.NoError(t, err)
	require.GreaterOrEqual(t, status, 400, string(raw))
	status, raw, err = acquisitionHTTPRequest(server, "POST", base+"/messages", "admin", "A", pilot.Scope.CommandKey, string(body))
	require.NoError(t, err)
	require.GreaterOrEqual(t, status, 400, string(raw))
	require.Zero(t, calls.Load())

	var plan struct {
		ProposalID string
		Proposal   workbenchProposalCard
	}
	require.NoError(t, json.Unmarshal(request("POST", base+"/messages", pilot.Scope.CommandKey, string(body), 200), &plan))
	require.NotEmpty(t, plan.ProposalID)
	require.True(t, plan.Proposal.ShortDescriptionPilot)
	require.True(t, plan.Proposal.ExecutionProfileReady)
	require.EqualValues(t, 1, calls.Load())
	request("POST", base+"/messages", pilot.Scope.CommandKey, string(body), 200)
	require.EqualValues(t, 1, calls.Load())

	confirm := base + "/proposals/" + plan.ProposalID + "/confirm"
	expires := pilot.ExpiresAt
	pilot.ExpiresAt = time.Now().Add(-time.Second)
	status, raw, err = acquisitionHTTPRequest(server, "POST", confirm, "admin", "B", uuid.NewString(), "")
	require.NoError(t, err)
	require.GreaterOrEqual(t, status, 400, string(raw))
	require.EqualValues(t, 1, calls.Load())
	pilot.ExpiresAt = expires

	var result struct{ Task aiworkbench.BusinessTask }
	confirmKey := uuid.NewString()
	require.NoError(t, json.Unmarshal(request("POST", confirm, confirmKey, "", 200), &result))
	require.NotEmpty(t, result.Task.ID)
	wantCalls := int32(2)
	if pilotScenario == " insufficient" {
		var detail struct{ Task workbenchTaskView }
		raw := request("GET", workbenchTaskBase+"/"+result.Task.ID, "", "", 200)
		require.NoError(t, json.Unmarshal(raw, &detail))
		require.Equal(t, "description_evidence_missing", detail.Task.Reason)
		require.Contains(t, string(raw), "Fabric composition is unavailable.")
		require.Empty(t, detail.Task.ReviewID)
		require.False(t, detail.Task.CanResume)
		require.False(t, detail.Task.CanStart)
	}
	if pilotScenario == " oversize" {
		wantCalls = 1
		var detail struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(request("GET", workbenchTaskBase+"/"+result.Task.ID, "", "", 200), &detail))
		require.Equal(t, "description_input_limit", detail.Task.Reason)
		require.Empty(t, detail.Task.ReviewID)
		require.False(t, detail.Task.CanResume)
		require.False(t, detail.Task.CanStart)
	}
	require.Equal(t, wantCalls, calls.Load())
	app.agent.config.PlatformChannels.DescriptionPilot = nil
	request("POST", confirm, confirmKey, "", 200)
	require.Equal(t, wantCalls, calls.Load())
	if pilotScenario == "" {
		var reviewed struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(request("POST", workbenchTaskBase+"/"+result.Task.ID+"/review", uuid.NewString(), "", 200), &reviewed))
		require.NotEmpty(t, reviewed.Task.ReviewID)
		require.False(t, reviewed.Task.CanResume)
		require.Equal(t, wantCalls, calls.Load(), "completed draft remains available when the deployment grant is removed")
	}
	var bucket struct{ Available, Consumed, Reserved int64 }
	require.NoError(t, app.agent.config.RunDB.Raw(`SELECT available, consumed, reserved FROM saas_organization_resource_buckets WHERE organization_id = ? AND resource_type = 'ai_point'`, "B").Scan(&bucket).Error)
	require.EqualValues(t, 800_000*int64(wantCalls), bucket.Consumed)
	require.EqualValues(t, 30_000_000-800_000*int64(wantCalls), bucket.Available)
	require.Zero(t, bucket.Reserved)
	var reservations, committed int64
	require.NoError(t, app.agent.config.RunDB.Raw(`SELECT count(*) FROM saas_organization_resource_reservations WHERE organization_id = ?`, "B").Scan(&reservations).Error)
	require.EqualValues(t, wantCalls, reservations, "oversize evidence does not create a generation reservation")
	require.NoError(t, app.agent.config.RunDB.Raw(`SELECT count(*) FROM saas_organization_resource_reservations WHERE organization_id = ? AND state = 'committed'`, "B").Scan(&committed).Error)
	require.EqualValues(t, wantCalls, committed)
}
