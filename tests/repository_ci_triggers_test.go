package tests

import (
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestRepositoryCITriggersAllChangedPaths(t *testing.T) {
	t.Parallel()

	content, err := os.ReadFile(filepath.Join("..", ".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		On struct {
			Push struct {
				Paths []string `yaml:"paths"`
			} `yaml:"push"`
			PullRequest struct {
				Paths []string `yaml:"paths"`
			} `yaml:"pull_request"`
		} `yaml:"on"`
	}
	if err := yaml.Unmarshal(content, &workflow); err != nil {
		t.Fatal(err)
	}
	for trigger, paths := range map[string][]string{
		"push":         workflow.On.Push.Paths,
		"pull_request": workflow.On.PullRequest.Paths,
	} {
		if !containsAnyExact(paths, "**") {
			t.Errorf("repository CI %s trigger must cover all changed paths so the Required CI Gate is stable", trigger)
		}
	}
}

func containsAnyExact(values []string, candidates ...string) bool {
	for _, value := range values {
		for _, candidate := range candidates {
			if value == candidate {
				return true
			}
		}
	}
	return false
}
