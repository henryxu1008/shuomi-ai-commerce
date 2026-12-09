package httpapi

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

func TestImageAnalysisConfirmationBindsPreparedImageAndModel(t *testing.T) {
	s := agentconfig.Snapshot{ID: "prepared-id", Digest: strings.Repeat("a", 64), ExecutionModelProfile: aicapability.ModelProfile{ModelID: aicapability.SingleImageMiniModel}, ImageAnalysis: &agentconfig.ImageAnalysisConfiguration{Schema: agentconfig.ImageAnalysisAuthorizedSchema, Image: aicapability.SingleImageInput{SelectionDigest: strings.Repeat("c", 64), ContentSHA256: strings.Repeat("d", 64)}}}
	c := imageAnalysisConfirmBody{Version: imageAnalysisSendVersion, PreparationID: s.ID, ConfigurationDigest: s.Digest, SelectionDigest: s.ImageAnalysis.Image.SelectionDigest, ContentSHA256: s.ImageAnalysis.Image.ContentSHA256, ModelID: s.ExecutionModelProfile.ModelID}
	require.True(t, c.matches(s))
	for _, field := range []string{"version", "image", "selection", "configuration", "model", "preparation"} {
		other := c
		switch field {
		case "version":
			other.Version = ""
		case "image":
			other.ContentSHA256 = strings.Repeat("e", 64)
		case "selection":
			other.SelectionDigest = strings.Repeat("e", 64)
		case "configuration":
			other.ConfigurationDigest = strings.Repeat("e", 64)
		case "model":
			other.ModelID = "other"
		case "preparation":
			other.PreparationID = "other"
		}
		require.False(t, other.matches(s), field)
	}
	s.ImageAnalysis.Schema = agentconfig.ImageAnalysisSchema
	require.False(t, c.matches(s), "an old preparation must never gain send authority")
}
