// Package einomodel is the bounded Eino component and single-send transport
// seam shared by Chat planning and Product title execution.
package einomodel

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	claude "github.com/cloudwego/eino-ext/components/model/claude"
	gemini "github.com/cloudwego/eino-ext/components/model/gemini"
	openaimodel "github.com/cloudwego/eino-ext/components/model/openai"
	qwen "github.com/cloudwego/eino-ext/components/model/qwen"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	jsonschema "github.com/eino-contrib/jsonschema"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/googleinteractions"
	"github.com/sirupsen/logrus"
	"google.golang.org/genai"
)

type AdapterKind string

const (
	AdapterOpenAIResponses       AdapterKind = "openai-responses"
	AdapterGRSaiResponses        AdapterKind = "grsai-responses"
	AdapterBailianResponses      AdapterKind = "bailian-responses"
	AdapterOpenAICompatible      AdapterKind = "openai-compatible"
	AdapterClaudeNative          AdapterKind = "claude-native"
	AdapterGoogleInteractions    AdapterKind = "google-interactions"
	AdapterGoogleGenerateContent AdapterKind = "google-generate-content"
	AdapterQwenCompatible        AdapterKind = "qwen-compatible"
)

var (
	ErrInvalid = errors.New("invalid bounded model configuration or output")
	// ErrObservedInvalidSettled is emitted only after the terminal recorder
	// accepted observed usage and its commercial settlement returned success.
	ErrObservedInvalidSettled = errors.New("observed invalid model output settled")
	// ErrNoDispatchReleased proves this call persisted the known-zero terminal
	// invocation and its ResourceAIPoint release returned success.
	ErrNoDispatchReleased = errors.New("model no-dispatch reservation released")
	ErrNotDispatched      = errors.New("model request not dispatched")
	ErrOutcomeUnknown     = errors.New("model outcome unknown; do not redispatch")
	ErrUsageUnknown       = errors.New("provider usage unknown")
)

type ComponentConfig struct {
	decisionResponsesFormat string
	commerceDecision        bool
	explicitNoCache         bool
	countedCommerceStream   bool
	commerceSchema          string
	ProductPlanning         bool
	ProjectSellingPoints    aicapability.Operation
	ThinkingMode            string
	Adapter                 AdapterKind
	ProviderID              string
	AdapterPolicyVersion    string
	Endpoint                string
	APIKey                  string
	ModelID                 string
	MaximumOutputTokens     int
}

// NewComponent always constructs an unbound model instance. Neither callers
// nor model output may supply Eino model.Option or a tool schema.
func NewComponent(ctx context.Context, cfg ComponentConfig, guard *GuardedClient) (model.BaseChatModel, error) {
	if ctx == nil || guard == nil || guard.Client == nil || cfg.commerceDecision != (guard.cfg.operation == aicapability.OperationCommerceGoalDecision) || cfg.commerceSchema != guard.cfg.commerceSchema || cfg.explicitNoCache != guard.cfg.explicitNoCache || cfg.explicitNoCache && !guard.cfg.longCommerceRoute() || cfg.countedCommerceStream != guard.cfg.countedCommerceStream || cfg.APIKey == "" || cfg.ModelID == "" ||
		cfg.MaximumOutputTokens < 1 || cfg.MaximumOutputTokens > 65536 ||
		!ValidAdapterEndpoint(cfg.Adapter, cfg.Endpoint) || cfg.Adapter != guard.cfg.Adapter ||
		cfg.ProviderID != guard.cfg.ProviderID || cfg.ProductPlanning != guard.cfg.ProductPlanning || cfg.ProjectSellingPoints != guard.cfg.ProjectSellingPoints || cfg.AdapterPolicyVersion != guard.cfg.AdapterPolicyVersion ||
		cfg.Endpoint != guard.cfg.Endpoint || cfg.ModelID != guard.cfg.ModelID ||
		cfg.MaximumOutputTokens != guard.cfg.MaximumOutputTokens || cfg.ThinkingMode != guard.cfg.ThinkingMode {
		return nil, ErrInvalid
	}
	maxTokens := cfg.MaximumOutputTokens
	if aicapability.SharedVisionPolicy(cfg.AdapterPolicyVersion) {
		return &sharedVisionComponent{cfg: cfg, guard: guard}, nil
	}
	switch cfg.Adapter {
	case AdapterGRSaiResponses, AdapterOpenAIResponses, AdapterBailianResponses:
		if cfg.AdapterPolicyVersion == aicapability.PlatformOpenAITextPolicy {
			contract, _ := matchDecision(guard.cfg.operation, guard.cfg.decisionFormat)
			cfg.decisionResponsesFormat = contract.responsesFormat
		}
		return newResponsesTextComponent(cfg, guard), nil
	case AdapterGRSaiGenerateContent:
		return &grsaiProductVisionComponent{config: cfg, guard: guard}, nil
	case AdapterGoogleGenerateContent:
		thinking := geminiThinkingConfig(cfg.ThinkingMode)
		if thinking == nil && cfg.AdapterPolicyVersion != aicapability.PlatformPresetTextPolicy {
			return nil, ErrInvalid
		}
		attempts := int32(1)
		client, err := genai.NewClient(ctx, &genai.ClientConfig{APIKey: cfg.APIKey, Backend: genai.BackendGeminiAPI, HTTPClient: guard.Client,
			HTTPOptions: genai.HTTPOptions{BaseURL: cfg.Endpoint, APIVersion: "v1beta", RetryOptions: &genai.HTTPRetryOptions{Attempts: &attempts}}})
		if err != nil {
			return nil, ErrInvalid
		}
		return gemini.NewChatModel(ctx, &gemini.Config{Client: client, Model: cfg.ModelID, MaxTokens: &maxTokens,
			ThinkingConfig:     thinking,
			ResponseModalities: []gemini.GeminiResponseModality{gemini.GeminiResponseModalityText}})
	case AdapterQwenCompatible:
		thinking := false
		return qwen.NewChatModel(ctx, &qwen.ChatModelConfig{APIKey: cfg.APIKey, BaseURL: cfg.Endpoint, Model: cfg.ModelID,
			MaxTokens: &maxTokens, HTTPClient: guard.Client, EnableThinking: &thinking})
	case AdapterGoogleInteractions:
		if cfg.ModelID != googleinteractions.Model {
			return nil, ErrInvalid
		}
		return &googleComponent{config: cfg, guard: guard}, nil
	case AdapterOpenAICompatible:
		if cfg.AdapterPolicyVersion == aicapability.PlatformBailianTextPolicy {
			maxTokens -= aicapability.BailianPlainChatVerificationOutputTolerance
			fields := map[string]any{"enable_thinking": false}
			var format *openaimodel.ChatCompletionResponseFormat
			if guard.cfg.decisionFormat != "" {
				if !guard.cfg.validDecisionFormat() || json.Unmarshal([]byte(guard.cfg.decisionFormat), &format) != nil {
					return nil, ErrInvalid
				}
			} else if guard.cfg.plainMessages == nil {
				fields["response_format"] = map[string]string{"type": "json_object"}
			}
			return openaimodel.NewChatModel(ctx, &openaimodel.ChatModelConfig{APIKey: cfg.APIKey, BaseURL: cfg.Endpoint, Model: cfg.ModelID, MaxCompletionTokens: &maxTokens, ResponseFormat: format, HTTPClient: guard.Client, ExtraFields: fields})
		}
		if officialPlainResponsesPolicy(cfg.AdapterPolicyVersion) {
			return newOfficialPlainResponsesModel(cfg, guard), nil
		}
		if cfg.AdapterPolicyVersion == aicapability.RegisteredPlainChatPolicy {
			chat := &openaimodel.ChatModelConfig{APIKey: cfg.APIKey, BaseURL: cfg.Endpoint, Model: cfg.ModelID, HTTPClient: guard.Client}
			if cfg.ProviderID == "openai" {
				chat.MaxCompletionTokens = &maxTokens
				chat.ExtraFields = map[string]any{"store": false}
			} else {
				chat.MaxTokens = &maxTokens
			}
			return openaimodel.NewChatModel(ctx, chat)
		}
		if cfg.AdapterPolicyVersion == aicapability.BailianProductVisionPolicy {
			_, format, ok := bailianPlanningFormat(guard.cfg.chatImages)
			if !ok {
				return nil, ErrInvalid
			}
			return openaimodel.NewChatModel(ctx, &openaimodel.ChatModelConfig{
				APIKey: cfg.APIKey, BaseURL: cfg.Endpoint, Model: cfg.ModelID, MaxTokens: &maxTokens, HTTPClient: guard.Client,
				ExtraFields: map[string]any{"enable_thinking": false, "response_format": format},
			})
		}
		if cfg.AdapterPolicyVersion == aicapability.EinoOpenAIImagePolicy {
			return openaimodel.NewChatModel(ctx, &openaimodel.ChatModelConfig{APIKey: cfg.APIKey, BaseURL: cfg.Endpoint, Model: cfg.ModelID,
				MaxTokens: &maxTokens, HTTPClient: guard.Client, ExtraFields: map[string]any{"n": 1, "store": false}})
		}
		if cfg.AdapterPolicyVersion == aicapability.SingleImageMiniAdapterPolicy || cfg.AdapterPolicyVersion == aicapability.ChatImageAdapterPolicy || cfg.AdapterPolicyVersion == TitlePilotOpenAIAdapterPolicy || officialMiniPolicy(cfg.AdapterPolicyVersion) || cfg.AdapterPolicyVersion == RegisteredCompatibleMiniPolicy {
			var format *openaimodel.ChatCompletionResponseFormat
			if guard.cfg.decisionFormat != "" {
				if !guard.cfg.validDecisionFormat() || json.Unmarshal([]byte(guard.cfg.decisionFormat), &format) != nil {
					return nil, ErrInvalid
				}
			}
			if guard.cfg.chatImages != nil && guard.cfg.chatImages.proposalSchema != "" {
				var spec jsonschema.Schema
				if guard.cfg.decisionFormat != "" || cfg.AdapterPolicyVersion != aicapability.ChatImageAdapterPolicy || !guard.cfg.UsageOnly || guard.cfg.chatImages.Operation != aicapability.OperationOwnProductIntake || json.Unmarshal([]byte(guard.cfg.chatImages.proposalSchema), &spec) != nil {
					return nil, ErrInvalid
				}
				format = &openaimodel.ChatCompletionResponseFormat{Type: openaimodel.ChatCompletionResponseFormatTypeJSONSchema, JSONSchema: &openaimodel.ChatCompletionResponseFormatJSONSchema{Name: "own_intake_proposal", Strict: true, JSONSchema: &spec}}
			}
			return openaimodel.NewChatModel(ctx, &openaimodel.ChatModelConfig{
				APIKey: cfg.APIKey, BaseURL: cfg.Endpoint, Model: cfg.ModelID,
				MaxCompletionTokens: &maxTokens, ResponseFormat: format, ReasoningEffort: openaimodel.ReasoningEffortLevel("none"),
				HTTPClient: guard.Client, ExtraFields: map[string]any{"n": 1, "store": false, "service_tier": "default"},
			})
		}
		var extra map[string]any
		if cfg.AdapterPolicyVersion == aicapability.PlatformPresetTextPolicy {
			extra = presetChatFields(cfg.ProviderID, cfg.ModelID)
		}
		if cfg.AdapterPolicyVersion == DashScopeDeepSeekV41FlashNonThinkingPolicy {
			extra = map[string]any{"enable_thinking": false}
		}
		return openaimodel.NewChatModel(ctx, &openaimodel.ChatModelConfig{
			APIKey: cfg.APIKey, BaseURL: cfg.Endpoint, Model: cfg.ModelID,
			MaxTokens: &maxTokens, HTTPClient: guard.Client, ExtraFields: extra,
		})
	case AdapterClaudeNative:
		endpoint := cfg.Endpoint
		return claude.NewChatModel(ctx, &claude.Config{
			APIKey: cfg.APIKey, BaseURL: &endpoint, Model: cfg.ModelID,
			MaxTokens: maxTokens, HTTPClient: guard.Client,
		})
	default:
		return nil, ErrInvalid
	}
}

