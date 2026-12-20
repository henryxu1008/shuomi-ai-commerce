package routeconfig

import (
	"context"
	"net/http"
)

type ImageTransportReader interface {
	PresetImageTransport(bool, string) http.RoundTripper
}

func (s *SharedModelService) PresetImageTransport(owned bool, provider string) http.RoundTripper {
	if s != nil {
		if c, ok := s.Catalog.(ImageTransportReader); ok {
			return c.PresetImageTransport(owned, provider)
		}
	}
	return nil
}

// An immediate pre-send check must never start another directory scan or
// refresh remote prices after qualifying the selected binding.
type ImageDispatchReader interface {
	ReadImageDispatch(context.Context, string, string) (AbilityImageOption, error)
}

func (s *SharedModelService) ReadImageDispatch(ctx context.Context, org, binding string) (AbilityImageOption, error) {
	if s == nil {
		return AbilityImageOption{}, ErrUnavailable
	}
	reader, ok := s.Catalog.(ImageDispatchReader)
	if !ok {
		return AbilityImageOption{}, ErrUnavailable
	}
	return reader.ReadImageDispatch(ctx, org, binding)
}

func (s *SharedModelService) ReadAbilityImages(ctx context.Context, org string) ([]AbilityImageOption, error) {
	if s == nil {
		return nil, ErrUnavailable
	}
	reader, ok := s.Catalog.(AbilityImageReader)
	if !ok {
		return nil, nil
	}
	return reader.ReadAbilityImages(ctx, org)
}
