package testrates

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOwnedTextSnapshotFollowsOnlyExplicitTextContradictions(t *testing.T) {
	const model = "gpt-5.4-mini"
	const old = model + "-2026-03-17"
	const next = model + "-2026-06-20"
	card := modelCapacityFixture()
	for _, tc := range []struct {
		name, from, to string
		text, commerce bool
	}{
		{"default", old, next, true, true},
		{"missing-default", "- Default snapshot: `" + old + "`\n", "", false, false},
		{"other-model", "Model ID: `" + model + "`", "Model ID: `other`", false, false},
		{"ordinary-does-not-require-structured", "## Supported features", "## Unsupported features", false, true},
		{"unsupported-responses", "| Supported |", "| Unsupported |", true, true},
		{"unsupported-text-input", "Input modalities: text, image", "Input modalities: image", true, true},
		{"unsupported-text-output", "Output modalities: text", "Output modalities: audio", true, true},
		{"unknown-modality", "Output modalities: text", "Output modalities: unknown", false, false},
		{"conflicting-modalities", "Output modalities: text", "Output modalities: audio\n\nNotes.\n\n- Output modalities: text", false, false},
		{"price-only", "$0.750", "$0.740", false, false},
		{"no-vision", "Input modalities: text, image", "Input modalities: text", false, false},
		{"ambiguous-default", old, next + "`\n- Default snapshot: `" + old, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			detail := strings.Replace(card, tc.from, tc.to, 1)
			c := New(publicTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.String() == openAIURL {
					return publicReply(openAIStandardFixture), nil
				}
				return publicReply(detail), nil
			}))
			require.False(t, c.OwnedTextSnapshotChanged(model, old))
			c.Resolve(t.Context(), "openai", model, func(context.Context) bool { return true })
			require.Equal(t, tc.text, c.OwnedTextSnapshotChanged(model, old))
			require.Equal(t, tc.text, c.OwnedTextSnapshotChanged(old, old))
			require.False(t, c.OwnedTextSnapshotChanged("other", old))
			require.Equal(t, tc.commerce, c.CommerceSnapshotChanged(model, model, old))
			if tc.name == "default" {
				require.False(t, c.OwnedTextSnapshotChanged(model, next))
			}
		})
	}
}
