package routeconfigstore

import (
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestPublicCapabilityIndexPostgres(t *testing.T) {
	_, db := fixture(t)
	ctx := t.Context()
	first, err := d.ReadPublicCapabilities(ctx, db, "openai")
	require.NoError(t, err)
	require.Equal(t, d.NoRevision, first.ID)
	rows := map[string]d.PublicAbilities{"picture": {Editing: true, Generation: true}}
	require.NoError(t, first.Update(ctx, db, rows))
	loaded, err := d.ReadPublicCapabilities(ctx, db, "openai")
	require.NoError(t, err)
	require.Equal(t, rows, loaded.Models)
	require.NoError(t, loaded.Update(ctx, db, rows))
	unchanged, err := d.ReadPublicCapabilities(ctx, db, "openai")
	require.NoError(t, err)
	require.Equal(t, loaded.ID, unchanged.ID)
	require.NoError(t, loaded.Update(ctx, db, map[string]d.PublicAbilities{"picture": {Generation: true}}))
	require.ErrorIs(t, loaded.Update(ctx, db, map[string]d.PublicAbilities{"picture": {Text: true}}), d.ErrConflict)
	current, err := d.ReadPublicCapabilities(ctx, db, "openai")
	require.NoError(t, err)
	require.Equal(t, d.PublicAbilities{Generation: true}, current.Models["picture"])
	require.ErrorIs(t, current.Update(ctx, db, map[string]d.PublicAbilities{"picture": {}}), d.ErrInvalid)
	different, err := d.ReadPublicCapabilities(ctx, db, "bailian")
	require.NoError(t, err)
	require.Empty(t, different.Models)
	_, err = d.ReadPublicCapabilities(ctx, db, "compatible")
	require.ErrorIs(t, err, d.ErrInvalid)
}
