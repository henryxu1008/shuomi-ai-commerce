package presetimage

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	strict "sigs.k8s.io/json"
)

var googleImageID = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]{0,127}$`)

// The shared builder already validates the actual image. Both adapters send
// inline bytes only; a caller cannot ask either provider to fetch a location.
func imageInlineParts(kind, ref string) (string, string, bool) {
	if kind == "generation" && ref == "" {
		return "", "", true
	}
	prefix, encoded, ok := strings.Cut(ref, ",")
	if !ok || kind != "editing" || encoded == "" {
		return "", "", false
	}
	switch prefix {
	case "data:image/png;base64":
		return "image/png", encoded, true
	case "data:image/jpeg;base64":
		return "image/jpeg", encoded, true
	}
	return "", "", false
}

func buildGoogle(p ai.PresetImage, prompt, ref string) (string, []byte, bool) {
	mime, encoded, ok := imageInlineParts(p.Ability, ref)
	if !ok || p.Provider != "google" || p.Variant != "google-1k" || p.Route != "" || !googleImageID.MatchString(p.Model) {
		return "", nil, false
	}
	parts := []any{map[string]string{"text": prompt}}
	if encoded != "" {
		parts = append(parts, map[string]any{"inlineData": map[string]string{"mimeType": mime, "data": encoded}})
	}
	// Nano Banana image tokens are not capped by maxOutputTokens.
	b, err := json.Marshal(map[string]any{
		"contents":         []any{map[string]any{"role": "user", "parts": parts}},
		"generationConfig": map[string]any{"candidateCount": 1, "responseModalities": []string{"IMAGE"}, "imageConfig": map[string]string{"aspectRatio": "1:1", "imageSize": "1K"}},
	})
	return "/v1beta/models/" + p.Model + ":generateContent", b, err == nil
}

type googleModalityCount struct {
	Kind   string `json:"modality"`
	Tokens *int64 `json:"tokenCount"`
}

func googleCounts(total *int64, details []googleModalityCount) (text, image int64, ok bool) {
	if total == nil || *total < 0 || *total > 1<<30 {
		return
	}
	var textSeen, imageSeen bool
	for _, count := range details {
		if count.Tokens == nil || *count.Tokens < 0 || *count.Tokens > *total {
			return
		}
		switch count.Kind {
		case "TEXT":
			if textSeen {
				return
			}
			textSeen = true
			text = *count.Tokens
		case "IMAGE":
			if imageSeen {
				return
			}
			imageSeen = true
			image = *count.Tokens
		default:
			return
		}
	}
	return text, image, text+image == *total
}

func googleImageUsage(model string, raw []byte) ai.BillableModelUsage {
	var envelope struct {
		Model string `json:"modelVersion"`
		Usage struct {
			In           *int64                `json:"promptTokenCount"`
			Inputs       []googleModalityCount `json:"promptTokensDetails"`
			Out          *int64                `json:"candidatesTokenCount"`
			Outputs      []googleModalityCount `json:"candidatesTokensDetails"`
			Thoughts     int64                 `json:"thoughtsTokenCount"`
			Total        *int64                `json:"totalTokenCount"`
			Cached       int64                 `json:"cachedContentTokenCount"`
			CacheDetails []googleModalityCount `json:"cacheTokensDetails"`
			Tools        int64                 `json:"toolUsePromptTokenCount"`
			ToolDetails  []googleModalityCount `json:"toolUsePromptTokensDetails"`
			Tier         string                `json:"serviceTier"`
		} `json:"usageMetadata"`
	}
	var none ai.BillableModelUsage
	// A conflicting model cannot be priced by the selected tariff, even on HTTP errors.
	if strict.UnmarshalCaseSensitivePreserveInts(raw, &envelope) != nil || envelope.Model != "" && envelope.Model != model {
		return none
	}
	u := envelope.Usage
	if u.Total == nil || *u.Total <= 0 || u.Thoughts < 0 || u.Thoughts > 1<<30 || u.Cached != 0 || u.Tools != 0 || len(u.CacheDetails) > 0 || len(u.ToolDetails) > 0 ||
		(u.Tier != "" && u.Tier != "standard" && u.Tier != "unspecified" && u.Tier != "STANDARD" && u.Tier != "SERVICE_TIER_UNSPECIFIED") {
		return none
	}
	inText, inImage, ok := googleCounts(u.In, u.Inputs)
	if !ok {
		return none
	}
	outText, outImage, ok := googleCounts(u.Out, u.Outputs)
	if !ok || *u.Total != *u.In+*u.Out+u.Thoughts {
		return none
	}
	usage := ai.BillableModelUsage{Complete: true, MappingVersion: ai.PresetImageTokensV1, InputText: inText, InputImage: inImage, OutputText: outText + u.Thoughts, OutputImage: outImage}
	if usage.Validate() != nil {
		return none
	}
	return usage
}

func observeGoogle(p ai.PresetImage, raw []byte, _ http.Header, success bool) Result {
	out := Result{Usage: googleImageUsage(p.Model, raw)}
	if !success || out.Usage.OutputImage <= 0 || out.Usage.InputText <= 0 || (p.Ability == "editing") != (out.Usage.InputImage > 0) {
		return out
	}
	var body struct {
		Error      json.RawMessage `json:"error"`
		ID         string          `json:"responseId"`
		Model      string          `json:"modelVersion"`
		Candidates []struct {
			Finish  string `json:"finishReason"`
			Content struct {
				Parts []struct {
					Inline struct {
						MIME string `json:"mimeType"`
						Data string `json:"data"`
					} `json:"inlineData"`
					File   json.RawMessage `json:"fileData"`
					Text   json.RawMessage `json:"text"`
					Hidden bool            `json:"thought"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if strict.UnmarshalCaseSensitivePreserveInts(raw, &body) != nil || len(body.Error) != 0 || body.Model != p.Model || len(body.Candidates) != 1 {
		return out
	}
	c := body.Candidates[0]
	if c.Finish != "STOP" || len(c.Content.Parts) != 1 {
		return out
	}
	part := c.Content.Parts[0]
	if part.Hidden || len(part.File) != 0 || len(part.Text) != 0 || part.Inline.MIME != "image/png" && part.Inline.MIME != "image/jpeg" {
		return out
	}
	data, e := base64.StdEncoding.Strict().DecodeString(part.Inline.Data)
	if e == nil && len(data) > 0 {
		out.ID, out.Image, out.Valid = body.ID, data, true
	}
	return out
}
