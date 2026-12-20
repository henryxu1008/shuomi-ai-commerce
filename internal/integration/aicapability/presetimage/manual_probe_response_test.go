package presetimage

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestGoogleUnpricedProbeCompletion(t *testing.T) {
	p := ai.PresetImage{Provider: "google", Model: "example-image", Variant: "google-1k", Ability: "generation", Rates: ai.OfficialModelRates{InputText: 1, OutputImage: 2}, Bound: ai.BillableModelUsage{MappingVersion: ai.PresetImageTokensV1, Complete: true, InputText: 16, OutputImage: 1000}}
	w, ok := Build(p, "sample", "")
	require.True(t, ok)
	const part = `{"inlineData":{"mimeType":"image/png","data":"QUJD"}}`
	for _, tc := range []struct {
		name, parts, finish string
		status              int
	}{
		{"complete", part, "STOP", 200},
		{"multi", part + "," + part, "STOP", 0},
		{"partial", part, "", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := `{"candidates":[{"content":{"parts":[` + tc.parts + `]},"finishReason":"` + tc.finish + `"}]}`
			out := Send(t.Context(), w, "sample", func(context.Context) bool { return true }, singleTransport(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(data))}, nil
			}))
			require.False(t, out.Valid)
			require.False(t, out.Usage.Complete)
			require.Equal(t, tc.status, out.ResponseStatus)
		})
	}
}
