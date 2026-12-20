package testrates

import (
	"strings"
	"testing"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestGRSaiImagePriceIsPerRequest(t *testing.T) {
	const row = `{"cacheCost":0,"closeModel":false,"cost":2600,"costType":0,"errorReturn":true,"inputTokens":0,"maintenance":"","name":"gpt-image-7.4-flare","outputTokens":0,"type":"image","violationReturn":true}`
	const banana = `{"cacheCost":0,"closeModel":false,"cost":1400,"costType":0,"errorReturn":true,"inputTokens":0,"maintenance":"","name":"nano-banana-8","outputTokens":0,"type":"image","violationReturn":true}`
	parse := func(rows string) []ai.PresetImage {
		return grsaiImages([]byte(consoleSample(`7:["$",{"models":[` + rows + `]}]`)))
	}
	got := parse(row + "," + banana)
	require.Len(t, got, 4)
	for i, ability := range []string{"generation", "editing"} {
		expected := ai.PresetImage{Provider: "grsai", Model: "gpt-image-7.4-flare", Ability: ability, Variant: "grsai-gpt-v1", Rates: ai.OfficialModelRates{OutputImagePerItem: 130000}, Bound: ai.BillableModelUsage{MappingVersion: ai.PresetImageItemsV1, Complete: true, OutputImageItems: 1}}
		require.Equal(t, expected, got[i])
		require.True(t, got[i].Valid())
		expected.Model = "nano-banana-8"
		expected.Variant = "grsai-nano-v1"
		expected.Rates.OutputImagePerItem = 70000
		require.Equal(t, expected, got[i+2])
	}
	for _, pair := range [][2]string{
		{`"image"`, `"text"`}, {`"cost":2600`, `"cost":0`}, {`"cost":2600`, `"cost":1844674407370955161`},
		{`"cost":2600`, `"cost":99,"cost":2600`},
		{`"costType":0`, `"costType":1`}, {`"costType":0,`, ""},
		{`"inputTokens":0`, `"inputTokens":20`}, {`"outputTokens":0`, `"outputTokens":1`}, {`"cacheCost":0`, `"cacheCost":1`},
		{`"closeModel":false`, `"closeModel":true`}, {`"maintenance":""`, `"maintenance":"offline"`},
		{`"violationReturn":true`, `"violationReturn":false`}, {`"errorReturn":true`, `"errorReturn":false`},
		{"gpt-image-7.4-flare", "other-image"}, {"gpt-image-7.4-flare", "gpt-image-2/../probe"},
	} {
		require.Empty(t, parse(strings.Replace(row, pair[0], pair[1], 1)), pair)
	}
	require.Equal(t, got[2:], parse(row+","+banana+","+strings.Replace(row, "2600", "1200", 1)))
	bad := consoleSample(`{"models":[` + row + `]}`)
	require.Empty(t, grsaiImages([]byte(bad+bad)))
}
