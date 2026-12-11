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

func TestBuyerCopyUsesOnlyExactlyConfirmedTrialAttributes(t *testing.T) {
	binding := agent.Binding{ProductKey: "product", CatalogVersion: "8", PublicationID: "publication"}
	const annotation = "（合成测试规格）"
	approved := []ConfirmedTrialAttribute{
		{Name: "杯盖开合方式", SavedValue: "手动翻盖" + annotation, Annotation: annotation},
		{Name: "杯身尺寸", SavedValue: "杯身高 20 cm × 直径 8 cm（不含杯盖，合成测试规格）", Annotation: "，合成测试规格"},
	}
	snapshot := catalog.ProductSnapshot{
		Title: "600 mL 不锈钢保温杯",
		Attributes: []catalog.Attribute{
			{Name: approved[0].Name, Value: approved[0].SavedValue},
			{Name: approved[1].Name, Value: approved[1].SavedValue},
			{Name: "示例批次", Value: "SAMPLE-8"},
		},
		Sources: []catalog.SourceRecord{{Detail: "canonical-source"}},
	}
	encode := func(snapshot catalog.ProductSnapshot) json.RawMessage {
		t.Helper()
		wire, err := json.Marshal(canonicalinspect.Output{ProductKey: binding.ProductKey, CatalogVersion: binding.CatalogVersion, CatalogPublicationID: binding.PublicationID, Snapshot: snapshot})
		require.NoError(t, err)
		return wire
	}
	var old, clean canonicalinspect.Output
	before, err := BuyerCopyEvidence(encode(snapshot), binding, nil)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(before, &old))
	projected, err := BuyerCopyEvidence(encode(snapshot), binding, approved)
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(projected, &clean))
	require.Equal(t, approved[0].SavedValue, old.Snapshot.Attributes[0].Value)
	require.Equal(t, approved[1].SavedValue, old.Snapshot.Attributes[1].Value)
	require.Equal(t, "手动翻盖", clean.Snapshot.Attributes[0].Value)
	require.Equal(t, "杯身高 20 cm × 直径 8 cm（不含杯盖）", clean.Snapshot.Attributes[1].Value)
	require.Equal(t, old.Snapshot.Attributes[2], clean.Snapshot.Attributes[2])
	require.Equal(t, old.Snapshot.Sources, clean.Snapshot.Sources)

	mutations := map[string][]catalog.Attribute{
		"missing":   snapshot.Attributes[1:],
		"duplicate": append(append([]catalog.Attribute(nil), snapshot.Attributes...), snapshot.Attributes[1]),
		"changed":   {{Name: approved[0].Name, Value: "滑盖" + annotation}, snapshot.Attributes[1]},
	}
	for name, attributes := range mutations {
		t.Run(name, func(t *testing.T) {
			changed := snapshot
			changed.Attributes = attributes
			_, err := BuyerCopyEvidence(encode(changed), binding, approved)
			require.Error(t, err)
		})
	}
}
