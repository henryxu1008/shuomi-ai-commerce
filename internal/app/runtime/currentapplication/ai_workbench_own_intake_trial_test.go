package currentapplication

import (
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
)

func TestOwnIntakeReviewCandidateRejectsLiveTrialConfiguration(t *testing.T) {
	if _, err := DecodeConfigDocument([]byte(`{"aiWorkbench":{"ownIntakeTrial":{}}}`)); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("retired trial configuration was not rejected: %v", err)
	}
	workbench := AIWorkbenchConfig{OwnProductAnalysis: &aiworkbench.OwnProductAnalysis{}}
	if err := workbench.validate(&Config{}); err == nil {
		t.Fatalf("analysis requires the isolated content/image configuration, got %v", err)
	}
}
