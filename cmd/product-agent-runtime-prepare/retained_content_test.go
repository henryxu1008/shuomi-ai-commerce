package main

import (
	"os"
	"path/filepath"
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
	path := filepath.Join(t.TempDir(), "anchor.json")
	for _, raw := range []string{
		`{"systemIdentifier":"1","systemIdentifier":"2","databaseOid":4}`,
		`{"systemIdentifier":"1","databaseOid":4,"surprise":true}`,
		`{"systemIdentifier":"1","databaseOid":4} {}`,
	} {
		require.NoError(t, os.WriteFile(path, []byte(raw), 0600))
		_, err := retainedAnchor(path)
		require.Error(t, err, raw)
	}
}
