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

func textCandidateWire(t *testing.T, rows []textVariant) []byte {
	t.Helper()
	raw, e := json.Marshal(textArguments{Title: "Tray", Variants: rows, Attributes: []textFact{}, Questions: []string{}})
	require.NoError(t, e)
	return raw
}

func TestNativeTextKeepsBlankAxisAndRejectsAnUnidentifiedEmptyRow(t *testing.T) {
	rows := []textVariant{
		{Attributes: []textAttribute{{Name: "Size", Value: ""}}, Evidence: "SKU A", SKU: "A"},
		{Attributes: []textAttribute{{Name: "Size", Value: ""}}, Evidence: "SKU B", SKU: "B"},
	}
	raw := textCandidateWire(t, rows)
	candidate, e := DecodeTextPreparation(raw, "SKU A and SKU B")
	require.NoError(t, e)
	require.Len(t, candidate.Rows, 2)
	require.Equal(t, map[string]string{"Size": ""}, candidate.Rows[0].Attributes)
	canonical, e := json.Marshal(candidate)
	require.NoError(t, e)
	_, e = ReadTextPreparation(canonical, "SKU A and SKU B")
	require.NoError(t, e)
	_, e = Decode(canonical, Input{Notes: "SKU A and SKU B"})
	require.ErrorIs(t, e, ErrInvalid)
	rows[1].SKU = ""
	_, e = DecodeTextPreparation(textCandidateWire(t, rows), "SKU A and SKU B")
	require.Error(t, e)
}

func TestNativeTextOnlyPrefillsExactSameRowMonetaryAndInventoryStatements(t *testing.T) {
	const notes = "Black M SKU BM USD 10 stock 0; White L SKU WL EUR 20 stock 8"
	rows := []textVariant{
		{Attributes: []textAttribute{{"Color", "Black"}, {"Size", "M"}}, Evidence: "Black M SKU BM USD 10 stock 0", SKU: "BM", PriceSuggestion: &PriceSuggestion{Amount: new(20.0), Currency: "EUR", Evidence: "EUR 20"}, StockSuggestion: &StockSuggestion{Quantity: new(int64(8)), Evidence: "stock 8"}},
		{Attributes: []textAttribute{{"Color", "White"}, {"Size", "L"}}, Evidence: "White L SKU WL EUR 20 stock 8", SKU: "WL", PriceSuggestion: &PriceSuggestion{Amount: new(20.0), Currency: "EUR", Evidence: "EUR 20"}, StockSuggestion: &StockSuggestion{Quantity: new(int64(8)), Evidence: "stock 8"}},
	}
	got, e := DecodeTextPreparation(textCandidateWire(t, rows), notes)
	require.NoError(t, e)
	require.Nil(t, got.Rows[0].PriceSuggestion)
	require.Nil(t, got.Rows[0].StockSuggestion)
	require.NotNil(t, got.Rows[1].PriceSuggestion)
	require.Equal(t, 20.0, *got.Rows[1].PriceSuggestion.Amount)
	require.NotNil(t, got.Rows[1].StockSuggestion)
	require.EqualValues(t, 8, *got.Rows[1].StockSuggestion.Quantity)
	// Existing legacy intake still treats source snippets as human suggestions.
	original := Candidate{Title: "Tray", Rows: []Row{
		{Attributes: map[string]string{"Color": "Black", "Size": "M"}, Evidence: rows[0].Evidence, SKU: "BM", PriceSuggestion: rows[0].PriceSuggestion, StockSuggestion: rows[0].StockSuggestion},
		{Attributes: map[string]string{"Color": "White", "Size": "L"}, Evidence: rows[1].Evidence, SKU: "WL", PriceSuggestion: rows[1].PriceSuggestion, StockSuggestion: rows[1].StockSuggestion},
	}}
	legacy, e := json.Marshal(original)
	require.NoError(t, e)
	_, e = Decode(legacy, Input{Notes: notes})
	require.NoError(t, e)
	_, e = ReadTextPreparation(legacy, notes)
	require.Error(t, e, "readback cannot accept unnormalized cross-row suggestions")
	// Keep the actual present zero, not a guessed one.
	rows[0].PriceSuggestion = &PriceSuggestion{Amount: new(10.0), Currency: "USD", Evidence: "USD 10"}
	rows[0].StockSuggestion = &StockSuggestion{Quantity: new(int64(0)), Evidence: "stock 0"}
	got, e = DecodeTextPreparation(textCandidateWire(t, rows), notes)
	require.NoError(t, e)
	require.Equal(t, 10.0, *got.Rows[0].PriceSuggestion.Amount)
	require.EqualValues(t, 0, *got.Rows[0].StockSuggestion.Quantity)
	rows[0].PriceSuggestion.Amount = new(20.0)
	rows[0].StockSuggestion.Quantity = new(int64(8))
	got, e = DecodeTextPreparation(textCandidateWire(t, rows), notes)
	require.NoError(t, e)
	require.Nil(t, got.Rows[0].PriceSuggestion)
	require.Nil(t, got.Rows[0].StockSuggestion)
}

