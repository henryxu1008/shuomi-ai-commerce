package storeobservations

import (
	"encoding/json"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/pkg/pgschema"
	"github.com/stretchr/testify/require"
)

func TestExactObservationContractsAvoidColdSQLParser(t *testing.T) {
	original := alignmentBaselineChecks["heads.heads_kind_check"]
	current := "CHECK ((kind IS NOT NULL))"
	catalog := func(def string, valid bool) []byte {
		raw, err := json.Marshal(map[string]any{
			"constraints": [][]any{{"heads", "heads_kind_check", "c", def, valid}},
			"indexes":     [][]any{{"heads_pkey", "CREATE UNIQUE INDEX heads_pkey ON store_observations.heads USING btree (id)", true, true}},
		})
		require.NoError(t, err)
		return raw
	}
	// Record real parser work, independent of process startup and host speed.
	var parses int
	equivalent := func(got, want string) bool {
		if got != want {
			parses++
		}
		return pgschema.SchemaConstraintEqual(got, want)
	}
	a, b := catalog(original, true), catalog(current, true)
	require.False(t, alignmentCatalogEqual(a, b, false, equivalent))
	require.True(t, alignmentCatalogEqual(a, b, true, equivalent))
	require.True(t, alignmentCatalogEqual(b, b, false, equivalent))
	require.False(t, alignmentCatalogEqual(catalog(original, false), b, true, equivalent))
	require.Zero(t, parses, "exact A and B both have known definitions")

	// A non-identical representation still uses PostgreSQL semantic comparison.
	require.True(t, alignmentCatalogEqual(catalog("CHECK (kind IS NOT NULL)", true), b, false, equivalent))
	require.Positive(t, parses)
	require.False(t, alignmentCatalogEqual(catalog("CHECK (true)", true), b, false, equivalent))
}
