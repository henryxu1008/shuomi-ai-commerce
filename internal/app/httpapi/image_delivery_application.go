package httpapi

import (
	"context"
	"errors"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/core/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	configstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agentconfig"
	assetstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/asset"
	capstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/storagecapacity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/s3"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"gorm.io/gorm"
)

func buildImageDeliveryStorage(ctx context.Context, cfg *config.Config, resourceDB *gorm.DB) (imageapp.DeliveryStorage, error) {
	settings := cfg.ImageAgent.DeliveryStorage
	if settings == nil || !cfg.StorageCapacity || resourceDB == nil ||
		settings.Bucket == "" || settings.Bucket == cfg.ImageAgent.ArtifactStore.S3.Bucket ||
		settings.Bucket == cfg.ProductCollectionSourceMedia.S3.Bucket || settings.AccessKeyID == "" || settings.SecretAccessKey == "" {
		return imageapp.DeliveryStorage{}, errors.New("product image delivery requires metered private storage")
	}
	clientConfig := s3.ClientConfig{Region: settings.Region, Endpoint: settings.Endpoint, AccessKeyID: settings.AccessKeyID,
		SecretAccessKey: settings.SecretAccessKey, UsePathStyle: settings.UsePathStyle,
		CapacityIdentityProvider: settings.CapacityIdentityProvider, CapacityMinIODeploymentID: settings.CapacityMinIODeploymentID}
	ns, err := s3.ResolveCapacityNamespace(ctx, clientConfig, settings.Bucket, settings.ArtifactMode)
	if err != nil {
		return imageapp.DeliveryStorage{}, err
	}
	repo, err := capstore.New(resourceDB)
	if err != nil {
		return imageapp.DeliveryStorage{}, err
	}
	if err := repo.EnsureNamespace(ctx, ns, asset.ImageDeliveryObjectPrefix, func(ctx context.Context) error {
		return s3.VerifyEmptyCapacityPrefix(ctx, clientConfig, settings.Bucket, asset.ImageDeliveryObjectPrefix, settings.ArtifactMode)
	}); err != nil {
		return imageapp.DeliveryStorage{}, err
	}
	client, err := s3.NewKnowledgeClient(clientConfig)
	if err != nil {
		return imageapp.DeliveryStorage{}, err
	}
	objects, err := s3.NewUploaderWithOptions(client, s3.UploaderOptions{Bucket: settings.Bucket,
		ArtifactCapabilities: s3.ArtifactStorageCapabilities{Mode: s3.ArtifactStorageMode(settings.ArtifactMode),
			COSImmutableNonVersionedBucketPolicy: settings.COSImmutableNonVersionedBucketPolicy}})
	if err != nil {
		return imageapp.DeliveryStorage{}, err
	}
	return imageapp.DeliveryStorage{Objects: objects, Capacity: repo, Namespace: ns}, nil
}

func buildImageDelivery(ctx context.Context, cfg *config.Config, productDB, resourceDB, assetDB *gorm.DB, sources asset.SourceSelectionReader, approvals asset.ApprovalCommitReader,
	localAdmission func(context.Context, asset.SourceSelection) error, sourceMedia *collectionSourceMediaDependencies) (*asset.ImageDeliveryService, error) {
	if cfg.ImageAgent.DeliveryStorage == nil {
		return nil, nil
	}
	db, err := assetstore.NewImageDeliveryRepository(ctx, assetDB)
	if err != nil {
		return nil, err
	}
	publications, err := productsourcing.NewOwnHistoryReader(productDB)
	if err != nil {
		return nil, err
	}
	storage, err := buildImageDeliveryStorage(ctx, cfg, resourceDB)
	if err != nil {
		return nil, err
	}
	return &asset.ImageDeliveryService{
		Materials: imageapp.DeliveryMaterials{Sources: sources, Publications: publications, Approvals: approvals, IdentifyOriginals: listingapp.SourceImages,
			LocalAdmission: localAdmission, OwnedSource: sourceMedia.readAuthorizedPublished, ExternalSource: newImageSetSourceByteReader()},
		Repository: db, Storage: storage,
	}, nil
}

func imageDeliveryAdmission(configuration *configstore.Store, live listingapp.OrganizationExecutionAuthorizer) func(context.Context, asset.SourceSelection) error {
	return func(ctx context.Context, source asset.SourceSelection) error {
		scope := collection.Scope{OrganizationID: source.TenantID, ActorID: source.ActorID, MemberID: source.MemberID}
		if err := live.AuthorizeExecution(ctx, scope, authz.PermissionImageAgentWrite); err != nil {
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
		action := agent.ExecutionAction{Ref: commercetool.ToolRef{ID: "product.image.delivery.confirm", Version: "v1.0.0"},
			Class: agent.ActionLocalWrite, Risk: commercetool.RiskWrite, SideEffect: commercetool.SideEffectBusinessMutation}
		if agent.EvaluateExecutionPolicy(mode.Mode, action, agent.ExecutionPolicyChecks{OwnerAuthorized: true,
			ContentValid: true, HumanContentConfirmed: true}).Outcome != agent.PolicyAllow {
			return imageagent.ErrCommandBlocked
		}
		return nil
	}
}
