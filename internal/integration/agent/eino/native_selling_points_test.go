package einoruntime

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/contentagent"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
)

func TestWorkbenchSellingPointsSkill(t *testing.T) {
	input := agent.ModelInput{
		Binding:          agent.Binding{ContextKind: "own_product", ContextID: "saved", ProductKey: "product", CatalogVersion: "2", PublicationID: "publication", TargetPlatform: "product"},
		ContentSelection: reviewproposal.ContentSelection{TargetLanguage: "en-US", SellingPoints: true, SellingPointsCount: 2},
		History: []agent.Observation{{
			Tool: contentagent.CanonicalEvidenceTool(), CallID: "saved-source", AuditStatus: commercetool.AuditStatusRecorded,
			Output: json.RawMessage("{" +
				"\"product_key\":\"product\",\"catalog_version\":\"2\",\"catalog_publication_id\":\"publication\"," +
				"\"snapshot\":{\"sources\":[{\"detail\":\"original-source\"}]}}"),
		}},
	}
	skill := WorkbenchSellingPointsSkill(
		func(context.Context, agent.ModelInput) (any, error) { return []string{"Use a concise tone."}, nil },
		func(r agent.Request) bool { return r.ContentSelection.SellingPointsOnly() },
	)
	require.True(t, skill.valid())
	require.False(t, skill.UseSourceTool)
	result, err := skill.ReadContext(t.Context(), input)
	require.NoError(t, err)
	wire, err := json.Marshal(result)
	require.NoError(t, err)
	require.JSONEq(t, "{\"language\":\"en-US\",\"count\":2,\"requirements\":[\"Use a concise tone.\"]}", string(wire))

	valid, err := skill.Decode(input, "[\"  600 mL capacity  \",\"Manual flip lid\"]")
	require.NoError(t, err)
	require.Equal(t, "propose", valid.Kind)
	require.Equal(t, []reviewproposal.FieldChange{{
		Field: "selling_points", Value: "[\"600 mL capacity\",\"Manual flip lid\"]", EvidenceIDs: []string{"original-source"},
	}}, valid.Candidate.Changes)
	input.ContentSelection.SellingPointsCount = 5
	five, err := skill.Decode(input, "[\"Capacity\",\"Material\",\"Lid\",\"Size\",\"Weight\"]")
	require.NoError(t, err)
	require.Len(t, five.Candidate.Changes, 1)
	input.ContentSelection.SellingPointsCount = 2

	gap, err := skill.Decode(input, "{\"missing\":\"What is the empty cup weight?\"}")
	require.NoError(t, err)
	require.Equal(t, "interrupt", gap.Kind)
	require.Equal(t, []string{"What is the empty cup weight?"}, gap.Unresolved)
	require.Empty(t, gap.Candidate.Changes)

	for name, output := range map[string]string{
		"duplicate":         "[\"Flip lid\",\"  flip   LID \"]",
		"wrong count":       "[\"Flip lid\"]",
		"empty":             "[\"Flip lid\",\" \"]",
		"wrong type":        "[\"Flip lid\",7]",
		"null":              "[\"Flip lid\",null]",
		"trailing":          "[\"Flip lid\",\"600 mL\"] true",
		"nested evidence":   "[\"Flip lid\",{\"text\":\"600 mL\",\"source\":\"invented\"}]",
		"missing blank":     "{\"missing\":\" \"}",
		"missing duplicate": "{\"missing\":\"Weight?\",\"missing\":\"Diameter?\"}",
		"model evidence":    "{\"missing\":\"Weight?\",\"source\":\"forged\"}",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := skill.Decode(input, output)
			require.Error(t, err)
		})
	}

	t.Run("source changes", func(t *testing.T) {
		changed := input
		changed.Binding.CatalogVersion = "3"
		_, err := skill.Decode(changed, "[\"Flip lid\",\"600 mL\"]")
		require.Error(t, err)
	})
	t.Run("unproven second source", func(t *testing.T) {
		changed := input
		changed.History = append([]agent.Observation(nil), input.History...)
		changed.History[0].Output = json.RawMessage("{\"product_key\":\"product\",\"catalog_version\":\"2\",\"catalog_publication_id\":\"publication\",\"snapshot\":{\"sources\":[{\"detail\":\"original-source\"},{\"detail\":\"original-source\"}]}}")
		_, err := skill.Decode(changed, "[\"Flip lid\",\"600 mL\"]")
		require.Error(t, err)
	})
}