type GuardConfig struct {
	registeredResponsesReasoning string
	operation                    aicapability.Operation
	decisionFormat               string
	commerceSchema               string
	boundedCommerceInput         int64
	explicitNoCache              bool
	countedCommerceStream        bool
	longCommerceReply            bool
	plainMessages                []aicapability.PlainReplyMessage
	platformPlainMini            bool
	estimatedSettlement          bool
	directSettlement             bool
	ProductPlanning              bool
	ProjectSellingPoints         aicapability.Operation
	ThinkingMode                 string
	// Exact canonical identity is supplied only by the qualified frozen
	// manufacturer/wire binding; a response cannot introduce a new alias.
	ResponseModelID            string
	SingleImage                *SingleImageRequest `json:"-"`
	chatImages                 *chatImageRequest   `json:"-"`
	visionDigest               string              `json:"-"`
	visionText                 *boundVisionText    `json:"-"`
	responsesInput             *boundVisionText    `json:"-"`
	approvedResponseWireDigest string
	platformProbeMetering      bool
	platformCachedPrice        bool
	ownedText                  bool
	skillAuthoringDirectOpenAI bool
	nativeProductContentDigest *atomic.Pointer[string]
	nativeBailianContentDigest *string
	Logger                     *logrus.Entry `json:"-"`
	Adapter                    AdapterKind
	ProviderID                 string
	AdapterPolicyVersion       string
	BillingUsageVersion        string
	UsageOnly                  bool
	Endpoint                   string
	ModelID                    string
	MaximumOutputTokens        int
	MaximumRequestBytes        int64
	MaximumResponseBytes       int64
	Timeout                    time.Duration
}

type ObservedUsage struct {
	BillableUsage    *aicapability.BillableModelUsage
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
	Known            bool

	// SDK comparison only. Never substitutes for the raw completion total.
	geminiSDKCandidates *int64
}

type GuardedClient struct {
	addressBlocked                 atomic.Bool
	decisionRejected               atomic.Bool
	Client                         *http.Client
	cfg                            GuardConfig
	endpoint                       *url.URL
	base                           http.RoundTripper
	finalGate                      func(context.Context) error
	bailianVerificationWireGate    func(context.Context, string) error
	sent                           atomic.Bool
	sendMu                         sync.Mutex
	mu                             sync.Mutex
	usage                          ObservedUsage
	providerRequestID              string
	openAIParameterRejectionIDHash string
	textFailureCode                string
	diagnostic                     *textDiagnostics
}

func (g *GuardedClient) diagnosticsFor(ctx context.Context) *textDiagnostics {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.diagnostic == nil {
		g.diagnostic, _ = ctx.Value(textDiagnosticKey{}).(*textDiagnostics)
		if g.diagnostic == nil {
			g.diagnostic = newTextDiagnostics(ctx, "", g.cfg.Logger)
		}
	}
	return g.diagnostic
}

