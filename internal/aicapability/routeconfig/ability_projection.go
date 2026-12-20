package routeconfig

import "context"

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