func TestNativeTextKeepsActualSingleAxisGroupsNotSpeculativeCartesianRows(t *testing.T) {
	rows := []textVariant{
		{Attributes: []textAttribute{{"Color", "Black"}, {"Size", "M"}}, Evidence: "Colors Black White sizes M L"},
		{Attributes: []textAttribute{{"Color", "White"}, {"Size", "L"}}, Evidence: "Colors Black White sizes M L"},
	}
	_, e := DecodeTextPreparation(textCandidateWire(t, rows), "Colors Black White sizes M L")
	require.Error(t, e)
	rows[1].Attributes = []textAttribute{{"Color", "Black"}, {"Size", "L"}}
	rows[0].Evidence = "Black M/L USD 10"
	rows[1].Evidence = rows[0].Evidence
	rows[0].PriceSuggestion = &PriceSuggestion{Amount: new(10.0), Currency: "USD", Evidence: "USD 10"}
	rows[1].PriceSuggestion = rows[0].PriceSuggestion
	rows = append(rows, textVariant{Attributes: []textAttribute{{"Color", "White"}, {"Size", "M"}}, Evidence: "White M"})
	got, e := DecodeTextPreparation(textCandidateWire(t, rows), "Black M/L USD 10 and White M")
	require.NoError(t, e)
	require.Len(t, got.Rows, 3)
	require.Equal(t, "L", got.Rows[1].Attributes["Size"])
	require.Nil(t, got.Rows[0].PriceSuggestion)
	require.Nil(t, got.Rows[1].PriceSuggestion)
	rows[0].Evidence = "Black M L"
	rows[1].Evidence = rows[0].Evidence
	rows[0].PriceSuggestion = nil
	rows[1].PriceSuggestion = nil
	_, e = DecodeTextPreparation(textCandidateWire(t, rows), "Black M L and White M")
	require.Error(t, e)
}

func TestNativeTextAmbiguousQuoteKeepsOnlyExplicitSKUIdentities(t *testing.T) {
	const notes = "SKU BM Black M and SKU WL White L USD 10 stock 0"
	rows := []textVariant{
		{Attributes: []textAttribute{{"Color", "Black"}, {"Size", "M"}}, Evidence: notes, SKU: "BM", PriceSuggestion: &PriceSuggestion{Amount: new(10.0), Currency: "USD", Evidence: "USD 10"}},
		{Attributes: []textAttribute{{"Color", "White"}, {"Size", "L"}}, Evidence: notes, SKU: "WL", StockSuggestion: &StockSuggestion{Quantity: new(int64(0)), Evidence: "stock 0"}},
	}
	got, e := DecodeTextPreparation(textCandidateWire(t, rows), notes)
	require.NoError(t, e)
	require.Len(t, got.Rows, 2)
	require.Equal(t, "BM", got.Rows[0].SKU)
	require.Equal(t, "WL", got.Rows[1].SKU)
	for _, r := range got.Rows {
		require.Equal(t, map[string]string{"Color": "", "Size": ""}, r.Attributes)
		require.Nil(t, r.PriceSuggestion)
		require.Nil(t, r.StockSuggestion)
	}
	// Clearly distinct SKU evidence cannot legitimize a duplicated complete combination.
	rows[0].Evidence = "Black M SKU BM"
	rows[1].Evidence = "Black M SKU WL"
	rows[1].Attributes = rows[0].Attributes
	rows[0].PriceSuggestion = nil
	rows[1].StockSuggestion = nil
	_, e = DecodeTextPreparation(textCandidateWire(t, rows), "Black M SKU BM and Black M SKU WL")
	require.Error(t, e)
}

