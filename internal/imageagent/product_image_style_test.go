package imageagent

import (
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/stretchr/testify/require"
)

func TestProductImageStyleFreezesExactExistingTemplate(t *testing.T) {
	ref := agentconfig.TemplateRef{TemplateID: "0aa2f89e-1261-4db0-9221-c522a4893dc0", Revision: "7"}
	tpl := agentconfig.Template{
		TemplateID: ref.TemplateID, AgentID: agentconfig.ImageAgentID, Lifecycle: "ACTIVE", Revision: "8", Version: "7",
		TemplateInput: agentconfig.TemplateInput{TargetPlatform: "product", Image: &agentconfig.SetTemplate{
			Schema: agentconfig.ImageConfigurationSchema, Mode: "standard", Background: "暖色工作室", Language: "zh",
			Carousel: []agentconfig.ContentTask{{ID: "cover", Purpose: "product_identity"}},
		}},
	}
	first, err := FreezeProductImageStyle(ref, tpl)
	require.NoError(t, err)
	require.True(t, first.Valid())
	require.Equal(t, "7", first.Template.Revision)
	require.Equal(t, "暖色工作室", first.Background)
	tpl.Image.Background = "中性白底"
	tpl.Version = "8"
	_, err = FreezeProductImageStyle(ref, tpl)
	require.ErrorIs(t, err, ErrValidation)
	ref.Revision = "8"
	second, err := FreezeProductImageStyle(ref, tpl)
	require.NoError(t, err)
	require.NotEqual(t, first.TemplateDigest, second.TemplateDigest)
	require.Equal(t, "暖色工作室", first.Background)

	tpl.TargetPlatform = "shein"
	_, err = FreezeProductImageStyle(ref, tpl)
	require.ErrorIs(t, err, ErrValidation)
}
