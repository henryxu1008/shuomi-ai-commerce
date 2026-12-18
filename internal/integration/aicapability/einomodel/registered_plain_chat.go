package einomodel

import (
	"net/http"
	"slices"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	strict "sigs.k8s.io/json"
)

func registeredPlainEndpoint(provider, base string) bool {
	return provider == "openai" && base == credential.OfficialOpenAIBaseURL
}

func validRegisteredPlainPath(req *http.Request, host string) bool {
	return req.URL.EscapedPath() == "/v1/chat/completions" && !req.URL.ForceQuery && req.URL.User == nil &&
		(req.Host == "" || strings.EqualFold(req.Host, host)) && len(req.Header.Values("Authorization")) == 1 &&
		strings.HasPrefix(req.Header.Get("Authorization"), "Bearer ") && len(req.Header.Get("Authorization")) > 7
}

func validRegisteredPlainWire(raw []byte, cfg GuardConfig) bool {
	var v struct {
		Model               string                           `json:"model"`
		Messages            []aicapability.PlainReplyMessage `json:"messages"`
		MaxTokens           *int                             `json:"max_tokens"`
		MaxCompletionTokens *int                             `json:"max_completion_tokens"`
		Stream              *bool                            `json:"stream"`
		Store               *bool                            `json:"store"`
	}
	violations, err := strict.UnmarshalStrict(raw, &v)
	if err != nil || len(violations) != 0 || v.Model != cfg.ModelID || v.Stream != nil && *v.Stream ||
		!slices.Equal(v.Messages, cfg.plainMessages) || len(v.Messages) < 2 {
		return false
	}
	return cfg.ProviderID == "openai" && v.MaxTokens == nil && v.MaxCompletionTokens != nil &&
		*v.MaxCompletionTokens == cfg.MaximumOutputTokens && v.Store != nil && !*v.Store
}

func registeredPlainResponseModel(raw []byte, model string) bool {
	var v struct {
		Model string `json:"model"`
	}
	return decodeOfficialUsage(raw, &v) && v.Model == model
}
