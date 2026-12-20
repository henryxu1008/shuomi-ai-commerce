package httpapi

import (
	"context"
	"errors"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

type artworkAdmissionConfiguration struct {
	agentconfig.ArtworkConfigurationRepository
	authorize func(context.Context, collection.Scope, string) error
}

func (c artworkAdmissionConfiguration) PrepareArtworkConfiguration(ctx context.Context, command agentconfig.ArtworkStartCommand) (agentconfig.ArtworkConfigurationSnapshot, error) {
	if err := c.requireSavePermission(ctx, command.Scope, command.MemberID); err != nil {
		return agentconfig.ArtworkConfigurationSnapshot{}, err
	}
	return c.ArtworkConfigurationRepository.PrepareArtworkConfiguration(ctx, command)
}

func (c artworkAdmissionConfiguration) AdmitArtworkRun(ctx context.Context, command agentconfig.ArtworkRunAdmissionCommand, limits agentconfig.ImageRunLimits) (agentconfig.ArtworkRunAdmissionReceipt, error) {
	if err := c.requireSavePermission(ctx, command.Scope, command.MemberID); err != nil {
		return agentconfig.ArtworkRunAdmissionReceipt{}, err
	}
	return c.ArtworkConfigurationRepository.AdmitArtworkRun(ctx, command, limits)
}

func (c artworkAdmissionConfiguration) CheckArtworkExecutionMode(ctx context.Context, identity agent.ExecutionIdentity, config agent.ConfigurationSnapshotRef, mode agent.ModeSnapshotRef) (agentconfig.ModeSnapshot, error) {
	if err := c.requireSavePermission(ctx, agent.Scope{OrganizationID: identity.OrganizationID, ActorID: identity.ActorID}, identity.MemberID); err != nil {
		return agentconfig.ModeSnapshot{}, err
	}
	return c.ArtworkConfigurationRepository.CheckArtworkExecutionMode(ctx, identity, config, mode)
}

// Only new preparation/admission and paid execution need the live save grant.
// Original configuration/admission reads keep the repository's exact ownership
// checks, so a revoked write grant cannot strand an existing receipt or result.
func (c artworkAdmissionConfiguration) requireSavePermission(ctx context.Context, scope agent.Scope, memberID string) error {
	subject := collection.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: memberID}
	if subject.Validate() != nil {
		return agentconfig.ErrForbidden
	}
	if c.ArtworkConfigurationRepository == nil || c.authorize == nil {
		return agentconfig.ErrUnavailable
	}
	err := c.authorize(ctx, subject, collection.PermissionManage)
	if errors.Is(err, collection.ErrForbidden) {
		return agentconfig.ErrForbidden
	}
	if errors.Is(err, collection.ErrUnavailable) {
		return agentconfig.ErrUnavailable
	}
	return err
}

