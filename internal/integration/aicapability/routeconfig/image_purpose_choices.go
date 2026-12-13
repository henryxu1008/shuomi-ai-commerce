package routeconfiguration

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

func (c *SharedCatalog) ImagePurposeChoiceEnabled() bool {
	return c != nil && c.Platform != nil && c.ImagePurposeAccess != nil
}

func (c *SharedCatalog) QualifiedImagePurposePair(ctx context.Context, org string) (d.ImagePurposePair, error) {
	if !c.ImagePurposeChoiceEnabled() {
		return d.ImagePurposePair{}, d.ErrNeedsConfiguration
	}
	planning, err := c.QualifyProductImagePlanning(ctx, org)
	if err != nil {
		return d.ImagePurposePair{}, err
	}
	if planning.CredentialOwner != credential.PlatformOwner || planning.Text == nil || !planning.Text.BailianProductVisionProfile() {
		return d.ImagePurposePair{}, d.ErrNeedsConfiguration
	}
	readFill := c.Platform.ReadPlatformGRSaiProductImage
	if c.Platform.PlatformGRSaiAutoFillConnection != "" {
		readFill = c.Platform.ReadPlatformGRSaiAutoFill
	} else {
		protected, err := storedGRSaiAutoFillConnection(ctx, c.Platform.Reader)
		if err != nil {
			return d.ImagePurposePair{}, err
		}
		if protected != "" {
			return d.ImagePurposePair{}, d.ErrNeedsConfiguration
		}
	}
	fill, _, err := readFill(ctx, org)
	if err != nil {
		return d.ImagePurposePair{}, err
	}
	if fill.CredentialOwner != credential.PlatformOwner || fill.Image == nil ||
		fill.Image.Protocol != aicapability.GRSaiProductImageProtocol ||
		fill.Price.UsageVersion != aicapability.GRSaiImageCountV1 {
		return d.ImagePurposePair{}, d.ErrNeedsConfiguration
	}
	if err := c.ImagePurposeAccess(ctx, org, planning.Reference, fill.Reference); err != nil {
		return d.ImagePurposePair{}, err
	}
	return d.ImagePurposePair{Planning: planning, SingleFill: fill}, nil
}
