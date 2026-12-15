package currentapplication

import (
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
)

func TestOwnIntakeReviewCandidateRejectsLiveTrialConfiguration(t *testing.T) {
	workbench := AIWorkbenchConfig{OwnIntakeTrial: &aiworkbench.OwnIntakeTrial{}}
	if err := workbench.validate(&Config{}); err == nil || err.Error() != "Chat new product trial is not enabled in this build" {
		t.Fatalf("live trial configuration must be unavailable in the review build, got %v", err)
	}
}
