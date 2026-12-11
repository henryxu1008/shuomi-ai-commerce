package einomodel

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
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
			decoded, err := decodeFactBackedSellingPoints(string(body), sel, facts, nil)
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
	action, err := decodeFactBackedSellingPoints(valid, sel, facts, nil)
	require.NoError(t, err)
	require.Equal(t, []string{"已有 1 条有依据的卖点，还缺 1 条。", "豆仓容量。请补充容量和单位。"}, action.Unresolved)
	require.Empty(t, action.Candidate.Changes)

	empty := `{"Kind":"interrupt","SellingPointFacts":[],"MissingEvidence":[` + field + `]}`
	action, err = decodeFactBackedSellingPoints(empty, sel, facts, nil)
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
		_, err := decodeFactBackedSellingPoints(raw, sel, facts, nil)
		require.Error(t, err)
	}
}

func TestConfirmedSellingPointDraftRequiresReviewedReferences(t *testing.T) {
	selection := p.ContentSelection{TargetLanguage: "en-US", SellingPoints: true, SellingPointsCount: 2}
	sources := map[string]contentagent.SellingPointFactSource{
		"/attributes/0/value": {Value: "ceramic"},
		"/attributes/1/value": {Value: "12 settings"},
		"/description":        {Value: "Packed in blue", AllowFragment: true},
	}
	approved := []contentagent.SellingPointFact{
		{Field: "/attributes/0/value", Quote: "ceramic"},
		{Field: "/attributes/1/value", Quote: "12 settings"},
	}
	candidate := p.Candidate{Changes: []p.FieldChange{{
		Field: "selling_points", Value: `["Ceramic grinding burrs","12 grind settings"]`, EvidenceIDs: []string{"source"},
	}}}
	for _, tc := range []struct {
		name, kind, code string
		facts            []sellingPointFact
	}{
		{"complete", "propose", "", approved},
		{"missed citation", "propose", "confirmed_selling_point_references_incomplete", approved[:1]},
		{"claims missing evidence", "interrupt", "confirmed_selling_point_references_incomplete", approved[:1]},
		{"switches to an unconfirmed fact", "propose", "unconfirmed_selling_point_reference", []sellingPointFact{approved[0], {Field: "/description", Quote: "blue"}}},
		{"counts a citation twice", "propose", "duplicate_selling_point_fact", []sellingPointFact{approved[0], approved[0]}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output := sellingPointFactAction{Action: agent.Action{Kind: tc.kind}, SellingPointFacts: tc.facts}
			if tc.kind == "propose" {
				output.Candidate = candidate
			} else {
				output.MissingEvidence = []sellingPointMissingEvidence{{Field: "容量", Question: "请补充容量。"}}
			}
			raw, err := json.Marshal(output)
			require.NoError(t, err)
			action, err := decodeFactBackedSellingPoints(string(raw), selection, sources, approved)
			if tc.code == "" {
				require.NoError(t, err)
				require.Equal(t, candidate, action.Candidate)
				return
			}
			var outputError *actionOutputError
			require.ErrorAs(t, err, &outputError)
			require.Equal(t, tc.code, outputError.Code)
			require.Empty(t, action.Unresolved)
			require.Empty(t, action.Candidate.Changes)
		})
	}
}

func TestConfirmedSellingPointInventoryWithSavedGrinder(t *testing.T) {
	fixture, err := os.ReadFile("../../../app/httpapi/testdata/issue132_title_pilot_v1/cases.json")
	require.NoError(t, err)
	var cases []struct {
		ID     string `json:"case_id"`
		Source struct {
			ProductCandidate struct {
				Title, Description string
				Attributes         map[string]string
			}
			RawReference struct{ ReferenceID string }
		}
	}
	require.NoError(t, json.Unmarshal(fixture, &cases))
	for _, row := range cases {
		if row.ID != "I132-A01" {
			continue
		}
		binding := agent.Binding{ProductKey: row.ID, CatalogVersion: "1", PublicationID: "published-I132-A01"}
		product := row.Source.ProductCandidate
		attributes := []map[string]string{}
		for _, name := range []string{"burr_material", "grind_settings", "handle_material"} {
			attributes = append(attributes, map[string]string{"name": name, "value": product.Attributes[name]})
		}
		raw, err := json.Marshal(map[string]any{
			"product_key": binding.ProductKey, "catalog_version": binding.CatalogVersion, "catalog_publication_id": binding.PublicationID,
			"snapshot": map[string]any{"title": product.Title, "description": product.Description, "attributes": attributes,
				"sources": []map[string]string{{"detail": row.Source.RawReference.ReferenceID}}},
		})
		require.NoError(t, err)
		inventory := &contentagent.ConfirmedSellingPointEvidence{
			Facts: []contentagent.SellingPointFact{
				{Field: "/attributes/0/value", Quote: "ceramic"},
				{Field: "/attributes/1/value", Quote: "12 settings"},
				{Field: "/attributes/2/value", Quote: "beech"},
				{Field: "/description", Quote: "by hand"},
				{Field: "/description", Quote: "small-batch coffee preparation"},
			},
			Question: "请补充豆仓可装入的咖啡豆重量，并注明单位。",
		}
		work := aiworkbench.ProductTaskContext{ConfirmedSellingPointEvidence: inventory}
		profile := aicapability.ModelProfile{AdapterKind: "bailian-responses", AdapterPolicyVersion: aicapability.BailianBuyerCopyVerificationPolicy,
			PromptVersion: agentconfig.BailianScopedContentPromptVersion, OutputSchemaVersion: agentconfig.ContentConfirmedSellingPointsActionVersion}
		evidence := []boundedContentEvidence{{Tool: contentagent.CanonicalEvidenceTool(), Output: raw}}
		in := agent.ModelInput{Binding: binding, ContentSelection: p.ContentSelection{
			TargetLanguage: "en-US", Title: true, SellingPoints: true, SellingPointsCount: 5}}
		prompt, err := boundedContentPrompt(profile, in, evidence, 1, work, nil, nil, nil)
		require.NoError(t, err)
		sources, err := sellingPointFactSources(prompt)
		require.NoError(t, err)
		action := sellingPointFactAction{
			Action: agent.Action{Kind: "propose", Candidate: p.Candidate{Changes: []p.FieldChange{
				{Field: "title", Value: "Northquill Manual Coffee Grinder", EvidenceIDs: []string{row.Source.RawReference.ReferenceID}},
				{Field: "selling_points", Value: `["Ceramic burrs","12 grind settings","Beech handle","Hand-operated grinding","For small-batch coffee preparation"]`,
					EvidenceIDs: []string{row.Source.RawReference.ReferenceID}},
			}}},
			SellingPointFacts: inventory.Facts,
		}
		modelFixture, err := json.Marshal(action)
		require.NoError(t, err)
		decoded, err := decodeFactBackedSellingPoints(string(modelFixture), in.ContentSelection, sources, inventory.Facts)
		require.NoError(t, err)
		require.Equal(t, action.Candidate, decoded.Candidate)
		in.ContentSelection.SellingPointsCount = 6
		_, err = boundedContentPrompt(profile, in, evidence, 1, work, nil, nil, nil)
		var gap *contentagent.SellingPointEvidenceGap
		require.ErrorAs(t, err, &gap)
		require.Equal(t, &contentagent.SellingPointEvidenceGap{Available: 5, Missing: 1, Question: inventory.Question}, gap)
		return
	}
	t.Fatal("I132-A01 grinder fixture missing")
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
