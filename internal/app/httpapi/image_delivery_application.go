package httpapi

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	appruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime/currentapplication"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/core/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	assetstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"gorm.io/gorm"
)

func buildImageDelivery(ctx context.Context, cfg *config.Config, productDB, resourceDB, assetDB *gorm.DB, sources asset.SourceSelectionReader, approvals asset.ApprovalCommitReader,
	localAdmission func(context.Context, asset.SourceSelection) error, sourceMedia *collectionSourceMediaDependencies) (*asset.ImageDeliveryService, error) {
	if cfg.ImageAgent.DeliveryStorage == nil {
		return nil, nil
	}
	db, err := assetstore.NewImageDeliveryRepository(ctx, assetDB)
	if err != nil {
		return nil, err
	}
	publications, err := newOwnProductHistoryReader(productDB)
	if err != nil {
		return nil, err
	}
	storage, err := appruntime.NewProductImageDeliveryStorage(ctx, cfg, resourceDB)
	if err != nil {
		return nil, err
	}
	return &asset.ImageDeliveryService{
		Materials: imageapp.DeliveryMaterials{Sources: sources, Publications: publications, Approvals: approvals, IdentifyOriginals: listingapp.SourceImages,
			LocalAdmission: localAdmission, OwnedSource: sourceMedia.readAuthorizedPublished, OwnedReference: sourceMedia.matchesPublishedReference, ExternalSource: newImageSetSourceByteReader()},
		Repository: db, Storage: storage, BatchEnabled: cfg.ImageAgent.DeliveryBatchEnabled,
	}, nil
}

type imageDeliveryConfiguration interface {
	ReadAgent(context.Context, agent.Scope, string) (agentconfig.OrganizationAgent, error)
	ReadExecutionMode(context.Context, agent.ExecutionIdentity, agentconfig.ResolvedModeSubject) (agentconfig.ExecutionModeRecord, error)
}

func imageDeliveryAdmission(configuration imageDeliveryConfiguration, live listingapp.OrganizationExecutionAuthorizer) func(context.Context, asset.SourceSelection) error {
	return imageLocalWriteAdmission(configuration, live, "product.image.delivery.confirm")
}

func imageLocalWriteAdmission(configuration imageDeliveryConfiguration, live listingapp.OrganizationExecutionAuthorizer, actionRef string) func(context.Context, asset.SourceSelection) error {
	return func(ctx context.Context, source asset.SourceSelection) error {
		scope := collection.Scope{OrganizationID: source.TenantID, ActorID: source.ActorID, MemberID: source.MemberID}
		if err := live.AuthorizeImageWrite(ctx, scope); err != nil {
			return err
		}
		identity := agent.ExecutionIdentity{OrganizationID: source.TenantID, ActorID: source.ActorID, MemberID: source.MemberID}
		current, err := configuration.ReadAgent(ctx, agent.Scope{OrganizationID: source.TenantID, ActorID: source.ActorID}, agentconfig.ImageAgentID)
		if err != nil || current.Activation != "ENABLED" {
			return imageagent.ErrCommandBlocked
		}
		subject := agentconfig.ResolvedModeSubject{
			Subject:    agentconfig.ModeSubject{Kind: agentconfig.RegisteredAgentSubject, ID: agentconfig.ImageAgentID},
			Definition: commercetool.AgentRef{ID: agentconfig.ImageAgentID, Version: agentconfig.ImageAgentVersion},
		}
		mode, err := configuration.ReadExecutionMode(ctx, identity, subject)
		if err != nil {
			return err
		}
		action := agent.ExecutionAction{Ref: commercetool.ToolRef{ID: actionRef, Version: "v1.0.0"},
			Class: agent.ActionLocalWrite, Risk: commercetool.RiskWrite, SideEffect: commercetool.SideEffectBusinessMutation}
		if agent.EvaluateExecutionPolicy(mode.Mode, action, agent.ExecutionPolicyChecks{OwnerAuthorized: true,
			ContentValid: true, HumanContentConfirmed: true}).Outcome != agent.PolicyAllow {
			return imageagent.ErrCommandBlocked
		}
		return nil
	}
}
