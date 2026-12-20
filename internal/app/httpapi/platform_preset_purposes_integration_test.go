//go:build integration

package httpapi

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	led "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Reuse the isolated two-consumer deployment. All network responses are
// synthetic, including the public price sheet and one user-confirmed probe.
func exercisePlatformPresetPurposes(t *testing.T, f responsesFixture, ledger *led.GormInvocationRecorder, resolver *governed.OrganizationRouteResolver, org string, owned d.ModelBindingReference) {
	for _, template := range []string{"minimax-cn-chat-v1", cred.OfficialMiniTemplate} {
		t.Run(template, func(t *testing.T) {
			ctx := t.Context()
			openAI := template == cred.OfficialMiniTemplate
			var active *cred.Management
			var err error
			model, protocolID := "Future-X4", providerpreset.PresetTextPolicy
			if openAI {
				active = f.management
				model, protocolID = "future-openai", cred.OpenAIResponsesTemplate
			} else {
				require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error {
					if err := tx.Exec("SET LOCAL ROLE product_agent_owner").Error; err != nil {
						return err
					}
					_, err := channelstore.EnableProviderPresetRegistration(ctx, tx)
					return err
				}))
				active, err = f.management.WithPresetRegistrationScopes(true, []cred.PresetRegistrationScope{{OrganizationID: cred.PlatformOwner, Template: template}})
				require.NoError(t, err)
			}
			f.platform.Management = active
			op := qualified.PlatformOpenAITextProbeOperator{Organization: "fixture-maintainer-org", Project: "fixture-maintainer-project", Member: "fixture-maintainer-member", Actor: "fixture-maintainer-user"}
			f.platform.MaintainerOrganization, f.platform.ProjectID = op.Organization, op.Project
			acc, err := active.CreateRegistration(ctx, cred.PlatformOwner, op.Actor, uuid.NewString(), cred.RegistrationInput{Name: "Synthetic " + template, Template: template, APIKey: "synthetic-" + template})
			require.NoError(t, err)
			conn := acc.Connection.ConnectionID
			require.NotEqual(t, f.platform.FixedMiniPurposes.ConnectionID, conn)
			now := time.Now().UTC()
			cfg := qualified.TextTestConfig{Operator: op, From: now.Add(-time.Minute), Until: now.Add(24 * time.Hour), Version: "preset-test", Source: "official-public-v1", EnterpriseRates: true, OpenAIEnterpriseText: true, BailianEnterpriseText: true, UnifiedText: true,
				Accounts: []qualified.TextTestAccount{{ConnectionID: f.platform.FixedMiniPurposes.ConnectionID, Provider: "openai", CredentialRevision: 1}}}
			docs := platformProbeRoundTrip(func(r *http.Request) (*http.Response, error) {
				require.Empty(t, r.Header.Get("Authorization"))
				if openAI {
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/markdown"}}, Body: io.NopCloser(strings.NewReader(officialPricingFixture(t, r)))}, nil
				}
				require.Equal(t, providerpreset.OfficialTextPriceURL("minimax"), r.URL.String())
				body := "## 语言模型\n\n### 官方模型\n\n| **模型** | **输入价格**  元/百万 tokens | **输出价格**  元/百万 tokens | **缓存读取**  元/百万 tokens |\n| :- | :-: | :-: | :-: |\n| **Future-X4** | 1.80 | 4.2 | 0.30 |\n"
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/markdown"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			sends := 0
			send := platformProbeRoundTrip(func(r *http.Request) (*http.Response, error) {
				require.Equal(t, "Bearer synthetic-"+template, r.Header.Get("Authorization"))
				if openAI {
					var body string
					switch r.URL.String() {
					case "https://api.openai.com/v1/responses/input_tokens":
						body = `{"object":"response.input_tokens","input_tokens":24}`
					case "https://api.openai.com/v1/responses":
						sends++
						body = `{"id":"resp_fixture","object":"response","model":"future-openai","status":"completed","service_tier":"default","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"{\"reply\":\"OK\"}"}]}],"usage":{"input_tokens":24,"input_tokens_details":{"cached_tokens":2},"output_tokens":6,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":30}}`
					default:
						t.Fatal("unexpected endpoint")
					}
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
				}
				sends++
				require.Equal(t, "https://api.minimax.cn/v1/chat/completions", r.URL.String())
				b, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				require.Contains(t, string(b), model)
				require.Contains(t, string(b), "JSON")
				body := fmt.Sprintf("{\"object\":\"chat.completion\",\"model\":%q,\"choices\":[{\"index\":0,\"finish_reason\":\"stop\",\"message\":{\"role\":\"assistant\",\"content\":%q}}],\"usage\":{\"prompt_tokens\":24,\"completion_tokens\":6,\"total_tokens\":30}}", model, "{\"reply\":\"OK\"}")
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			})
			f.platform.TextTests, err = qualified.NewTextTests(cfg, ledger, f.channels, send, docs)
			require.NoError(t, err)
			auth := func(context.Context) bool { return true }
			grant := qualified.PlatformPublishInput{ExpectedRevision: d.NoRevision, ExpectedConnectionRevision: acc.Connection.Revision, RegisteredText: true, ModelAction: "register", CapabilityProfile: protocolID, Channel: d.PlatformChannel{ConnectionID: conn, Organizations: []string{}}, TextModel: &d.PlatformTextModelInput{Model: model, Organizations: []string{}}}
			directoryReady := false
			f.platform.DirectorySelection = func(protocol, id string, revision int64, name string) bool {
				return directoryReady && protocol == protocolID && id == conn && revision == acc.Connection.Revision && name == model
			}
			_, err = f.platform.PublishModel(ctx, op.Actor, uuid.NewString(), grant, auth)
			require.Error(t, err)
			directoryReady = true
			registered, err := f.platform.PublishModel(ctx, op.Actor, uuid.NewString(), grant, auth)
			require.NoError(t, err)
			key := uuid.NewString()
			v, err := f.platform.PlatformTextTest(ctx, op, conn, model, key, false, nil, auth)
			require.NoError(t, err)
			require.NotNil(t, v.Offer, "%+v", v)
			require.Equal(t, registered.ID, v.ModelVersion)
			require.Zero(t, sends)
			cmd := &qualified.FixedMiniInput{PlatformOpenAITextProbeInput: qualified.PlatformOpenAITextProbeInput{Model: model, ModelVersion: v.ModelVersion, CredentialRevision: v.CredentialRevision, OfferID: v.Offer.ID}, QuoteToken: v.Offer.QuoteToken}
			v, err = f.platform.PlatformTextTest(ctx, op, conn, model, key, false, cmd, auth)
			require.NoError(t, err)
			require.Equal(t, "verified", v.Status, "%+v", v)
			require.Equal(t, "automatic", v.EnterprisePrice)
			require.Equal(t, 1, sends)
			head, err := f.platform.Reader.Current(ctx, d.PlatformRegisteredTextScope(conn))
			require.NoError(t, err)
			m := head.Payload.PlatformChannel.TextModels[0]
			require.Empty(t, m.Organizations)
			require.NotEmpty(t, m.PriceID)
			ref := m.Reference(conn)
			grant.ModelAction, grant.CapabilityProfile, grant.ExpectedRevision = "", "", head.ID
			grant.TextModel.PriceID = m.PriceID
			publish := func(orgs ...string) (d.Revision, error) {
				grant.TextModel.Organizations = append([]string{}, orgs...)
				return f.platform.PublishRegisteredText(ctx, op.Actor, uuid.NewString(), grant, auth)
			}
			_, err = publish("other")
			require.Error(t, err)
			granted, err := publish(org)
			require.NoError(t, err)
			for _, purpose := range []string{string(ai.OperationAIWorkbenchChatPlan), d.ProductTitlePurpose} {
				view, err := f.service.ModelPurposes(ctx, org, purpose)
				require.NoError(t, err)
				chosen := false
				for _, opt := range view.Options {
					if opt.Reference == ref {
						require.NotEmpty(t, opt.Quote)
						require.Equal(t, purpose == string(ai.OperationAIWorkbenchChatPlan), opt.PlainChatReady)
						_, err = f.service.ChooseModelPurpose(ctx, org, "admin", uuid.NewString(), d.ModelPurposeInput{Purpose: purpose, ExpectedRevision: view.Revision, Reference: &ref, Quote: opt.Quote}, func(context.Context) error { return nil })
						require.NoError(t, err)
						chosen = true
					}
				}
				require.True(t, chosen, purpose)
			}
			for _, in := range []ai.TextInputIdentity{
				{OrganizationID: org, Operation: ai.OperationAIWorkbenchChatPlan},
				{OrganizationID: org, Operation: ai.OperationProductContentDecision, ModelPurpose: ai.ContentTitle, AgentRunID: "run"},
				{OrganizationID: org, Operation: ai.OperationProductAgentDecision, AgentRunID: "title-run"},
				plainReplyRoute(org),
			} {
				route, err := resolver.Resolve(ctx, in)
				require.NoError(t, err)
				require.True(t, route.Profile.PlatformEnterpriseText())
				require.Equal(t, openAI, route.Profile.PlatformOpenAIText())
				require.Equal(t, conn, route.Profile.ConnectionID)
				if openAI {
					require.Equal(t, "USD", route.Profile.OfficialTariff.Currency)
				} else {
					require.Equal(t, "CNY", route.Profile.OfficialTariff.Currency)
					require.EqualValues(t, 1800000, route.Profile.OfficialTariff.Rates.InputText)
				}
				require.Equal(t, "USD", route.Profile.Currency)
				in.Profile = route.Profile
				in.ActorID, in.MemberID, in.InvocationID, in.System, in.Prompt = "actor", "member", "call", "task", "question"
				if in.ChatPlainReply {
					in.TaskBudget = ai.TextTaskBudget{Tokens: 20000, CostMicros: 61440, ModelCalls: 1, Currency: "USD"}
					in.Budget = ai.MiniTextBudget(in.Profile, 20000, 61440, 1, 10000000)
				}
				q, e := ai.QuoteText(in)
				require.NoError(t, e)
				require.True(t, route.TextPurposeSpendLimits.Covers(q.MaximumCostMicros, q.EffectiveBudget.MaximumMicropoints))
			}
			for _, operation := range []ai.Operation{ai.OperationProductResearchDecision, ai.OperationProductSelectionDecision} {
				q, _, e := f.service.ReadModelPurpose(ctx, org, operation, "")
				require.NoError(t, e)
				require.Equal(t, owned, q.Reference)
			}
			grant.ExpectedRevision = granted.ID
			_, err = publish()
			require.NoError(t, err)
			_, err = resolver.Resolve(ctx, plainReplyRoute(org))
			require.Error(t, err)
			require.Equal(t, 1, sends)
		})
	}
}
