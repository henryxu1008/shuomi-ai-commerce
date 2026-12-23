package goalread

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research"
	"github.com/stretchr/testify/require"
)

func TestInventoryNeverTreatsCapabilityAsSavedAndKeepsAllCurrentScenarios(t *testing.T) {
	r := setup(t, 2)
	if r.samples.Items[1].Observation.Ref.Selection.ItemID < r.samples.Items[0].Observation.Ref.Selection.ItemID {
		r.samples.Items[0], r.samples.Items[1] = r.samples.Items[1], r.samples.Items[0]
	}
	r.ok(DiscoverRef(), 0)
	page := r.ok(SamplesRef(), 1, "s1")
	require.True(t, page.Rows[0].AssessmentLookupSupported)
	require.False(t, page.Rows[0].AssessmentAvailable)
	observed := r.ok(InspectRef(), 2, "s1", "s2")
	require.Equal(t, "NO_VISIBLE_SAVED_ASSESSMENT", observed.Rows[0].AssessmentState)
	require.False(t, observed.Rows[0].AssessmentAvailable)
	_, e := r.call(AssessmentRef(), 3, "s1")
	require.Error(t, e)
	r.assessmentCandidate = r.samples.Items[0].ID
	for i, channel := range []string{"Retail", "Direct"} {
		id := uuid.NewString()
		r.assessments.Items = append(r.assessments.Items, research.AssessmentView{ID: id, Revision: int64(i + 2), At: time.Now().UTC(), Applicability: "CURRENT", Detail: &research.AssessmentDetail{Ref: research.AssessmentRef{ID: id, Revision: 1, InputHash: strings.Repeat("a", 64), ContextHash: strings.Repeat("b", 64)}, Market: r.samples.Items[0].Observation.Ref.Selection, RuleVersion: research.CostRuleVersion, Input: research.CostInput{Channel: channel}, Result: research.CostResult{Status: "COMPUTABLE", Contribution: "3.00"}}})
	}
	observed = r.ok(InspectRef(), 2, "s1", "s2")
	require.Equal(t, 2, observed.Rows[0].CurrentSaved)
	detail := r.ok(AssessmentRef(), 4, "s1")
	require.Len(t, detail.Rows, 2)
	require.Contains(t, detail.Warnings, "MULTIPLE_CURRENT_SCENARIOS")
	require.Equal(t, "Retail", detail.Rows[0].Assumptions.Channel)
	require.Equal(t, "Direct", detail.Rows[1].Assumptions.Channel)
}