func validEndpoint(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed == nil || parsed.Hostname() == "" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.Fragment != "" {
		return false
	}
	if parsed.Scheme == "https" {
		return true
	}
	if parsed.Scheme != "http" {
		return false
	}
	host := parsed.Hostname()
	return strings.EqualFold(host, "localhost") || net.ParseIP(host) != nil && net.ParseIP(host).IsLoopback()
}

func isResponsesTextAdapter(adapter AdapterKind) bool {
	return adapter == AdapterGRSaiResponses || standardResponsesAdapter(adapter)
}

func standardResponsesAdapter(adapter AdapterKind) bool {
	return adapter == AdapterOpenAIResponses || adapter == AdapterBailianResponses
}

// ValidEndpoint uses the same endpoint admission rule as the final transport.
func ValidEndpoint(raw string) bool { return validEndpoint(raw) }

func ValidAdapterEndpoint(adapter AdapterKind, raw string) bool {
	if adapter == AdapterOpenAIResponses {
		return raw == credential.OfficialOpenAIBaseURL
	}
	if adapter == AdapterGRSaiResponses {
		return raw == credential.GRSaiResponsesBaseURL
	}
	if adapter == AdapterBailianResponses {
		return raw != "" && credential.BailianResponsesBaseURL(raw) == raw
	}
	if adapter == AdapterGRSaiGenerateContent {
		return raw == grsaiProductVisionEndpoint
	}
	if adapter == AdapterGoogleGenerateContent {
		u, err := url.Parse(raw)
		return err == nil && validEndpoint(raw) && (u.Path == "" || u.Path == "/")
	}
	if adapter == AdapterGoogleInteractions {
		return googleinteractions.ValidEndpoint(raw)
	}
	return validEndpoint(raw)
}

// NewGuardedClient creates a per-invocation transport. Even if an SDK retries,
// follows a redirect, or Generate is called twice, only one underlying model
// RoundTrip can occur. finalGate runs at the actual HTTP handoff.
func NewGuardedClient(cfg GuardConfig, base http.RoundTripper, finalGate func(context.Context) error) (*GuardedClient, error) {
	limit := int64(1 << 20)
	if cfg.AdapterPolicyVersion == aicapability.ChatImageAdapterPolicy || cfg.AdapterPolicyVersion == aicapability.SharedChatVisionPolicy || cfg.AdapterPolicyVersion == aicapability.BailianProductVisionPolicy || cfg.Adapter == AdapterGRSaiGenerateContent {
		limit = aicapability.MaximumChatImageWire
	}
	if (cfg.Adapter != AdapterOpenAICompatible && cfg.Adapter != AdapterClaudeNative && cfg.Adapter != AdapterGoogleInteractions &&
		cfg.Adapter != AdapterGoogleGenerateContent && cfg.Adapter != AdapterGRSaiGenerateContent && cfg.Adapter != AdapterQwenCompatible && !isResponsesTextAdapter(cfg.Adapter)) ||
		!ValidAdapterEndpoint(cfg.Adapter, cfg.Endpoint) || cfg.ModelID == "" || cfg.MaximumOutputTokens < 1 ||
		cfg.MaximumOutputTokens > 65536 || cfg.MaximumRequestBytes < 1 ||
		cfg.MaximumRequestBytes > limit || cfg.MaximumResponseBytes < 1 ||
		cfg.MaximumResponseBytes > 1<<20 || cfg.Timeout <= 0 || cfg.Timeout > 2*time.Minute ||
		finalGate == nil || cfg.longCommerceReply && !cfg.longCommerceRoute() {
		return nil, ErrInvalid
	}
	ownedMini := cfg.ownedText && cfg.UsageOnly && cfg.Adapter == AdapterOpenAIResponses && cfg.ProviderID == "openai" &&
		cfg.AdapterPolicyVersion == aicapability.PlatformOpenAITextPolicy && cfg.ModelID == aicapability.OpenAIFixedMiniDiagnosticModel
	if !ownedMini && !validFixedAdapterPolicy(cfg.Adapter, cfg.ProviderID, cfg.ModelID, cfg.AdapterPolicyVersion) {
		return nil, ErrInvalid
	}
	if cfg.AdapterPolicyVersion == TitlePilotOpenAIAdapterPolicy &&
		(cfg.Endpoint != TitlePilotOpenAIEndpoint || cfg.MaximumOutputTokens != TitlePilotCompletionTokens) {
		return nil, ErrInvalid
	}
	platformOpenAI := cfg.AdapterPolicyVersion == aicapability.PlatformOpenAITextPolicy
	platformPreset := cfg.AdapterPolicyVersion == aicapability.PlatformPresetTextPolicy
	if (cfg.AdapterPolicyVersion == aicapability.PlatformBailianTextPolicy || platformOpenAI || platformPreset) && cfg.responsesInput != nil {
		frozen := *cfg.responsesInput
		cfg.responsesInput = &frozen
	}
	if officialPlainResponsesPolicy(cfg.AdapterPolicyVersion) || cfg.AdapterPolicyVersion == aicapability.PlatformBailianTextPolicy || platformOpenAI || platformPreset {
		cfg.plainMessages = append([]aicapability.PlainReplyMessage(nil), cfg.plainMessages...)
	}
	if !cfg.validDecisionFormat() || officialMiniPolicy(cfg.AdapterPolicyVersion) && (cfg.Endpoint != TitlePilotOpenAIEndpoint || cfg.MaximumOutputTokens > 4096) {
		return nil, ErrInvalid
	}
	if cfg.AdapterPolicyVersion == aicapability.RegisteredPlainChatPolicy && (!registeredPlainEndpoint(cfg.ProviderID, cfg.Endpoint) ||
		cfg.MaximumOutputTokens > aicapability.RegisteredPlainChatOutputCap || cfg.BillingUsageVersion != aicapability.ReferenceTextTotalsV1 || cfg.SingleImage != nil || cfg.chatImages != nil || cfg.visionText != nil) {
		return nil, ErrInvalid
	}
	if cfg.AdapterPolicyVersion == RegisteredCompatibleMiniPolicy && (credential.CompatibleBaseURL(cfg.Endpoint) != cfg.Endpoint ||
		cfg.MaximumOutputTokens > 4096 || cfg.BillingUsageVersion != aicapability.ReferenceTextTotalsV1) {
		return nil, ErrInvalid
	}
	if cfg.ProductPlanning && !SupportsProductPlanning(aicapability.ModelProfile{
		AdapterKind: string(cfg.Adapter), AdapterPolicyVersion: cfg.AdapterPolicyVersion,
	}) {
		return nil, ErrInvalid
	}
	if cfg.ProjectSellingPoints != "" && (cfg.ProductPlanning || aicapability.ProjectSellingPointsFormat(cfg.ProjectSellingPoints) == "" ||
		!SupportsProductPlanning(aicapability.ModelProfile{AdapterKind: string(cfg.Adapter), AdapterPolicyVersion: cfg.AdapterPolicyVersion})) {
		return nil, ErrInvalid
	}
	if isResponsesTextAdapter(cfg.Adapter) && (cfg.UsageOnly && !cfg.ownedText || !platformOpenAI && cfg.BillingUsageVersion != aicapability.ReferenceTextTotalsV1 ||
		cfg.MaximumOutputTokens > ResponsesTextMaximumOutputTokens && !cfg.longCommerceRoute() || cfg.SingleImage != nil || cfg.chatImages != nil || cfg.visionText != nil) {
		return nil, ErrInvalid
	}
	if standardResponsesAdapter(cfg.Adapter) && cfg.MaximumOutputTokens < 16 {
		return nil, ErrInvalid
	}
	if cfg.Adapter == AdapterGoogleGenerateContent && !platformPreset && !cfg.presetVision() {
		if !aicapability.ValidGeminiThinkingMode(cfg.ThinkingMode) {
			return nil, ErrInvalid
		}
	} else if cfg.ThinkingMode != "" {
		return nil, ErrInvalid
	}
	if cfg.Adapter == AdapterGRSaiGenerateContent {
		if _, ok := grsaiVisionContract(cfg.chatImages, cfg.AdapterPolicyVersion); !ok || cfg.MaximumOutputTokens > 2048 ||
			cfg.SingleImage != nil || cfg.visionText != nil || cfg.UsageOnly ||
			cfg.BillingUsageVersion != aicapability.ReferenceTextTotalsV1 {
			return nil, ErrInvalid
		}
		frozen := *cfg.chatImages
		frozen.Images = append([]aicapability.SingleImageInput(nil), frozen.Images...)
		cfg.chatImages = &frozen
	} else if cfg.AdapterPolicyVersion == aicapability.BailianProductVisionPolicy {
		if _, _, ok := bailianPlanningFormat(cfg.chatImages); !ok || credential.BailianResponsesBaseURL(cfg.Endpoint) != cfg.Endpoint ||
			cfg.SingleImage != nil || cfg.visionText != nil || cfg.UsageOnly ||
			cfg.MaximumOutputTokens > aicapability.BailianProductVisionOutputTokens || cfg.BillingUsageVersion != "openai-text-v1" {
			return nil, ErrInvalid
		}
		frozen := *cfg.chatImages
		frozen.Images = append([]aicapability.SingleImageInput(nil), frozen.Images...)
		cfg.chatImages = &frozen
	} else if aicapability.SharedVisionPolicy(cfg.AdapterPolicyVersion) {
		if !validSharedVisionConfig(cfg) {
			return nil, ErrInvalid
		}
		if cfg.SingleImage != nil {
			frozen := *cfg.SingleImage
			cfg.SingleImage = &frozen
		} else {
			frozen := *cfg.chatImages
			frozen.Images = append([]aicapability.SingleImageInput(nil), frozen.Images...)
			cfg.chatImages = &frozen
		}
	} else if cfg.AdapterPolicyVersion == aicapability.ChatImageAdapterPolicy {
		if cfg.chatImages == nil || cfg.SingleImage != nil || cfg.visionText != nil || cfg.Endpoint != TitlePilotOpenAIEndpoint ||
			cfg.BillingUsageVersion != "openai-text-v1" || cfg.chatImages.System == "" || cfg.chatImages.Prompt == "" ||
			cfg.UsageOnly && (cfg.chatImages.Operation != aicapability.OperationOwnProductIntake || !aicapability.ValidChatImages(cfg.chatImages.Images)) ||
			!cfg.UsageOnly && !aicapability.ValidMultiImageInput(cfg.chatImages.Operation, cfg.chatImages.Images) {
			return nil, ErrInvalid
		}
		frozen := *cfg.chatImages
		frozen.Images = append([]aicapability.SingleImageInput(nil), frozen.Images...)
		cfg.chatImages = &frozen
	} else if cfg.chatImages != nil {
		return nil, ErrInvalid
	} else if cfg.visionText != nil {
		if !aicapability.SingleImagePurpose(cfg.AdapterPolicyVersion) || cfg.SingleImage != nil || cfg.visionText.System == "" || cfg.visionText.Prompt == "" {
			return nil, ErrInvalid
		}
		frozen := *cfg.visionText
		cfg.visionText = &frozen
	} else if aicapability.SingleImagePurpose(cfg.AdapterPolicyVersion) {
		if !validSingleImageRequest(cfg) {
			return nil, ErrInvalid
		}
		frozen := *cfg.SingleImage
		cfg.SingleImage = &frozen
	} else if cfg.SingleImage != nil {
		return nil, ErrInvalid
	}
	if cfg.Adapter == AdapterGoogleInteractions && (cfg.ModelID != googleinteractions.Model || cfg.MaximumRequestBytes > 128<<10 || cfg.MaximumResponseBytes > 256<<10) {
		return nil, ErrInvalid
	}
	endpoint, _ := url.Parse(cfg.Endpoint)
	if base == nil {
		base = NewSingleSendHTTPTransport()
	}
	guard := &GuardedClient{cfg: cfg, endpoint: endpoint, base: base, finalGate: finalGate}
	guard.Client = &http.Client{Transport: guard, Timeout: cfg.Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return guard, nil
}

// NewSingleSendHTTPTransport configures a fresh HTTP/1.1 connection per request.
func NewSingleSendHTTPTransport() *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DisableKeepAlives = true
	transport.ForceAttemptHTTP2 = false
	transport.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
	// Clone can inherit h2 ALPN from the initialized default transport.
	// Advertise only the protocol handled by this single-send transport.
	if transport.TLSClientConfig == nil {
		transport.TLSClientConfig = &tls.Config{}
	}
	transport.TLSClientConfig.NextProtos = []string{"http/1.1"}
	return transport
}

