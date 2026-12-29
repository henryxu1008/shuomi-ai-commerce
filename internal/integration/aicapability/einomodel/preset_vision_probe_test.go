package einomodel

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/stretchr/testify/require"
)

func TestVisionBrokerRequiresVerifiableUpstream(t *testing.T) {
	const model = "seller/future-model"
	for _, provider := range []string{"siliconflow", "grsai", "openrouter"} {
		p, ok := providerpreset.PlatformTextService(provider)
		require.True(t, ok)
		w, ok := NewAbilityProbe(provider, p.BaseURL(), model, "", "vision")
		require.Equal(t, provider == "openrouter", ok)
		if !ok {
			continue
		}
		for _, actual := range []string{"Seller", "Other"} {
			out := SendPlatformTest(t.Context(), w, ai.TextTestInvocationID("fixture"), "fake", time.Now().Add(time.Minute), func(context.Context) bool { return true }, openAIProbeTransport(func(r *http.Request) (*http.Response, error) {
				body, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				require.Contains(t, string(body), `"allow_fallbacks":false`)
				require.Contains(t, string(body), `"only":["seller"]`)
				reply := paidBailianResponse("RED")
				raw, err := io.ReadAll(reply.Body)
				require.NoError(t, err)
				reply.Body = io.NopCloser(strings.NewReader(strings.Replace(string(raw), `"future-model"`, `"seller/future-model","provider":"`+actual+`"`, 1)))
				return reply, nil
			}))
			require.Equal(t, actual == "Seller", out.Passed)
			require.Equal(t, actual == "Seller", out.Usage.Known)
		}
	}
}
func TestVisionPresetWire(t *testing.T) {
	for _, template := range providerpreset.Templates() {
		p, _ := providerpreset.Lookup(template)
		if p.Broker {
			continue
		}
		t.Run(template, func(t *testing.T) {
			wire, ok := NewAbilityProbe(p.BillingService, p.BaseURL(), "future-model", "", "vision")
			require.True(t, ok)
			_, ok = NewAbilityProbe(p.BillingService, p.BaseURL()+"/other", "future-model", "", "vision")
			require.False(t, ok)
			for _, answer := range []string{"Red", "RED and blue"} {
				observed := SendPlatformTest(t.Context(), wire, ai.TextTestInvocationID("fixture"), "fake", time.Now().Add(time.Minute), func(context.Context) bool { return true }, openAIProbeTransport(func(r *http.Request) (*http.Response, error) {
					require.Equal(t, presetEndpoint(p, "future-model"), r.URL.String())
					body, err := io.ReadAll(r.Body)
					require.NoError(t, err)
					require.Contains(t, string(body), "image/png")
					require.NotContains(t, string(body), "fake")
					require.False(t, strings.Contains(strings.ToLower(string(body)), "\"red\""))
					return presetReply(p.Protocol, answer), nil
				}))
				require.True(t, observed.Sent)
				require.True(t, observed.Usage.Known)
				require.Equal(t, answer == "Red", observed.Passed)
			}
		})
	}
}
