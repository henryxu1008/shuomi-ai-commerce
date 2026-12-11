package imageagent

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProductImageObservationPlanChoosesOnlyAuthorizedMissingGoal(t *testing.T) {
	basis := ProductImagePlanningBasis{
		Goals: []ProductImageGoal{
			{ID: "cover", Group: "carousel", Purpose: "product_identity", VisibleRequirements: map[string]ImageVisibleRequirement{
				"background": {Expected: "white", Allowed: []string{"white", "entryway"}},
			}},
			{ID: "scenario", Group: "detail", Purpose: "use_scenario", Brief: "Show the empty rack in an entryway.",
				GenerationApproved: true, VisibleRequirements: map[string]ImageVisibleRequirement{
					"background":    {Expected: "entryway", Allowed: []string{"white", "entryway"}},
					"shoes-on-rack": {Expected: "empty", Allowed: []string{"empty", "loaded"}},
				}},
		},
		Originals: []PlanningOriginal{{ID: "original-1"}, {ID: "original-2"}},
	}
	raw := func(rack string) []byte {
		return []byte("{\"observations\":[{\"sourceId\":\"original-1\",\"observed\":{\"background\":\"white\",\"shoes-on-rack\":\"empty\"}}," +
			"{\"sourceId\":\"original-2\",\"observed\":{\"background\":\"entryway\",\"shoes-on-rack\":\"" + rack + "\"}}]}")
	}

	plan, err := DecodeProductImagePlanForVersion(raw("loaded"), basis, ProductImageObservationPlanVersion)
	require.NoError(t, err)
	require.Equal(t, "original-1", plan.Slots[0].SourceID)
	require.Len(t, plan.GenerationSlots(), 1)
	require.Equal(t, "scenario", plan.GenerationSlots()[0].GoalID)
	_, _, err = plan.DerivedParameters("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa")
	require.NoError(t, err)
	require.Equal(t, []string{"original-1"}, plan.GenerationSlots()[0].References)

	plan, err = DecodeProductImagePlanForVersion(raw("unknown"), basis, ProductImageObservationPlanVersion)
	require.NoError(t, err)
	require.Empty(t, plan.GenerationSlots())
	require.Equal(t, "check", plan.Slots[1].Action)
	require.Contains(t, plan.Slots[1].Reason, "鞋架是否空置")

	plan, err = DecodeProductImagePlanForVersion(raw("empty"), basis, ProductImageObservationPlanVersion)
	require.NoError(t, err)
	require.Empty(t, plan.GenerationSlots())
	require.Equal(t, "original-2", plan.Slots[1].SourceID)

	_, err = DecodeProductImagePlanForVersion(raw("fabricated"), basis, ProductImageObservationPlanVersion)
	require.ErrorIs(t, err, ErrValidation)

	basis.Goals[0].GenerationApproved = true
	_, err = DecodeProductImagePlanForVersion(raw("loaded"), basis, ProductImageObservationPlanVersion)
	require.ErrorIs(t, err, ErrValidation)
}

func TestImageObservationPromptDoesNotIncludeFrozenAnswersOrBrief(t *testing.T) {
	basis := ProductImagePlanningBasis{
		Goals: []ProductImageGoal{{ID: "private-goal", Group: "detail", Purpose: "use_scenario", Brief: "Private brief",
			VisibleRequirements: map[string]ImageVisibleRequirement{"shoes-on-rack": {Expected: "empty", Allowed: []string{"loaded", "empty"}}}}},
		Originals: []PlanningOriginal{{ID: "original-1"}, {ID: "original-2"}},
	}
	prompt, err := basis.ImageObservationInput()
	require.NoError(t, err)
	encoded, err := json.Marshal(prompt)
	require.NoError(t, err)
	require.Contains(t, string(encoded), "\"original-1\"")
	require.Contains(t, string(encoded), "\"empty\"")
	require.NotContains(t, string(encoded), "\"expected\"")
	require.NotContains(t, string(encoded), "private-goal")
	require.NotContains(t, string(encoded), "Private brief")
}
