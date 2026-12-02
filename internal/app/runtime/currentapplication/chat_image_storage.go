package currentapplication

import (
	"context"
	"errors"

	capstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/storagecapacity"
	s3integration "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/s3"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/storagecapacity"
	"gorm.io/gorm"
)

// PrivateImageStorageRuntime carries the private object and capacity ports to the application composer.
type PrivateImageStorageRuntime struct {
	Objects   *s3integration.Uploader
	Capacity  storagecapacity.WriteAdmissionRecorder
	Namespace string
}

func prepareChatImageStorage(ctx context.Context, cfg *Config, db *gorm.DB) (*PrivateImageStorageRuntime, error) {
	if cfg.AIWorkbench == nil || cfg.AIWorkbench.ChatImageStorage == nil {
		return nil, nil
	}
	settings := *cfg.AIWorkbench.ChatImageStorage
	if !cfg.StorageCapacity || db == nil || settings.Bucket == "" || settings.AccessKeyID == "" || settings.SecretAccessKey == "" ||
		settings.Mode != "aws" && settings.Mode != "cos" || settings.Mode == "cos" && !settings.COSImmutableNonVersionedBucketPolicy {
		return nil, errors.New("Chat images require metered private immutable storage")
	}
	if cfg.SourceMedia != nil && cfg.SourceMedia.S3.Bucket == settings.Bucket && cfg.SourceMedia.S3.Endpoint == settings.Endpoint {
		return nil, errors.New("Chat images require a bucket separate from public source media")
	}
	return preparePrivateImageStorage(ctx, db, settings, "chat-image/", true)
}

func preparePrivateImageStorage(ctx context.Context, db *gorm.DB, settings KnowledgeStorageConfig, prefix string, usePathStyle bool) (*PrivateImageStorageRuntime, error) {
	clientConfig := settings.capacityClientConfig()
	clientConfig.UsePathStyle = usePathStyle
	namespace, err := s3integration.ResolveCapacityNamespace(ctx, clientConfig, settings.Bucket, settings.Mode)
	if err != nil {
		return nil, errors.New("private image storage identity is not admitted")
	}
	repo, err := capstore.New(db)
	if err != nil {
		return nil, err
	}
	if err = repo.EnsureNamespace(ctx, namespace, prefix, func(ctx context.Context) error {
		return s3integration.VerifyEmptyCapacityPrefix(ctx, clientConfig, settings.Bucket, prefix, settings.Mode)
	}); err != nil {
		return nil, errors.New("private image storage capacity namespace is not admitted")
	}
	client, err := s3integration.NewKnowledgeClient(clientConfig)
	if err != nil {
		return nil, errors.New("private image storage client is unavailable")
	}
	objects, err := s3integration.NewUploaderWithOptions(client, s3integration.UploaderOptions{
		Bucket: settings.Bucket, ArtifactCapabilities: s3integration.ArtifactStorageCapabilities{
			Mode: s3integration.ArtifactStorageMode(settings.Mode), COSImmutableNonVersionedBucketPolicy: settings.COSImmutableNonVersionedBucketPolicy,
		},
	})
	if err != nil {
		return nil, err
	}
	return &PrivateImageStorageRuntime{Objects: objects, Capacity: repo, Namespace: namespace}, nil
}