func configuredImageAgentCapabilities(ctx context.Context, agentID string, authorize func(context.Context, ...string) (agent.Scope, error), runtime *fullImageApplication) []agentconfig.Capability {
	capabilities := productImageAgentCapabilities(ctx, authorize)
	if agentID == agentconfig.ArtworkAgentID {
		capabilities[1].Support = "NOT_SUPPORTED"
		capabilities[1].Readiness = "UNAVAILABLE"
		capabilities[1].Reason = "从主题创作全新图案，无需商品原图"
	}
	if runtime != nil && runtime.executionDisabled {
		capabilities[0].Readiness = "UNAVAILABLE"
		capabilities[0].Reason = "图片生成功能已关闭，历史记录仍可查看"
		return capabilities
	}
	if runtime != nil && (agentID != agentconfig.ArtworkAgentID || runtime.artwork != nil) {
		capability := &capabilities[0]
		id, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
		scope, authorization := authorize(ctx, authz.PermissionImageAgentWrite)
		identity := imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol, TenantID: id.TenantID, UserID: id.UserID, MemberID: id.EffectiveMemberID}
		if !ok || authorization != nil {
			capability.Readiness = "REQUIRES_AUTHORIZATION"
			capability.Reason = "需要当前企业图片生成权限"
		} else if agentID == agentconfig.ArtworkAgentID && !artworkSaveAuthorized(ctx, authorize, scope, id) {
			capability.Readiness = "REQUIRES_AUTHORIZATION"
			capability.Reason = "需要当前企业资料管理权限以保存生成图案"
		} else if agentID == agentconfig.ImageAgentID && runtime.platformDefaultEnabled &&
			scope == (agent.Scope{OrganizationID: id.TenantID, ActorID: id.UserID}) && hasProductImageOption(ctx, runtime.quotes, identity, true) {
			capability.Readiness = "AVAILABLE"
			capability.Reason = "自有商品可使用平台默认模型，确认计划后按企业点数生成"
		} else if !runtime.gate.AllowTenantStart(ctx, id.TenantID) {
			capability.Reason = "当前企业尚未开放图片生成"
			if agentID == agentconfig.ImageAgentID && runtime.platformDefaultEnabled {
				capability.Reason = "平台默认商品生图模型暂不可用"
			}
		} else {
			_, err := runtime.quotes.ReadImageGenerationQuote(ctx, identity, nil)
			if err == nil {
				capability.Readiness = "AVAILABLE"
				capability.Reason = "可准备整套计划，确认点数后生成"
				if agentID == agentconfig.ArtworkAgentID {
					capability.Reason = "可输入主题准备原创图案报价，确认后生成"
				}
			} else if agentID == agentconfig.ArtworkAgentID && hasGenerationOption(ctx, runtime.quotes, identity) {
				capability.Readiness = "AVAILABLE"
				capability.Reason = "可选择已开通的生图型号，确认报价后生成"
			} else if agentID == agentconfig.ImageAgentID && hasProductImageOption(ctx, runtime.quotes, identity, false) {
				capability.Readiness = "AVAILABLE"
				capability.Reason = "自有商品可选用企业图片渠道，确认计划后生成"
			} else {
				capability.Readiness = "NEEDS_CONFIGURATION"
				capability.Reason = "需要有效的企业图片模型配置与凭据"
			}
		}
	}
	return capabilities
}

func hasGenerationOption(ctx context.Context, quotes imageagent.ImageSetQuoteReader, identity imageagent.ExecutionIdentity) bool {
	reader, ok := quotes.(imageagent.ImageGenerationOptionsReader)
	if !ok {
		return false
	}
	options, err := reader.ReadImageGenerationOptions(ctx, identity)
	if err != nil {
		return false
	}
	for _, o := range options {
		if o.Ability == "generation" && o.Route != nil && o.Route.Valid() {
			return true
		}
	}
	return false
}
func hasProductImageOption(ctx context.Context, quotes imageagent.ImageSetQuoteReader, identity imageagent.ExecutionIdentity, platform bool) bool {
	reader, ok := quotes.(imageagent.ImageGenerationOptionsReader)
	if !ok {
		return false
	}
	options, err := reader.ReadImageGenerationOptions(ctx, identity)
	if err != nil {
		return false
	}
	for _, option := range options {
		if option.Ability == "generation" || option.Route == nil || !option.Route.Valid() {
			continue
		}
		if platform && d.IsPlatformProductImageBinding(option.Route.BindingID) && option.Points > 0 ||
			!platform && (option.UnitVersion == agentconfig.ProviderImageUsageUnit || option.Ability == "editing" && option.Points > 0) {
			return true
		}
	}
	return false
}

func artworkSaveAuthorized(ctx context.Context, authorize func(context.Context, ...string) (agent.Scope, error), imageScope agent.Scope, identity authidentity.AuthenticatedIdentity) bool {
	// The handler accepts ANY of its permissions, so these grants must be read
	// separately and bound to the same authenticated organization and actor.
	saveScope, err := authorize(ctx, collection.PermissionManage)
	return err == nil && saveScope == imageScope && imageScope == (agent.Scope{OrganizationID: identity.TenantID, ActorID: identity.UserID}) && identity.EffectiveOrganizationID == identity.TenantID
}
