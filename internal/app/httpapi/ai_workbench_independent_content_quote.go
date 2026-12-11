package httpapi

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
)

func (a *aiWorkbenchApplication) independentContentQuote() *qualified.BailianIndependentContentQuote {
	if a.agent == nil || a.agent.config.PlatformChannels == nil {
		return nil
	}
	return a.agent.config.PlatformChannels.IndependentContentQuote
}

func (a *aiWorkbenchApplication) independentQuoteConversation(ctx context.Context, owner aiworkbench.Scope, id string) (bool, error) {
	c, err := a.store.Get(ctx, owner, id)
	if err != nil {
		return false, err
	}
	return c.BusinessScope != nil && c.BusinessScope.TrialQuoteOnly, nil
}
