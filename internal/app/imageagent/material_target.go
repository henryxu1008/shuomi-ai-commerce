package imageagentapp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	productimage "github.com/henryxu1008/shuomi-ai-commerce/internal/product/image"
	"golang.org/x/sync/errgroup"
	"image"
	"time"
)

// Original material has no official publishing claim. Its actual artifact is
// still validated by the existing bounded probe before the Asset transaction.
type ImageSetMaterialTargetResolver struct {
	Official           asset.ImageSetTargetResolver
	ReadBytes          SourceByteReader
	ReadGeneratedBytes GeneratedMaterialByteReader
	ReadOwnedSource    func(context.Context, string, string, int64) ([]byte, bool, error)
}

func (r ImageSetMaterialTargetResolver) ResolveImageSetTarget(ctx context.Context, source asset.SourceSelection, target *asset.ImageSetTarget, selected []asset.ApprovedAsset) (asset.ImageSetTargetResolution, error) {
	if source.TargetPlatform != "product" {
		if r.Official == nil {
			return asset.ImageSetTargetResolution{}, asset.ErrRepositoryUnavailable
		}
		return r.Official.ResolveImageSetTarget(ctx, source, target, selected)
	}
	if ctx == nil || target != nil || r.ReadBytes == nil || len(selected) == 0 || len(selected) > 40 {
		return asset.ImageSetTargetResolution{}, asset.ErrInvalidApproval
	}
	for _, item := range selected {
		if item.OfficialPlacement != nil {
			return asset.ImageSetTargetResolution{}, asset.ErrInvalidApproval
		}
	}
	bounded, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	group, probeContext := errgroup.WithContext(bounded)
	group.SetLimit(4)
	for index, item := range selected {
		group.Go(func() error {
			var content []byte
			var err error
			switch {
			case item.GenerationEvidence != nil:
				if r.ReadGeneratedBytes == nil {
					return asset.ErrInvalidApproval
				}
				content, err = r.ReadGeneratedBytes(probeContext, source, item, productimage.MaxInlineArtifactBytes)
			case item.SourceApproval != nil && item.SourceApproval.ManualMedia != nil:
				content, err = r.readManualMaterial(probeContext, item)
				if err != nil {
					return err
				}
			default:
				if _, err := imageagent.ValidateSafeImageURL(item.URL); err != nil {
					return asset.ErrInvalidApproval
				}
				content, err = r.ReadBytes(probeContext, imageagent.AuthorizedAsset{ID: item.ID, URL: item.URL}, productimage.MaxInlineArtifactBytes)
			}
			if err != nil || len(content) == 0 || len(content) > productimage.MaxInlineArtifactBytes {
				return asset.ErrInvalidApproval
			}
			configuration, format, err := image.DecodeConfig(bytes.NewReader(content))
			if err != nil || (format != "jpeg" && format != "png" && format != "webp") || configuration.Width <= 0 || configuration.Height <= 0 || configuration.Width > 10000 || configuration.Height > 10000 || int64(configuration.Width)*int64(configuration.Height) > 20_000_000 {
				return asset.ErrInvalidApproval
			}
			if _, _, err = image.Decode(bytes.NewReader(content)); err != nil || probeContext.Err() != nil {
				return asset.ErrInvalidApproval
			}
			if item.GenerationEvidence != nil {
				hash := sha256.Sum256(content)
				if hex.EncodeToString(hash[:]) != item.GenerationEvidence.ArtifactHash || configuration.Width != item.Width || configuration.Height != item.Height {
					return asset.ErrApprovalConflict
				}
			}
			if (item.SourceApproval == nil || item.SourceApproval.ManualMedia != nil) && (configuration.Width != item.Width || configuration.Height != item.Height) {
				return asset.ErrApprovalConflict
			}
			if item.SourceApproval != nil {
				selected[index].Width, selected[index].Height = configuration.Width, configuration.Height
			}
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return asset.ImageSetTargetResolution{}, err
	}
	return asset.ImageSetTargetResolution{}, nil
}

func (r ImageSetMaterialTargetResolver) readManualMaterial(ctx context.Context, item asset.ApprovedAsset) ([]byte, error) {
	approval := item.SourceApproval
	ref := approval.ManualMedia
	if r.ReadOwnedSource == nil || !ref.Valid() || item.SourceAssetID != "source-media-"+ref.Hash ||
		approval.ReferenceHash != asset.ReferenceHash(item.SourceAssetID, item.URL) {
		return nil, asset.ErrInvalidApproval
	}
	// Reusing an approved upload must read the original uploader's object.
	content, owned, err := r.ReadOwnedSource(ctx, approval.ActorID, item.URL, ref.Bytes)
	if err != nil || !owned {
		return nil, asset.ErrInvalidApproval
	}
	hash := sha256.Sum256(content)
	if int64(len(content)) != ref.Bytes || hex.EncodeToString(hash[:]) != ref.Hash {
		return nil, asset.ErrApprovalConflict
	}
	return content, nil
}
