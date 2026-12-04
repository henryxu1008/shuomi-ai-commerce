package imageagent

import (
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestImageBillingUnitFollowsFrozenQuoteForOwnProducts(t *testing.T) {
	plan := Plan{
		Set:   &ImageSetPlan{Source: ImageSourceBinding{OwnProduct: true}, MaxPoints: 42},
		Slots: []Slot{{Recipe: &ImageSlotRecipe{Quote: ImageGenerationQuote{Points: 42}}}},
	}
	require.Equal(t, aicapability.AIPointMicrounitV1, imageSetLimits(plan, 30).UnitVersion)
	plan.Slots[0].Recipe.Quote = ImageGenerationQuote{BillingMode: aicapability.ModelUsageOnly}
	plan.Set.MaxPoints = 0
	require.Equal(t, providerUsageUnit, imageSetLimits(plan, 30).UnitVersion)
}