func TestNativeTextUnknownRangeCurrencyAndNumericFragmentsAreNotAutofilled(t *testing.T) {
	for _, trial := range []struct {
		note, priceQuote, stockQuote string
		amount                       float64
		quantity                     int64
		currency                     string
	}{
		{"SKU Q USD 100 stock 10", "USD 10", "stock 1", 10, 1, "USD"},
		{"SKU Q USD 10.50 stock 5", "USD 10", "stock 5", 10, 4, "USD"},
		{"SKU Q USD 10-20 stock 0-5", "USD 10", "stock 0", 10, 0, "USD"},
		{"SKU Q USD 10 or EUR 20 stock 0 or stock 8", "USD 10", "stock 0", 10, 0, "USD"},
		{"SKU Q $10 size 0", "$10", "size 0", 10, 0, "USD"},
	} {
		row := textVariant{Attributes: []textAttribute{}, Evidence: trial.note, SKU: "Q", PriceSuggestion: &PriceSuggestion{Amount: &trial.amount, Currency: trial.currency, Evidence: trial.priceQuote}, StockSuggestion: &StockSuggestion{Quantity: &trial.quantity, Evidence: trial.stockQuote}}
		got, e := DecodeTextPreparation(textCandidateWire(t, []textVariant{row}), trial.note)
		require.NoError(t, e, trial.note)
		require.Nil(t, got.Rows[0].PriceSuggestion, trial.note)
		require.Nil(t, got.Rows[0].StockSuggestion, trial.note)
	}
	// A numeric SKU and an inventory statement before the price are not
	// competing currency or specification statements.
	r := textVariant{Attributes: []textAttribute{}, Evidence: "SKU 123 stock 0 USD 10", SKU: "123", PriceSuggestion: &PriceSuggestion{Amount: new(10.0), Currency: "USD", Evidence: "USD 10"}, StockSuggestion: &StockSuggestion{Quantity: new(int64(0)), Evidence: "stock 0"}}
	got, e := DecodeTextPreparation(textCandidateWire(t, []textVariant{r}), r.Evidence)
	require.NoError(t, e)
	require.NotNil(t, got.Rows[0].PriceSuggestion)
	require.NotNil(t, got.Rows[0].StockSuggestion)
}

func TestNativeTextNumericSpecificationAndDeclarationSpansAreCanonical(t *testing.T) {
	const notes = "Black 10/20 USD 30 stock 40 and White 30; Blue 40"
	rows := []textVariant{
		{Attributes: []textAttribute{{"Color", "Black"}, {"Size", "10"}}, Evidence: "Black 10/20 USD 30 stock 40", PriceSuggestion: &PriceSuggestion{Amount: new(30.0), Currency: "USD", Evidence: "USD 30"}, StockSuggestion: &StockSuggestion{Quantity: new(int64(40)), Evidence: "stock 40"}},
		{Attributes: []textAttribute{{"Color", "Black"}, {"Size", "20"}}, Evidence: "Black 10/20 USD 30 stock 40", PriceSuggestion: &PriceSuggestion{Amount: new(30.0), Currency: "USD", Evidence: "USD 30"}, StockSuggestion: &StockSuggestion{Quantity: new(int64(40)), Evidence: "stock 40"}},
		{Attributes: []textAttribute{{"Color", "White"}, {"Size", "30"}}, Evidence: "White 30"},
		{Attributes: []textAttribute{{"Color", "Blue"}, {"Size", "40"}}, Evidence: "Blue 40"},
	}
	got, err := DecodeTextPreparation(textCandidateWire(t, rows), notes)
	require.NoError(t, err)
	require.Len(t, got.Rows, 4)
	require.Equal(t, "10", got.Rows[0].Attributes["Size"])
	require.Equal(t, "20", got.Rows[1].Attributes["Size"])
	require.Nil(t, got.Rows[0].PriceSuggestion)
	require.Nil(t, got.Rows[0].StockSuggestion)
	require.Nil(t, got.Rows[1].PriceSuggestion)
	require.Nil(t, got.Rows[1].StockSuggestion)
	canonical, err := json.Marshal(got)
	require.NoError(t, err)
	for i := 0; i < 2; i++ {
		read, err := ReadTextPreparation(canonical, notes)
		require.NoError(t, err)
		encoded, err := json.Marshal(read)
		require.NoError(t, err)
		require.Equal(t, canonical, encoded)
	}

	// Prefix ISO declaration is not a suffix declaration of the preceding
	// numeric size; both native labels and bare compact values work.
	for _, quote := range []string{"Black 10 USD 30 stock 0", "Black size 10 USD 30 stock 0", "Black 10 30 USD stock 0"} {
		row := textVariant{Attributes: []textAttribute{{"Color", "Black"}, {"Size", "10"}}, Evidence: quote,
			PriceSuggestion: &PriceSuggestion{Amount: new(30.0), Currency: "USD", Evidence: "USD 30"}, StockSuggestion: &StockSuggestion{Quantity: new(int64(0)), Evidence: "stock 0"}}
		if strings.Contains(quote, "30 USD") {
			row.PriceSuggestion.Evidence = "30 USD"
		}
		got, err := DecodeTextPreparation(textCandidateWire(t, []textVariant{row}), quote)
		require.NoError(t, err, quote)
		require.Equal(t, "10", got.Rows[0].Attributes["Size"], quote)
		require.NotNil(t, got.Rows[0].PriceSuggestion, quote)
		require.EqualValues(t, 30, *got.Rows[0].PriceSuggestion.Amount)
		require.NotNil(t, got.Rows[0].StockSuggestion, quote)
		require.EqualValues(t, 0, *got.Rows[0].StockSuggestion.Quantity)
	}
}

