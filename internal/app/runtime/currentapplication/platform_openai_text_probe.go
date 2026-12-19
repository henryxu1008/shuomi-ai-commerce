package currentapplication

import (
	"context"
	"errors"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"gorm.io/gorm"
)

func (c *Config) hasOpenAIPlatformTextProbe() bool {
	return c != nil && c.ModelRoutePricing != nil && c.ModelRoutePricing.OpenAIPlatformTextProbe != nil && c.ModelRoutePricing.OpenAIPlatformTextProbe.Purpose == "" && c.ModelRoutePricing.OpenAIPlatformTextProbe.Validate()
}

func (c *Config) prepareOpenAIPlatformTextProbe(ctx context.Context, agentDB *gorm.DB, secrets credential.SecretReader) (*qualified.PlatformOpenAITextProbe, error) {
	return c.buildOpenAIPlatformTextProbe(secrets, func() (*aistore.GormInvocationRecorder, error) {
		if agentDB == nil {
			return nil, errors.New("platform OpenAI probe requires filtered usage storage")
		}
		ledger, err := aistore.NewStartupInvocationRecorder(ctx, agentDB)
		if err != nil || !ledger.SharedPlatformDispatchPrepared(ctx) {
			return nil, errors.New("platform OpenAI probe requires the independently prepared platform verification dispatch ledger")
		}
		return ledger, nil
	})
}

func (c *Config) buildOpenAIPlatformTextProbe(secrets credential.SecretReader, openLedger func() (*aistore.GormInvocationRecorder, error)) (*qualified.PlatformOpenAITextProbe, error) {
	if c == nil || c.ModelRoutePricing == nil || c.ModelRoutePricing.OpenAIPlatformTextProbe == nil {
		return nil, nil
	}
	grant := c.ModelRoutePricing.OpenAIPlatformTextProbe
	if grant.Purpose != "" || !grant.ValidForReceiptRead() {
		return nil, errors.New("platform OpenAI probe requires an exact and bounded Responses grant")
	}
	canDispatch := c.hasOpenAIPlatformTextProbe()
	if canDispatch && secrets == nil {
		return nil, errors.New("platform OpenAI probe requires existing bounded secrets")
	}
	ledger, err := openLedger()
	if err != nil {
		return nil, err
	}
	if ledger == nil {
		return nil, errors.New("platform OpenAI probe requires filtered usage storage")
	}
	// Historical receipts remain readable even when current reviewed evidence
	// does not authorize any new request. No Key reader or transport is wired.
	probe := &qualified.PlatformOpenAITextProbe{Grant: *grant, Ledger: ledger}
	if canDispatch {
		probe.Secrets = secrets
		probe.Transport = governed.NewRegisteredChannelTransport()
	}
	return probe, nil
}
