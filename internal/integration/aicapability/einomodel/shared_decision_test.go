package einomodel

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/stretchr/testify/require"
)

func TestSharedDecisionAdmission(t *testing.T) {
	for _, template := range []string{"openai", "bailian", "deepseek-official-chat-v1"} {
		for _, op := range []ai.Operation{ai.OperationProductResearchDecision, ai.OperationProductSelectionDecision} {
			t.Run(template+"/"+string(op), func(t *testing.T) {
				resolver, live, _ := ownedTextFixture(t, template)
				p := &live.policy.Profile
				p.PromptVersion, p.OutputSchemaVersion = agentconfig.ResearchPromptVersion, agentconfig.ResearchActionVersion
				if op == ai.OperationProductSelectionDecision {
					p.PromptVersion, p.OutputSchemaVersion = agentconfig.SelectionPromptVersion, agentconfig.SelectionActionVersion
				}
				for _, observed := range []bool{false, true} {
					format, err := OwnedDecisionFormat(op, observed)
					require.NoError(t, err)
					in := ai.TextInputIdentity{OrganizationID: "tenant", ActorID: "actor", MemberID: "member", InvocationID: "invoke", Operation: op, AgentRunID: "run", System: "task", Prompt: "question", Profile: *p, DecisionFormat: format}
					_, err = resolver.Resolve(t.Context(), in)
					if template == "deepseek-official-chat-v1" {
						require.Error(t, err)
						continue
					}
					require.NoError(t, err)
					require.True(t, ValidRouteProfile(*p, op))
					require.False(t, ValidRouteProfile(*p, ai.OperationAIWorkbenchChatPlan))
					_, err = ai.QuoteText(in)
					require.NoError(t, err)
					bad := in
					bad.DecisionFormat = "{}"
					_, err = resolver.Resolve(t.Context(), bad)
					require.Error(t, err)
					bad = in
					bad.DecisionFormat = ""
					_, err = ai.QuoteText(bad)
					require.Error(t, err)
					bad = in
					bad.ChatTextSkill = true
					_, err = ai.QuoteText(bad)
					require.Error(t, err)
				}
			})
		}
	}
}

