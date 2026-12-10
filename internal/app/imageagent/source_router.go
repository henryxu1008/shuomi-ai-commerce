package imageagentapp

import (
	"context"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
)

// Routing is selected by the server route or the immutable plan. A missing or
// denied owner never causes another source table to be tried.
type ImageSetSourceRouter struct {
	Acquisition, Supply, OwnProduct ImageSetSourceReader
}

func (r ImageSetSourceRouter) ReadImageSetSource(ctx context.Context, identity imageagent.ExecutionIdentity, input imageagent.PrepareImageSetInput) (imageagent.ImageSetPreparation, error) {
	var reader ImageSetSourceReader
	switch input.ContextKind {
	case imageagent.ImageSourceAcquisition:
		reader = r.Acquisition
	case imageagent.ImageSourceListing:
		reader = r.Supply
	case imageagent.ImageSourceOwnProduct:
		reader = r.OwnProduct
	default:
		return imageagent.ImageSetPreparation{}, imageagent.ErrIdentityRequired
	}
	if reader == nil {
		return imageagent.ImageSetPreparation{}, imageagent.ErrIdentityRequired
	}
	prepared, err := reader.ReadImageSetSource(ctx, identity, input)
	if err == nil && prepared.Source.ContextKind != input.ContextKind {
		return imageagent.ImageSetPreparation{}, imageagent.ErrIdentityRequired
	}
	return prepared, err
}
