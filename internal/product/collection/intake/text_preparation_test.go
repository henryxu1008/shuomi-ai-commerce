package intake

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNativeTextPreparationKeepsIdentifiedPartialRowsWithoutChangingPhotoIntake(t *testing.T) {
	const raw = `{"title":"Tray","description":"","brand":null,"attributes":[],"variants":[{"attributes":[],"evidence":"SKU A","sku":"A","priceSuggestion":null,"stockSuggestion":null},{"attributes":[],"evidence":"SKU B","sku":"B","priceSuggestion":null,"stockSuggestion":null}],"questions":["Which colors?"]}`
	candidate, e := DecodeTextPreparation([]byte(raw), "Own tray SKU A and SKU B")
	require.NoError(t, e)
	require.Len(t, candidate.Rows, 2)
	require.Empty(t, candidate.Rows[0].Attributes)
	require.Empty(t, candidate.Rows[1].Attributes)
	canonical, e := json.Marshal(candidate)
	require.NoError(t, e)
	_, e = ReadTextPreparation(canonical, "Own tray SKU A and SKU B")
	require.NoError(t, e)
	_, e = Decode(canonical, Input{Notes: "Own tray SKU A and SKU B"})
	require.ErrorIs(t, e, ErrInvalid, "old photo intake does not inherit native partial mode")
	_, e = DecodeTextPreparation([]byte(strings.Replace(raw, `"sku":"B"`, `"sku":""`, 1)), "Own tray SKU A and SKU B")
	require.Error(t, e)
	_, e = DecodeTextPreparation([]byte(strings.Replace(raw, `"evidence":"SKU B","sku":"B"`, `"evidence":"SKU A","sku":"A"`, 1)), "Own tray SKU A and SKU B")
	require.Error(t, e)
	_, e = DecodeTextPreparation([]byte(raw), strings.Repeat("A", 4097))
	require.Error(t, e, "too much text is not silently truncated")
}