func TestSharedDecisionExecutionAndBoundTextSkill(t *testing.T) {
	for _, owner := range []string{"owned", "paid"} {
		for _, template := range []string{"openai", "bailian", "deepseek-official-chat-v1"} {
			for _, mode := range []string{"research_inspect_v1", "research_proposal_v1", "selection_inspect_v1", "selection_proposal_v1", "skill"} {
				if template == "deepseek-official-chat-v1" && mode != "skill" {
					continue
				}
				t.Run(owner+"/"+template+"/"+mode, func(t *testing.T) {
					resolver, live, _ := ownedTextFixture(t, template)
					if owner == "paid" {
						if template == "deepseek-official-chat-v1" {
							resolver, live, _ = presetFixture(t, template)
						} else if template == "bailian" {
							resolver, live, _ = paidBailianFixture(t)
						} else {
							resolver, live, _ = paidOpenAIFixture(t)
						}
					}
					in := ai.TextInputIdentity{OrganizationID: "tenant", ActorID: "actor", MemberID: "member", InvocationID: "invoke", Operation: ai.OperationAIWorkbenchChatPlan, System: "task", Prompt: "question"}
					p := &live.policy.Profile
					if mode == "skill" {
						in.ChatTextSkill = true
						_, err := resolver.Resolve(t.Context(), in)
						require.Error(t, err)
						live.policy.ChatTextSkillReady = true
						in.TaskBudget = ai.TextTaskBudget{Tokens: 20000, ModelCalls: 1}
						if owner == "paid" {
							in.TaskBudget.CostMicros, in.TaskBudget.Currency = 61440, "USD"
						}
						in.Budget = ai.MiniTextBudget(*p, 20000, 61440, 1, 10000000)
					} else {
						in.AgentRunID = "run"
						in.Operation = ai.OperationProductResearchDecision
						p.PromptVersion, p.OutputSchemaVersion = agentconfig.ResearchPromptVersion, agentconfig.ResearchActionVersion
						if strings.HasPrefix(mode, "selection_") {
							in.Operation = ai.OperationProductSelectionDecision
							p.PromptVersion, p.OutputSchemaVersion = agentconfig.SelectionPromptVersion, agentconfig.SelectionActionVersion
						}
						var err error
						in.DecisionFormat, err = OwnedDecisionFormat(in.Operation, strings.HasSuffix(mode, "_proposal_v1"))
						require.NoError(t, err)
					}
					in.Profile = *p
					quote, err := ai.QuoteText(in)
					require.NoError(t, err)
					ledger := &recordingLedger{}
					sends := 0
					tr := openAIProbeTransport(func(req *http.Request) (*http.Response, error) {
						sends++
						raw, err := io.ReadAll(req.Body)
						require.NoError(t, err)
						require.NotContains(t, string(raw), ai.PlatformTextJSONInstruction)
						answer := `{"action":{"Kind":"interrupt","Unresolved":["unknown"]}}`
						if mode == "skill" {
							answer = "answer"
							require.NotContains(t, string(raw), "json_object")
							require.NotContains(t, string(raw), "json_schema")
						} else {
							require.Contains(t, string(raw), mode)
							require.Contains(t, string(raw), `"type":"json_schema"`)
							require.Contains(t, string(raw), `"strict":true`)
						}
						if template == "deepseek-official-chat-v1" {
							return presetReply(in.Profile.AdapterKind, answer), nil
						}
						if template == "bailian" {
							return paidBailianResponse(answer), nil
						}
						resp := paidOpenAIResponse(t, "plain")
						body, err := io.ReadAll(resp.Body)
						require.NoError(t, err)
						encoded, err := json.Marshal(answer)
						require.NoError(t, err)
						resp.Body = io.NopCloser(strings.NewReader(strings.Replace(string(body), `"answer"`, string(encoded), 1)))
						return resp, nil
					})
					ex := Executor{Ledger: ledger, Admission: NewBoundedAdmission(), Resolve: resolver.Resolve, Authorize: func(context.Context, ai.TextInputIdentity) error { return nil }, AuthorizeInvocation: func(context.Context, ai.InvocationRecord) error { return nil }, BaseTransport: tr}
					if template == "deepseek-official-chat-v1" {
						ex.OwnedPresetTransport, ex.PresetTransport = tr, tr
					}
					_, err = ex.GenerateWithGates(t.Context(), in, quote, func(string) error { return nil }, func(context.Context) error { return nil }, func(context.Context) (func(), error) { return func() {}, nil })
					require.NoError(t, err)
					require.Equal(t, 1, sends)
					require.Equal(t, owner == "paid", ledger.reserved)
					require.Len(t, ledger.records, 2)
					require.True(t, ledger.records[1].UsageKnown)
					total := 38
					if template == "openai" {
						total = 44
					}
					require.Equal(t, total, ledger.records[1].TotalTokens)
					require.Equal(t, in.Operation, ledger.records[1].Operation)
					require.Equal(t, in.AgentRunID, ledger.records[1].AgentRunID)
					require.Equal(t, p.BillingMode, ledger.records[1].BillingMode)
				})
			}
		}
	}
}

func TestSharedDecisionGuardDoesNotAcceptPromptOnlyPresets(t *testing.T) {
	preset, ok := providerpreset.PlatformTextService("deepseek")
	require.True(t, ok)
	cfg := GuardConfig{Adapter: AdapterOpenAICompatible, AdapterPolicyVersion: ai.PlatformPresetTextPolicy, ProviderID: "deepseek", ModelID: "future-model", Endpoint: preset.BaseURL(), MaximumOutputTokens: 64, BillingUsageVersion: ai.ReferenceTextTotalsV1, operation: ai.OperationProductResearchDecision, responsesInput: &boundVisionText{System: "task", Prompt: "question"}}
	format, err := OwnedDecisionFormat(cfg.operation, false)
	require.NoError(t, err)
	cfg.decisionFormat = format
	require.False(t, cfg.validDecisionFormat())
}