func (g *GuardedClient) rejectedBeforeDial() bool {
	return g != nil && g.addressBlocked.Load()
}

func (g *GuardedClient) NetworkSends() int {
	if g == nil || !g.sent.Load() {
		return 0
	}
	return 1
}

func (g *GuardedClient) Usage() ObservedUsage {
	if g == nil {
		return ObservedUsage{}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.usage
}

func (g *GuardedClient) ProviderRequestID() string {
	if g == nil {
		return ""
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.providerRequestID
}

func (g *GuardedClient) RoundTrip(req *http.Request) (*http.Response, error) {
	if g == nil || req == nil || req.URL == nil || req.Method != http.MethodPost ||
		req.URL.Scheme != g.endpoint.Scheme || !strings.EqualFold(req.URL.Host, g.endpoint.Host) ||
		!strings.HasPrefix(req.URL.EscapedPath(), strings.TrimSuffix(g.endpoint.EscapedPath(), "/")+"/") ||
		req.URL.RawQuery != "" || req.URL.Fragment != "" || req.Body == nil ||
		isResponsesTextAdapter(g.cfg.Adapter) && (req.URL.EscapedPath() != g.endpoint.EscapedPath()+"/responses" || req.URL.ForceQuery || req.URL.User != nil) ||
		standardResponsesAdapter(g.cfg.Adapter) && req.Host != "" && !strings.EqualFold(req.Host, g.endpoint.Host) ||
		(g.cfg.AdapterPolicyVersion == TitlePilotOpenAIAdapterPolicy || officialMiniPolicy(g.cfg.AdapterPolicyVersion)) && req.URL.EscapedPath() != "/v1/chat/completions" ||
		(officialPlainResponsesPolicy(g.cfg.AdapterPolicyVersion) || g.cfg.AdapterPolicyVersion == aicapability.PlatformOpenAITextPolicy || aicapability.SharedVisionPolicy(g.cfg.AdapterPolicyVersion) && g.cfg.ProviderID == "openai") && !officialPlainResponsesPath(req) ||
		(g.cfg.AdapterPolicyVersion == aicapability.PlatformPresetTextPolicy || g.cfg.presetVision()) && !validPresetPath(req, g.cfg) ||
		g.cfg.AdapterPolicyVersion == aicapability.RegisteredPlainChatPolicy && !validRegisteredPlainPath(req, g.endpoint.Host) ||
		(g.cfg.AdapterPolicyVersion == RegisteredCompatibleMiniPolicy || g.cfg.AdapterPolicyVersion == aicapability.ChatImageAdapterPolicy) && req.URL.EscapedPath() != "/v1/chat/completions" ||
		(g.cfg.AdapterPolicyVersion == aicapability.BailianProductVisionPolicy || g.cfg.AdapterPolicyVersion == aicapability.PlatformBailianTextPolicy || aicapability.SharedVisionPolicy(g.cfg.AdapterPolicyVersion) && g.cfg.ProviderID == "bailian") &&
			(req.URL.EscapedPath() != g.endpoint.EscapedPath()+"/chat/completions" || req.URL.ForceQuery || req.URL.User != nil ||
				req.Host != "" && !strings.EqualFold(req.Host, g.endpoint.Host) ||
				len(req.Header.Values("Authorization")) != 1 || !strings.HasPrefix(req.Header.Get("Authorization"), "Bearer ") ||
				len(req.Header.Get("Authorization")) <= len("Bearer ")) ||
		g.cfg.Adapter == AdapterGoogleInteractions && req.URL.EscapedPath() != "/v1beta/interactions" ||
		g.cfg.Adapter == AdapterGRSaiGenerateContent && (req.URL.EscapedPath() != "/v1beta/models/"+g.cfg.ModelID+":generateContent" ||
			req.URL.ForceQuery || req.URL.User != nil || req.Host != "" && !strings.EqualFold(req.Host, g.endpoint.Host) ||
			len(req.Header.Values("Authorization")) != 1 || !strings.HasPrefix(req.Header.Get("Authorization"), "Bearer ") ||
			len(req.Header.Get("Authorization")) <= len("Bearer ") || len(req.Header.Values("X-Goog-Api-Key")) != 0) ||
		g.cfg.Adapter == AdapterGoogleGenerateContent && req.URL.EscapedPath() != "/v1beta/models/"+g.cfg.ModelID+":generateContent" ||
		g.cfg.SingleImage != nil && !aicapability.SharedVisionPolicy(g.cfg.AdapterPolicyVersion) && g.cfg.Adapter != AdapterGoogleGenerateContent &&
			req.URL.EscapedPath() != strings.TrimSuffix(g.endpoint.EscapedPath(), "/")+"/chat/completions" {
		return nil, ErrNotDispatched
	}
	diagnostic := g.diagnosticsFor(req.Context())
	body, err := io.ReadAll(io.LimitReader(req.Body, g.cfg.MaximumRequestBytes+1))
	_ = req.Body.Close()
	if err != nil || int64(len(body)) > g.cfg.MaximumRequestBytes ||
		g.cfg.boundedCommerceInput != 0 && int64(len(body))+boundedTextFraming > g.cfg.boundedCommerceInput || !g.matchesWire(req, body) ||
		g.cfg.approvedResponseWireDigest != "" && responseWireDigest(body) != g.cfg.approvedResponseWireDigest {
		diagnostic.emit(req.Context(), "wire_guard", "rejected_before_handoff")
		return nil, ErrNotDispatched
	}
	preview := plainReplyPreview(req.Context())
	stream := preview != nil && g.cfg.Adapter == AdapterOpenAICompatible &&
		g.cfg.AdapterPolicyVersion == OpenAIMiniTextAdapterPolicy && g.cfg.UsageOnly &&
		len(g.cfg.plainMessages) >= 2 && g.cfg.decisionFormat == aicapability.PlainReplyFormat
	responsesStream := preview != nil && officialPlainResponsesPolicy(g.cfg.AdapterPolicyVersion)
	countedStream := g.cfg.countedCommerceStream
	if countedStream {
		// The stream option is already part of the exact SDK Create digest;
		// unlike ordinary preview, never append fields after Count/claim.
		if !g.cfg.countedCommerceRoute() || g.cfg.approvedResponseWireDigest == "" || g.endpoint.String() != aicapability.OfficialOpenAITextEndpoint {
			return nil, ErrNotDispatched
		}
		req = req.Clone(req.Context())
		req.Header.Set("Accept", "text/event-stream")
	}
	if stream || responsesStream {
		// This path is bound to the ordinary official Mini input above;
		// don't turn another adapter, a route approval or a new execution
		// into a trial just because it happens to carry a context value.
		if g.endpoint.String() != aicapability.OfficialOpenAITextEndpoint ||
			stream && (g.cfg.ModelID != aicapability.SingleImageMiniModel || g.cfg.BillingUsageVersion != "openai-text-v1") ||
			req.URL.Scheme != "https" || req.URL.ForceQuery || req.URL.User != nil ||
			g.cfg.approvedResponseWireDigest != "" || req.Host != "" && !strings.EqualFold(req.Host, g.endpoint.Host) {
			return nil, ErrNotDispatched
		}
		if responsesStream {
			body = append(body[:len(body)-1], `, "stream":true}`...)
			if int64(len(body)) > g.cfg.MaximumRequestBytes {
				return nil, ErrNotDispatched
			}
		} else {
			body, err = plainStreamWire(body, g.cfg.MaximumRequestBytes)
		}
		if err != nil {
			return nil, err
		}
		req = req.Clone(req.Context())
		req.Header.Set("Accept", "text/event-stream")
	}
	g.sendMu.Lock()
	if g.sent.Load() {
		g.sendMu.Unlock()
		diagnostic.emit(req.Context(), "handoff", "duplicate_blocked")
		return nil, ErrOutcomeUnknown
	}
	if err := g.finalGate(req.Context()); err != nil {
		g.sendMu.Unlock()
		diagnostic.emit(req.Context(), "final_gate", "rejected_before_handoff")
		return nil, errors.Join(ErrNotDispatched, err)
	}
	if g.bailianVerificationWireGate != nil {
		if err := g.bailianVerificationWireGate(req.Context(), responseWireDigest(body)); err != nil {
			g.sendMu.Unlock()
			return nil, errors.Join(ErrNotDispatched, err)
		}
	}
	if !g.sent.CompareAndSwap(false, true) {
		g.sendMu.Unlock()
		return nil, ErrOutcomeUnknown
	}
	g.sendMu.Unlock()
	diagnostic.set("handoffs", 1)
	req.Body = io.NopCloser(bytes.NewReader(body))
	req.ContentLength = int64(len(body))
	req.GetBody = nil
	req = req.WithContext(httptrace.WithClientTrace(req.Context(), diagnostic.trace()))
	response, err := g.base.RoundTrip(req)
	if err != nil {
		diagnostic.emit(req.Context(), "transport", diagnosticErrorCategory(err))
		if (g.cfg.Adapter == AdapterGRSaiGenerateContent || g.cfg.AdapterPolicyVersion == aicapability.PlatformPresetTextPolicy || g.cfg.presetVision()) && errors.Is(err, errRegisteredAddressBlocked) {
			g.addressBlocked.Store(true)
			return nil, ErrNotDispatched
		}
		return nil, ErrOutcomeUnknown
	}
	if response == nil || response.Body == nil {
		diagnostic.emit(req.Context(), "transport", "response_missing")
		return nil, ErrOutcomeUnknown
	}
	diagnostic.response(response.StatusCode, response.Header.Get("X-Request-Id"), nil, g.cfg.Adapter)
	contentType := response.Header.Get("Content-Type")
	if (stream || responsesStream || countedStream) && response.StatusCode == http.StatusOK {
		mediaType, _, err := mime.ParseMediaType(contentType)
		if err != nil || mediaType != "text/event-stream" {
			_ = response.Body.Close()
			return nil, ErrOutcomeUnknown
		}
		var normalized []byte
		if countedStream {
			normalized, err = readCountedResponsesStream(req.Context(), response.Body, g.cfg)
		} else if responsesStream {
			normalized, err = readOfficialPlainResponsesStream(req.Context(), response.Body, g.cfg, preview)
		} else {
			normalized, err = readPlainProviderStream(req.Context(), response.Body, g.cfg.ModelID, g.cfg.MaximumResponseBytes, preview)
		}
		_ = response.Body.Close()
		if err != nil {
			return nil, err
		}
		plainStreamResponse(response, normalized)
		contentType = "application/json"
	}
	jsonResponse := strings.HasPrefix(contentType, "application/json")
	if (g.cfg.AdapterPolicyVersion == aicapability.PlatformBailianTextPolicy || g.cfg.AdapterPolicyVersion == aicapability.PlatformOpenAITextPolicy || g.cfg.AdapterPolicyVersion == aicapability.PlatformPresetTextPolicy || g.cfg.presetVision()) && (response.StatusCode != http.StatusOK || !fixedMiniResponseJSON(response.Header)) {
		_ = response.Body.Close()
		return nil, ErrOutcomeUnknown
	}
	if standardResponsesAdapter(g.cfg.Adapter) || officialPlainResponsesPolicy(g.cfg.AdapterPolicyVersion) {
		mediaType, _, err := mime.ParseMediaType(contentType)
		jsonResponse = err == nil && mediaType == "application/json"
	}
	if (g.cfg.Adapter == AdapterGoogleInteractions || isResponsesTextAdapter(g.cfg.Adapter) || officialPlainResponsesPolicy(g.cfg.AdapterPolicyVersion)) && (response.StatusCode != http.StatusOK || !jsonResponse) {
		_ = response.Body.Close()
		diagnostic.emit(req.Context(), "response", "http_or_content_type_rejected")
		return nil, ErrOutcomeUnknown
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, g.cfg.MaximumResponseBytes+1))
	_ = response.Body.Close()
	if err != nil || int64(len(raw)) > g.cfg.MaximumResponseBytes {
		category := "read_failed"
		if int64(len(raw)) > g.cfg.MaximumResponseBytes {
			category = "response_too_large"
		}
		diagnostic.emit(req.Context(), "response_body", category)
		return nil, ErrOutcomeUnknown
	}
	diagnostic.response(response.StatusCode, response.Header.Get("X-Request-Id"), raw, g.cfg.Adapter)
	diagnostic.set("response_bytes", len(raw))
	diagnostic.emit(req.Context(), "response", "response_received")
	g.observeOpenAIParameterRejection(req, body, response, raw)
	if _, strict := matchDecision(g.cfg.operation, g.cfg.decisionFormat); strict && g.cfg.Adapter == AdapterOpenAICompatible && !validDecisionCompletion(raw) {
		// The SDK may discard a refusal paired with nonempty content. Keep
		// observing usage below, but never accept the accompanying action.
		g.decisionRejected.Store(true)
	}
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		usage := observeUsage(raw, g.cfg.Adapter)
		if g.cfg.nativeProductContentDigest != nil {
			if counters, err := ObserveOfficialOpenAITextUsage(raw); err == nil {
				usage = ObservedUsage{PromptTokens: int(counters.InputText), CompletionTokens: int(counters.OutputText),
					TotalTokens: int(counters.InputText + counters.OutputText), Known: true, BillableUsage: &counters}
			}
		}
		if g.cfg.UsageOnly && g.cfg.BillingUsageVersion == "openai-text-v1" {
			if counters, err := ObserveOfficialOpenAITextUsage(raw); err == nil {
				usage = ObservedUsage{PromptTokens: int(counters.InputText), CompletionTokens: int(counters.OutputText),
					TotalTokens: int(counters.InputText + counters.OutputText), Known: true, BillableUsage: &counters}
			}
		}
		if g.cfg.Adapter == AdapterOpenAICompatible && g.cfg.BillingUsageVersion == aicapability.ReferenceTextTotalsV1 {
			usage = observeReferenceTextUsage(raw)
		}
		if g.cfg.AdapterPolicyVersion == aicapability.PlatformBailianTextPolicy {
			if !registeredPlainResponseModel(raw, g.cfg.ModelID) || !plainChatVerificationDefaultTier(raw) || !bailianNonThinkingUsage(raw) || usage.PromptTokens < 1 {
				usage = ObservedUsage{}
			}
			if !validBailianBusinessReply(raw, g.cfg.plainMessages != nil) || usage.CompletionTokens < 1 {
				g.decisionRejected.Store(true)
			}
		}
		if g.cfg.AdapterPolicyVersion == aicapability.RegisteredPlainChatPolicy && !registeredPlainResponseModel(raw, g.cfg.ModelID) {
			usage = ObservedUsage{}
		}
		if g.cfg.AdapterPolicyVersion == RegisteredCompatibleMiniPolicy {
			var responseIdentity struct {
				Model string `json:"model"`
			}
			if json.Unmarshal(raw, &responseIdentity) != nil || responseIdentity.Model != g.cfg.ModelID {
				usage = ObservedUsage{}
			}
		}
		if g.cfg.BillingUsageVersion == aicapability.ReferenceTextTotalsV1 &&
			(g.cfg.Adapter == AdapterQwenCompatible || g.cfg.Adapter == AdapterGoogleGenerateContent || g.cfg.Adapter == AdapterGRSaiGenerateContent || g.cfg.Adapter == AdapterClaudeNative ||
				g.cfg.AdapterPolicyVersion == aicapability.EinoOpenAIImagePolicy) {
			usage = observeNativeReferenceUsage(raw, g.cfg)
		}
		if g.cfg.AdapterPolicyVersion == DashScopeDeepSeekV41FlashNonThinkingPolicy {
			usage = observeDeepSeekUsage(raw)
		}
		if (g.cfg.SingleImage != nil || g.cfg.chatImages != nil || g.cfg.visionText != nil || g.cfg.AdapterPolicyVersion == TitlePilotOpenAIAdapterPolicy || officialMiniPolicy(g.cfg.AdapterPolicyVersion)) &&
			(usage.BillableUsage == nil || g.cfg.BillingUsageVersion != aicapability.ReferenceTextTotalsV1 && !validStrictOpenAIResponseUsage(raw, g.cfg.ModelID)) {
			usage = ObservedUsage{}
		}
		var providerID string
		if aicapability.SharedVisionPolicy(g.cfg.AdapterPolicyVersion) {
			usage, providerID = observeSharedVision(raw, g.cfg)
		}
		if g.cfg.AdapterPolicyVersion == aicapability.BailianProductVisionPolicy {
			usage, providerID = observeBailianPlanningUsage(raw)
		}
		if g.cfg.Adapter == AdapterGRSaiGenerateContent {
			var identity struct {
				ResponseID string `json:"responseId"`
			}
			if decodeOfficialUsage(raw, &identity) {
				providerID = googleinteractions.SafeRequestID(identity.ResponseID)
			}
			if providerID == "" {
				usage = ObservedUsage{}
			}
		}
		if isResponsesTextAdapter(g.cfg.Adapter) {
			var rejection responsesUsageRejection
			usage, providerID, rejection = observeResponsesTextUsageWithReason(raw, g.cfg)
			// Keep this diagnostic scoped to the affected policy. Other
			// policies may replace the counters below.
			if rejection != "" && g.cfg.AdapterPolicyVersion == aicapability.PlatformOpenAITextPolicy {
				diagnostic.set("usage_rejection_reason", string(rejection))
			}
			if g.cfg.AdapterPolicyVersion == aicapability.PlatformOpenAITextPolicy && (!validPlatformOpenAIReply(raw, g.cfg) || usage.CompletionTokens < 1) {
				g.decisionRejected.Store(true)
			}
		}
		if g.cfg.Adapter == AdapterGoogleInteractions {
			parsed := googleinteractions.Observe(raw, g.cfg.MaximumOutputTokens)
			usage = googleTextUsage(parsed, g.cfg.BillingUsageVersion)
			providerID = parsed.ID
		}
		if officialPlainResponsesPolicy(g.cfg.AdapterPolicyVersion) {
			_, usage, providerID = observeOfficialPlainResponses(raw, g.cfg)
		}
		if g.cfg.AdapterPolicyVersion == aicapability.PlatformPresetTextPolicy {
			var valid bool
			usage, valid, _ = observePreset(raw, g.cfg, func(s string) bool {
				if g.cfg.plainMessages != nil {
					return strings.TrimSpace(s) != ""
				}
				var obj map[string]any
				return decodeOfficialUsage([]byte(s), &obj) && obj != nil
			})
			if !valid {
				g.decisionRejected.Store(true)
			}
		}
		g.mu.Lock()
		g.usage = usage
		g.providerRequestID = providerID
		g.mu.Unlock()
	}
	response.Body = io.NopCloser(bytes.NewReader(raw))
	response.ContentLength = int64(len(raw))
	return response, nil
}

