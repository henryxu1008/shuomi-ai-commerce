package einomodel

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/stretchr/testify/require"
)

type ownedTextReader struct {
	*channelReaderFixture
	owned int
}

func (r *ownedTextReader) Metadata(_ context.Context, org, id string) (credential.Metadata, error) {
	if r.secret.Metadata.OrganizationID != org || r.secret.Metadata.ConnectionID != id {
		return credential.Metadata{}, credential.ErrNotFound
	}
	return r.secret.Metadata, nil
}
func (r *ownedTextReader) ResolveOwnedText(_ context.Context, m credential.Metadata) (credential.Secret, error) {
	r.owned++
	if r.secret.Metadata != m {
		return credential.Secret{}, credential.ErrChanged
	}
	return r.secret, nil
}

func ownedTextFixture(t *testing.T, template string) (*OrganizationRouteResolver, *changingPolicies, *ownedTextReader) {
	t.Helper()
	id := ai.ScopedCommandID("uc-", "connection", "tenant", "actor", "key")
	reader := &ownedTextReader{channelReaderFixture: testChannelReader("tenant", id, credential.OfficialOpenAIBaseURL)}
	m := reader.secret.Metadata
	m.Account = "default"
	p := testTextProfile(m.BaseURL)
	p.ClientName = ai.ScopedCommandID("um-", "owned-model", "tenant", id, paidOpenAIModel)
	p.ModelID, p.OwnedTextEvidence = paidOpenAIModel, "proof"
	p.PromptVersion, p.OutputSchemaVersion = "ai-workbench-chat-plan-v4", "ai-workbench-plan-decision-v1"
	p.BillingMode, p.Currency, p.UsageMappingVersion = ai.ModelUsageOnly, "", ai.ReferenceTextTotalsV1
	p.CostPricingVersion, p.InputMicrosPerMillion, p.OutputMicrosPerMillion, p.OfficialTariff = "", 0, 0, ai.OfficialModelTariff{}
	switch template {
	case "openai", "mini":
		m.Provider, m.Channel, m.Region = "openai", credential.OfficialOpenAIChannel, "global"
		p.AdapterKind, p.AdapterPolicyVersion, p.UsageMappingVersion, p.OwnedTextSnapshot = string(AdapterOpenAIResponses), ai.PlatformOpenAITextPolicy, "openai-text-v1", paidOpenAISnapshot
		if template == "mini" {
			p.ModelID, p.OwnedTextSnapshot = ai.OpenAIFixedMiniDiagnosticModel, ai.OpenAIFixedMiniDiagnosticModel
		}
	case "bailian":
		m.Provider, m.Channel, m.Region, m.BaseURL = "bailian", credential.EnterpriseBailianCatalog, "cn-beijing", credential.EnterpriseBailianCatalogBase("llm-synthetic")
		p.AdapterPolicyVersion, p.OwnedInferenceDigest = ai.PlatformBailianTextPolicy, endpointDigest(credential.EnterpriseBailianInferenceBase(m.BaseURL))
	default:
		d, ok := providerpreset.PlatformTextProfile(template)
		require.True(t, ok)
		m.Provider, m.Channel, m.Region, m.BaseURL = d.BillingService, template, d.Region, d.BaseURL()
		p.AdapterPolicyVersion, p.AdapterKind = ai.PlatformPresetTextPolicy, d.Protocol
		if d.BillingService == "openrouter" {
			p.ModelID = "openai/future-model"
		}
	}
	p.EndpointIdentityDigest, p.ProviderID = endpointDigest(m.BaseURL), m.Provider
	reader.secret.Metadata = m.WithIdentity()
	live := &changingPolicies{policy: fixtureChannelPolicy(p, reader.channelReaderFixture)}
	live.policy.PlatformTextOrganization = "tenant"
	resolver, err := NewManagedOrganizationRouteResolver(reader, live)
	require.NoError(t, err)
	return resolver.WithPlainReplyMetadata(reader), live, reader
}

