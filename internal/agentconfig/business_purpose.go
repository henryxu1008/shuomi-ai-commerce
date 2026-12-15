package agentconfig

import (
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

func ContentPurpose(selection proposal.ContentSelection) string {
	if !selection.Valid() {
		return ""
	}
	switch {
	case len(selection.Fields()) > 1:
		return ai.ContentCombined
	case selection.Title:
		return ai.ContentTitle
	case selection.Description:
		return ai.ContentDescription
	case selection.SellingPoints:
		return ai.ContentSellingPoints
	case selection.SEOKeywords:
		return ai.ContentSEO
	}
	return ""
}
