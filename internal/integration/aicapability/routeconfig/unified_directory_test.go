package routeconfiguration

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

type unifiedDirectoryRoundTrip func(*http.Request) (*http.Response, error)

func (f unifiedDirectoryRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestUnifiedDirectoryCodec(t *testing.T) {
	for _, tc := range []struct {
		provider, raw, status string
		models                []string
	}{
		{"google", `{"models":[{"name":"models/gemini-opaque","supportedGenerationMethods":["generateContent"]},{"name":"models/no","supportedGenerationMethods":["embedContent"]}],"nextPageToken":"x"}`, "partial", []string{"gemini-opaque"}},
		{"anthropic", `{"data":[{"type":"model","id":"next-model"}],"has_more":false}`, "listed", []string{"next-model"}},
		{"siliconflow", `{"data":[{"id":"abc/test-name"},{"id":"abc/test-name"}]}`, "listed", []string{"abc/test-name"}},
		{"deepseek", `{"data":[{"id":"a","id":"b"}]}`, "unavailable", nil},
		{"openai", `{"data":[{"id":"ft:private"},{"id":"gpt-new","object":"model"}]}`, "listed", []string{"gpt-new"}},
		{"zhipu", `{"data":[{"id":"my-private-key"}]}`, "unavailable", nil},
		{"moonshot", `{"data":[]}`, "empty", nil},
	} {
		got, status := unifiedDirectoryIDs(tc.provider, []byte(tc.raw), "private-key", map[string][]string{})
		if status != tc.status || !slices.Equal(got, tc.models) {
			t.Fatalf("%s: %q %v", tc.provider, status, got)
		}
	}
}
func TestUnifiedDirectoryRequest(t *testing.T) {
	for _, p := range []string{"google", "anthropic", "deepseek", "openrouter"} {
		sent := 0
		transport := unifiedDirectoryRoundTrip(func(r *http.Request) (*http.Response, error) {
			sent++
			if r.Method != "GET" || r.Body != nil || r.URL.Scheme != "https" || strings.Contains(r.URL.String(), "private-key") {
				t.Fatal("bad wire")
			}
			want := map[string]string{"google": "X-Goog-Api-Key", "anthropic": "X-Api-Key"}[p]
			if want != "" && (r.Header.Get(want) != "private-key" || r.Header.Get("Authorization") != "") || want == "" && r.Header.Get("Authorization") != "Bearer private-key" {
				t.Fatal("wrong auth")
			}
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://other.invalid"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
		})
		if _, status := readUnifiedDirectory(context.Background(), transport, p, "private-key", map[string][]string{}); status != "unavailable" || sent != 1 {
			t.Fatal(status, sent)
		}
	}
}

func TestUnifiedCapabilitiesRequireStructuredEvidence(t *testing.T) {
	tc := []struct {
		provider, raw string
		want          []string
	}{
		{"openrouter", `{"data":[{"id":"future","architecture":{"input_modalities":["text","image"],"output_modalities":["text","image"]}}]}`, []string{"text", "vision", "generation", "editing"}},
		{"openrouter", `{"data":[{"id":"future","architecture":{"input_modalities":["text"],"output_modalities":["image"]}}]}`, []string{"generation"}},
		{"anthropic", `{"data":[{"id":"future","type":"model","capabilities":{"image_input":{"supported":true}}}]}`, []string{"text", "vision"}},
		{"openai", `{"data":[{"id":"future","object":"model","capabilities":{"image_input":{"supported":true}}}]}`, nil},
	}
	for _, v := range tc {
		dst := map[string][]string{}
		ids, status := unifiedDirectoryIDs(v.provider, []byte(v.raw), "private-key", dst)
		if status != "listed" || !slices.Equal(ids, []string{"future"}) || !slices.Equal(dst["future"], v.want) {
			t.Fatalf("%s: %v %s %+v", v.provider, ids, status, dst)
		}
	}
}