func (g *GuardedClient) matchesWire(req *http.Request, body []byte) bool {
	if digest := g.cfg.nativeBailianContentDigest; digest != nil {
		return !req.URL.ForceQuery && req.URL.User == nil &&
			(req.Host == "" || strings.EqualFold(req.Host, g.endpoint.Host)) && responseWireDigest(body) == *digest
	}
	if g.cfg.nativeProductContentDigest == nil {
		return validWire(body, g.cfg)
	}
	digest := g.cfg.nativeProductContentDigest.Load()
	return digest != nil && !req.URL.ForceQuery && req.URL.User == nil &&
		(req.Host == "" || strings.EqualFold(req.Host, g.endpoint.Host)) &&
		responseWireDigest(body) == *digest && validNativeProductContentWire(body, g.cfg.ModelID, g.cfg.MaximumOutputTokens)
}

func officialMiniPolicy(policy string) bool {
	return policy == OpenAIMiniTextAdapterPolicy || policy == OwnedDecisionPolicy
}

func (cfg GuardConfig) validDecisionFormat() bool {
	if cfg.AdapterPolicyVersion == aicapability.PlatformPresetTextPolicy {
		return validPresetConfig(cfg)
	}
	if cfg.AdapterPolicyVersion == aicapability.PlatformOpenAITextPolicy {
		return validPlatformOpenAIConfig(cfg)
	}
	if cfg.AdapterPolicyVersion == aicapability.PlatformBailianTextPolicy {
		return validBailianTextConfig(cfg)
	}
	if officialPlainResponsesPolicy(cfg.AdapterPolicyVersion) {
		_, err := officialPlainResponsesWire(cfg)
		return err == nil
	}
	if cfg.AdapterPolicyVersion == aicapability.RegisteredPlainChatPolicy {
		return len(cfg.plainMessages) >= 2 && cfg.operation == aicapability.OperationAIWorkbenchChatPlan && cfg.decisionFormat == "" && cfg.UsageOnly && cfg.Adapter == AdapterOpenAICompatible
	}
	if cfg.plainMessages != nil || cfg.decisionFormat == aicapability.PlainReplyFormat {
		return len(cfg.plainMessages) >= 2 && cfg.operation == aicapability.OperationAIWorkbenchChatPlan && cfg.decisionFormat == aicapability.PlainReplyFormat && (cfg.UsageOnly || cfg.platformPlainMini) && cfg.AdapterPolicyVersion == OpenAIMiniTextAdapterPolicy
	}
	if cfg.AdapterPolicyVersion == OpenAIMiniTextAdapterPolicy && !cfg.UsageOnly && (cfg.operation == aicapability.OperationProductSelectionDecision || cfg.operation == aicapability.OperationProductResearchDecision) {
		_, ok := matchDecision(cfg.operation, cfg.decisionFormat)
		return ok
	}
	if cfg.AdapterPolicyVersion != OwnedDecisionPolicy {
		return cfg.decisionFormat == ""
	}
	_, ok := matchDecision(cfg.operation, cfg.decisionFormat)
	return cfg.UsageOnly && ok
}

