package agentconfig

import (
	"testing"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
)

func TestContentPurposeByApprovedFields(t *testing.T) {
	for _, tc := range []struct {
		sel  proposal.ContentSelection
		want string
	}{
		{proposal.ContentSelection{Title: true}, ai.ContentTitle},
		{proposal.ContentSelection{Description: true}, ai.ContentDescription},
		{proposal.ContentSelection{SEOKeywords: true}, ai.ContentSEO},
		{proposal.ContentSelection{SellingPoints: true, SellingPointsCount: 3}, ai.ContentSellingPoints},
		{proposal.ContentSelection{SellingPoints: true, SellingPointsCount: 2, Title: true}, ai.ContentCombined},
		{proposal.ContentSelection{SEOKeywords: true, Description: true}, ai.ContentCombined},
	} {
		require.Empty(t, ContentPurpose(tc.sel))
		tc.sel.TargetLanguage = "ja-JP"
		require.Equal(t, tc.want, ContentPurpose(tc.sel))
	}
}
