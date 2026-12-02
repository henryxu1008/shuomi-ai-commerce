package currentapplication

import (
	"context"
	"errors"

	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/core/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"gorm.io/gorm"
)

func NewProductImageDeliveryStorage(ctx context.Context, cfg *config.Config, resourceDB *gorm.DB) (imageapp.DeliveryStorage, error) {
	settings := cfg.ImageAgent.DeliveryStorage
	if settings == nil || !cfg.StorageCapacity || resourceDB == nil ||
		settings.Bucket == "" || settings.Bucket == cfg.ImageAgent.ArtifactStore.S3.Bucket ||
		settings.Bucket == cfg.ProductCollectionSourceMedia.S3.Bucket || settings.AccessKeyID == "" || settings.SecretAccessKey == "" ||
		settings.ArtifactMode != "aws" && settings.ArtifactMode != "cos" ||
		settings.ArtifactMode == "cos" && !settings.COSImmutableNonVersionedBucketPolicy {
		return imageapp.DeliveryStorage{}, errors.New("product image delivery requires metered private storage")
	}
	private := KnowledgeStorageConfig{Region: settings.Region, Endpoint: settings.Endpoint, AccessKeyID: settings.AccessKeyID,
		SecretAccessKey: settings.SecretAccessKey, Bucket: settings.Bucket, Mode: settings.ArtifactMode,
		COSImmutableNonVersionedBucketPolicy: settings.COSImmutableNonVersionedBucketPolicy,
		CapacityIdentityProvider:             settings.CapacityIdentityProvider, CapacityMinIODeploymentID: settings.CapacityMinIODeploymentID}
	runtime, err := preparePrivateImageStorage(ctx, resourceDB, private, asset.ImageDeliveryObjectPrefix, settings.UsePathStyle)
	if err != nil {
		return imageapp.DeliveryStorage{}, err
	}
	return imageapp.DeliveryStorage{Objects: runtime.Objects, Capacity: runtime.Capacity, Namespace: runtime.Namespace}, nil
}
