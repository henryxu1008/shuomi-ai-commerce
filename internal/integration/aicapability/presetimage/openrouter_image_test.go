package presetimage

import (
	"net/http"
	"strings"
	"testing"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestRouterImageOnlySelectedProvider(t *testing.T) {
	p := ai.PresetImage{Provider: "openrouter", Model: "seller/image", Variant: "router-1k", Route: "seed|Seed", Ability: "editing"}
	const ref = "data:image/png;base64,QUJD"
	path, b, ok := buildRouter(p, "change", ref)
	require.True(t, ok)
	require.Equal(t, "/api/v1/images", path)
	require.JSONEq(t, `{"model":"seller/image","prompt":"change","resolution":"1K","aspect_ratio":"1:1","n":1,"response_format":"b64_json","provider":{"only":["seed"],"allow_fallbacks":false},"input_references":[{"type":"image_url","image_url":{"url":"`+ref+`"}}]}`, string(b))
	for _, r := range []string{"", "http://invalid.example", "data:application/octet-stream;base64,QUJD"} {
		_, _, ok = buildRouter(p, "change", r)
		require.False(t, ok)
	}
	p.Ability = "generation"
	_, b, ok = buildRouter(p, "make", "")
	require.True(t, ok)
	require.NotContains(t, string(b), "input_references")
	_, _, ok = buildRouter(p, "make", ref)
	require.False(t, ok)
	for _, route := range []string{"seed", "s|a|b", "seed|", "unknown/control|a", "seed,other|Seed", "|Seed"} {
		p.Route = route
		_, _, ok = buildRouter(p, "make", "")
		require.False(t, ok)
	}
}

func TestRouterImageUsageAndUpstreamIdentity(t *testing.T) {
	p := ai.PresetImage{Provider: "openrouter", Model: "seller/image", Variant: "router-1k", Route: "seed|Seed", Ability: "editing", Rates: ai.OfficialModelRates{OutputImagePerItem: 40000}}
	const item = `{"media_type":"image/png","b64_json":"QUJD"}`
	const good = `{"created":10,"data":[` + item + `],"usage":{"cost":0.04,"total_tokens":113}}`
	h := http.Header{"X-Provider-Name": {"Seed"}, "X-Generation-Id": {"gen-1"}}
	read := func(raw string, ok bool) Result { return observeRouter(p, []byte(raw), h, ok) }
	got := read(good, true)
	require.True(t, got.Valid)
	require.Equal(t, []byte("ABC"), got.Image)
	require.Equal(t, "gen-1", got.ID)
	require.Equal(t, ai.BillableModelUsage{MappingVersion: ai.PresetImageItemsV1, Complete: true, OutputImageItems: 1, ImageCostMicros: 40000}, got.Usage)
	for _, raw := range []string{strings.Replace(good, "{", `{"model":"another",`, 1), strings.Replace(good, item, item+","+item, 1), strings.Replace(good, "QUJD", "!bad", 1), strings.Replace(good, item, "12", 1), strings.Replace(good, "image/png", "image/svg+xml", 1), strings.Replace(good, "b64_json", "url", 1)} {
		out := read(raw, true)
		require.False(t, out.Valid)
		require.Equal(t, int64(40000), out.Usage.ImageCostMicros)
	}
	for _, v := range []string{"-0.1", "0", "null", "\"0.04\"", "1e1000"} {
		out := read(strings.Replace(good, "0.04", v, 1), true)
		require.False(t, out.Valid)
		require.False(t, out.Usage.Complete)
	}
	over := read(strings.Replace(good, "0.04", "0.101", 1), true)
	require.False(t, over.Valid)
	require.Equal(t, int64(101000), over.Usage.ImageCostMicros)
	fail := read(`{"error":{"message":"failed"},"usage":{"cost":0.02}}`, false)
	require.False(t, fail.Valid)
	require.Equal(t, int64(20000), fail.Usage.ImageCostMicros)
	require.Zero(t, fail.Usage.OutputImageItems)
	h.Add("X-Provider-Name", "wrong")
	require.False(t, read(good, true).Valid)
	h.Set("X-Provider-Name", "other")
	require.False(t, read(good, true).Valid)
}
