package currentapplication

import (
	"context"
	"errors"

	fx "github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime/automaticfx"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	routestore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
)

// RetainedFXOwner is the process-side seam for an isolated, pre-admitted
// installation adapter. Never exposed through normal application flags/HTTP.
// Its caller holds the release lock, a no-egress clone and the one-time claim;
// the original config and pinned owner address must agree before any DB open.
func RetainedFXOwner(ctx context.Context, cfg *Config, expectedAddress string, task fx.RetainedFXTask, evidence *fx.RetainedFXQueueEvidence, deps Dependencies, revalidateAndClaim func(context.Context) error) (res error) {
	if ctx == nil || cfg == nil || revalidateAndClaim == nil || expectedAddress == "" || cfg.ProductAgent == nil || cfg.ModelRoutePricing == nil || cfg.ModelRoutePricing.Writer == nil || cfg.ModelRoutePricing.AutomaticFX == nil || deps.OpenProductAgent == nil || deps.OpenModelRouteWriter == nil || deps.DialDataServicesWorkflow == nil || deps.CloseDatabase == nil {
		return errors.New("original FX owner configuration unavailable")
	}
	owner := cfg.ModelRoutePricing.AutomaticFX
	if owner.TemporalNamespace != task.Namespace || owner.TemporalAddress != expectedAddress || cfg.validate() != nil {
		return errors.New("retained FX owner does not match installation")
	}
	defs, err := cfg.modelRouteDefinitions()
	if err != nil {
		return err
	}
	catalog, err := qualified.NewCatalog(defs)
	if err != nil {
		return err
	}
	reader, err := deps.OpenProductAgent(ctx, cfg.ProductAgent.Database)
	if err != nil || reader == nil {
		return errors.New("original product reader unavailable")
	}
	defer func() { res = errors.Join(res, deps.CloseDatabase(reader)) }()
	target := *cfg.ModelRoutePricing.Writer
	if err = routestore.VerifyWriterConnections(ctx, reader, cfg.ModelRoutePricing.writerConnections(target)); err != nil {
		return errors.New("original writer capacity unavailable")
	}
	writer, err := deps.OpenModelRouteWriter(ctx, target)
	if err != nil || writer == nil || writer == reader {
		return errors.New("original pricing writer unavailable")
	}
	defer func() { res = errors.Join(res, deps.CloseDatabase(writer)) }()
	_, _, prices, err := prepareSharedModelServices(ctx, reader, writer, catalog)
	if err != nil {
		return errors.New("original pricing roles or schema unavailable")
	}
	c, closeOwner, err := deps.DialDataServicesWorkflow(ctx, owner.TemporalAddress, owner.TemporalNamespace)
	if closeOwner != nil {
		defer func() { res = errors.Join(res, closeOwner()) }()
	}
	if err != nil || c == nil || closeOwner == nil {
		return errors.New("original FX namespace unavailable")
	}
	return fx.RunIsolatedRetainedOwner(ctx, c, prices, task, evidence, revalidateAndClaim)
}
