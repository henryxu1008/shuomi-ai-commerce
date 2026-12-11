package aiworkbench

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConfirmedImageReuseRetainsConsentWithoutRequiringARun(t *testing.T) {
	raw := `{
	  "version": "workbench-image-confirmed-reuse-v1",
	  "key":"11111111-1111-4111-8111-111111111111","memberId":"member","productKey":"product",
	  "input":{"consent":{"maximumMicropoints":"20000000"},"source":{"contextKind":"supply","itemId":"22222222-2222-4222-8222-222222222222","originalPublicationId":"publication","originalSnapshotVersion":2,"effectiveCatalogVersion":2,"targetPlatform":"product"},"basis":"originals","count":1},
	  "plan":{"requested":1,"slots":[{"material":{"sourceId":"front"},"edit":{"operation":"pad"}}]},
	  "confirmedPreviewDigests":["` + strings.Repeat("a", 64) + `"]
	}`
	intent, _, err := DecodeImageTaskIntent([]byte(raw))
	require.NoError(t, err)
	require.Nil(t, intent.Autonomous)
	require.EqualValues(t, 20_000_000, intent.Input.Consent.MaximumMicropoints)
	for _, rejected := range []string{
		strings.Replace(raw, `"sourceId":"front"`, `"sourceId":"front","assetId":"different"`, 1),
		strings.Replace(raw, `"slots":[{"material":{"sourceId":"front"},"edit":{"operation":"pad"}}]`, `"slots":[]`, 1),
		strings.Replace(raw, strings.Repeat("a", 64), "invalid", 1),
		strings.Replace(raw, "workbench-image-confirmed-reuse-v1", "workbench-image-reuse-v1", 1),
	} {
		_, _, err := DecodeImageTaskIntent([]byte(rejected))
		require.ErrorIs(t, err, ErrInvalid)
	}
}
