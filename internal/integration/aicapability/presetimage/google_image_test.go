package presetimage

import (
	"strings"
	"testing"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestGoogleImageWire(t *testing.T) {
	p := ai.PresetImage{Provider: "google", Model: "example-image", Variant: "google-1k", Ability: "editing"}
	const ref = "data:image/jpeg;base64,QUJD"
	path, b, ok := buildGoogle(p, "change", ref)
	require.True(t, ok)
	require.Equal(t, "/v1beta/models/example-image:generateContent", path)
	require.JSONEq(t, `{"contents":[{"role":"user","parts":[{"text":"change"},{"inlineData":{"mimeType":"image/jpeg","data":"QUJD"}}]}],"generationConfig":{"candidateCount":1,"responseModalities":["IMAGE"],"imageConfig":{"aspectRatio":"1:1","imageSize":"1K"}}}`, string(b))
	for _, r := range []string{"", "https://untrusted.invalid", "data:text/html;base64,QUJD"} {
		_, _, ok = buildGoogle(p, "x", r)
		require.False(t, ok)
	}
	p.Ability = "generation"
	_, b, ok = buildGoogle(p, "make", "")
	require.True(t, ok)
	require.NotContains(t, string(b), "inlineData")
	_, _, ok = buildGoogle(p, "make", ref)
	require.False(t, ok)
	for _, model := range []string{"a/b", "foo?api", "model:x", "..", "%00"} {
		p.Model = model
		_, _, ok = buildGoogle(p, "make", "")
		require.False(t, ok)
	}
}

func TestGoogleImageUsageRemainsWhenResultRejected(t *testing.T) {
	const part = `{"inlineData":{"mimeType":"image/png","data":"QUJD"}}`
	const good = `{"modelVersion":"example-image","responseId":"r","candidates":[{"content":{"role":"model","parts":[` + part + `]},"finishReason":"STOP"}],"usageMetadata":{"promptTokenCount":100,"promptTokensDetails":[{"modality":"IMAGE","tokenCount":98},{"modality":"TEXT","tokenCount":2}],"candidatesTokenCount":1120,"candidatesTokensDetails":[{"modality":"IMAGE","tokenCount":1120}],"thoughtsTokenCount":31,"totalTokenCount":1251,"serviceTier":"standard"}}`
	p := ai.PresetImage{Provider: "google", Model: "example-image", Variant: "google-1k", Ability: "editing"}
	read := func(raw string, ok bool) Result { return observeGoogle(p, []byte(raw), nil, ok) }
	got := read(good, true)
	require.True(t, got.Valid)
	require.Equal(t, []byte("ABC"), got.Image)
	require.Equal(t, "r", got.ID)
	require.Equal(t, ai.BillableModelUsage{MappingVersion: ai.PresetImageTokensV1, Complete: true, InputText: 2, InputImage: 98, OutputText: 31, OutputImage: 1120}, got.Usage)
	for _, status := range []bool{true, false} {
		require.Empty(t, read(strings.Replace(good, "example-image", "wrong", 1), status))
	}
	for _, raw := range []string{strings.Replace(good, part, part+","+part, 1), strings.Replace(good, "QUJD", "!bad", 1), strings.Replace(good, part, "12", 1), strings.Replace(good, "STOP", "OTHER", 1), strings.Replace(good, "image/png", "image/svg+xml", 1)} {
		out := read(raw, true)
		require.False(t, out.Valid)
		require.Equal(t, got.Usage, out.Usage)
	}
	out := read(good, false)
	require.False(t, out.Valid)
	require.Equal(t, got.Usage, out.Usage)
	for _, bad := range []string{strings.Replace(good, "1251", "1249", 1), strings.Replace(good, "standard", "priority", 1), strings.Replace(good, "98", "99", 1), strings.Replace(good, "IMAGE", "AUDIO", 1), strings.Replace(good, "1120", "-1", 1), strings.Replace(good, "promptTokenCount", "wrong", 1), strings.Replace(good, "thoughtsTokenCount", "cachedContentTokenCount", 1)} {
		out = read(bad, true)
		require.False(t, out.Valid)
		require.False(t, out.Usage.Complete)
	}
	out = read(`{"usageMetadata":{"promptTokenCount":17,"promptTokensDetails":[{"modality":"TEXT","tokenCount":17}],"candidatesTokenCount":0,"totalTokenCount":17}}`, false)
	require.False(t, out.Valid)
	require.True(t, out.Usage.Complete)
	require.Equal(t, int64(17), out.Usage.InputText)
}
