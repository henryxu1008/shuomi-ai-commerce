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
	routerEP          = `{"model_id":"seller/future-9.0","provider_name":"Seller","tag":"seller","service_tier":null,"status":0,"supported_parameters":["max_tokens"],"context_length":200000,"max_prompt_tokens":100000,"pricing":` + routerSampleRates + `}`
)

func routerDetail(rows string) string {
	return `{"data":{"id":"seller/future-9.0","endpoints":[` + rows + `]}}`
}
func TestUnavailablePresetDetailIsNotAnEmptyDirectory(t *testing.T) {
	c := New(publicTransport(func(r *http.Request) (*http.Response, error) {
		require.Empty(t, r.Header.Get("Authorization"))
		return nil, context.DeadlineExceeded
	}))
	h, why := c.PublicHint(t.Context(), "openrouter", "seller/test", func(context.Context) bool { return true })
	require.Zero(t, h)
	require.Equal(t, "price-unavailable", why)
}

func TestRouterPublicHintsSeparateFromTextPriceAndAuthorization(t *testing.T) {
	calls := 0
	c := New(publicTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		require.Empty(t, r.Header.Get("Authorization"))
		require.Equal(t, providerpreset.OfficialTextPriceURL("openrouter"), r.URL.String())
		resp := publicReply(`{"data":[{"id":"seller/future","architecture":{"input_modalities":["text","image"],"output_modalities":["image"]}}]}`)
		resp.Header.Set("Content-Type", "application/json")
		return resp, nil
	}))
	allow := func(context.Context) bool { return true }
	h, why := c.PublicHint(t.Context(), "openrouter", "seller/future", allow)
	require.Equal(t, DirectoryHint{Generation: true, Editing: true}, h)
	require.Empty(t, why)
	h, why = c.PublicHint(t.Context(), "openrouter", "other/future", allow)
	require.Zero(t, h)
	require.Empty(t, why)
	h, why = c.PublicHint(t.Context(), "openrouter", "seller/future", func(context.Context) bool { return false })
	require.Zero(t, h)
	require.Equal(t, "account-changed", why)
	_, ok := c.Current("openrouter", "seller/future", time.Now())
	require.False(t, ok)
	require.Empty(t, c.PublicModels(t.Context(), "openrouter", allow))
	require.Equal(t, 1, calls)
}
func TestRouterIndexBeforeDetail(t *testing.T) {
	var targets []string
	endpoint := routerEP
	now := time.Now().UTC()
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
			return reply(routerDetail(endpoint)), nil
		default:
			t.Fatalf("unrecognized public request %q", r.URL.String())
			return nil, nil
		}
	}))
	c.now = func() time.Time { return now }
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
	now = now.Add(41 * time.Second)
	endpoint = strings.ReplaceAll(routerEP, "0.000008", "0.000009")
	_, why = c.Resolve(t.Context(), "openrouter", routerModel, allow)
	require.Equal(t, "price-missing", why)
	_, ok = c.Current("openrouter", routerModel, now)
	require.False(t, ok, "observed endpoint change must invalidate the unexpired offer")
}
func TestRouterExactProviderRate(t *testing.T) {
	row := parseSchedule("openrouter", []byte(routerIndex), time.Now()).rows[routerModel]
	proof := routerDetail(routerEP)
	require.True(t, routerMatches(&row, []byte(proof)))
	for _, bad := range []string{
		routerDetail(routerEP + "," + routerEP),
		strings.ReplaceAll(proof, "max_tokens", "temperature"),
		strings.ReplaceAll(proof, "supported_parameters", "unsupported"),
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
