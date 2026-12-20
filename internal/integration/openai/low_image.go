package openai

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"image"
	"strings"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/httpimage"
	strict "sigs.k8s.io/json"
)

// Both the probe and the worker use this exact, single-image profile.
// A reference can only be an inline file. Do not opt into stored edits.
func LowImageBody(model, prompt, reference string) ([]byte, error) {
	if model == "" || len(model) > 128 || len(prompt) > 4096 || strings.TrimSpace(prompt) == "" || !utf8.ValidString(prompt) {
		return nil, ErrFlareUsageUnknown
	}
	body := flareImageRequest{Model: model, Prompt: prompt, N: 1, Size: "1024x1024", Quality: "low", OutputFormat: "png"}
	if reference == "" {
		return json.Marshal(body)
	}
	prefix, encoded, ok := strings.Cut(reference, ",")
	if !ok || (prefix != "data:image/jpeg;base64" && prefix != "data:image/png;base64") || len(encoded) > base64.StdEncoding.EncodedLen(10<<20) {
		return nil, ErrFlareUsageUnknown
	}
	original, err := base64.StdEncoding.Strict().DecodeString(encoded)
	if err != nil || len(original) > 10<<20 {
		return nil, ErrFlareUsageUnknown
	}
	mime, w, h, err := httpimage.InspectGeneratedArtifact(original)
	if err != nil || prefix != "data:"+mime+";base64" || w > 8192 || h > 8192 || w*h > 16<<20 {
		return nil, ErrFlareUsageUnknown
	}
	if _, _, err = image.Decode(bytes.NewReader(original)); err != nil {
		return nil, ErrFlareUsageUnknown
	}
	body.Images = []flareImageInput{{ImageURL: reference}}
	return json.Marshal(struct {
		flareImageRequest
		Store bool `json:"store"`
	}{body, false})
}

// Missing or contradictory billing evidence is unknown. A malformed image
// with trustworthy counters still needs to be metered, never delivered.
func ObserveLowImage(raw []byte, model string, receivedOK bool) (FlareImageObservation, error) {
	if !utf8.Valid(raw) {
		return FlareImageObservation{}, ErrFlareUsageUnknown
	}
	u, err := ObserveFlareImageUsage(raw)
	if err != nil || !u.InputImageKnown || !u.InputTextKnown || u.TotalTokens == 0 {
		return FlareImageObservation{}, ErrFlareUsageUnknown
	}
	var counts struct {
		Usage struct {
			Details map[string]json.RawMessage `json:"input_tokens_details"`
		} `json:"usage"`
	}
	if json.Unmarshal(raw, &counts) != nil {
		return FlareImageObservation{}, ErrFlareUsageUnknown
	}
	for key, count := range counts.Usage.Details {
		if key != "image_tokens" && key != "text_tokens" && string(count) != "0" {
			return FlareImageObservation{}, ErrFlareUsageUnknown
		}
	}
	var body struct {
		Error   json.RawMessage `json:"error"`
		Model   *string         `json:"model"`
		Size    *string         `json:"size"`
		Quality *string         `json:"quality"`
		Data    []struct {
			B64 string          `json:"b64_json"`
			URL json.RawMessage `json:"url"`
		} `json:"data"`
	}
	sum := sha256.Sum256(raw)
	digest := hex.EncodeToString(sum[:])
	v := FlareImageObservation{Usage: u, ResultDigest: digest, ResponseID: "sha256:" + digest, ResultUnavailable: "invalid_result"}
	if !receivedOK || u.OutputTokens == 0 || u.InputTextTokens == 0 {
		return v, nil
	}
	violations, err := strict.UnmarshalStrict(raw, &body, strict.DisallowDuplicateFields)
	if err != nil || len(violations) != 0 {
		return v, nil
	}
	if len(body.Error) != 0 && string(body.Error) != "null" || body.Model != nil && *body.Model != model || body.Size != nil && *body.Size != "1024x1024" || body.Quality != nil && *body.Quality != "low" ||
		len(body.Data) != 1 || len(body.Data[0].URL) > 0 || len(body.Data[0].B64) > base64.StdEncoding.EncodedLen(32<<20) {
		return v, nil
	}
	data, err := base64.StdEncoding.Strict().DecodeString(body.Data[0].B64)
	if err != nil || len(data) > 32<<20 {
		return v, nil
	}
	kind, w, h, err := httpimage.InspectGeneratedArtifact(data)
	if err != nil || kind != "image/png" || w != 1024 || h != 1024 {
		return v, nil
	}
	if _, _, err = image.Decode(bytes.NewReader(data)); err != nil {
		return v, nil
	}
	v.ImageBytes, v.ResultUnavailable = data, ""
	return v, nil
}
