package routeconfiguration

import (
	"context"
	"io"
	"mime"
	"net/http"
	"slices"
	"strings"
	"unicode/utf8"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	strictjson "sigs.k8s.io/json"
)

// No request parameter can choose a host or supply a pagination URL.
func readUnifiedDirectory(ctx context.Context, tr http.RoundTripper, provider, key string, abilities map[string][]string) ([]string, string) {
	if tr == nil || key == "" {
		return nil, "unavailable"
	}
	profile, ok := providerpreset.PlatformTextService(provider)
	endpoint := profile.BaseURL() + "/models"
	switch provider {
	case "openai":
		endpoint = credential.OfficialOpenAIBaseURL + "/models"
	case "anthropic":
		endpoint = profile.Origin + "/v1/models?limit=100"
	case "google":
		endpoint = profile.Origin + "/v1beta/models?pageSize=256"
	case "siliconflow":
		endpoint += "?type=text"
	case "minimax":
		return nil, "unsupported" // Public tariff is the directory for this service.
	default:
		if !ok {
			return nil, "unsupported"
		}
	}
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if e != nil {
		return nil, "unavailable"
	}
	req.Header.Set("Accept", "application/json")
	switch provider {
	case "anthropic":
		req.Header.Set("X-Api-Key", key)
		req.Header.Set("Anthropic-Version", "2023-06-01")
	case "google":
		req.Header.Set("X-Goog-Api-Key", key)
	default:
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, e := tr.RoundTrip(req)
	if e != nil {
		return nil, "unavailable"
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return nil, "invalid-key"
	case http.StatusForbidden:
		return nil, "permission-denied"
	case 404, 405, 501:
		return nil, "unsupported"
	case 429:
		return nil, "rate-limited"
	case http.StatusOK:
	default:
		return nil, "unavailable"
	}
	media, params, e := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if e != nil || len(resp.Header.Values("Content-Type")) != 1 || media != "application/json" || params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8") {
		return nil, "unavailable"
	}
	const maxBytes = 4 << 20
	raw, e := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if e != nil || len(raw) > maxBytes || !utf8.Valid(raw) {
		return nil, "unavailable"
	}
	return unifiedDirectoryIDs(provider, raw, key, abilities)
}

func directoryAbilities(text, vision, generation, editing bool) []string {
	var out []string
	if text {
		out = append(out, "text")
	}
	if vision {
		out = append(out, "vision")
	}
	if generation {
		out = append(out, "generation")
	}
	if editing {
		out = append(out, "editing")
	}
	return out
}

func unifiedDirectoryIDs(provider string, raw []byte, key string, abilities map[string][]string) ([]string, string) {
	var page struct {
		Error any `json:"error"`
		Data  []struct {
			ID           string `json:"id"`
			Object       string `json:"object"`
			Type         string `json:"type"`
			Architecture struct {
				Input  []string `json:"input_modalities"`
				Output []string `json:"output_modalities"`
			} `json:"architecture"`
			Capabilities struct {
				ImageInput struct {
					Supported bool `json:"supported"`
				} `json:"image_input"`
			} `json:"capabilities"`
		} `json:"data"`
		More   bool `json:"has_more"`
		Models []struct {
			Name    string   `json:"name"`
			Methods []string `json:"supportedGenerationMethods"`
		} `json:"models"`
		Token string `json:"nextPageToken"`
	}
	violations, e := strictjson.UnmarshalStrict(raw, &page, strictjson.DisallowDuplicateFields)
	if e != nil || len(violations) != 0 || page.Error != nil || len(page.Data)+len(page.Models) > 4096 || key == "" || strings.Contains(string(raw), key) {
		return nil, "unavailable"
	}
	var ids []string
	if provider == "google" {
		if page.Models == nil {
			return nil, "unavailable"
		}
		for _, m := range page.Models {
			id, ok := strings.CutPrefix(m.Name, "models/")
			if ok && !strings.Contains(id, "/") && slices.Contains(m.Methods, "generateContent") {
				ids = append(ids, id)
			}
		}
	} else {
		if page.Data == nil {
			return nil, "unavailable"
		}
		for _, m := range page.Data {
			if provider == "openai" && (m.Object != "model" || strings.HasPrefix(strings.ToLower(m.ID), "ft:")) || provider == "anthropic" && m.Type != "model" {
				continue
			}
			switch provider {
			case "openrouter":
				in, out := m.Architecture.Input, m.Architecture.Output
				imageInput, textOutput, imageOutput := slices.Contains(in, "image"), slices.Contains(out, "text"), slices.Contains(out, "image")
				types := directoryAbilities(textOutput && (len(in) == 0 || slices.Contains(in, "text")), imageInput && textOutput, slices.Contains(in, "text") && imageOutput, imageInput && imageOutput)
				if len(types) == 0 {
					continue
				}
				abilities[m.ID] = types
			case "anthropic":
				abilities[m.ID] = directoryAbilities(true, m.Capabilities.ImageInput.Supported, false, false)
			}
			ids = append(ids, m.ID)
		}
	}
	seen := map[string]bool{}
	unique := ids[:0]
	for _, id := range ids {
		if ai.ValidRegisteredPlatformTextModel(id) && !seen[id] && !strings.Contains(id, key) {
			unique = append(unique, id)
			seen[id] = true
		}
	}
	if len(unique) == 0 {
		return nil, "empty"
	}
	if page.More || page.Token != "" {
		return unique, "partial"
	}
	return unique, "listed"
}
