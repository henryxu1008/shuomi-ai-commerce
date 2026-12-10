package httpapi

import (
	"context"
	"errors"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
)

func readProductImageStyle(ctx context.Context, reader imageMemberConfigurationReader, scope agent.Scope) (*imageagent.ProductImageStyle, error) {
	if reader == nil {
		return nil, nil
	}
	configured, err := reader.ReadAgent(ctx, scope, agentconfig.ImageAgentID)
	if errors.Is(err, agentconfig.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if configured.Activation != "ENABLED" || configured.DefaultTemplate == nil {
		return nil, nil
	}
	ref := *configured.DefaultTemplate
	version, err := agentconfig.ParseModeRevision(ref.Revision)
	if err != nil || version == 0 {
		return nil, agentconfig.ErrUnavailable
	}
	template, err := reader.ReadTemplate(ctx, scope, agentconfig.ImageAgentID, ref.TemplateID, version)
	if errors.Is(err, agentconfig.ErrNotFound) || errors.Is(err, agentconfig.ErrArchived) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if template.Lifecycle != "ACTIVE" || template.TargetPlatform != "product" {
		return nil, nil
	}
	style, err := imageagent.FreezeProductImageStyle(ref, template)
	if err != nil {
		return nil, err
	}
	return &style, nil
}
