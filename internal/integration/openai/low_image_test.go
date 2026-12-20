package openai

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLowImageWireAndUsage(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewGray(image.Rect(0, 0, 1024, 1024))))
	data := base64.StdEncoding.EncodeToString(buf.Bytes())
	ref := "data:image/png;base64," + data
	raw, err := LowImageBody("image-next", "paint", "")
	require.NoError(t, err)
	require.JSONEq(t, `{"model":"image-next","prompt":"paint","n":1,"size":"1024x1024","quality":"low","output_format":"png"}`, string(raw))
	raw, err = LowImageBody("image-next", "edit", ref)
	require.NoError(t, err)
	require.Contains(t, string(raw), ref)
	for _, v := range []string{"https://invalid.test", "data:image/jpeg;base64," + data, "data:image/png;base64,YQ=="} {
		_, err = LowImageBody("image-next", "edit", v)
		require.Error(t, err)
	}
	_, err = LowImageBody("image-next", strings.Repeat("a", 4097), "")
	require.Error(t, err)
	resp := `{"usage":{"input_tokens":20,"output_tokens":196,"total_tokens":216,"input_tokens_details":{"text_tokens":5,"image_tokens":15}},"data":[{"b64_json":"` + data + `"}]}`
	got, err := ObserveLowImage([]byte(resp), "image-next", true)
	require.NoError(t, err)
	require.NotEmpty(t, got.ImageBytes)
	require.NotEmpty(t, got.ResultDigest)
	inputOnly, err := ObserveLowImage([]byte(`{"error":{"code":"failed"},"usage":{"input_tokens":15000,"output_tokens":0,"total_tokens":15000,"input_tokens_details":{"text_tokens":100,"image_tokens":14900}}}`), "image-next", false)
	require.NoError(t, err)
	require.EqualValues(t, 15000, inputOnly.Usage.TotalTokens)
	require.NotEmpty(t, inputOnly.ResultUnavailable)
	for _, broken := range []string{strings.Replace(resp, "216", "217", 1), strings.Replace(resp, "image_tokens", "unknown", 1), strings.Replace(resp, "15", "14", 1)} {
		_, err = ObserveLowImage([]byte(broken), "image-next", true)
		require.Error(t, err)
	}
	for _, broken := range []string{strings.Replace(resp, data, "xxx", 1), strings.Replace(resp, `"`+data+`"`, "42", 1), strings.Replace(resp, `"data":`, `"quality":false,"data":`, 1), strings.Replace(resp, `"data":`, `"error":{"code":"failed"},"data":`, 1), strings.Replace(resp, `"data":`, `"model":"other","data":`, 1), strings.Replace(resp, `"data":[`, `"data":[{},`, 1)} {
		bad, err := ObserveLowImage([]byte(broken), "image-next", true)
		require.NoError(t, err)
		require.Empty(t, bad.ImageBytes)
		require.NotEmpty(t, bad.ResultUnavailable)
		require.EqualValues(t, 216, bad.Usage.TotalTokens)
	}
}
