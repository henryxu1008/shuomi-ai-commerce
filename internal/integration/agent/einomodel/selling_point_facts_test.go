package einomodel

import (
	"encoding/json"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/contentagent"
	p "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
)

func TestFactBackedSellingPointsRejectsUnboundOrRepeatedItems(t *testing.T) {
	sel := p.ContentSelection{TargetLanguage: "en-US", SellingPoints: true, SellingPointsCount: 2}
	facts := map[string]contentagent.SellingPointFactSource{
		"/title":              {Value: "Manual grinder with ceramic burrs", AllowFragment: true},
		"/description":        {Value: "Manual grinder for small batches", AllowFragment: true},
		"/attributes/0/value": {Value: "12 settings"},
	}
	for _, tc := range []struct {
		name   string
		points string
		refs   []sellingPointFact
		code   string
	}{
		{"valid", `["Ceramic burrs","12 grind settings"]`, []sellingPointFact{{"/title", "ceramic burrs"}, {"/attributes/0/value", "12 settings"}}, ""},
		{"missing reference", `["Ceramic burrs","12 grind settings"]`, []sellingPointFact{{"/title", "ceramic burrs"}}, "selling_point_fact_count"},
		{"wrong text count", `["Ceramic burrs"]`, []sellingPointFact{{"/title", "ceramic burrs"}, {"/attributes/0/value", "12 settings"}}, "selling_point_fact_count"},
		{"reused fact", `["Ceramic burrs","Burrs made of ceramic"]`, []sellingPointFact{{"/title", "ceramic burrs"}, {"/title", "ceramic burrs"}}, "duplicate_selling_point_fact"},
		{"same quote in two fields", `["Manual grinding","Operates by hand"]`, []sellingPointFact{{"/title", "Manual grinder"}, {"/description", "Manual grinder"}}, "duplicate_selling_point_fact"},
		{"overlapping evidence", `["Manual grinding","Operates by hand"]`, []sellingPointFact{{"/title", "Manual grinder"}, {"/title", "Manual"}}, "overlapping_selling_point_facts"},
		{"unknown field", `["Ceramic burrs","12 grind settings"]`, []sellingPointFact{{"/title", "ceramic burrs"}, {"/internal", "12 settings"}}, "unobserved_selling_point_fact"},
		{"changed value", `["Ceramic burrs","20 grind settings"]`, []sellingPointFact{{"/title", "ceramic burrs"}, {"/attributes/0/value", "20 settings"}}, "unobserved_selling_point_fact"},
		{"repeated copy", `["Ceramic burrs","CERAMIC  BURRS"]`, []sellingPointFact{{"/title", "ceramic burrs"}, {"/attributes/0/value", "12 settings"}}, "duplicate_or_empty_selling_point"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			action := sellingPointFactAction{
				Action: agent.Action{Kind: "propose", Candidate: p.Candidate{
					Changes: []p.FieldChange{{Field: "selling_points", Value: tc.points, EvidenceIDs: []string{"base-source"}}},
				}},
				SellingPointFacts: tc.refs,
			}
			body, err := json.Marshal(action)
			require.NoError(t, err)
			decoded, err := decodeFactBackedSellingPoints(string(body), sel, facts)
			if tc.code == "" {
				require.NoError(t, err)
				require.Equal(t, action.Candidate, decoded.Candidate)
			} else {
				var rejected *actionOutputError
				require.ErrorAs(t, err, &rejected)
				require.Equal(t, tc.code, rejected.Code)
			}
		})
	}
}

func TestSellingPointGapShowsCheckedCountsAndSpecificQuestions(t *testing.T) {
	sel := p.ContentSelection{TargetLanguage: "en-US", SellingPoints: true, SellingPointsCount: 2}
	facts := map[string]contentagent.SellingPointFactSource{"/attributes/0/value": {Value: "12 settings"}}
	const ref = `{"Field":"/attributes/0/value","Quote":"12 settings"}`
	const field = `{"Field":"豆仓容量","Question":"请补充容量和单位。"}`
	valid := `{"Kind":"interrupt","SellingPointFacts":[` + ref + `],"MissingEvidence":[` + field + `]}`
	action, err := decodeFactBackedSellingPoints(valid, sel, facts)
	require.NoError(t, err)
	require.Equal(t, []string{"已有 1 条有依据的卖点，还缺 1 条。", "豆仓容量。请补充容量和单位。"}, action.Unresolved)
	require.Empty(t, action.Candidate.Changes)

	empty := `{"Kind":"interrupt","SellingPointFacts":[],"MissingEvidence":[` + field + `]}`
	action, err = decodeFactBackedSellingPoints(empty, sel, facts)
	require.NoError(t, err)
	require.Equal(t, "已有 0 条有依据的卖点，还缺 2 条。", action.Unresolved[0])

	for _, raw := range []string{
		`{"Kind":"interrupt","Unresolved":["More information is needed."]}`,
		`{"Kind":"interrupt","SellingPointFacts":[],"Available":1,"MissingEvidence":[` + field + `]}`,
		`{"Kind":"interrupt","SellingPointFacts":[],"MissingEvidence":[{"Field":"豆仓容量","Question":""}]}`,
		`{"Kind":"interrupt","SellingPointFacts":[],"MissingEvidence":[` + field + `,` + field + `]}`,
		`{"Kind":"interrupt","SellingPointFacts":[` + ref + `,` + ref + `],"MissingEvidence":[` + field + `]}`,
		`{"Kind":"interrupt","SellingPointFacts":[],"MissingEvidence":[` + field + `],"Candidate":{"Changes":[{"Field":"selling_points","Value":"partial"}]}}`,
	} {
		_, err := decodeFactBackedSellingPoints(raw, sel, facts)
		require.Error(t, err)
	}
}

func TestSellingPointFactSourcesRequireAnActualMeasurement(t *testing.T) {
	for _, tc := range []struct {
		name, field, value string
		available          bool
	}{
		{"empty weight", "weight", `{}`, false},
		{"weight unit only", "weight", `{"unit":"g"}`, false},
		{"weight without unit", "weight", `{"value":250}`, false},
		{"measured weight", "weight", `{"value":250,"unit":"g"}`, true},
		{"empty dimensions", "dimensions", `{}`, false},
		{"dimensions unit only", "dimensions", `{"unit":"cm"}`, false},
		{"negative dimension", "dimensions", `{"width":-8,"height":20,"unit":"cm"}`, false},
		{"dimensions without unit", "dimensions", `{"height":20}`, false},
		{"measured height", "dimensions", `{"height":20,"unit":"cm"}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			prompt := `{"Input":{"History":[{"Output":{"snapshot":{"specifications":{"` + tc.field + `":` + tc.value + `}}}}]}}`
			sources, err := sellingPointFactSources([]byte(prompt))
			require.NoError(t, err)
			err = validateSellingPointFacts([]sellingPointFact{{"/specifications/" + tc.field, tc.value}}, sources)
			if tc.available {
				require.NoError(t, err)
				return
			}
			var rejected *actionOutputError
			require.ErrorAs(t, err, &rejected)
			require.Equal(t, "unobserved_selling_point_fact", rejected.Code)
		})
	}
}
