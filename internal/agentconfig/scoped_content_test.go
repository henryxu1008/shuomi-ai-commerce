package agentconfig

import (
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
)

func TestSharedProjectSellingPointsKeepsItsQualifiedCounts(t *testing.T) {
	request := agent.Request{
		Binding:          agent.Binding{ContextKind: "own_product", TargetPlatform: "product"},
		ContentSelection: reviewproposal.ContentSelection{TargetLanguage: "en-US", SellingPoints: true},
		ManualReviewOnly: true,
		PromptVersion:    aicapability.ProjectSellingPointsContentPromptVersion,
		WorkbenchContextRef: agent.WorkbenchContextRef{
			Contract:       agent.WorkbenchProductTaskContextContract,
			ConversationID: "00000000-0000-0000-0000-000000000001",
			CommandKey:     "00000000-0000-0000-0000-000000000002",
			Digest:         strings.Repeat("a", 64),
		},
	}
	for _, count := range []int{1, 2} {
		request.ContentSelection.SellingPointsCount = count
		require.True(t, SharedProjectSellingPoints(request), "existing qualified count %d", count)
	}
	request.ContentSelection.SellingPointsCount = 5
	require.True(t, request.ContentSelection.Valid(), "the general domain selection can describe five")
	require.False(t, SharedProjectSellingPoints(request), "the existing format only qualifies one or two")
}
