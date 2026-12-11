package imageagent

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestObservationExistingFillNeedsDefiniteGap(t *testing.T) {
	basis := ProductImagePlanningBasis{
		Goals: []ProductImageGoal{
			{ID: "scene", Group: "detail", Purpose: "use_scenario",
				VisibleRequirements: map[string]ImageVisibleRequirement{
					"setting": {Expected: "interior", Allowed: []string{"interior", "white"}},
				}},
		},
		Originals: []PlanningOriginal{{ID: "one"}, {ID: "two"}},
	}
	for _, tc := range []struct {
		name, observations, action string
		gap                        bool
	}{
		{"definite missing", `[{"sourceId":"one","observed":{"setting":"white"}},{"sourceId":"two","observed":{"setting":"white"}}]`, "check", true},
		{"incomplete evidence", `[{"sourceId":"one","observed":{"setting":"white"}},{"sourceId":"two","observed":{"setting":"unknown"}}]`, "check", false},
		{"use existing original first", `[{"sourceId":"one","observed":{"setting":"white"}},{"sourceId":"two","observed":{"setting":"interior"}}]`, "reuse", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(`{"observations":` + tc.observations + `}`)
			plan, err := DecodeProductImagePlanForVersion(raw, basis, ProductImageObservationPlanVersion)
			require.NoError(t, err)
			require.Len(t, plan.Slots, 1)
			require.Equal(t, tc.action, plan.Slots[0].Action)
			require.Equal(t, tc.gap, plan.Slots[0].ConfirmedGap)
			require.Empty(t, plan.GenerationSlots())
		})
	}
}
