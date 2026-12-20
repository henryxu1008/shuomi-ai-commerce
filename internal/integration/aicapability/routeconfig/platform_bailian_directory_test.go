package routeconfiguration

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type bailianDirectoryRoundTrip func(*http.Request) (*http.Response, error)

func (f bailianDirectoryRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestUnifiedBailianDirectoryRetainsOnlySupportedCapabilities(t *testing.T) {
	const base = "https://beijing-a.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"
	const response = `{"success":true,"output":{"page_no":2,"page_size":20,"total":25,"models":[
 {"model":"only-text","capabilities":["TG"]},
 {"model":"both","capabilities":["VU","TG","VG"]},
 {"model":"only-image","capabilities":["IG"],"inference_metadata":{"request_modality":["Text","Image"],"response_modality":["Image"]}},
 {"model":"unknown","capabilities":["VG"]},
 {"model":"vision-only","capabilities":["VU"]}]}}`
	dst := map[string][]string{}
	d := platformBailianDirectory{abilities: dst, transport: bailianDirectoryRoundTrip(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "https://beijing-a.cn-beijing.maas.aliyuncs.com/api/v1/models?capabilities=TG&capabilities=VU&capabilities=IG&page_no=2&page_size=20", r.URL.String())
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(response))}, nil
	})}
	got := d.read(t.Context(), base, "synthetic-directory-key", 2)
	require.Equal(t, "listed", got.Status)
	require.Equal(t, []string{"only-text", "both", "only-image", "vision-only"}, got.Models)
	require.Equal(t, map[string][]string{"only-text": {"text"}, "both": {"text", "vision"}, "only-image": {"generation", "editing"}, "vision-only": {"vision"}}, dst)
}

func TestNativeBailianDirectoryHasOnlyTheSavedOfficialWorkspacePath(t *testing.T) {
	const exact = "https://beijing-a.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"
	require.Equal(t, "https://beijing-a.cn-beijing.maas.aliyuncs.com/api/v1/models?capabilities=TG&page_no=2&page_size=20", platformBailianDirectoryURL(exact, 2))
	for _, base := range []string{"", strings.Replace(exact, "https", "http", 1), exact + "/", "https://dashscope.aliyuncs.com/compatible-mode/v1",
		strings.Replace(exact, "cn-beijing", "cn-shanghai", 1), strings.Replace(exact, ".com/", ".com.attacker.invalid/", 1), exact + "?provider=other",
		strings.Replace(exact, ".com/", ".com:443/", 1), strings.Replace(exact, "beijing-a", "user@beijing-a", 1), strings.Replace(exact, "/compatible-mode/v1", "/api/v1/models", 1)} {
		require.Empty(t, platformBailianDirectoryURL(base, 1))
	}
	require.Empty(t, platformBailianDirectoryURL(exact, 0))
	require.Empty(t, platformBailianDirectoryURL(exact, 101))
}

func TestBailianDirectoryReadsOnlyStrictMetadataAndNeverFollowsRedirect(t *testing.T) {
	const exact = "https://beijing-a.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"
	const key = "synthetic-directory-key"
	base := `{"success":true,"code":null,"output":{"total":40,"page_no":1,"page_size":20,"models":[`
	for _, tc := range []struct {
		name, status, body string
		code               int
		count              int
		more               bool
	}{
		{"published metadata only", "listed", base + `{"model":"text-1","capabilities":["TG"],"description":"do not project","prices":[{"private":"never project"}]},{"model":"image-1","capabilities":["IG"]}]}}`, 200, 1, true},
		{"empty filtered page still has next", "empty", base + `{"model":"image","capabilities":["IG"]}]}}`, 200, 0, true},
		{"copied secret not projected", "unconfirmed", base + `{"model":"synthetic-directory-key","capabilities":["TG"]}]}}`, 200, 0, false},
		{"duplicate fields rejected", "unconfirmed", strings.Replace(base, `"page_no":1`, `"page_no":1,"page_no":1`, 1) + `]}}`, 200, 0, false},
		{"page mismatch rejected", "unconfirmed", strings.Replace(base, `"page_no":1`, `"page_no":2`, 1) + `]}}`, 200, 0, false},
		{"not directory response", "unconfirmed", `{"success":true,"output":{"model":"no"}}`, 200, 0, false},
		{"upstream unavailable status", "unavailable", `{"message":"not for client"}`, 503, 0, false},
		{"wrong secret", "authentication-rejected", `{"message":"not for client"}`, 401, 0, false},
		{"insufficient scope", "permission-denied", `{"message":"not for client"}`, 403, 0, false},
		{"provider retry", "throttled", "", 429, 0, false},
		{"redirect never followed", "unavailable", "", 307, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			d := &platformBailianDirectory{transport: bailianDirectoryRoundTrip(func(r *http.Request) (*http.Response, error) {
				calls++
				require.Equal(t, http.MethodGet, r.Method)
				require.Nil(t, r.Body)
				require.Equal(t, "Bearer "+key, r.Header.Get("Authorization"))
				require.Equal(t, "beijing-a.cn-beijing.maas.aliyuncs.com", r.URL.Host)
				headers := http.Header{"Content-Type": {"application/json"}}
				if tc.code == 307 {
					headers.Set("Location", "https://elsewhere.invalid/api/v1/models")
				}
				if tc.code == 429 {
					headers.Set("Retry-After", "6")
				}
				return &http.Response{StatusCode: tc.code, Header: headers, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			got := d.read(context.Background(), exact, key, 1)
			require.Equal(t, tc.status, got.Status)
			require.Len(t, got.Models, tc.count)
			require.Equal(t, tc.more, got.HasMore)
			require.Equal(t, 1, calls)
			require.Equal(t, 1, got.Page)
			require.Equal(t, tc.code == 429, got.RetryAfter != nil)
		})
	}
	calls := 0
	d := &platformBailianDirectory{transport: bailianDirectoryRoundTrip(func(r *http.Request) (*http.Response, error) { calls++; return nil, errors.New("not for client") })}
	require.Equal(t, "unavailable", d.read(context.Background(), exact, key, 1).Status)
	require.Equal(t, "unavailable", d.read(context.Background(), "https://elsewhere.invalid", key, 1).Status)
	require.Equal(t, 1, calls)
}