func TestNativeTextGroupedNumberFragmentsAreNotDeclaredFacts(t *testing.T) {
	for _, trial := range []struct{ quote, price, stock string }{
		{"SKU A 1,000 USD 1,000 in stock", "000 USD", "000 in stock"},
		{"SKU A 1.000 USD 1.000 in stock", "000 USD", "000 in stock"},
		{"SKU A 1/000 USD 1/000 in stock", "000 USD", "000 in stock"},
		{"SKU A USD 0,100 stock 0,100", "USD 0", "stock 0"},
	} {
		row := textVariant{Attributes: []textAttribute{}, Evidence: trial.quote, SKU: "A",
			PriceSuggestion: &PriceSuggestion{Amount: new(0.0), Currency: "USD", Evidence: trial.price}, StockSuggestion: &StockSuggestion{Quantity: new(int64(0)), Evidence: trial.stock}}
		got, err := DecodeTextPreparation(textCandidateWire(t, []textVariant{row}), trial.quote)
		require.NoError(t, err, trial.quote)
		require.Equal(t, "A", got.Rows[0].SKU)
		require.Nil(t, got.Rows[0].PriceSuggestion, trial.quote)
		require.Nil(t, got.Rows[0].StockSuggestion, trial.quote)
	}
}

func TestNativeTextRequiresClosedRowEvidenceEvenWhenModelOmitsOtherRows(t *testing.T) {
	// The model supplied only BM. A second candidate is not needed to
	// detect the unclaimed other SKU, price statement, or negated prose.
	for _, quote := range []string{
		"Black M SKU BM and White L SKU WL EUR 20 stock 8",
		"Black M SKU BM price not EUR 20 stock 8",
		"Black M SKU BM EUR 20 or 30 stock 8",
		"Black M SKU BM EUR 20 inventory not stock 8",
	} {
		row := textVariant{Attributes: []textAttribute{{"Color", "Black"}, {"Size", "M"}}, Evidence: quote, SKU: "BM",
			PriceSuggestion: &PriceSuggestion{Amount: new(20.0), Currency: "EUR", Evidence: "EUR 20"},
			StockSuggestion: &StockSuggestion{Quantity: new(int64(8)), Evidence: "stock 8"}}
		got, err := DecodeTextPreparation(textCandidateWire(t, []textVariant{row}), quote)
		require.NoError(t, err, quote)
		require.Equal(t, "BM", got.Rows[0].SKU)
		require.Equal(t, map[string]string{"Color": "", "Size": ""}, got.Rows[0].Attributes, quote)
		require.Nil(t, got.Rows[0].PriceSuggestion, quote)
		require.Nil(t, got.Rows[0].StockSuggestion, quote)
	}
	// A bare list of alternative axes must not prove even one combination
	// when the model silently omitted all of the other candidates.
	row := textVariant{Attributes: []textAttribute{{"Color", "Black"}, {"Size", "M"}}, Evidence: "Colors Black White sizes M L"}
	_, err := DecodeTextPreparation(textCandidateWire(t, []textVariant{row}), row.Evidence)
	require.Error(t, err)
	// Explicit field labels do not support swapping model-proposed values.
	row = textVariant{Attributes: []textAttribute{{"Color", "BM"}}, Evidence: "SKU BM Color WL", SKU: "WL"}
	_, err = DecodeTextPreparation(textCandidateWire(t, []textVariant{row}), row.Evidence)
	require.Error(t, err)
}

