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
	switch provider {
	case "openai":
		return base == credential.OfficialOpenAIBaseURL
	case "openai-compatible":
		return credential.CompatibleBaseURL(base) == base && base != ""
	}
	return false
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
	if cfg.ProviderID == "openai" {
		return v.MaxTokens == nil && v.MaxCompletionTokens != nil && *v.MaxCompletionTokens == cfg.MaximumOutputTokens && v.Store != nil && !*v.Store
	}
	return v.MaxTokens != nil && *v.MaxTokens == cfg.MaximumOutputTokens && v.MaxCompletionTokens == nil && v.Store == nil
}

func registeredPlainResponseModel(raw []byte, model string) bool {
	var v struct {
		Model string `json:"model"`
	}
	return decodeOfficialUsage(raw, &v) && v.Model == model
}
