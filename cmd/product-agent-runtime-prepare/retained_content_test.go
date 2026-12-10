package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/schema/productagentruntime"
	"github.com/stretchr/testify/require"
)

func TestRetainedSocketMatchesPrivateAnchor(t *testing.T) {
	anchor := productagentruntime.RetainedContentAnchor{SocketDirectory: "/var/run/postgresql", Port: 5432}
	const correct = "host=/var/run/postgresql port=5432 dbname=shopify1842_workbench user=postgres sslmode=disable"
	if _, err := retainedSocketConfig(correct, anchor); err != nil {
		t.Fatal(err)
	}
	for _, wrong := range []string{
		"host=127.0.0.1 port=5432 user=postgres sslmode=disable",
		"host=/tmp port=5432 user=postgres sslmode=disable",
		"host=/var/run/postgresql port=15432 user=postgres sslmode=disable",
		"host=/var/run/postgresql port=5432 user=ai_workbench_runtime sslmode=disable",
		"host=/var/run/postgresql,/tmp port=5432 user=postgres sslmode=disable",
	} {
		_, err := retainedSocketConfig(wrong, anchor)
		require.Error(t, err, wrong)
	}
}

func TestRetainedAnchorRejectsAmbiguousInput(t *testing.T) {
	for _, raw := range []string{
		`{"systemIdentifier":"1","systemIdentifier":"2","databaseOid":4}`,
		`{"systemIdentifier":"1","databaseOid":4,"surprise":true}`,
		`{"systemIdentifier":"1","databaseOid":4} {}`,
	} {
		_, err := decodeRetainedAnchor([]byte(raw))
		require.Error(t, err, raw)
	}
}

func TestRetainedAnchorRequiresPrivateRegularFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the retained maintenance entry runs on the PostgreSQL Unix socket")
	}
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "anchor.json")
	require.NoError(t, os.WriteFile(path, []byte(`{"systemIdentifier":"1","databaseOid":4,"socketDirectory":"/var/run/postgresql","port":5432}`), 0600))
	anchor, err := retainedAnchor(ctx, path)
	require.NoError(t, err)
	require.Equal(t, uint32(4), anchor.DatabaseOID)

	link := filepath.Join(dir, "link.json")
	require.NoError(t, os.Symlink(path, link))
	_, err = retainedAnchor(ctx, link)
	require.ErrorContains(t, err, "protected regular file")
	require.NoError(t, os.Chmod(path, 0644))
	_, err = retainedAnchor(ctx, path)
	require.ErrorContains(t, err, "protected regular file")
}
