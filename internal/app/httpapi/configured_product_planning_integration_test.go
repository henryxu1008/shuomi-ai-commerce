//go:build integration

package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einoplanner"
	"github.com/stretchr/testify/require"
)

func TestConfiguredProductPlanningUsesOrdinaryAndProjectOwners(t *testing.T) {
	t.Run("new configured Responses models", func(t *testing.T) {
		testProductAgentOwnersWithPlanning(t, "own content chat", nil, func(settings *ProductAgentDependencies, calls *atomic.Int32) func(testing.TB, string) {
			return configureSharedGRSaiPlanning(t, settings, calls)
		})
	})
	t.Run("existing Qwen4-Max", func(t *testing.T) {
		testProductAgentOwners(t, "own content chat qwen shared planning")
	})
}

func configureSharedGRSaiPlanning(t *testing.T, settings *ProductAgentDependencies, calls *atomic.Int32) func(testing.TB, string) {
	t.Helper()
	ctx, now := context.Background(), time.Now().UTC()
	const org = "B"
	plan, content := aicapability.OperationAIWorkbenchChatPlan, aicapability.OperationProductContentDecision
	contentAnchor := settings.ContentTextPolicies[org]
	planAnchor := contentAnchor
	planAnchor.Profile.PromptVersion, planAnchor.Profile.OutputSchemaVersion = einoplanner.ProductContextPromptVersion, "ai-workbench-plan-decision-v1"
	fixture := newResponsesFixtureFor(t, org, nil, map[aicapability.Operation]governed.RoutePolicy{plan: planAnchor, content: contentAnchor}, true, content, aicapability.OperationAIWorkbenchProjectPlan)
	status, raw := fixture.request("create", "", uuid.NewString(), map[string]string{"expectedMemberId": fixture.actor.EffectiveMemberID,
		"name": "Isolated Responses fixture", "template": credential.GRSaiResponsesTemplate, "apiKey": "synthetic-shared-planning-key"})
	require.Equal(t, http.StatusOK, status, string(raw))
	var created struct{ Result credential.RegistrationResult }
	require.NoError(t, json.Unmarshal(raw, &created))
	connection := created.Result.Connection.ConnectionID
	metadata, err := fixture.channels.Metadata(ctx, credential.PlatformOwner, connection)
	require.NoError(t, err)

	models := map[string]string{"first": "fixture-previously-unlisted-planning-model", "second": "fixture-other-planning-model"}
	prices := make([]d.PublishedModelPrice, 0, len(models))
	for _, model := range models {
		prices = append(prices, d.PublishedModelPrice{
			ID: "price-" + model, Provider: "openai", Model: model, Channel: credential.GRSaiResponsesChannel, PlatformConnectionID: connection,
			Region: "global", ServiceType: "standard-sync", Currency: "CNY", UsageVersion: aicapability.ReferenceTextTotalsV1,
			Rates: aicapability.OfficialModelRates{InputText: 1_000_000, OutputText: 2_000_000}, SourceURL: "https://developers.openai.com/api/docs/pricing",
			VerifiedAt: now, EffectiveFrom: now.Add(-time.Minute), EffectiveUntil: now.Add(time.Hour),
		})
		fixture.platform.TextEvidence = append(fixture.platform.TextEvidence, qualified.PlatformTextEvidence{
			ConnectionID: connection, CredentialReference: metadata.Reference, Model: model, Version: "verified-planning-fixture",
			ProductPlanningContract:      aicapability.ProductPlanningSchemaVersion,
			ProjectSellingPointsContract: aicapability.ProjectSellingPointsContractVersion, Purposes: []aicapability.Operation{plan, content},
			ProjectSellingPointsPlanSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(aicapability.ProjectSellingPointsFormat(plan)))),
			MaximumPromptTokens:            32_000, MaximumCompletionTokens: 2048, InputMicrosPerMillion: 1_000_000, OutputMicrosPerMillion: 2_000_000,
		})
	}
	require.NoError(t, qualified.ValidatePlatformTextEvidence(fixture.platform.TextEvidence))
	_, err = fixture.prices.Publish(ctx, "platform", uuid.NewString(), d.PlatformPricesInput{ExpectedRevision: d.NoRevision, Prices: prices})
	require.NoError(t, err)
	revision := d.NoRevision
	for _, price := range prices {
		revision = fixture.prepareModel(t, connection, revision, price.Model, "register", "product-planning", "project-selling-points")
		status, raw := fixture.request("publication", connection, uuid.NewString(), struct {
			qualified.PlatformPublishInput
			ExpectedMemberID string `json:"expectedMemberId"`
		}{ExpectedMemberID: fixture.actor.EffectiveMemberID, PlatformPublishInput: qualified.PlatformPublishInput{
			ExpectedRevision: revision, Channel: d.PlatformChannel{ConnectionID: connection},
			TextModel: &d.PlatformTextModelInput{Model: price.Model, PriceID: price.ID, Organizations: []string{org}},
		}})
		require.Equal(t, http.StatusOK, status, string(raw))
		var published struct{ Revision string }
		require.NoError(t, json.Unmarshal(raw, &published))
		require.NotEmpty(t, published.Revision)
		revision = published.Revision
	}
	choose := func(tb testing.TB, name string) {
		tb.Helper()
		if name == "withdraw second evidence" || name == "restore second evidence" || name == "withdraw second selling points" {
			for i := range fixture.platform.TextEvidence {
				row := &fixture.platform.TextEvidence[i]
				if row.Model == models["second"] {
					if name == "withdraw second selling points" {
						row.ProjectSellingPointsContract = ""
						return
					}
					row.ProductPlanningContract = ""
					if name == "restore second evidence" {
						row.ProductPlanningContract = aicapability.ProductPlanningSchemaVersion
					}
					return
				}
			}
			tb.Fatal("second model fixture evidence missing")
		}
		options, err := fixture.service.TextChoices(ctx, org)
		require.NoError(tb, err)
		model := models[name]
		for _, option := range options.Options {
			if option.Model == model {
				_, err = fixture.service.ChooseText(ctx, org, "admin", uuid.NewString(), d.TextChoiceInput{
					ExpectedRevision: options.Revision, Reference: option.Reference, Quote: option.Quote,
				})
				require.NoError(tb, err)
				return
			}
		}
		tb.Fatalf("no qualified fixture for %s", model)
	}
	choose(t, "first")
	require.True(t, fixture.platform.Catalog.UsesOptionalProjectPlan(org))
	_, _, err = fixture.service.ReadProjectPlan(ctx, org)
	require.ErrorIs(t, err, d.ErrNeedsConfiguration, "published GRSai model must not enter the separate optional project-plan operation")
	settings.PlatformChannels = fixture.platform
	settings.ChannelCredentials = fixture.channels
	settings.CurrentTextPolicies = qualified.SharedTextReader{Service: fixture.service}
	settings.TextTransport = acquisitionHTTPTransport(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, credential.GRSaiResponsesBaseURL+"/responses", req.URL.String())
		require.Equal(t, "Bearer synthetic-shared-planning-key", req.Header.Get("Authorization"))
		var wire struct {
			Model, Input, Instructions string
			Text                       json.RawMessage
		}
		require.NoError(t, json.NewDecoder(req.Body).Decode(&wire))
		require.Contains(t, []string{models["first"], models["second"]}, wire.Model)
		var answer string
		switch {
		case strings.Contains(string(wire.Text), `"name":"project_selling_points_plan"`):
			require.JSONEq(t, aicapability.ProjectSellingPointsFormat(plan), string(wire.Text))
			require.Equal(t, aicapability.ProjectSellingPointsPlanSystemPrompt, wire.Instructions)
			require.Contains(t, wire.Input, `"sellingPoints":true`)
			require.NotContains(t, wire.Input, "original project goal")
			if sharedPlanningFixtureLatestMessage(t, wire.Input) == "Simulate lost usage for the project selling points" {
				result := fmt.Sprintf(`{"id":"selling-planning-%d","model":%q,"status":"in_progress","output":[]}`, calls.Add(1), wire.Model)
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(result))}, nil
			}
			count := "ONE"
			if wire.Model == models["second"] {
				count = "TWO"
			}
			answer = fmt.Sprintf(`{"decision":{"mode":"READY","count":%q}}`, count)
		case strings.Contains(string(wire.Text), `"name":"project_selling_points_content"`):
			require.JSONEq(t, aicapability.ProjectSellingPointsFormat(content), string(wire.Text))
			require.Contains(t, wire.Input, "Saved own product description")
			require.Contains(t, wire.Input, "product.canonical.inspect")
			require.NotContains(t, wire.Input, `"GoalSummary"`)
			if wire.Model == models["first"] {
				require.Contains(t, wire.Input, `"sellingPointsCount":1`)
				answer = `{"mode":"PROPOSE","selling_points":["600 mL capacity"],"evidence_ids":["S1"],"unresolved":[]}`
			} else {
				require.Contains(t, wire.Input, `"sellingPointsCount":2`)
				answer = `{"mode":"PROPOSE","selling_points":["600 mL capacity","Stainless steel construction"],"evidence_ids":["S1"],"unresolved":[]}`
			}
		case len(wire.Text) != 0:
			require.JSONEq(t, aicapability.ProductPlanningTextFormat, string(wire.Text))
			require.Contains(t, wire.Input, `"targetLanguage":"en-US"`)
			require.Contains(t, wire.Input, `"title":true`)
			require.Contains(t, wire.Input, "Saved own product")
			latest := sharedPlanningFixtureLatestMessage(t, wire.Input)
			if latest == "Simulate lost usage after sending" {
				result := fmt.Sprintf(`{"id":"product-planning-%d","model":%q,"status":"in_progress","output":[]}`, calls.Add(1), wire.Model)
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(result))}, nil
			}
			answer = `{"mode":"READY","text":"Draft one English title from saved facts"}`
			if latest == "Ask which verified title fact to use" {
				answer = `{"mode":"CLARIFY","text":"Which verified detail should I use?"}`
			}
		case strings.Contains(wire.Input, `"History":null`):
			answer = `{"Kind":"tool","Tool":{"ID":"product.canonical.inspect","Version":"v2.0.0"}}`
		default:
			body, err := json.Marshal(map[string]any{"messages": []map[string]string{{"content": wire.Input}}})
			require.NoError(t, err)
			answer = ownContentFixtureProposal(t, &http.Request{Body: io.NopCloser(strings.NewReader(string(body)))}, "title")
		}
		result := fmt.Sprintf(`{"id":"product-planning-%d","model":%q,"status":"completed","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":180,"output_tokens":45,"total_tokens":225}}`, calls.Add(1), wire.Model, answer)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(result))}, nil
	})
	return choose
}
