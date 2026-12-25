package goalread

import (
	"encoding/json"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
)

func TestLocalInspectRequiresWholeCompleteAmazonPage(t *testing.T) {
	for _, tc := range []struct {
		name                             string
		count                            int
		mixed, shein, incomplete, hidden bool
		eligible                         bool
	}{
		{name: "two", count: 2, eligible: true},
		{name: "five", count: 5, eligible: true},
		{name: "empty"},
		{name: "one", count: 1},
		{name: "six", count: 6},
		{name: "paginated", count: 2, incomplete: true},
		{name: "hidden", count: 3, hidden: true},
		{name: "mixed", count: 2, mixed: true},
		{name: "shein", count: 2, shein: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := setup(t, tc.count)
			for i := range r.samples.Items {
				if tc.shein || tc.mixed && i == 1 {
					v := &r.samples.Items[i]
					v.Observation.Ref.Source.Kind = collection.SourceSHEINUSData
					v.EvidenceDigest = v.Observation.Ref.Digest()
				}
			}
			if tc.hidden {
				r.samples.Items[0].Observation = nil
			}
			if tc.incomplete {
				r.samples.NextCursor = uuid.NewString()
			}
			r.ok(DiscoverRef(), 0)
			r.ok(SamplesRef(), 1, "s1")
			page := r.observations[1]
			input, err := LocalInspectInput(page)
			require.NoError(t, err)
			if !tc.eligible {
				require.Nil(t, input)
				require.Len(t, r.audits, 2)
				return
			}
			require.Equal(t, page.CallID, input.CallID)
			require.Len(t, input.Refs, tc.count)
			for i, x := range input.Refs {
				require.Equal(t, "s"+strconv.Itoa(i+1), x)
			}
			// Even a forged complete-looking set cannot substitute another
			// row's original product or choose one product twice.
			o, err := parse(page)
			require.NoError(t, err)
			o.Proof.Pins[1].Choice.Selection.ItemID = o.Proof.Pins[0].Choice.Selection.ItemID
			page.Output, err = json.Marshal(o)
			require.NoError(t, err)
			_, err = LocalInspectInput(page)
			require.Error(t, err)
			require.Len(t, r.audits, 2)
		})
	}
}

func TestLocalInspectionDoesNotInventMissingComparableFields(t *testing.T) {
	gaps := missingQuoteFields(row{Gaps: []string{"shipping", "tax", "secret_internal_path"}})
	require.Contains(t, gaps, "展示报价未记录")
	require.Contains(t, gaps, "币种未记录")
	require.Contains(t, gaps, "包装数量未记录或无法核实")
	require.Contains(t, gaps, "销售单位未记录或无法核实")
	require.Contains(t, gaps, "无运费证据")
	require.Contains(t, gaps, "无税费证据")
	require.NotContains(t, gaps, "secret_internal_path")
}

func TestLocalInspectionLabelsSyntheticPriceBasisAndNeverInventsPrice(t *testing.T) {
	r := setup(t, 2)
	if r.samples.Items[1].Observation.Ref.Selection.ItemID < r.samples.Items[0].Observation.Ref.Selection.ItemID {
		r.samples.Items[0], r.samples.Items[1] = r.samples.Items[1], r.samples.Items[0]
	}
	r.samples.Items[0].Observation.PriceBasis = "synthetic_listing_offer"
	r.samples.Items[1].Observation.Price = nil
	r.ok(DiscoverRef(), 0)
	r.ok(SamplesRef(), 1, "s1")
	r.ok(InspectRef(), 2, "s1", "s2")
	d, p, out := r.observations[0], r.observations[1], r.observations[2]
	var err error
	p.ObservationInput, err = LocalSamplesInput(d)
	require.NoError(t, err)
	out.ObservationInput, err = LocalInspectInput(p)
	require.NoError(t, err)
	require.NoError(t, r.g.AuthorizeReadback(r.ctx, r.b, r.observations))
	text, err := DescribeLocalInspection(d, p, out)
	require.NoError(t, err)
	require.Contains(t, text, "合成样例展示价")
	require.Contains(t, text, "展示报价未记录")
	require.Contains(t, text, "部分报价口径字段不完整")
	require.NotRegexp(t, `(^|[^0-9.])0 USD`, text)
}