func validWire(raw []byte, cfg GuardConfig) bool {
	if aicapability.SharedVisionPolicy(cfg.AdapterPolicyVersion) {
		return validSharedVisionConfig(cfg) && wireSHA(raw) == cfg.visionDigest
	}
	if cfg.AdapterPolicyVersion == aicapability.PlatformPresetTextPolicy {
		return validPresetWire(raw, cfg)
	}
	if cfg.AdapterPolicyVersion == aicapability.PlatformOpenAITextPolicy {
		if !validPlatformOpenAIConfig(cfg) {
			return false
		}
		if cfg.plainMessages != nil {
			expected, err := marshalPlainResponsesWire(cfg)
			return err == nil && bytes.Equal(raw, expected)
		}
		return validResponsesTextWire(raw, cfg)
	}
	if cfg.AdapterPolicyVersion == aicapability.PlatformBailianTextPolicy {
		return validBailianTextWire(raw, cfg)
	}
	if officialPlainResponsesPolicy(cfg.AdapterPolicyVersion) {
		expected, err := officialPlainResponsesWire(cfg)
		return err == nil && bytes.Equal(raw, expected)
	}
	if cfg.AdapterPolicyVersion == aicapability.RegisteredPlainChatPolicy {
		return cfg.validDecisionFormat() && validRegisteredPlainWire(raw, cfg)
	}
	if cfg.Adapter == AdapterGRSaiGenerateContent {
		return validGRSaiProductVisionWire(raw, cfg)
	}
	if isResponsesTextAdapter(cfg.Adapter) {
		return validResponsesTextWire(raw, cfg)
	}
	if officialMiniPolicy(cfg.AdapterPolicyVersion) || cfg.AdapterPolicyVersion == RegisteredCompatibleMiniPolicy {
		return cfg.validDecisionFormat() && validBoundedOpenAITextWire(raw, cfg.ModelID, cfg.MaximumOutputTokens, cfg.decisionFormat, cfg.plainMessages)
	}
	if cfg.AdapterPolicyVersion == TitlePilotOpenAIAdapterPolicy {
		return validTitlePilotWire(raw, cfg.ModelID)
	}
	if cfg.Adapter == AdapterGoogleGenerateContent {
		return validGeminiWire(raw, cfg)
	}
	if cfg.Adapter == AdapterQwenCompatible || cfg.AdapterPolicyVersion == aicapability.EinoOpenAIImagePolicy {
		return validPurposeChatWire(raw, cfg)
	}
	if cfg.AdapterPolicyVersion == aicapability.BailianProductVisionPolicy {
		return validBailianPlanningWire(raw, cfg)
	}
	if cfg.AdapterPolicyVersion == aicapability.SingleImageMiniAdapterPolicy || cfg.AdapterPolicyVersion == aicapability.ChatImageAdapterPolicy {
		return validOpenAIImageWire(raw, cfg)
	}
	var envelope map[string]json.RawMessage
	if json.Unmarshal(raw, &envelope) != nil || envelope == nil {
		return false
	}
	var modelID string
	if json.Unmarshal(envelope["model"], &modelID) != nil || modelID != cfg.ModelID {
		return false
	}
	if cfg.AdapterPolicyVersion == DashScopeDeepSeekV41FlashNonThinkingPolicy &&
		!bytes.Equal(bytes.TrimSpace(envelope["enable_thinking"]), []byte("false")) {
		return false
	}
	if cfg.Adapter == AdapterGoogleInteractions {
		for _, key := range []string{"store", "background", "stream"} {
			if !bytes.Equal(bytes.TrimSpace(envelope[key]), []byte("false")) {
				return false
			}
		}
		for _, key := range []string{"tools", "tool_choice", "previous_interaction_id", "agent", "environment", "cached_content"} {
			if _, found := envelope[key]; found {
				return false
			}
		}
		var input, system string
		var generation struct {
			Max      int    `json:"max_output_tokens"`
			Thinking string `json:"thinking_level"`
		}
		return json.Unmarshal(envelope["input"], &input) == nil && input != "" &&
			json.Unmarshal(envelope["system_instruction"], &system) == nil && system != "" &&
			json.Unmarshal(envelope["generation_config"], &generation) == nil && generation.Thinking == "low" && generation.Max == cfg.MaximumOutputTokens
	}
	if _, found := envelope["tools"]; found {
		return false
	}
	if _, found := envelope["tool_choice"]; found {
		return false
	}
	if stream, found := envelope["stream"]; found && string(stream) != "false" {
		return false
	}
	var max int
	if cfg.Adapter == AdapterClaudeNative {
		if json.Unmarshal(envelope["max_tokens"], &max) != nil {
			return false
		}
	} else if value, found := envelope["max_completion_tokens"]; found {
		if json.Unmarshal(value, &max) != nil {
			return false
		}
	} else if json.Unmarshal(envelope["max_tokens"], &max) != nil {
		return false
	}
	return max > 0 && max <= cfg.MaximumOutputTokens
}

