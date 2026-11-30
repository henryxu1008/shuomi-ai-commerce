package currentapplication

import (
	"context"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/core/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/httpimage"
	s3integration "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/s3"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"net/url"
	"strings"
)

func ValidateSourceMediaStorage(c config.ImageAgentArtifactStoreConfig, isolatedTrial bool) error {
	if !c.Enabled || c.Provider != "s3" || strings.TrimSpace(c.S3.Region) == "" || strings.TrimSpace(c.S3.AccessKeyID) == "" || strings.TrimSpace(c.S3.SecretAccessKey) == "" || strings.TrimSpace(c.S3.Bucket) == "" || len(c.S3.Bucket) > 128 || c.IsolatedTrialGeneratedURLs {
		return collection.ErrUnavailable
	}
	if isolatedTrial {
		if c.S3.ArtifactMode != "aws" || !c.S3.UsePathStyle {
			return collection.ErrUnavailable
		}
		_, err := productsourcing.NewIsolatedTrialSourceMediaURLPolicy(c.PublicBase, c.S3.Bucket, c.S3.Endpoint)
		return err
	}
	parsed, e := url.Parse(c.PublicBase)
	if _, err := httpimage.ValidatePublicHTTPSURL(c.PublicBase); err != nil || e != nil || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.Port() != "" && parsed.Port() != "443" {
		return collection.ErrUnavailable
	}
	if c.S3.Endpoint != "" {
		u, e := url.Parse(c.S3.Endpoint)
		if e != nil || u.Hostname() == "" || u.Scheme != "http" && u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
			return collection.ErrUnavailable
		}
	}
	if c.S3.ArtifactMode != "aws" && (c.S3.ArtifactMode != "cos" || !c.S3.COSImmutableNonVersionedBucketPolicy || c.S3.Endpoint == "") {
		return collection.ErrUnavailable
	}
	return nil
}
func NewSourceMediaStorage(c config.ImageAgentArtifactStoreConfig, isolatedTrial bool) (productsourcing.SourceMediaStorage, error) {
	if err := ValidateSourceMediaStorage(c, isolatedTrial); err != nil {
		return nil, collection.ErrUnavailable
	}
	client, err := s3integration.NewClient(s3integration.ClientConfig{Region: c.S3.Region, Endpoint: c.S3.Endpoint, AccessKeyID: c.S3.AccessKeyID, SecretAccessKey: c.S3.SecretAccessKey, UsePathStyle: c.S3.UsePathStyle})
	if err != nil {
		return nil, err
	}
	return s3integration.NewUploaderWithOptions(client, s3integration.UploaderOptions{Bucket: c.S3.Bucket, PublicBase: c.PublicBase, ArtifactCapabilities: s3integration.ArtifactStorageCapabilities{Mode: s3integration.ArtifactStorageMode(c.S3.ArtifactMode), COSImmutableNonVersionedBucketPolicy: c.S3.COSImmutableNonVersionedBucketPolicy}})
}

// NewShopifyTrialOwnedSourceReader exposes only the authorized published
// object read operation to the dedicated Shopify media trial.
func NewShopifyTrialOwnedSourceReader(c config.ImageAgentArtifactStoreConfig) (func(context.Context, string, string, int64) ([]byte, bool, error), error) {
	storage, err := NewSourceMediaStorage(c, true)
	if err != nil {
		return nil, err
	}
	return (productsourcing.SourceMedia{Storage: storage}).ReadAuthorizedPublished, nil
}
