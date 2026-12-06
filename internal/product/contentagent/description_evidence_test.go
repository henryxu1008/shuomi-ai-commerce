package contentagent

import (
	"encoding/json"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
	"github.com/stretchr/testify/require"
)

func TestSingleCanonicalSellingPointSourceFollowsTheFrozenProduct(t *testing.T) {
	binding := agent.Binding{ProductKey: "product", CatalogVersion: "5", PublicationID: "approved-publication"}
	source := catalog.SourceRecord{Detail: "catalog-source"}
	for _, tc := range []struct {
		name    string
		sources []catalog.SourceRecord
		want    string
	}{
		{name: "one source", sources: []catalog.SourceRecord{source}, want: source.Detail},
		{name: "no sources"},
		{name: "empty source", sources: []catalog.SourceRecord{{}}},
		{name: "extra empty record", sources: []catalog.SourceRecord{source, {}}},
		{name: "same detail in multiple records", sources: []catalog.SourceRecord{source, source}},
		{name: "different sources", sources: []catalog.SourceRecord{source, {Detail: "second-source"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(canonicalinspect.Output{
				ProductKey: binding.ProductKey, CatalogVersion: binding.CatalogVersion, CatalogPublicationID: binding.PublicationID,
				Snapshot: catalog.ProductSnapshot{Sources: tc.sources},
			})
			require.NoError(t, err)
			id, err := SingleCanonicalSellingPointSource(raw, binding)
			require.NoError(t, err)
			require.Equal(t, tc.want, id)

			for _, other := range []agent.Binding{
				{ProductKey: "unrelated", CatalogVersion: binding.CatalogVersion, PublicationID: binding.PublicationID},
				{ProductKey: binding.ProductKey, CatalogVersion: "6", PublicationID: binding.PublicationID},
				{ProductKey: binding.ProductKey, CatalogVersion: binding.CatalogVersion, PublicationID: "unrelated"},
			} {
				id, err := SingleCanonicalSellingPointSource(raw, other)
				require.ErrorIs(t, err, agent.ErrUnavailable)
				require.Empty(t, id)
			}
		})
	}
}
