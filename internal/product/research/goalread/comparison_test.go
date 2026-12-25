package goalread

import (
	"encoding/json"
	"slices"
	"strconv"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/selection"
	"github.com/stretchr/testify/require"
)

func TestInspectRequiresDeclaredPackAndSalesUnitForEachQuote(t *testing.T) {
	attr := func(path, name, value string) selection.Fact {
		raw, e := json.Marshal(struct{ Name, Value string }{name, value})
		require.NoError(t, e)
		return selection.Fact{Path: path, Value: raw}
	}
	p1 := attr("attributes.0", "pack", "1 piece")
	p2 := attr("attributes.2", "pack", "2 pieces")
	piece := attr("attributes.1", "sales unit", "piece")
	box := attr("attributes.3", "sales unit", "box")
	both := []selection.Fact{p1, piece}
	for _, tc := range []struct {
		name        string
		left, right []selection.Fact
		status      string
	}{
		{"both records omit both fields", nil, nil, "PRICE_BASIS_INCOMPLETE"},
		{"one record lacks all terms", both, nil, "PRICE_BASIS_INCOMPLETE"},
		{"one record lacks a pack", both, []selection.Fact{piece}, "PRICE_BASIS_INCOMPLETE"},
		{"neither has a sales unit", []selection.Fact{p1}, []selection.Fact{p1}, "PRICE_BASIS_INCOMPLETE"},
		{"one record lacks a sales unit", both, []selection.Fact{p1}, "PRICE_BASIS_INCOMPLETE"},
		{"ambiguous pack on one record", both, []selection.Fact{p1, p2, piece}, "PRICE_BASIS_INCOMPLETE"},
		{"conflicting units within a record", []selection.Fact{p1, piece, box}, both, "PRICE_BASIS_INCOMPLETE"},
		{"identical unspecified count", []selection.Fact{attr("attributes.0", "pack", "assorted"), piece}, []selection.Fact{attr("attributes.0", "pack", "assorted"), piece}, "PRICE_BASIS_INCOMPLETE"},
		{"identical unspecified unit", []selection.Fact{p1, attr("attributes.1", "sales unit", "N/A")}, []selection.Fact{p1, attr("attributes.1", "sales unit", "N/A")}, "PRICE_BASIS_INCOMPLETE"},
		{"same free text is not a unit", []selection.Fact{p1, attr("attributes.1", "sales unit", "not provided")}, []selection.Fact{p1, attr("attributes.1", "sales unit", "not provided")}, "PRICE_BASIS_INCOMPLETE"},
		{"same placeholder in another language", []selection.Fact{p1, attr("attributes.1", "sales unit", "待补充")}, []selection.Fact{p1, attr("attributes.1", "sales unit", "待补充")}, "PRICE_BASIS_INCOMPLETE"},
		{"dimension not a sales unit", both, []selection.Fact{p1, attr("attributes.1", "measurement unit", "cm")}, "PRICE_BASIS_INCOMPLETE"},
		{"inferred units not confirmed", both, []selection.Fact{p1, piece, {Path: "attributes.1.uncertainty", Value: json.RawMessage("true")}}, "PRICE_BASIS_INCOMPLETE"},
		{"different confirmed packs", both, []selection.Fact{p2, piece}, "COMPARISON_BASIS_DIFFERS"},
		{"different confirmed units", both, []selection.Fact{p1, box}, "COMPARISON_BASIS_DIFFERS"},
		{"same confirmed basis", both, both, "READY"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := setup(t, 2)
			if r.samples.Items[1].Observation.Ref.Selection.ItemID < r.samples.Items[0].Observation.Ref.Selection.ItemID {
				r.samples.Items[0], r.samples.Items[1] = r.samples.Items[1], r.samples.Items[0]
			}
			a, b := r.samples.Items[0], r.samples.Items[1]
			r.facts = map[string][]selection.Fact{a.ID: tc.left, b.ID: tc.right}
			r.ok(DiscoverRef(), 0)
			r.ok(SamplesRef(), 1, "s1")
			out := r.ok(InspectRef(), 2, "s1", "s2")
			require.Equal(t, tc.status, out.Status)
			require.Len(t, out.Rows, 2)
			require.Equal(t, *a.Observation.Price, *out.Rows[0].Price)
			require.Equal(t, *b.Observation.Price, *out.Rows[1].Price)
			if tc.status == "READY" {
				require.NotContains(t, out.Warnings, "DO_NOT_RANK_BY_UNIT_PRICE")
			} else {
				require.Contains(t, out.Warnings, "DO_NOT_RANK_BY_UNIT_PRICE")
				require.Contains(t, out.Warnings, tc.status)
			}
			require.Equal(t, tc.status == "PRICE_BASIS_INCOMPLETE", out.Incomplete)
			discover, page, inspection := r.observations[0], r.observations[1], r.observations[2]
			var err error
			page.ObservationInput, err = LocalSamplesInput(discover)
			require.NoError(t, err)
			inspection.ObservationInput, err = LocalInspectInput(page)
			require.NoError(t, err)
			require.NoError(t, r.g.AuthorizeReadback(r.ctx, r.b, r.observations))
			text, err := DescribeLocalInspection(discover, page, inspection)
			require.NoError(t, err)
			require.Contains(t, text, a.Observation.Title)
			require.Contains(t, text, strconv.FormatFloat(*a.Observation.Price, 'f', -1, 64)+" "+a.Observation.Currency)
			require.Contains(t, text, strconv.FormatFloat(*b.Observation.Price, 'f', -1, 64)+" "+b.Observation.Currency)
			require.Contains(t, text, "不据此排名")
			require.NotContains(t, text, "inspectionDigest")
			if tc.status == "READY" {
				require.Contains(t, text, "已知字段上口径一致")
			} else {
				require.NotContains(t, text, "已知字段上口径一致")
			}
			if tc.status == "PRICE_BASIS_INCOMPLETE" {
				require.Contains(t, text, "部分报价口径字段不完整")
			}
			if slices.Contains(out.Warnings, "COMPARISON_BASIS_DIFFERS") {
				require.Contains(t, text, "报价比较口径不同")
			}
		})
	}
}
