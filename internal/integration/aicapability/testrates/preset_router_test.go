package testrates

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/stretchr/testify/require"
)

const (
	routerModel       = "seller/future-9.0"
	routerSampleRates = `{"prompt":"0.000002","completion":"0.000008","input_cache_read":"0.0000005","discount":0}`
	routerIndex       = `{"data":[{"id":"seller/future-9.0","architecture":{"input_modalities":["text","image"],"output_modalities":["text"]},"context_length":200000,"pricing":` + routerSampleRates + `}]}`
	routerEP          = `{"model_id":"seller/future-9.0","provider_name":"Seller","tag":"seller","service_tier":null,"status":0,"context_length":200000,"max_prompt_tokens":100000,"pricing":` + routerSampleRates + `}`
)

func routerDetail(rows string) string {
	return `{"data":{"id":"seller/future-9.0","endpoints":[` + rows + `]}}`
}
func TestRouterIndexBeforeDetail(t *testing.T) {
	var targets []string
	c := New(publicTransport(func(r *http.Request) (*http.Response, error) {
		targets = append(targets, r.URL.String())
		require.True(t, documentRequestAllowed(r))
		require.Empty(t, r.Header.Get("Authorization"))
		reply := func(value string) *http.Response {
			res := publicReply(value)
			res.Header.Set("Content-Type", "application/json")
			return res
		}
		switch r.URL.String() {
		case providerpreset.OfficialTextPriceURL("openrouter"):
			return reply(routerIndex), nil
		case routerPrefix + routerModel + "/endpoints":
			return reply(routerDetail(routerEP)), nil
		default:
			t.Fatalf("unrecognized public request %q", r.URL.String())
			return nil, nil
		}
	}))
	allow := func(context.Context) bool { return true }
	preview := c.Preview(t.Context(), "openrouter", []string{routerModel, "private/model"}, allow)
	require.Len(t, targets, 1)
	require.Len(t, preview, 1)
	require.Equal(t, int64(2_000_000), preview[routerModel].Input)
	require.Equal(t, int64(500_000), preview[routerModel].Cached)
	_, ok := c.Current("openrouter", routerModel, time.Now())
	require.False(t, ok)
	_, why := c.Resolve(t.Context(), "openrouter", "private/model", allow)
	require.Equal(t, "price-missing", why)
	require.Len(t, targets, 1)
	p, why := c.Resolve(t.Context(), "openrouter", routerModel, allow)
	require.Empty(t, why)
	require.Len(t, targets, 2)
	require.NotEqual(t, [32]byte{}, p.Detail)
	require.Equal(t, int64(100_000), p.EnterpriseMaxInput)
}
func TestRouterExactProviderRate(t *testing.T) {
	row := parseSchedule("openrouter", []byte(routerIndex), time.Now()).rows[routerModel]
	proof := routerDetail(routerEP)
	require.True(t, routerMatches(&row, []byte(proof)))
	for _, bad := range []string{
		routerDetail(routerEP + "," + routerEP),
		routerDetail(routerEP + "," + strings.ReplaceAll(routerEP, `"tag":"seller"`, `"tag":"seller/experimental"`)),
		strings.ReplaceAll(proof, "Seller", "Vendor"),
		strings.ReplaceAll(proof, "0.000008", "0.000009"),
		strings.ReplaceAll(proof, "0.0000005", "0.00000050000000001"),
		strings.ReplaceAll(proof, `"discount":0`, `"request":"0.0000001"`),
		strings.ReplaceAll(proof, `"discount":0`, `"prompt":"0.000007","discount":0,"prompt":"0.000002"`),
		strings.ReplaceAll(proof, `"discount":0`, `"input_cache_write":"0.0000001"`),
		strings.ReplaceAll(proof, "null", `"flex"`),
		strings.ReplaceAll(proof, `"status":0`, `"status":1`),
	} {
		require.False(t, routerMatches(&row, []byte(bad)), bad)
	}
}
