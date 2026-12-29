package einomodel

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
)

// The probe and the selected business operation share a single, inline-only
// projection. Only the caller can supply an authorized system prompt and image.
func presetVisionBody(p providerpreset.Profile, model string, output int, system, prompt, mediaType, dataBase64 string) []byte {
	if !p.SupportsVision() || !validPresetAdapter(AdapterKind(p.Protocol), p.BillingService, model) || output < 1 || output > 4096 || prompt == "" || (mediaType != "image/png" && mediaType != "image/jpeg") || dataBase64 == "" {
		return nil
	}
	body := map[string]any{"model": model, "max_tokens": output}
	switch AdapterKind(p.Protocol) {
	case AdapterClaudeNative:
		if system != "" {
			body["system"] = system
		}
		source := map[string]string{"type": "base64", "media_type": mediaType, "data": dataBase64}
		body["messages"] = []any{map[string]any{"role": "user", "content": []any{map[string]any{"type": "image", "source": source}, map[string]string{"type": "text", "text": prompt}}}}
	case AdapterGoogleGenerateContent:
		image := map[string]any{"inlineData": map[string]string{"mimeType": mediaType, "data": dataBase64}}
		body = map[string]any{"contents": []any{map[string]any{"role": "user", "parts": []any{image, map[string]string{"text": prompt}}}}, "generationConfig": map[string]any{"maxOutputTokens": output, "responseModalities": []string{"TEXT"}}}
		if system != "" {
			body["systemInstruction"] = map[string]any{"parts": []any{map[string]string{"text": system}}}
		}
	case AdapterOpenAICompatible:
		var messages []any
		if system != "" {
			messages = append(messages, map[string]string{"role": "system", "content": system})
		}
		parts := []any{map[string]string{"type": "text", "text": prompt}, map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:" + mediaType + ";base64," + dataBase64}}}
		body["messages"] = append(messages, map[string]any{"role": "user", "content": parts})
		for k, v := range presetChatFields(p.BillingService, model) {
			body[k] = v
		}
	default:
		return nil
	}
	b, _ := json.Marshal(body)
	return b
}

func setPresetAuth(req *http.Request, adapter AdapterKind, key string) {
	switch adapter {
	case AdapterClaudeNative:
		req.Header.Set("X-Api-Key", key)
		req.Header.Set("Anthropic-Version", "2023-06-01")
	case AdapterGoogleGenerateContent:
		req.Header.Set("X-Goog-Api-Key", key)
	default:
		req.Header.Set("Authorization", "Bearer "+key)
	}
}

func (c *sharedVisionComponent) presetReply(ctx context.Context, body []byte) ([]byte, error) {
	p, ok := providerpreset.PlatformTextService(c.cfg.ProviderID)
	if !ok || !p.SupportsVision() || p.BaseURL() != c.cfg.Endpoint {
		return nil, ErrNotDispatched
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, presetEndpoint(p, c.cfg.ModelID), bytes.NewReader(body))
	if err != nil {
		return nil, ErrNotDispatched
	}
	req.GetBody = nil
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	setPresetAuth(req, c.cfg.Adapter, c.cfg.APIKey)
	resp, err := c.guard.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, ErrInvalid
	}
	// The guarded transport buffers only the bounded, metered response.
	return io.ReadAll(resp.Body)
}