func TestNativeTextExplicitPluralAxisLabelPreservesNumericGroup(t *testing.T) {
	const notes = "Black sizes 10/11 USD 12; White size 12 SKU W12"
	rows := []textVariant{
		{Attributes: []textAttribute{{"Color", "Black"}, {"Size", "10"}}, Evidence: "Black sizes 10/11 USD 12", PriceSuggestion: &PriceSuggestion{Amount: new(12.0), Currency: "USD", Evidence: "USD 12"}},
		{Attributes: []textAttribute{{"Color", "Black"}, {"Size", "11"}}, Evidence: "Black sizes 10/11 USD 12", PriceSuggestion: &PriceSuggestion{Amount: new(12.0), Currency: "USD", Evidence: "USD 12"}},
		{Attributes: []textAttribute{{"Color", "White"}, {"Size", "12"}}, Evidence: "White size 12 SKU W12", SKU: "W12"},
	}
	got, err := DecodeTextPreparation(textCandidateWire(t, rows), notes)
	require.NoError(t, err)
	require.Len(t, got.Rows, 3)
	require.Equal(t, "10", got.Rows[0].Attributes["Size"])
	require.Equal(t, "11", got.Rows[1].Attributes["Size"])
	require.Equal(t, "12", got.Rows[2].Attributes["Size"])
	require.Nil(t, got.Rows[0].PriceSuggestion)
	require.Nil(t, got.Rows[1].PriceSuggestion)
	canonical, err := json.Marshal(got)
	require.NoError(t, err)
	read, err := ReadTextPreparation(canonical, notes)
	require.NoError(t, err)
	encoded, err := json.Marshal(read)
	require.NoError(t, err)
	require.Equal(t, canonical, encoded)
}

func TestNativeTextNumericSuggestionsRequireCompleteOriginalStatement(t *testing.T) {
	for _, trial := range []struct{ notes, quote, evidence string }{
		{"SKU A USD 10-20", "SKU A USD 10", "USD 10"},
		{"SKU A USD 10 or USD20", "SKU A USD 10", "USD 10"},
		{"not USD 10 SKU A", "USD 10 SKU A", "USD 10"},
		{"SKU A USD 10, or USD 20", "SKU A USD 10", "USD 10"},
		{"SKU A 1,000 USD", "000 USD", "000 USD"},
	} {
		row := textVariant{Attributes: []textAttribute{}, Evidence: trial.quote, SKU: "A",
			PriceSuggestion: &PriceSuggestion{Amount: new(10.0), Currency: "USD", Evidence: trial.evidence}}
		// The quote containing only a currency fragment cannot even establish
		// the SKU; the other cropped statements can retain their SKU.
		if trial.quote == "000 USD" {
			_, err := DecodeTextPreparation(textCandidateWire(t, []textVariant{row}), trial.notes)
			require.Error(t, err)
			continue
		}
		got, err := DecodeTextPreparation(textCandidateWire(t, []textVariant{row}), trial.notes)
		require.NoError(t, err, trial.notes)
		require.Equal(t, "A", got.Rows[0].SKU)
		require.Nil(t, got.Rows[0].PriceSuggestion, trial.notes)
		canonical, err := json.Marshal(got)
		require.NoError(t, err)
		_, err = ReadTextPreparation(canonical, trial.notes)
		require.NoError(t, err)
	}
	row := textVariant{Attributes: []textAttribute{}, Evidence: "SKU A USD 10 stock 0", SKU: "A",
		PriceSuggestion: &PriceSuggestion{Amount: new(10.0), Currency: "USD", Evidence: "USD 10"},
		StockSuggestion: &StockSuggestion{Quantity: new(int64(0)), Evidence: "stock 0"}}
	for _, notes := range []string{row.Evidence, "Prepare this product;\t" + row.Evidence + " \nOther text", "Prepare this product\r\n" + row.Evidence + "；", "First;  " + row.Evidence + "  ;Last"} {
		got, err := DecodeTextPreparation(textCandidateWire(t, []textVariant{row}), notes)
		require.NoError(t, err, notes)
		require.NotNil(t, got.Rows[0].PriceSuggestion, notes)
		require.NotNil(t, got.Rows[0].StockSuggestion, notes)
		require.EqualValues(t, 0, *got.Rows[0].StockSuggestion.Quantity)
	}
	for _, notes := range []string{"No final values, " + row.Evidence, row.Evidence + "-5", row.Evidence + " or stock 3"} {
		got, err := DecodeTextPreparation(textCandidateWire(t, []textVariant{row}), notes)
		require.NoError(t, err, notes)
		require.Nil(t, got.Rows[0].PriceSuggestion, notes)
		require.Nil(t, got.Rows[0].StockSuggestion, notes)
	}
}
