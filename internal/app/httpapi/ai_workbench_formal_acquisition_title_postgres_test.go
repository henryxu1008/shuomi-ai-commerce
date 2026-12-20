//go:build integration

package httpapi

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFormalBailianAcquisitionTitleHTTP(t *testing.T) {
	// This suite never restarts PostgreSQL. Keep its disposable data off the
	// shared Docker disk while exercising real transactions and write deadlines.
	admin, conn := startCommercialPostgres(t, "postgres:17.2-alpine", "--tmpfs", "/var/lib/postgresql/data:rw,size=1024m")
	require.NoError(t, admin.Exec("CREATE ROLE issue398_owner LOGIN CREATEDB CREATEROLE SUPERUSER PASSWORD 'title-cutover-fixture'").Error)
	t.Setenv("ISSUE398_TEST_DSN", fmt.Sprintf("host=127.0.0.1 port=%d user=issue398_owner password=title-cutover-fixture dbname=issue347 sslmode=disable", conn.Port))
	t.Run("legacy-confirmation", func(t *testing.T) { testProductAgentOwners(t, "content flow chat") })
	for _, scenario := range []string{
		"authorized-and-replay", "withdrawn", "withdrawn-after-claim", "wrong-purpose", "one-platform-release",
		"reactivated-before-prepare", "read-only-after-claim", "reactivated-after-claim",
	} {
		t.Run(scenario, func(t *testing.T) { testProductAgentOwners(t, "content flow chat") })
	}
	t.Run("shared-description-release", func(t *testing.T) { testProductAgentOwners(t, "content flow chat") })
	t.Run("shared-selling-points-release", func(t *testing.T) { testProductAgentOwners(t, "content flow chat") })
	t.Run("listing-copy", func(t *testing.T) {
		for _, scenario := range []string{"completed", "source-expired", "unknown", "reuse-pending", "after-points", "description-first"} {
			t.Run(scenario, func(t *testing.T) {
				testProductAgentOwnersWithFixtures(t, "content flow chat", nil, nil, &productContentHTTPFixture{
					transport: listingCopyFixtureTransport,
					exercise:  exerciseListingCopyFieldExecution,
				})
			})
		}
	})
}
