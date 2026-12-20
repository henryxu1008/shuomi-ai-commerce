package presetimage

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestDomesticWire(t *testing.T) {
	const ref = "data:image/png;base64,QUJD"
	for _, tc := range []struct{ provider, ability, path, variant, extra string }{
		{"volcengine", "generation", "/api/v3/images/generations", "ark-single-v1", `"size":"1024x1024","response_format":"b64_json"`},
		{"volcengine", "editing", "/api/v3/images/generations", "ark-paid-input-v1", `"size":"1024x1024","response_format":"b64_json","image":"` + ref + `"`},
		{"minimax", "editing", "/v1/images/edits", "minimax-h3-v1", `"size":"1024x1024","response_format":"b64_json","n":1,"images":[{"image_url":"` + ref + `"}]`},
		{"minimax", "generation", "/v1/images/generations", "minimax-h3-v1", `"size":"1024x1024","response_format":"b64_json","n":1,"disable_prompt_enhanced":true`},
		{"siliconflow", "editing", "/v1/images/generations", "siliconflow-image-v1", `"images":[{"url":"` + ref + `"}]`},
		{"siliconflow", "generation", "/v1/images/generations", "siliconflow-image-v1", `"image_size":"1024x1024"`},
		{"zhipu", "generation", "/api/paas/v4/images/generations", "bigmodel-image-v1", `"size":"1024x1024"`},
	} {
		p := ai.PresetImage{Provider: tc.provider, Ability: tc.ability, Model: "sample", Variant: tc.variant}
		p.Rates.OutputImagePerItem = 100000
		p.Bound = ai.BillableModelUsage{Complete: true, MappingVersion: ai.PresetImageItemsV1, OutputImageItems: 1}
		if tc.variant == "ark-paid-input-v1" {
			p.Rates.InputImage = 40000
			p.Bound.InputImage = 1
		}
		if tc.provider == "minimax" {
			p.Rates = ai.OfficialModelRates{InputText: 15000000, InputImage: 10000000, OutputImage: 25000000}
			p.Bound = ai.BillableModelUsage{Complete: true, MappingVersion: ai.PresetImageTokensV1, InputText: 8192, OutputImage: 4096}
			if tc.ability == "editing" {
				p.Bound.InputImage = 4096
			}
		}
		input, other := "", ref
		if p.Ability == "editing" {
			input, other = other, input
		}
		path, b, ok := buildDomestic(p, "prompt", input)
		require.True(t, ok)
		require.Equal(t, tc.path, path)
		require.JSONEq(t, `{"model":"sample","prompt":"prompt",`+tc.extra+`}`, string(b))
		_, _, ok = buildDomestic(p, "prompt", other)
		require.False(t, ok)
		_, _, ok = buildDomestic(p, "prompt", "https://example.invalid/ref.png")
		require.False(t, ok)
	}
}

func TestDomesticMiniMaxUsageIndependentOfMedia(t *testing.T) {
	const good = `{"model":"example","data":[{"b64_json":"QUJD","size":"1024x1024"}],"usage":{"generated_images":1,"input_tokens":14,"output_tokens":32,"total_tokens":46,"input_tokens_details":{"text_tokens":12,"image_tokens":2},"output_tokens_details":{"image_tokens":32}}}`
	p := ai.PresetImage{Provider: "minimax", Model: "example", Ability: "editing", Variant: "minimax-h3-v1"}
	parse := func(s string, success bool) Result { return observeDomestic(p, []byte(s), nil, success) }
	got := parse(good, true)
	require.True(t, got.Valid)
	require.Equal(t, []byte("ABC"), got.Image)
	require.Equal(t, ai.BillableModelUsage{Complete: true, MappingVersion: ai.PresetImageTokensV1, InputText: 12, InputImage: 2, OutputImage: 32}, got.Usage)
	for _, raw := range []string{strings.Replace(good, `"QUJD"`, "12", 1), strings.Replace(good, "QUJD", "bad!", 1), strings.Replace(good, "1024x1024", "2048x2048", 1), strings.Replace(good, "1,\"input_tokens\"", "2,\"input_tokens\"", 1)} {
		r := parse(raw, true)
		require.False(t, r.Valid)
		require.Equal(t, got.Usage, r.Usage)
	}
	require.Equal(t, got.Usage, parse(good, false).Usage)
	require.False(t, parse(good, false).Valid)
	for _, bad := range []string{strings.Replace(good, "example", "other", 1), strings.Replace(good, "46", "45", 1), strings.Replace(good, `"text_tokens":12`, `"cache":12`, 1), strings.Replace(good, `"text_tokens":12`, `"text_tokens":11`, 1)} {
		r := parse(bad, true)
		require.False(t, r.Valid)
		require.False(t, r.Usage.Complete)
	}
	noOutput := strings.NewReplacer(`"generated_images":1`, `"generated_images":0`, ":32", ":0", ":46", ":14").Replace(good)
	r := parse(noOutput, false)
	require.False(t, r.Valid)
	require.True(t, r.Usage.Complete)
	require.Zero(t, r.Usage.OutputImage)
}

func TestDomesticSingleImageReceipts(t *testing.T) {
	const ark = `{"model":"example","data":[{"size":"1024x1024","b64_json":"QUJD"}],"usage":{"input_images":1,"generated_images":1,"output_tokens":5,"total_tokens":5}}`
	const img = `{"url":"https://cdn.example/img.png"}`
	for _, tc := range []struct{ provider, variant, good string }{
		{"zhipu", "bigmodel-image-v1", `{"created":1689918217,"data":[` + img + `]}`},
		{"siliconflow", "siliconflow-image-v1", `{"images":[` + img + `],"seed":22}`},
		{"volcengine", "ark-paid-input-v1", ark},
	} {
		p := ai.PresetImage{Provider: tc.provider, Model: "example", Ability: "generation", Variant: tc.variant}
		if tc.provider == "volcengine" {
			p.Ability = "editing"
		}
		parse := func(raw string) Result { return observeDomestic(p, []byte(raw), http.Header{}, true) }
		r := parse(tc.good)
		require.True(t, r.Valid)
		expected := ai.BillableModelUsage{MappingVersion: ai.PresetImageItemsV1, Complete: true, OutputImageItems: 1}
		if tc.provider == "volcengine" {
			expected.InputImage = 1
		}
		require.Equal(t, expected, r.Usage)
		if tc.provider == "volcengine" {
			require.Equal(t, []byte("ABC"), r.Image)
			for _, bad := range []string{strings.Replace(ark, "input_images", "unknown", 1), strings.Replace(ark, "1024x1024", "4096x4096", 1), strings.Replace(ark, "QUJD", "oops!", 1)} {
				require.False(t, parse(bad).Valid)
			}
			r = parse(strings.Replace(ark, `"generated_images":1`, `"generated_images":2`, 1))
		} else {
			require.Equal(t, "https://cdn.example/img.png", r.URL)
			r = parse(strings.Replace(tc.good, img, img+","+img, 1))
		}
		require.False(t, r.Valid)
		if tc.provider == "zhipu" {
			require.Equal(t, int64(1), r.Usage.OutputImageItems)
		} else {
			require.Equal(t, int64(2), r.Usage.OutputImageItems)
		}
		require.False(t, parse(`{"error":{"code":1}}`).Valid)
		var m map[string]any
		require.NoError(t, json.Unmarshal([]byte(tc.good), &m))
		m["error"] = "failure"
		raw, _ := json.Marshal(m)
		require.False(t, parse(string(raw)).Valid)
	}
}