func TestProductModelPreviewReadsMetadataWithoutOpeningOwnedCredentials(t *testing.T) {
	resolver, live, reader := ownedTextFixture(t, "openai")
	live.policy.Profile.PromptVersion = "product-content-agent-v1"
	live.policy.Profile.OutputSchemaVersion = "product-content-action-v1"
	for _, p := range ai.OperationPurposes(ai.OperationProductContentDecision) {
		profile, err := resolver.ProductContentProfile(t.Context(), "tenant", p)
		require.NoError(t, err)
		require.Equal(t, live.policy.Profile, profile)
		require.Equal(t, ai.ModelUsageOnly, profile.BillingMode)
	}
	for _, p := range []string{"", "product.content.default", string(ai.OperationAIWorkbenchChatPlan)} {
		_, err := resolver.ProductContentProfile(t.Context(), "tenant", p)
		require.ErrorIs(t, err, ErrNotDispatched)
	}
	_, err := resolver.ProductContentProfile(t.Context(), "other", ai.ContentDescription)
	require.ErrorIs(t, err, ErrNotDispatched)
	live.policy.Profile.PromptVersion = ai.ProductTitleProfilePrompt
	live.policy.Profile.OutputSchemaVersion = ai.ProductTitleProfileOutput
	profile, err := resolver.ProductTitleProfile(t.Context(), "tenant")
	require.NoError(t, err)
	require.Equal(t, live.policy.Profile, profile)
	reader.secret.Metadata.Enabled = false
	_, err = resolver.ProductTitleProfile(t.Context(), "tenant")
	require.ErrorIs(t, err, ErrNotDispatched)
	require.Zero(t, reader.owned)
	require.Zero(t, reader.reads)
}

func TestOwnedEnterpriseTextRouting(t *testing.T) {
	for _, template := range []string{"openai", "bailian", "deepseek-official-chat-v1"} {
		resolver, live, reader := ownedTextFixture(t, template)
		in := ai.TextInputIdentity{OrganizationID: "tenant", Operation: ai.OperationAIWorkbenchChatPlan}
		good := live.policy
		for _, change := range []func(*RoutePolicy){
			func(v *RoutePolicy) { v.CredentialOwner = credential.PlatformOwner },
			func(v *RoutePolicy) { v.PlatformTextOrganization = "other" },
			func(v *RoutePolicy) { v.Profile.OwnedTextEvidence = "" },
			func(v *RoutePolicy) { v.Profile.CredentialVersion = "other" },
			func(v *RoutePolicy) { v.Profile.EndpointIdentityDigest = "other" },
			func(v *RoutePolicy) { v.Profile.OwnedInferenceDigest = endpointDigest("other") },
			func(v *RoutePolicy) { v.TextPurposeSpendLimits.MaximumCostMicros = 1 },
		} {
			live.policy = good
			change(&live.policy)
			_, err := resolver.Resolve(t.Context(), in)
			require.Error(t, err)
		}
		live.policy = good
		for _, bad := range []ai.TextInputIdentity{
			{OrganizationID: "other", Operation: in.Operation}, {OrganizationID: "tenant", Operation: ai.OperationProductSelectionDecision},
			{OrganizationID: "tenant", Operation: ai.OperationProductResearchDecision}, {OrganizationID: "tenant", Operation: in.Operation, ChatTextSkill: true},
		} {
			_, err := resolver.Resolve(t.Context(), bad)
			require.Error(t, err)
		}
		reader.secret.Metadata.Revision++
		reader.secret.Metadata = reader.secret.Metadata.WithIdentity()
		_, err := resolver.Resolve(t.Context(), in)
		require.Error(t, err)
		require.Zero(t, reader.reads)
		require.Zero(t, reader.owned)
	}
}

// Mirror the content runtime: derive only from the live base profile after
// the Workbench has authorized the exact product scope.
func scopedContentResolver(r *OrganizationRouteResolver) func(context.Context, ai.TextInputIdentity) (QualifiedRoute, error) {
	return func(ctx context.Context, input ai.TextInputIdentity) (QualifiedRoute, error) {
		route, err := r.Resolve(ctx, input)
		if err == nil && input.Profile.PromptVersion == agentconfig.ScopedContentPromptVersion {
			route.Profile = agentconfig.ScopedContentProfileForPrompt(route.Profile, input.Profile.PromptVersion)
		}
		return route, err
	}
}

func TestSharedContentScopeDerivedOnly(t *testing.T) {
	resolver, live, reader := ownedTextFixture(t, "openai")
	in := ai.TextInputIdentity{OrganizationID: "tenant", Operation: ai.OperationProductContentDecision, AgentRunID: "run"}
	live.policy.Profile.PromptVersion, live.policy.Profile.OutputSchemaVersion = agentconfig.ContentPromptVersion, agentconfig.ContentActionVersion
	live.policy.Profile = agentconfig.ScopedContentProfile(live.policy.Profile)
	require.False(t, ValidRouteShape(live.policy.Profile, in.Operation))
	_, err := resolver.Resolve(t.Context(), in)
	require.Error(t, err)
	require.Zero(t, reader.owned)
	require.True(t, ValidRouteProfile(live.policy.Profile, in.Operation))
	for _, operation := range []ai.Operation{ai.OperationProductAgentDecision, ai.OperationProductSelectionDecision, ai.OperationProductResearchDecision, ai.OperationAIWorkbenchChatPlan} {
		require.False(t, ValidRouteProfile(live.policy.Profile, operation))
	}
	live.policy.Profile.OutputSchemaVersion = "unapproved"
	require.False(t, ValidRouteProfile(live.policy.Profile, in.Operation))
}

