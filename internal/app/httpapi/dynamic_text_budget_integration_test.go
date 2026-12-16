//go:build integration

package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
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

func TestUnifiedSavedProductContentHTTPEstimated(t *testing.T) {
	for _, name := range append(append([]string(nil), directContentFixtureCases...), "history", "history-apply") {
		t.Run(name, func(t *testing.T) {
			testProductAgentOwnersWithPlanning(t, "unified adk own content chat", nil,
				func(settings *ProductAgentDependencies, calls *atomic.Int32) func(testing.TB, string) {
					configureOfficialDynamicProductFixture(t, settings, calls, true)
					return nil
				})
		})
	}
}

func TestDynamicTextBudgetReachesOriginalWorkbenchReviews(t *testing.T) {
	t.Run("Qwen ordinary description", func(t *testing.T) {
		testProductAgentOwners(t, "own content chat qwen daily dynamic budget")
	})
	t.Run("official Responses project selling points", func(t *testing.T) {
		testProductAgentOwnersWithPlanning(t, "own content chat", nil, func(settings *ProductAgentDependencies, calls *atomic.Int32) func(testing.TB, string) {
			configureOfficialDynamicProductFixture(t, settings, calls, false)
			return nil
		})
	})
}

func TestEstimatedTextProjectUsesAuthorizedBudgetAndOriginalReview(t *testing.T) {
	testProductAgentOwnersWithPlanning(t, "own content chat", nil, func(settings *ProductAgentDependencies, calls *atomic.Int32) func(testing.TB, string) {
		configureOfficialDynamicProductFixture(t, settings, calls, true)
		return nil
	})
}

func TestEstimatedTextQwenKeepsFullProductContext(t *testing.T) {
	testProductAgentOwners(t, "own content chat qwen daily estimated budget")
}

func TestBailianStrictSharedPlanningOutgrowsRetiredProfile(t *testing.T) {
	testProductAgentOwners(t, "own content chat qwen shared planning dynamic budget")
}

