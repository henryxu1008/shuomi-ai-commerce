package imageagent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestAutonomousGenerationInputOnlyContainsMissingSlots(t *testing.T) {
	basis, proposed := visualPlanFixture(t, 5)
	raw, err := json.Marshal(proposed)
	require.NoError(t, err)
	plan, err := DecodeProductImagePlan(raw, basis)
	require.NoError(t, err)

	grant := AutonomousImageGrant{TaskID: uuid.NewString(), GenerationKey: uuid.NewString(), IntentDigest: strings.Repeat("a", 64),
		PlanOutputDigest: strings.Repeat("b", 64), RemainingMicropoints: 9_000_000, ExpiresUnix: 1_900_000_000}
	input := PrepareImageSetInput{}
	generation, err := plan.bindMissingImages(input, grant)
	require.NoError(t, err)
	require.Equal(t, []string{"goal-5"}, generation.SelectedTaskIDs)
	require.Equal(t, []string{"original-2", "original-7"}, generation.PerSlot.Selections[0].orderedIDs())
	require.Equal(t, grant.RequestID(), generation.RequestID)
	require.NotEqual(t, grant.RequestID(), grant.ConfirmActionID())
	require.NoError(t, grant.CheckQuote(9_000_000))
	require.ErrorIs(t, grant.CheckQuote(13_000_000), ErrCommandBlocked)
	require.ErrorIs(t, grant.CheckQuote(0), ErrCommandBlocked)
}

func TestAutonomousGenerationDoesNotTurnChecksIntoMissingSlots(t *testing.T) {
	basis, proposed := visualPlanFixture(t, 2)
	proposed.Slots[1] = PlannedImageSlot{GoalID: "goal-2", Action: "check", Reason: "请核对配件"}
	raw, err := json.Marshal(proposed)
	require.NoError(t, err)
	plan, err := DecodeProductImagePlan(raw, basis)
	require.NoError(t, err)
	_, err = plan.bindMissingImages(PrepareImageSetInput{}, AutonomousImageGrant{TaskID: uuid.NewString(), GenerationKey: uuid.NewString(),
		IntentDigest: strings.Repeat("a", 64), PlanOutputDigest: strings.Repeat("b", 64), RemainingMicropoints: 1, ExpiresUnix: 1_900_000_000})
	require.ErrorIs(t, err, ErrCommandBlocked)
}

func TestAutonomousRemainingImageBudgetWaitsForSettlement(t *testing.T) {
	available, err := AutonomousRemainingImageBudget(13_000_000, 20_000_000, 4_000_000, true)
	require.NoError(t, err)
	require.EqualValues(t, 9_000_000, available)
	available, err = AutonomousRemainingImageBudget(13_000_000, 11_000_000, 4_000_000, true)
	require.NoError(t, err)
	require.EqualValues(t, 7_000_000, available)
	for _, inputs := range [][3]int64{{13, 13, 13}, {13, 13, -1}, {13, 0, 0}} {
		_, err := AutonomousRemainingImageBudget(inputs[0], inputs[1], inputs[2], true)
		require.ErrorIs(t, err, ErrCommandBlocked)
	}
	_, err = AutonomousRemainingImageBudget(13_000_000, 20_000_000, 0, false)
	require.ErrorIs(t, err, ErrCommandBlocked)
}
