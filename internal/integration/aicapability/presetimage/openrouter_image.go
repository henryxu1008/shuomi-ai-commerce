package presetimage

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	strict "sigs.k8s.io/json"
)

var routerBaseTag = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

func buildRouter(p ai.PresetImage, prompt, ref string) (string, []byte, bool) {
	_, _, valid := imageInlineParts(p.Ability, ref)
	tag, name, ok := strings.Cut(p.Route, "|")
	if !valid || p.Provider != "openrouter" || p.Variant != "router-1k" || !ok || name == "" || strings.Contains(name, "|") || !routerBaseTag.MatchString(tag) {
		return "", nil, false
	}
	body := map[string]any{
		"model": p.Model, "prompt": prompt, "n": 1, "resolution": "1K", "aspect_ratio": "1:1",
		"response_format": "b64_json", "provider": map[string]any{"only": []string{tag}, "allow_fallbacks": false},
	}
	if ref != "" {
		body["input_references"] = []any{map[string]any{"type": "image_url", "image_url": map[string]string{"url": ref}}}
	}
	b, err := json.Marshal(body)
	return "/api/v1/images", b, err == nil
}

// The Images API returns the total debit in USD. Use decimal arithmetic and
// never substitute the published unit price when the receipt is incomplete.
var routerUSDCost = regexp.MustCompile(`^(0|[1-9][0-9]{0,5})(?:\.([0-9]{1,6})0*)?$`)

func routerCostMicros(raw json.RawMessage) int64 {
	m := routerUSDCost.FindSubmatch(raw)
	if m == nil {
		return 0
	}
	n, e := strconv.ParseInt(string(m[1])+string(m[2])+strings.Repeat("0", 6-len(m[2])), 10, 64)
	if e != nil {
		return 0
	}
	return n
}

func observeRouter(p ai.PresetImage, raw []byte, h http.Header, success bool) Result {
	var envelope struct {
		Usage struct {
			Cost json.RawMessage `json:"cost"`
		} `json:"usage"`
		Model json.RawMessage `json:"model"`
		Data  json.RawMessage `json:"data"`
		Error json.RawMessage `json:"error"`
	}
	if strict.UnmarshalCaseSensitivePreserveInts(raw, &envelope) != nil {
		return Result{}
	}
	cost := routerCostMicros(envelope.Usage.Cost)
	if cost <= 0 {
		return Result{}
	}
	out := Result{Usage: ai.BillableModelUsage{Complete: true, MappingVersion: ai.PresetImageItemsV1, ImageCostMicros: cost}}
	var items []json.RawMessage
	if json.Unmarshal(envelope.Data, &items) != nil {
		return out
	}
	out.Usage.OutputImageItems = int64(len(items))
	_, name, ok := strings.Cut(p.Route, "|")
	var model string
	if len(envelope.Model) > 0 && (json.Unmarshal(envelope.Model, &model) != nil || model != p.Model) {
		return out
	}
	if !ok || !success || len(envelope.Error) != 0 || len(items) != 1 || cost != p.Rates.OutputImagePerItem ||
		len(h.Values("X-Provider-Name")) != 1 || h.Get("X-Provider-Name") != name || len(h.Values("X-Generation-Id")) != 1 || h.Get("X-Generation-Id") == "" {
		return out
	}
	var row struct {
		Data  string          `json:"b64_json"`
		Media string          `json:"media_type"`
		URL   json.RawMessage `json:"url"`
	}
	if strict.UnmarshalCaseSensitivePreserveInts(items[0], &row) != nil || len(row.URL) != 0 ||
		row.Media != "" && row.Media != "image/png" && row.Media != "image/jpeg" {
		return out
	}
	data, e := base64.StdEncoding.Strict().DecodeString(row.Data)
	if e == nil && len(data) > 0 {
		out.ID, out.Image, out.Valid = h.Get("X-Generation-Id"), data, true
	}
	return out
}
