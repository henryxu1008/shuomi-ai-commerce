package tests

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func expectedRetiredListingKitWorkflow(owner string) map[string]any {
	return map[string]any{
		"name":        "ListingKit " + owner + " Deploy",
		"on":          map[string]any{"workflow_dispatch": map[string]any{}},
		"permissions": map[string]any{},
		"jobs": map[string]any{"retired": map[string]any{
			"runs-on": "ubuntu-latest",
			"steps":   []any{map[string]any{"run": "echo \"::error::Legacy ListingKit " + owner + " release and rollback are retired; current-application production release is NOT_READY.\"\nexit 1\n"}},
		}},
	}
}

func TestListingKitRetiredReleaseEntrypointsHaveOnlyFixedFailure(t *testing.T) {
	for file, owner := range map[string]string{"listingkit-deploy.yml": "API", "listingkit-ui-deploy.yml": "UI"} {
		content, err := os.ReadFile(filepath.Join("..", ".github", "workflows", file))
		if err != nil {
			t.Fatal(err)
		}
		if err := validateRetiredListingKitWorkflow(content, owner); err != nil {
			t.Errorf("%s: %v", file, err)
		}
	}
	content, err := os.ReadFile(filepath.Join("..", "scripts", "build-push-deploy-listingkit-workbench.ps1"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(content)) != `throw "Legacy ListingKit API/UI release and rollback are retired; current-application production release is NOT_READY."` {
		t.Error("retired PowerShell wrapper must contain only its unconditional literal throw")
	}
}

// Neither workflow may gain triggers, credentials, jobs or commands. Check the
// entire YAML stream: Unmarshal alone would silently ignore a trailing document.
func validateRetiredListingKitWorkflow(content []byte, owner string) error {
	decoder := yaml.NewDecoder(bytes.NewReader(content))
	var actual map[string]any
	if err := decoder.Decode(&actual); err != nil {
		return err
	}
	var extra yaml.Node
	if err := decoder.Decode(&extra); err != io.EOF {
		return fmt.Errorf("retired release workflow must be exactly one YAML document")
	}
	if !reflect.DeepEqual(actual, expectedRetiredListingKitWorkflow(owner)) {
		return fmt.Errorf("retired %s workflow must contain only its permission-free, unconditional denial", owner)
	}
	return nil
}

func TestRetiredReleasePolicyRejectsWorkflowDrift(t *testing.T) {
	for _, owner := range []string{"API", "UI"} {
		for _, tc := range []struct {
			name   string
			mutate func(map[string]any)
		}{
			{"automatic trigger", func(w map[string]any) { w["on"] = map[string]any{"push": map[string]any{}} }},
			{"token scope", func(w map[string]any) { w["permissions"] = map[string]any{"id-token": "write"} }},
			{"extra job", func(w map[string]any) { w["jobs"].(map[string]any)["publish"] = map[string]any{} }},
			{"different runner", func(w map[string]any) {
				w["jobs"].(map[string]any)["retired"].(map[string]any)["runs-on"] = "self-hosted"
			}},
			{"action step", func(w map[string]any) {
				w["jobs"].(map[string]any)["retired"].(map[string]any)["steps"] = []any{map[string]any{"uses": "./some-action"}}
			}},
			{"successful exit", func(w map[string]any) {
				w["jobs"].(map[string]any)["retired"].(map[string]any)["steps"] = []any{map[string]any{"run": "exit 0"}}
			}},
		} {
			t.Run(owner+"/"+tc.name, func(t *testing.T) {
				w := expectedRetiredListingKitWorkflow(owner)
				tc.mutate(w)
				raw, err := yaml.Marshal(w)
				if err != nil {
					t.Fatal(err)
				}
				if validateRetiredListingKitWorkflow(raw, owner) == nil {
					t.Fatal("accepted altered workflow")
				}
			})
		}
		raw, err := yaml.Marshal(expectedRetiredListingKitWorkflow(owner))
		if err != nil {
			t.Fatal(err)
		}
		if validateRetiredListingKitWorkflow(append(raw, []byte("\n---\nname: unexpected\n")...), owner) == nil {
			t.Fatal("accepted trailing document")
		}
	}
}
