package aicapability

import "testing"

func TestOpenAIFixedMiniRequestKeyPreservesCanonicalV4(t *testing.T) {
	for _, tc := range []struct {
		name string
		key  string
		want bool
	}{
		{"legacy canonical", "a3f7ec9b-61b2-43b5-8d98-348c2001a6cf", true},
		{"legacy permissive variant", "a3f7ec9b-61b2-43b5-0d98-348c2001a6cf", true},
		{"canonical zero", "00000000-0000-0000-0000-000000000000", false},
		{"not v4", "a3f7ec9b-61b2-73b5-8d98-348c2001a6cf", false},
		{"uppercase", "A3f7ec9b-61b2-43b5-8d98-348c2001a6cf", false},
		{"non hex", "a3f7ec9g-61b2-43b5-8d98-348c2001a6cf", false},
		{"wrong separators", "a3f7ec9b_61b2-43b5-8d98-348c2001a6cf", false},
		{"extra separator", "a3f7ec9b-61b2-43b5-8d98-348c2001a6c-", false},
		{"undashed", "a3f7ec9b61b243b58d98348c2001a6cf", false},
		{"braced", "{a3f7ec9b-61b2-43b5-8d98-348c2001a6cf}", false},
		{"urn", "urn:uuid:a3f7ec9b-61b2-43b5-8d98-348c2001a6cf", false},
		{"whitespace", " a3f7ec9b-61b2-43b5-8d98-348c2001a6cf", false},
		{"empty", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := ValidOpenAIFixedMiniRequestKey(tc.key); got != tc.want {
				t.Fatalf("ValidOpenAIFixedMiniRequestKey(%q) = %t, want %t", tc.key, got, tc.want)
			}
		})
	}
}