func TestOwnedEnterpriseTextExecution(t *testing.T) {
	for _, template := range []string{"openai", "mini", "bailian", "deepseek-official-chat-v1", "anthropic-official-messages-v1", "google-gemini-content-v1", "openrouter-chat-v1"} {
		modes := []string{"plain", "plan", "content", "scoped", "title", "store", "revoked", "drift"}
		if template == "openai" {
			modes = append(modes, "alias")
		}
		for _, mode := range modes {
			t.Run(template+"/"+mode, func(t *testing.T) {
				resolver, live, reader := ownedTextFixture(t, template)
				in := ai.TextInputIdentity{OrganizationID: "tenant", ActorID: "actor", MemberID: "member", InvocationID: "invoke", Operation: ai.OperationAIWorkbenchChatPlan, System: "task", Prompt: "question"}
				switch mode {
				case "plain":
					in.ChatPlainReply = true
					in.PlainHistory = []ai.PlainReplyTurn{{User: "prior question", Assistant: "prior response"}}
					in.TaskBudget = ai.TextTaskBudget{Tokens: 20000, ModelCalls: 1}
					_, err := resolver.PlainReplyProfile(t.Context(), in)
					require.NoError(t, err)
					require.Zero(t, reader.owned)
				case "content", "scoped":
					in.Operation, in.AgentRunID = ai.OperationProductContentDecision, "run"
					live.policy.Profile.PromptVersion, live.policy.Profile.OutputSchemaVersion = "product-content-agent-v1", "product-content-action-v1"
				case "title":
					in.Operation, in.AgentRunID = ai.OperationProductAgentDecision, "title"
					live.policy.Profile.PromptVersion, live.policy.Profile.OutputSchemaVersion = ai.ProductTitleProfilePrompt, ai.ProductTitleProfileOutput
				}
				if mode == "store" {
					resolver = resolver.WithChatStoreIntent("tenant")
					in.Operation = ai.OperationAIWorkbenchStoreRoute
					in.TaskBudget = ai.TextTaskBudget{Tokens: 20000, ModelCalls: 1}
				}
				route, err := resolver.Resolve(t.Context(), in)
				require.NoError(t, err)
				require.Empty(t, route.CredentialOwner)
				in.Profile = route.Profile
				if mode == "scoped" {
					in.Profile = agentconfig.ScopedContentProfile(in.Profile)
				}
				if mode == "plain" || mode == "content" || mode == "scoped" || mode == "store" {
					in.Budget = ai.MiniTextBudget(in.Profile, 20000, 0, 1, 0)
				}
				quote, err := ai.QuoteText(in)
				require.NoError(t, err)
				ledger := &recordingLedger{}
				sends := 0
				tr := openAIProbeTransport(func(req *http.Request) (*http.Response, error) {
					sends++
					raw, err := io.ReadAll(req.Body)
					require.NoError(t, err)
					require.Contains(t, string(raw), "question")
					if mode == "plain" {
						require.Contains(t, string(raw), "prior response")
					} else {
						require.Contains(t, string(raw), "JSON")
					}
					var reply *http.Response
					text := "{\"reply\":\"OK\"}"
					if mode == "plain" {
						text = "answer"
					}
					switch template {
					case "openai", "mini":
						require.Equal(t, credential.OfficialOpenAIBaseURL+"/responses", req.URL.String())
						reply = paidOpenAIResponse(t, mode)
					case "bailian":
						require.Equal(t, "https://llm-synthetic.cn-beijing.maas.aliyuncs.com/compatible-mode/v1/chat/completions", req.URL.String())
						reply = paidBailianResponse(text)
					default:
						desc, _ := providerpreset.Lookup(template)
						require.Equal(t, presetEndpoint(desc, in.Profile.ModelID), req.URL.String())
						reply = presetReply(desc.Protocol, text)
					}
					raw, err = io.ReadAll(reply.Body)
					require.NoError(t, err)
					body := string(raw)
					if template == "openrouter-chat-v1" {
						body = "{\"provider\":\"OpenAI\"," + strings.Replace(body[1:], "future-model", in.Profile.ModelID, 1)
					}
					if template == "mini" {
						body = strings.Replace(body, paidOpenAISnapshot, in.Profile.ModelID, 1)
					}
					if mode == "drift" {
						body = strings.Replace(body, in.Profile.ModelID, "other", 1)
					}
					reply.Body = io.NopCloser(strings.NewReader(body))
					return reply, nil
				})
				refuse := openAIProbeTransport(func(*http.Request) (*http.Response, error) { t.Fatal("crossed transports"); return nil, nil })
				ex := Executor{Ledger: ledger, Admission: NewBoundedAdmission(), Resolve: scopedContentResolver(resolver),
					Authorize:           func(context.Context, ai.TextInputIdentity) error { return nil },
					AuthorizeInvocation: func(context.Context, ai.InvocationRecord) error { return nil }, BaseTransport: tr, PresetTransport: refuse}
				resolve := ex.Resolve
				rechecked := false
				ex.Resolve = func(ctx context.Context, input ai.TextInputIdentity) (QualifiedRoute, error) {
					claim, ok := ai.OwnedTextClaim(ctx)
					if len(ledger.records) == 0 || in.Operation != ai.OperationAIWorkbenchChatPlan && in.Operation != ai.OperationProductContentDecision {
						require.False(t, ok)
					} else {
						require.True(t, ok)
						require.Equal(t, ledger.records[0], claim)
						rechecked = true
					}
					return resolve(ctx, input)
				}
				if in.Profile.AdapterPolicyVersion == ai.PlatformPresetTextPolicy {
					ex.BaseTransport, ex.OwnedPresetTransport = refuse, tr
				}
				_, err = ex.GenerateWithGates(t.Context(), in, quote, func(string) error { return nil }, func(context.Context) error { return nil }, func(context.Context) (func(), error) {
					if mode == "revoked" {
						live.policy.Profile.OwnedTextEvidence = "changed"
					}
					return func() {}, nil
				})
				require.Zero(t, reader.reads)
				require.Positive(t, reader.owned)
				require.False(t, ledger.reserved)
				if mode == "revoked" {
					require.ErrorIs(t, err, ErrNotDispatched)
					require.Zero(t, sends)
					return
				}
				if mode == "drift" || mode == "alias" {
					require.ErrorIs(t, err, ErrOutcomeUnknown)
					require.Equal(t, 1, sends)
					require.Len(t, ledger.records, 1)
					return
				}
				require.NoError(t, err)
				require.Equal(t, 1, sends)
				require.Len(t, ledger.records, 2)
				if mode == "plain" || mode == "content" {
					require.True(t, rechecked)
				}
				fact := ledger.records[1]
				require.Equal(t, ai.ModelUsageOnly, fact.BillingMode)
				require.Equal(t, ai.InvocationSucceeded, fact.Outcome)
				require.True(t, fact.UsageKnown)
				require.NotNil(t, fact.BillableUsage)
				require.False(t, fact.EstimatedCostKnown)
				require.Zero(t, fact.OfficialTariff)
				require.Positive(t, fact.TotalTokens)
				require.Equal(t, quote.MaximumTokens, fact.MaximumPromptTokens+fact.MaximumCompletionTokens)
			})
		}
	}
}

func TestOwnedPresetAddressScope(t *testing.T) {
	pins := map[string]string{"api.anthropic.com": "198.18.1.1", "openrouter.ai": "198.18.1.2", "grsaiapi.com": "198.18.1.3"}
	var answer, addr string
	tr := ownedPresetTransport(pins, func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr(answer)}, nil
	}, func(_ context.Context, _, a string) (net.Conn, error) { addr = a; return nil, net.ErrClosed })
	for _, tt := range []struct{ host, ip, want string }{
		{"api.anthropic.com", "198.18.1.1", "198.18.1.1:443"},
		{"api.anthropic.com", "198.18.1.2", ""},
		{"openrouter.ai", "8.8.8.8", ""},
		{"generativelanguage.googleapis.com", "8.8.8.8", ""},
		{"grsaiapi.com", "198.18.1.3", ""},
		{"grsaiapi.com", "8.8.8.8", ""},
		{"api.deepseek.com", "8.8.8.8", "8.8.8.8:443"},
		{"api.deepseek.com", "198.18.1.1", ""},
	} {
		addr, answer = "", tt.ip
		_, _ = tr.DialContext(t.Context(), "tcp", tt.host+":443")
		require.Equal(t, tt.want, addr)
	}
}
