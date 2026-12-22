package setup

import (
	"encoding/json"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/setupcontrol"
	"github.com/stretchr/testify/require"
	"os"
	"path/filepath"
	"testing"
)

func TestCandidateOnlyChangesSelectedModuleAndPreservesOtherFacts(t *testing.T) {
	original := map[string]any{"schemaVersion": float64(1), "knowledge": map[string]any{"enabled": true, "database": map[string]any{"password": "private", "user": "knowledge_runtime"}}, "controlledLocalDraft": map[string]any{"enabled": true, "allowedOrganizationIds": []any{"A"}}, "sentinel": "preserved"}
	candidate, e := changeModules(original, nil, map[string]bool{"knowledge": false})
	require.NoError(t, e)
	require.Equal(t, "preserved", candidate["sentinel"])
	require.Equal(t, original["controlledLocalDraft"], candidate["controlledLocalDraft"])
	require.Equal(t, false, candidate["knowledge"].(map[string]any)["enabled"])
	require.Equal(t, true, original["knowledge"].(map[string]any)["enabled"])
	_, e = changeModules(original, nil, map[string]bool{"not-an-owner": true})
	require.ErrorIs(t, e, setupcontrol.ErrInvalid)
	_, e = changeModules(original, nil, map[string]bool{"toolMarket": true})
	require.ErrorIs(t, e, setupcontrol.ErrInvalid)
}
func TestCandidatePreservesExactUnselectedJSONNumbers(t *testing.T) {
	original := map[string]any{"knowledge": map[string]any{"enabled": true}, "unchanged": map[string]any{"revision": json.Number("9007199254740993"), "rate": json.Number("0.1234567890123456789")}}
	next, e := changeModules(original, nil, map[string]bool{"knowledge": false})
	require.NoError(t, e)
	require.Equal(t, marshal(original["unchanged"]), marshal(next["unchanged"]))
}
func TestReleasePathsAcceptNextRouteNamesAndRejectTraversal(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "src", "[...path]", "route.ts")
	require.NoError(t, os.MkdirAll(filepath.Dir(file), 0700))
	require.NoError(t, os.WriteFile(file, []byte("route"), 0600))
	d := &Driver{source: root, release: Release{Files: map[string]string{"src/[...path]/route.ts": hash([]byte("route"))}}}
	require.NoError(t, d.verifySource())
	d.release.Files = map[string]string{"src/../outside": hash(nil)}
	require.ErrorIs(t, d.verifySource(), setupcontrol.ErrInvalid)
}
func TestNewInstallRejectsRetainedResourcesBeforeDispatch(t *testing.T) {
	require.ErrorIs(t, validateNew(setupcontrol.Request{Mode: "fresh", Project: "original", Profile: "base", ApplicationPort: 35444, IdentityPort: 35443, MailPort: 35425}, true), setupcontrol.ErrInvalid)
	require.ErrorIs(t, validateNew(setupcontrol.Request{Mode: "fresh", Project: "new-project", Profile: "base", ApplicationPort: 35444, IdentityPort: 35444, MailPort: 35425}, false), setupcontrol.ErrInvalid)
	require.NoError(t, validateNew(setupcontrol.Request{Mode: "fresh", Project: "new-project", Profile: "base", ApplicationPort: 45444, IdentityPort: 45443, MailPort: 45425}, false))
}
func TestFreshInstallSelectsOneExistingManifestFromReleaseSource(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "..", ".."))
	require.NoError(t, err)
	for profile, relative := range map[string]string{
		"base":    "deployments/docker/account/base.yaml",
		"unified": "deployments/docker/compose.yaml",
	} {
		file, err := freshComposeFile(root, profile)
		require.NoError(t, err)
		require.Equal(t, filepath.Join(root, filepath.FromSlash(relative)), file)
		require.FileExists(t, file)
	}
	for _, profile := range []string{"", "chat", "retained", "../../other"} {
		_, err := freshComposeFile(root, profile)
		require.ErrorIs(t, err, setupcontrol.ErrInvalid)
	}
}
func TestUnifiedRejectsInternalObjectStoragePorts(t *testing.T) {
	for _, port := range []int{9101, 9102} {
		for _, identity := range []bool{false, true} {
			r := setupcontrol.Request{Mode: "fresh", Project: "new-project", Profile: "unified", ApplicationPort: 45444, IdentityPort: 45443, MailPort: 45425}
			if identity {
				r.IdentityPort = port
			} else {
				r.ApplicationPort = port
			}
			require.ErrorIs(t, validateNew(r, false), setupcontrol.ErrInvalid)
		}
	}
}
func TestPrivateConfigurationCannotImportForeignIdentityOrDatabase(t *testing.T) {
	original := map[string]any{"identity": map[string]any{"issuer": "https://localhost:45443"}, "sourceAccountDatabase": map[string]any{"host": "127.0.0.1", "port": float64(5433), "database": "source_accounts", "user": "source_runtime", "password": "private"}}
	provided := map[string]any{}
	require.NoError(t, json.Unmarshal(marshal(original), &provided))
	require.True(t, sameDeployment(original, provided))
	provided["knowledge"] = map[string]any{"database": map[string]any{"host": "foreign", "port": float64(5433), "database": "knowledge", "user": "knowledge_runtime", "password": "private"}}
	require.False(t, sameDeployment(original, provided))
	delete(provided, "knowledge")
	provided["identity"] = map[string]any{"issuer": "https://another-instance"}
	require.False(t, sameDeployment(original, provided))
}
