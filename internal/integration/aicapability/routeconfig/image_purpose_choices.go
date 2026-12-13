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

// HasDedicatedGRSaiAutoFill also sees a withdrawn publication so a cold image
// runtime cannot silently choose the manual route in its place.
func (c *SharedCatalog) HasDedicatedGRSaiAutoFill(ctx context.Context) (bool, error) {
	if c == nil || c.Platform == nil {
		return false, nil
	}
	if c.Platform.PlatformGRSaiAutoFillConnection != "" {
		return true, nil
	}
	protected, err := storedGRSaiAutoFillConnection(ctx, c.Platform.Reader)
	return protected != "", err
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
	dedicated, err := c.HasDedicatedGRSaiAutoFill(ctx)
	if err != nil {
		return d.ImagePurposePair{}, err
	}
	if dedicated {
		readFill = c.Platform.ReadPlatformGRSaiAutoFill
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