func TestIssue1783GenerationAdmissionHTTP(t *testing.T) {
	for _, scope := range []string{"ordinary", "project"} {
		t.Run(scope, func(t *testing.T) {
			testProductAgentOwnersWithPlanning(t, "own content chat", nil, func(settings *ProductAgentDependencies, calls *atomic.Int32) func(testing.TB, string) {
				configureOfficialDynamicProductFixture(t, settings, calls, true)
				return nil
			})
		})
	}
}
func configureOfficialDynamicProductFixture(t *testing.T, settings *ProductAgentDependencies, calls *atomic.Int32, estimated bool) {
	t.Helper()
	ctx, now := context.Background(), time.Now().UTC()
	const organization, outputCap = "B", 500
	const model, channel = credential.OpenAIResponsesModel, credential.OfficialOpenAIChannel
	plan, content := aicapability.OperationAIWorkbenchChatPlan, aicapability.OperationProductContentDecision
	contentAnchor := settings.ContentTextPolicies[organization]
	contentAnchor.Profile.MaximumPromptTokens, contentAnchor.Profile.MaximumInputBytes = 32<<10, 128<<10
	planAnchor := contentAnchor
	planAnchor.Profile.PromptVersion, planAnchor.Profile.OutputSchemaVersion = einoplanner.ProductContextPromptVersion, "ai-workbench-plan-decision-v1"
	f := newResponsesFixtureFor(t, organization, nil, map[aicapability.Operation]governed.RoutePolicy{
		plan: planAnchor, content: contentAnchor,
	}, false, content)
	code, raw := f.request("create", "", uuid.NewString(), map[string]string{
		"expectedMemberId": f.actor.EffectiveMemberID, "name": "Isolated dynamic fixture",
		"template": credential.OpenAIResponsesTemplate, "apiKey": "synthetic-dynamic-fixture",
	})
	require.Equal(t, http.StatusOK, code, string(raw))
	var registered struct{ Result credential.RegistrationResult }
	require.NoError(t, json.Unmarshal(raw, &registered))
	connection := registered.Result.Connection.ConnectionID
	meta, err := f.channels.Metadata(ctx, credential.PlatformOwner, connection)
	require.NoError(t, err)
	const priceID = "fixture-dynamic-price"
	price := d.PublishedModelPrice{ID: priceID, Provider: "openai", Model: model, Channel: channel,
		PlatformConnectionID: connection, Region: "global", ServiceType: "standard-sync", Currency: "USD", UsageVersion: aicapability.ReferenceTextTotalsV1,
		Rates:     aicapability.OfficialModelRates{InputText: 250_000, OutputText: 500_000},
		SourceURL: "https://developers.openai.com/api/docs/pricing", VerifiedAt: now, EffectiveFrom: now.Add(-time.Minute), EffectiveUntil: now.Add(time.Hour)}
	fx := d.PublishedFXRate{Currency: "USD", CNYMicrosPerCurrencyUnit: 7_000_000, SourceURL: "https://www.chinamoney.com.cn/",
		RateDate: now.Format(time.DateOnly), VerifiedAt: now, EffectiveFrom: now.Add(-time.Minute), EffectiveUntil: now.Add(time.Hour)}
	prices, err := f.prices.Publish(ctx, "platform", uuid.NewString(), d.PlatformPricesInput{
		ExpectedRevision: d.NoRevision, Prices: []d.PublishedModelPrice{price}, FX: []d.PublishedFXRate{fx},
	})
	require.NoError(t, err)
	require.Len(t, prices.Payload.PlatformPrices.Prices, 1)
	f.platform.OpenAITextEvidence = []qualified.OpenAITextEvidence{{
		ConnectionID: connection, CredentialReference: meta.Reference, Model: model, ServiceTier: "default", Version: "fixture-official-v1",
		Purposes: []aicapability.Operation{plan, content}, ProductPlanningContract: aicapability.ProductPlanningSchemaVersion,
		ProjectSellingPointsContract: aicapability.ProjectSellingPointsContractVersion, MaximumPromptTokens: 32 << 10, MaximumCompletionTokens: 512,
		ProjectSellingPointsPlanSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(aicapability.ProjectSellingPointsFormat(plan)))),
		TextCapacity: aicapability.TextCapacityEvidence{
			Version: "fixture-official-dynamic-v1", PriceVersion: prices.Payload.PlatformPrices.Prices[0].Version,
			EndpointDigest: meta.EndpointDigest, ValidUntil: now.Add(time.Hour).Unix(),
			ContextTokens: 40 << 10, InputTokens: 32 << 10, OutputTokens: outputCap, WireBytes: 32 << 10,
			ContextFraming: 40, BillingFraming: 64, OutputIncludesReasoning: true,
		},
	}}
	if estimated {
		evidence := &f.platform.OpenAITextEvidence[0].TextCapacity
		if strings.HasSuffix(t.Name(), "Issue1783GenerationAdmissionHTTP/project") {
			evidence.InputTokens = 10_000
		}
		evidence.BillingFraming = 0
		evidence.EstimatePolicy = aicapability.TextEstimatePolicy{Version: "fixture-risk-v1", Scope: "fixture-official-route", HoldMicropoints: 2_000_000, InputMarginBPS: 1000}
		require.NoError(t, settings.PointAccountingDB.Exec(`INSERT INTO saas_model_text_risk_controls
			(id,policy_version,scope,hold_micropoints,platform_limit,scope_limit,window_seconds,enabled)
			VALUES ('responses-estimated-text',?,?,2000000,20000000,20000000,86400,true)`, evidence.EstimatePolicy.Version, evidence.EstimatePolicy.Scope).Error)
	}
	draft := f.prepareModel(t, connection, d.NoRevision, model, "register", "product-planning", "project-selling-points")
	publish := func() (int, []byte) {
		return f.request("publication", connection, uuid.NewString(), struct {
			qualified.PlatformPublishInput
			ExpectedMemberID string `json:"expectedMemberId"`
		}{ExpectedMemberID: f.actor.EffectiveMemberID, PlatformPublishInput: qualified.PlatformPublishInput{
			ExpectedRevision: draft, Channel: d.PlatformChannel{ConnectionID: connection},
			TextModel: &d.PlatformTextModelInput{Model: model, PriceID: priceID, Organizations: []string{organization}},
		}})
	}
	capacity := &f.platform.OpenAITextEvidence[0].TextCapacity
	until := capacity.ValidUntil
	capacity.ValidUntil = now.Add(-time.Second).Unix()
	code, raw = publish()
	require.Equal(t, http.StatusConflict, code, "expired capacity cannot be published: %s", raw)
	capacity.ValidUntil = until
	code, raw = publish()
	require.Equal(t, http.StatusOK, code, string(raw))
	options, err := f.service.TextChoices(ctx, organization)
	require.NoError(t, err)
	require.Len(t, options.Options, 1)
	_, err = f.service.ChooseText(ctx, organization, "admin", uuid.NewString(), d.TextChoiceInput{
		ExpectedRevision: options.Revision, Reference: options.Options[0].Reference, Quote: options.Options[0].Quote,
	})
	require.NoError(t, err)
	settings.PlatformChannels, settings.ChannelCredentials = f.platform, f.channels
	settings.CurrentTextPolicies = qualified.SharedTextReader{Service: f.service}
	policy, err := settings.CurrentTextPolicies.ReadPolicy(ctx, governed.RouteKey{OrganizationID: organization, Operation: plan})
	require.NoError(t, err)
	require.True(t, policy.ProjectSellingPointsReady)
	require.Equal(t, f.platform.OpenAITextEvidence[0].TextCapacity, policy.TextCapacity)
	settings.TextTransport = acquisitionHTTPTransport(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, credential.OfficialOpenAIBaseURL+"/responses", req.URL.String())
		var wire struct {
			Model, Input string
			MaxOutput    int64 `json:"max_output_tokens"`
			Text         json.RawMessage
		}
		require.NoError(t, json.NewDecoder(req.Body).Decode(&wire))
		require.Equal(t, model, wire.Model)
		if strings.Contains(wire.Input, "Plan an English title for the selected product in this step.") ||
			len(wire.Text) == 0 && strings.Contains(wire.Input, "Draft one English title from saved facts") {
			require.EqualValues(t, outputCap, wire.MaxOutput)
		}
		var answer string
		actualOutput := int64(45)
		switch {
		case strings.Contains(wire.Input, directContentFixtureMessage), strings.Contains(wire.Input, afterApplyText):
			require.Empty(t, wire.Text)
			answer = directContentFixtureCandidate(t, wire.Input)
		case strings.Contains(string(wire.Text), `"name":"project_selling_points_plan"`):
			require.EqualValues(t, outputCap, wire.MaxOutput)
			require.JSONEq(t, aicapability.ProjectSellingPointsFormat(plan), string(wire.Text))
			answer = `{"decision":{"mode":"READY","count":"ONE"}}`
			if strings.HasSuffix(t.Name(), "Issue1783GenerationAdmissionHTTP/project") {
				answer = `{"decision":{"mode":"READY","count":"TWO"}}`
			}
			if estimated && strings.Contains(wire.Input, "Draft 2 English") {
				answer = `{"decision":{"mode":"READY","count":"TWO"}}`
			}
			if estimated && sharedPlanningFixtureLatestMessage(t, wire.Input) == "Ask how many project selling points" {
				answer = `{"decision":{"mode":"CLARIFY","question":"Would you like one or two selling points?"}}`
			}
			if estimated && sharedPlanningFixtureLatestMessage(t, wire.Input) == "Fixture retired planning failure" {
				answer = `{"mode":"READY","count":1,"text":"Retired required summary"}`
			}
			if estimated && strings.HasSuffix(t.Name(), "Issue1783GenerationAdmissionHTTP/project") {
				require.Contains(t, wire.Input, "rivet-01")
				require.Contains(t, wire.Input, "rivet-30")
			} else if estimated {
				require.Contains(t, wire.Input, "bottle-metal-600")
			}
		case strings.Contains(string(wire.Text), `"name":"project_selling_points_content"`):
			require.EqualValues(t, outputCap, wire.MaxOutput)
			require.JSONEq(t, aicapability.ProjectSellingPointsFormat(content), string(wire.Text))
			require.Contains(t, wire.Input, "600 mL. Material: stainless steel")
			require.NotContains(t, wire.Input, `"GoalSummary"`)
			count := 1
			if estimated && strings.Contains(wire.Input, `"sellingPointsCount":2`) {
				count = 2
			}
			require.Contains(t, wire.Input, `"sellingPointsCount":`+strconv.Itoa(count))
			answer = `{"mode":"PROPOSE","selling_points":["600 mL capacity"],"evidence_ids":["S1"],"unresolved":[]}`
			if count == 2 {
				var input struct {
					WorkContext struct {
						UserRequirements []string `json:"user_requirements"`
					}
				}
				require.NoError(t, json.Unmarshal([]byte(wire.Input), &input))
				require.Equal(t, []string{fixtureLongSellingPointsRequirements}, input.WorkContext.UserRequirements)
				answer = `{"mode":"PROPOSE","selling_points":["600 mL capacity","Stainless steel construction"],"evidence_ids":["S1"],"unresolved":[]}`
			}
			if estimated {
				items, err := json.Marshal([]string{fixtureSellingPointCapacity, fixtureSellingPointMaterial}[:count])
				require.NoError(t, err)
				answer = fmt.Sprintf(`{"mode":"PROPOSE","selling_points":%s,"evidence_ids":["S1"],"unresolved":[]}`, items)
			}
			if !estimated && strings.Contains(wire.Input, "Fixture retired fixed-price resume") {
				answer = `{"mode":"INTERRUPT","selling_points":[],"evidence_ids":[],"unresolved":["Please confirm which fact to emphasize."]}`
			}
			if estimated && strings.Contains(wire.Input, "Fixture execution limit anomaly") {
				actualOutput = wire.MaxOutput + 1
			}
		case len(wire.Text) != 0:
			require.JSONEq(t, aicapability.ProductPlanningTextFormat, string(wire.Text))
			if strings.HasSuffix(t.Name(), "Issue1783GenerationAdmissionHTTP/ordinary") {
				require.Contains(t, wire.Input, "rivet-01")
				require.Contains(t, wire.Input, "rivet-30")
			}
			answer = `{"mode":"READY","text":"Draft one English title from saved facts"}`
			if sharedPlanningFixtureLatestMessage(t, wire.Input) == "Ask which verified title fact to use" {
				answer = `{"mode":"CLARIFY","text":"Which verified detail should I use?"}`
			}
		case strings.HasSuffix(t.Name(), "Issue1783GenerationAdmissionHTTP/ordinary"):
			for i := 1; i <= 30; i++ {
				require.Contains(t, wire.Input, fmt.Sprintf("rivet-%02d", i))
			}
			require.Contains(t, wire.Input, "304不锈钢")
			body, err := json.Marshal(map[string]any{"messages": []map[string]string{{"content": wire.Input}}})
			require.NoError(t, err)
			answer = ownContentFixtureProposal(t, &http.Request{Body: io.NopCloser(strings.NewReader(string(body)))}, "description")
		case strings.Contains(wire.Input, `"History":null`):
			answer = `{"Kind":"tool","Tool":{"ID":"product.canonical.inspect","Version":"v2.0.0"}}`
		default:
			body, err := json.Marshal(map[string]any{"messages": []map[string]string{{"content": wire.Input}}})
			require.NoError(t, err)
			answer = ownContentFixtureProposal(t, &http.Request{Body: io.NopCloser(strings.NewReader(string(body)))}, "title")
		}
		result := fmt.Sprintf(`{"id":"fixture-dynamic-%d","model":%q,"service_tier":"default","status":"completed","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":180,"output_tokens":%d,"total_tokens":%d,"output_tokens_details":{"reasoning_tokens":10}}}`, calls.Add(1), model, answer, actualOutput, 180+actualOutput)
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(result))}, nil
	})
}
