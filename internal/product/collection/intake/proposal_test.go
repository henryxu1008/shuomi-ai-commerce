package intake

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProposalValidationReasonsDoNotIncludeProviderText(t *testing.T) {
	input := Materials{Photos: []string{strings.Repeat("a", 64)}}
	for _, tc := range []struct{ raw, code string }{
		{"not JSON with private text", "invalid_json"},
		{`{"secretProviderField":"private text"}`, "invalid_schema"},
		{`{"photos":[]}`, "image_reference"},
	} {
		_, err := DecodeProposal([]byte(tc.raw), input)
		require.ErrorIs(t, err, ErrInvalid)
		var issue ValidationIssue
		require.ErrorAs(t, err, &issue)
		require.Equal(t, tc.code, issue.Code)
		require.NotContains(t, IssueToken(err), "private text")
	}
}

func TestProposalDistinguishesEvidenceAndDuplicateSKU(t *testing.T) {
	id := strings.Repeat("a", 64)
	input := Materials{Photos: []string{id}, Notes: "36–37 A1，38–39 A1"}
	p := Proposal{
		Photos: []PhotoChoice{{ID: id, Use: "common", Reason: "Front view"}},
		Variants: []ProposedVariant{
			{Attributes: map[string]string{"Size": "36–37"}, SKU: "A1", Evidence: Evidence{Quote: "36–37 A1"}},
			{Attributes: map[string]string{"Size": "38–39"}, SKU: "A1", Evidence: Evidence{Quote: "38–39 A1"}},
		},
	}
	check := func(field, code string) {
		t.Helper()
		raw, err := json.Marshal(p)
		require.NoError(t, err)
		_, err = DecodeProposal(raw, input)
		require.ErrorIs(t, err, ErrInvalid)
		require.Equal(t, &ValidationIssue{field, code}, IssueFromToken(IssueToken(err)))
	}
	check("rows[1].sku", "duplicate_sku")
	p.Variants[1].SKU = "B2"
	check("rows[1].sku", "source_evidence")
	p.Variants[1].SKU = ""
	p.Variants[1].Attributes["Size"] = "38-39"
	check("rows[1].attributes", "source_evidence")
	p.Variants[1].Attributes["Size"] = "38–39"
	p.Title = &Suggestion{Value: "Slippers", Evidence: Evidence{Sources: []string{id}, Quote: "unverified OCR"}}
	check("title", "source_evidence")
}

func TestProposalTracksPhotoPurposeAndEvidence(t *testing.T) {
	ids := []string{strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)}
	ref := strings.Repeat("d", 64)
	in := Materials{Notes: "绿色 M，库存0，品牌无", Goal: "英语", Photos: ids, References: []string{ref}}
	p := Proposal{Title: &Suggestion{"Cotton jacket", Evidence{Sources: ids[:1]}}, Questions: []Suggestion{{"标签与资料不一致，请核实品牌", Evidence{Sources: []string{ids[2], ref}}}},
		Variants: []ProposedVariant{{Attributes: map[string]string{"颜色": "绿色", "尺码": "M"}, Evidence: Evidence{Quote: "绿色 M，库存0"}}}}
	for _, id := range ids {
		p.Photos = append(p.Photos, PhotoChoice{ID: id, Use: "common", Reason: "Shows garment detail"})
	}
	check := func(success bool) {
		data, _ := json.Marshal(p)
		_, err := DecodeProposal(data, in)
		if success {
			require.NoError(t, err)
		} else {
			require.Error(t, err)
		}
	}
	check(true)
	p.Variants[0].Attributes = nil
	check(false)
	p.Variants[0].Attributes = map[string]string{}
	check(true)
	p.Photos[0].ID = ref
	check(false)
	p.Photos[0].ID = ids[1]
	check(false)
	p.Photos[0].ID = ids[0]
	p.Photos[0].Use = "skip"
	check(true)
	p.Photos[0].Use = "variant"
	check(false)
	p.Photos[0].Variant = 1
	check(true)
	zero := int64(0)
	p.Variants[0].StockSuggestion = &StockSuggestion{Quantity: &zero, Evidence: "OCR 0"}
	check(false)
	p.Variants[0].StockSuggestion.Evidence = "库存0"
	check(true)
	p.Questions[0].Sources = []string{"unknown"}
	check(false)
	p.Questions = []Suggestion{{"需要实拍底部", Evidence{Sources: ids}}}
	check(true)
	p.Title.Value = "<img src=x>"
	check(false)
	p.Title.Value = "Coat"
	p.Photos = p.Photos[:2]
	check(false)
	_, err := DecodeProposal([]byte(`{"questions":[],"tool":"publish"}`), in)
	require.Error(t, err)
}