func observeUsage(raw []byte, adapter AdapterKind) ObservedUsage {
	if adapter == AdapterOpenAICompatible {
		var result struct {
			Usage *struct {
				Prompt     *int `json:"prompt_tokens"`
				Completion *int `json:"completion_tokens"`
				Total      *int `json:"total_tokens"`
			} `json:"usage"`
		}
		if json.Unmarshal(raw, &result) != nil || result.Usage == nil ||
			result.Usage.Prompt == nil || result.Usage.Completion == nil || result.Usage.Total == nil {
			return ObservedUsage{}
		}
		p, c, t := *result.Usage.Prompt, *result.Usage.Completion, *result.Usage.Total
		if p < 0 || c < 0 || t <= 0 || p+c != t {
			return ObservedUsage{}
		}
		observed := ObservedUsage{PromptTokens: p, CompletionTokens: c, TotalTokens: t, Known: true}
		if billable, err := ObserveOfficialOpenAITextUsage(raw); err == nil {
			observed.BillableUsage = &billable
		}
		return observed
	}
	var result struct {
		Usage *struct {
			Input      *int `json:"input_tokens"`
			Output     *int `json:"output_tokens"`
			CacheRead  int  `json:"cache_read_input_tokens"`
			CacheWrite int  `json:"cache_creation_input_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(raw, &result) != nil || result.Usage == nil ||
		result.Usage.Input == nil || result.Usage.Output == nil {
		return ObservedUsage{}
	}
	// V1's two-category tariff has no cache rates. A cache-bearing native
	// response remains unknown until an admitted cost policy can map it.
	u := result.Usage
	if *u.Input < 0 || *u.Output < 0 || u.CacheRead != 0 || u.CacheWrite != 0 ||
		*u.Input+*u.Output <= 0 {
		return ObservedUsage{}
	}
	return ObservedUsage{PromptTokens: *u.Input, CompletionTokens: *u.Output,
		TotalTokens: *u.Input + *u.Output, Known: true}
}

type TextOutput struct {
	Content           string
	FinishReason      string
	Usage             ObservedUsage
	ProviderRequestID string
}

// GenerateText makes one non-streaming, no-tool call. Raw counter presence is
// supplied by the guarded transport, not inferred from Eino's optional ints.
func GenerateText(ctx context.Context, component model.BaseChatModel, system, prompt string, guard *GuardedClient) (TextOutput, error) {
	if ctx == nil || component == nil || guard == nil || system == "" || prompt == "" {
		return TextOutput{}, ErrInvalid
	}
	return generateMessages(ctx, component, []*schema.Message{schema.SystemMessage(system), schema.UserMessage(prompt)}, guard)
}

func generatePlainMessages(ctx context.Context, component model.BaseChatModel, guard *GuardedClient) (TextOutput, error) {
	messages := make([]*schema.Message, 0, len(guard.cfg.plainMessages))
	for _, m := range guard.cfg.plainMessages {
		messages = append(messages, &schema.Message{Role: schema.RoleType(m.Role), Content: m.Content})
	}
	return generateMessages(ctx, component, messages, guard)
}

func generateMessages(ctx context.Context, component model.BaseChatModel, messages []*schema.Message, guard *GuardedClient) (TextOutput, error) {
	diagnostic := guard.diagnosticsFor(ctx)
	message, err := component.Generate(ctx, messages)
	usage := guard.Usage()
	diagnostic.set("usage_known", usage.Known)
	if err != nil {
		diagnostic.emit(ctx, "sdk", diagnostic.sdkCategory(err))
		if guard.NetworkSends() == 0 {
			return TextOutput{}, errors.Join(ErrNotDispatched, err)
		}
		if (guard.cfg.UsageOnly || guard.cfg.estimatedSettlement || guard.cfg.directSettlement || aicapability.SharedVisionPolicy(guard.cfg.AdapterPolicyVersion) || guard.cfg.AdapterPolicyVersion == aicapability.PlatformBailianTextPolicy || guard.cfg.AdapterPolicyVersion == aicapability.PlatformOpenAITextPolicy || guard.cfg.AdapterPolicyVersion == aicapability.PlatformPresetTextPolicy) && usage.Known {
			return TextOutput{Usage: usage, ProviderRequestID: guard.ProviderRequestID()}, ErrInvalid
		}
		return TextOutput{Usage: usage, ProviderRequestID: guard.ProviderRequestID()}, ErrOutcomeUnknown
	}
	output := TextOutput{Usage: usage, ProviderRequestID: guard.ProviderRequestID()}
	if message != nil && message.ResponseMeta != nil {
		output.Content = message.Content
		output.FinishReason = message.ResponseMeta.FinishReason
	}
	if !usage.Known {
		diagnostic.emit(ctx, "usage", "usage_missing_or_invalid")
		return output, ErrUsageUnknown
	}
	maxContent := 16 << 10
	if guard.cfg.longCommerceRoute() {
		maxContent = 64 << 10 // strict action payload; natural text is validated separately.
	}
	if guard.decisionRejected.Load() || message == nil || message.Role != schema.Assistant || message.ResponseMeta == nil ||
		!usage.matchesSDKUsage(guard.cfg.Adapter, message.ResponseMeta.Usage) ||
		len(message.ToolCalls) != 0 || message.ToolCallID != "" ||
		!validComponentTextParts(message, guard.cfg.Adapter) ||
		message.ReasoningContent != "" || !safeComponentMetadata(message.Extra) ||
		message.Content == "" || len(message.Content) > maxContent ||
		(output.FinishReason != "stop" && output.FinishReason != "end_turn" && !((guard.cfg.Adapter == AdapterGoogleGenerateContent || guard.cfg.Adapter == AdapterGRSaiGenerateContent) && output.FinishReason == "STOP")) {
		diagnostic.emit(ctx, "output_validation", "rejected")
		return output, ErrInvalid
	}
	return output, nil
}

func safeComponentMetadata(extra map[string]any) bool {
	for key, value := range extra {
		// The pinned OpenAI component records its request ID in Extra. It is
		// metadata, never text for the planner or title consumer.
		if key != "openai-request-id" || len(fmt.Sprint(value)) > 128 {
			return false
		}
	}
	return true
}
