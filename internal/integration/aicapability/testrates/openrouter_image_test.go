package testrates

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestRouterImageCatalogOnlySuppliesPublicIDs(t *testing.T) {
	card := `{"id":"seller/new-image","architecture":{"input_modalities":["text","image"],"output_modalities":["image"]},"endpoints":"/api/v1/images/models/seller/new-image/endpoints"}`
	doc := func(cards ...string) []byte { return []byte(`{"data":[` + strings.Join(cards, ",") + `]}`) }
	require.Equal(t, []string{"seller/new-image"}, routerImageIDs(doc(card)))
	require.Empty(t, routerImageIDs(doc(card, card)))
	onlyEdit := strings.Replace(card, `"architecture"`, `"supported_parameters":{"input_references":{"type":"range","min":1,"max":4}},"architecture"`, 1)
	require.Equal(t, DirectoryHint{Editing: true}, routerImageHints(doc(onlyEdit))["seller/new-image"])
	require.Empty(t, routerImageIDs(doc(strings.Replace(card, "/api/v1", "https://wrong.test", 1), strings.ReplaceAll(card, "seller/new-image", "seller/../path"), strings.Replace(card, `"output_modalities":["image"]`, `"output_modalities":["text"]`, 1))))
}

func TestRouterImageSingleEndpointAndReferencePrice(t *testing.T) {
	ep := `{"provider_name":"Seed","provider_tag":"seed","supported_parameters":{"resolution":{"type":"enum","values":["1K","2K"]},"aspect_ratio":{"type":"enum","values":["1:1"]},"n":{"type":"range","min":1,"max":4},"input_references":{"type":"range","min":0,"max":3}},"input_image_role":"edit","pricing":[{"billable":"output_image","unit":"image","cost_usd":0.04,"variant":"1k"},{"billable":"output_image","unit":"image","cost_usd":0.07,"variant":"2k"},{"billable":"input_image","unit":"image","cost_usd":0.005}],"input_modalities":[{"type":"text"},{"type":"image","supported_inputs":{"references":{"type":"integer","min":0,"max":3}}}],"output_modalities":[{"type":"image"}]}`
	doc := func(ends ...string) []byte {
		return []byte(`{"id":"seller/new-image","endpoints":[` + strings.Join(ends, ",") + `]}`)
	}
	for _, first := range []string{"generation", "editing"} {
		other, minRef := "editing", "0"
		if first == "editing" {
			other, minRef = "generation", "1"
		}
		h := imageRoundTrip(func(r *http.Request) (*http.Response, error) {
			body := string(doc(ep))
			if r.URL.String() == routerImageURL {
				body = `{"data":[{"id":"seller/new-image","architecture":{"input_modalities":["text","image"],"output_modalities":["image"]},"supported_parameters":{"input_references":{"type":"range","min":` + minRef + `,"max":` + minRef + `}},"endpoints":"/api/v1/images/models/seller/new-image/endpoints"}]}`
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		c := New(h)
		allow := func(context.Context) bool { return true }
		_, why := c.ResolveAbility(t.Context(), "openrouter", "seller/new-image", first, allow)
		require.Empty(t, why)
		_, ok := c.CurrentAbility("openrouter", "seller/new-image", other, time.Now())
		require.False(t, ok)
		_, why = c.ResolveAbility(t.Context(), "openrouter", "seller/new-image", other, allow)
		require.Equal(t, "unsupported-protocol", why)
	}
	rows := routerImages("seller/new-image", doc(ep))
	require.Len(t, rows, 2)
	for i, a := range []string{"generation", "editing"} {
		require.Equal(t, ai.PresetImage{Model: "seller/new-image", Provider: "openrouter", Variant: "router-1k", Route: "seed|Seed", Ability: a, Rates: ai.OfficialModelRates{OutputImagePerItem: 40000 + 5000*int64(i)}, Bound: ai.BillableModelUsage{Complete: true, MappingVersion: ai.PresetImageItemsV1, OutputImageItems: 1}}, rows[i])
	}
	require.Empty(t, routerImages("seller/other", doc(ep)))
	require.Empty(t, routerImages("seller/new-image", doc(ep, ep)))
	for _, invalid := range []string{strings.Replace(ep, `"1k"`, `"high"`, 1), strings.Replace(ep, `"2k"`, `"1k"`, 1), strings.Replace(ep, `"unit":"image"`, `"unit":"token"`, 1), strings.Replace(ep, "0.04", "-2", 1), strings.Replace(ep, "0.04", "0.00000001", 1), strings.Replace(ep, `"1:1"`, `"3:2"`, 1), strings.Replace(ep, `"1K"`, `"2K"`, 1), strings.Replace(ep, "seed", "a|b", 1)} {
		require.Empty(t, routerImages("seller/new-image", doc(invalid)), invalid)
	}
	for _, onlyGeneration := range []string{strings.Replace(ep, `"edit"`, `"style"`, 1), strings.Replace(ep, `"max":3`, `"max":0`, 1)} {
		out := routerImages("seller/new-image", doc(onlyGeneration))
		require.Len(t, out, 1)
		require.Equal(t, "generation", out[0].Ability)
	}
}
