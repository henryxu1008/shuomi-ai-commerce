package httpapi

import (
	"encoding/json"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/intake"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

func TestStructuredProposalKeepsCompleteTextTokens(t *testing.T) {
	for _, v := range []string{"ABC-123", "XXX_6789"} {
		notes := strings.Repeat("x", 508) + " " + v
		table := proposalSources(intake.Materials{Notes: notes}, "original")
		suffix := sourcePrefix("original")
		require.Equal(t, v, table.Text["N2"+suffix])
		require.Equal(t, notes, table.Text["N1"+suffix]+table.Text["N2"+suffix])
	}
}

func TestStructuredProposalRestoresOnlyOriginalEvidence(t *testing.T) {
	m := intake.Materials{Notes: "每款 USD 9.90。36–37 库存 34 件，38–39 库存 33 件，40–41 库存 33 件。", Goal: "English", Answers: "盒装", Photos: []string{strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)}, References: []string{strings.Repeat("d", 64)}}
	b, _ := json.Marshal(proposalSources(m, "snapshot-A"))
	require.NotContains(t, string(b), m.Photos[0])
	require.NotContains(t, string(b), m.References[0])
	template := `{"title":{"value":"Plush Slippers","sources":["P1@","R1@"],"text":""},"description":null,"brand":null,"attributes":[{"name":"Packaging","suggestion":{"value":"Box","sources":[],"text":"A1@"}}],"variants":[{"attributes":[{"name":"Size","value":"36–37"}],"sources":[],"text":"N1@","sku":"","price":{"amount":9.9,"currency":"USD","text":"N1@"},"stock":{"quantity":34,"text":"N1@"}},{"attributes":[{"name":"Size","value":"38–39"}],"sources":[],"text":"N1@","sku":"","price":{"amount":9.9,"currency":"USD","text":"N1@"},"stock":{"quantity":33,"text":"N1@"}},{"attributes":[{"name":"Size","value":"40–41"}],"sources":[],"text":"N1@","sku":"","price":{"amount":9.9,"currency":"USD","text":"N1@"},"stock":{"quantity":33,"text":"N1@"}}],"photos":[{"id":"P2@","use":"common","variant":0,"reason":"Use existing white background"},{"id":"P1@","use":"common","variant":0,"reason":"Context"},{"id":"P3@","use":"skip","variant":0,"reason":"Repeated angle"}],"questions":[{"value":"Confirm brand","sources":["P1@","R1@"],"text":""}],"gaps":[]}`
	sample := strings.ReplaceAll(template, "@", sourcePrefix("snapshot-A"))
	_, cross := decodeStructuredProposal([]byte(sample), m, "snapshot-B")
	require.Error(t, cross)
	decode := func(s string) (intake.Proposal, error) { return decodeStructuredProposal([]byte(s), m, "snapshot-A") }
	p, e := decode(sample)
	require.NoError(t, e)
	require.Equal(t, m.Photos[1], p.Photos[0].ID)
	require.Equal(t, []string{m.Photos[0], m.References[0]}, p.Questions[0].Sources)
	require.Nil(t, p.Brand)
	require.Equal(t, m.Answers, p.Attributes["Packaging"].Quote)
	require.Len(t, p.Variants, 3)
	for i, v := range p.Variants {
		require.Equal(t, 9.90, *v.PriceSuggestion.Amount)
		require.Equal(t, []int64{34, 33, 33}[i], *v.StockSuggestion.Quantity)
		require.Equal(t, m.Notes, v.StockSuggestion.Evidence)
	}
	for _, pair := range [][2]string{
		{`"id":"P2@"`, `"id":"R1@"`}, {`"id":"P2@"`, `"id":"P1@"`}, {`"id":"P2@"`, `"id":"P02@"`}, {`"P1@","R1@"`, `"P1@","P1@"`}, {`"P1@","R1@"`, `"P1@","R2@"`}, {`"text":"N1@"`, `"text":"goal"`},
		{`"currency":"USD","text":"N1@"`, `"currency":"USD","text":"R1@"`}, {`"quantity":34,"text":"N1@"`, `"quantity":34,"text":"P1@"`},
		{`"quantity":34`, `"quantity":null`}, {`"quantity":34`, `"quantity":0,"quantity":34`}, {`"amount":9.9`, `"amount":"9.90"`},
		{`"name":"Size","value":"36–37"`, `"name":"Size","value":"36–37"},{"name":"Size","value":"38–39"`},
		{`"brand":null,`, ``}, {`"gaps":[]`, `"gaps":[],"extra":"private text"`},
	} {
		altered := strings.ReplaceAll(strings.Replace(template, pair[0], pair[1], 1), "@", sourcePrefix("snapshot-A"))
		require.NotEqual(t, sample, altered)
		_, err := decode(altered)
		require.ErrorIs(t, err, intake.ErrInvalid, pair[0])
		require.NotContains(t, intake.IssueToken(err), "private text")
	}
}

func TestStructuredProposalUnknownTextReportsSafeField(t *testing.T) {
	m := intake.Materials{Notes: "One pair", Photos: []string{strings.Repeat("a", 64)}}
	table := proposalSources(m, "snapshot")
	bad := map[string]any{"value": "Pair", "text": "private-invalid-id", "sources": table.Photos}
	row := func(text string) any {
		return map[string]any{"attributes": []any{}, "sku": "", "price": nil, "stock": nil, "sources": table.Photos, "text": text}
	}
	for _, tc := range []struct {
		key, field string
		value      any
	}{
		{"title", "title", bad}, {"description", "description", bad}, {"brand", "brand", bad},
		{"attributes", "attributes", []any{map[string]any{"name": "private-attribute", "suggestion": bad}}},
		{"questions", "questions", []any{bad}}, {"gaps", "gaps", []any{bad}},
		{"variants", "rows[1].evidence", []any{row(""), row("private-invalid-id")}},
	} {
		t.Run(tc.key, func(t *testing.T) {
			wire := map[string]any{"title": nil, "brand": nil, "description": nil, "attributes": []any{}, "variants": []any{}, "photos": []any{map[string]any{"id": table.Photos[0], "variant": 0, "use": "common", "reason": "Front"}}, "gaps": []any{}, "questions": []any{}}
			wire[tc.key] = tc.value
			raw, err := json.Marshal(wire)
			require.NoError(t, err)
			_, err = decodeStructuredProposal(raw, m, "snapshot")
			require.ErrorIs(t, err, intake.ErrInvalid)
			token := intake.IssueToken(err)
			require.NotContains(t, token, "private")
			require.Equal(t, &intake.ValidationIssue{Field: tc.field, Code: "source_evidence"}, intake.IssueFromToken(token))
		})
	}
}
