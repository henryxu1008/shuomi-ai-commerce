package presetimage

import (
	"strings"
	"testing"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func grsaiTestQuote() ai.PresetImage {
	return ai.PresetImage{Provider: "grsai", Model: "gpt-image-2.6-flare", Ability: "generation", Variant: "grsai-gpt-v1", Rates: ai.OfficialModelRates{OutputImagePerItem: 130000}, Bound: ai.BillableModelUsage{MappingVersion: ai.PresetImageItemsV1, Complete: true, OutputImageItems: 1}}
}

func TestGRSaiImageRequest(t *testing.T) {
	p := grsaiTestQuote()
	path, b, ok := buildGRSai(p, "cat", "")
	require.True(t, ok)
	require.Equal(t, "/v1/api/generate", path)
	require.JSONEq(t, `{"model":"gpt-image-2.6-flare","prompt":"cat","images":[],"aspectRatio":"1024x1024","quality":"low","replyType":"json"}`, string(b))

	p.Model = "gpt-image-2.6"
	_, b, ok = buildGRSai(p, "cat", "")
	require.True(t, ok)
	require.JSONEq(t, `{"model":"gpt-image-2.6","prompt":"cat","images":[],"aspectRatio":"1024x1024","quality":"auto","replyType":"json"}`, string(b))
	const sample = "data:image/png;base64,QUJD"
	_, _, ok = buildGRSai(p, "cat", sample)
	require.False(t, ok)
	p.Ability = "editing"
	p.Model = "nano-banana-3"
	_, _, ok = buildGRSai(p, "cat", sample)
	require.False(t, ok, "variant must match")
	p.Variant = "grsai-nano-v1"
	_, b, ok = buildGRSai(p, "cat", sample)
	require.True(t, ok)
	require.JSONEq(t, `{"model":"nano-banana-3","prompt":"cat","images":["data:image/png;base64,QUJD"],"aspectRatio":"1:1","imageSize":"1K","replyType":"json"}`, string(b))
	for _, ref := range []string{"", "https://example.org/file.png", "data:image/svg+xml;base64,QUJD"} {
		_, _, ok = buildGRSai(p, "cat", ref)
		require.False(t, ok)
	}
}

func TestGRSaiReportsCreditsIndependentOfOutputValidity(t *testing.T) {
	p := grsaiTestQuote()
	const uri = "https://file1.aitohumanize.com/file/fcdd2d07449d438d9d69d450f5626976.png"
	const result = `{"url":"` + uri + `"}`
	const reply = `{"id":"14-5f3cf761-a4bb-486a-8016-77f490998f80","status":"succeeded","results":[` + result + `],"usage":{"credits":2700}}`
	check := func(src string, ok bool) Result { return observeGRSai(p, []byte(src), nil, ok) }
	got := check(reply, true)
	require.True(t, got.Valid)
	require.Equal(t, uri, got.URL)
	require.Equal(t, int64(1), got.Usage.OutputImageItems)
	amount, known := p.Cost(got.Usage)
	require.True(t, known)
	require.Equal(t, int64(135000), amount)
	for _, src := range []string{strings.Replace(reply, result, result+","+result, 1), strings.Replace(reply, result, "false", 1), strings.Replace(reply, result, `{"url":33}`, 1), strings.Replace(reply, result, "", 1), strings.Replace(reply, `"status"`, `"error":"failed","status"`, 1), strings.Replace(reply, "succeeded", "violation", 1)} {
		r := check(src, true)
		require.False(t, r.Valid)
		require.Empty(t, r.URL)
		require.Equal(t, int64(135000), r.Usage.ImageCostMicros)
	}
	r := check(strings.Replace(reply, "succeeded", "failed", 1), false)
	require.False(t, r.Valid)
	require.Equal(t, int64(0), r.Usage.OutputImageItems)
	amount, known = p.Cost(r.Usage)
	require.True(t, known)
	require.Equal(t, int64(135000), amount)
	for _, wrong := range []string{`{}`, `null`, `{"credits":-3}`, `{"credits":0}`, `{"credits":0.5}`, `{"credits":"2600"}`, `{"credits":1844674407370955161}`} {
		r = check(strings.Replace(reply, `{"credits":2700}`, wrong, 1), true)
		require.Empty(t, r, wrong)
	}
	require.Empty(t, check(`{"id":"abc","status":"running"}`, true))
}
