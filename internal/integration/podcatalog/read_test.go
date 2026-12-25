package podcatalog

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/pod"
	"github.com/stretchr/testify/require"
)

type testTransport func(*http.Request) (*http.Response, error)

func (f testTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestBoundedReadDoesNotFollowRedirectOrReturnUnvalidatedResponse(t *testing.T) {
	scope := collection.Scope{OrganizationID: "org", ActorID: "actor", MemberID: "member"}
	a := pod.CatalogAccess{Scope: scope, Connection: pod.SupplierConnection{OrganizationID: "org", Provider: "fixture", AccountID: "acct", Revision: "r1"}, Recheck: func(context.Context) error { return nil }}
	for _, v := range []struct {
		body, content string
		status        int
	}{
		{"01234567890123456", "application/json", 200},
		{"{}", "text/html", 200},
		{"{}", "application/json", 302},
		{`{"a":1,"a":2}`, "application/json", 200},
		{"{\"x\":\"\xff\"}", "application/json", 200},
	} {
		sends := 0
		r, err := NewReader(testTransport(func(req *http.Request) (*http.Response, error) {
			sends++
			require.Equal(t, "https://api.example.invalid/api/v1/test", req.URL.String())
			require.Equal(t, http.MethodGet, req.Method)
			require.Nil(t, req.Body)
			return &http.Response{StatusCode: v.status, Header: http.Header{"Content-Type": []string{v.content}, "Location": []string{"https://unapproved.invalid/elsewhere"}}, Body: io.NopCloser(strings.NewReader(v.body))}, nil
		}), "api.example.invalid", "fixture-v1", strings.Repeat("a", 64), time.Now)
		require.NoError(t, err)
		var dto map[string]any
		proof, err := r.Get(t.Context(), a, "/api/v1/test", nil, http.Header{"Authorization": []string{"Bearer fixture"}}, 16, &dto)
		require.Error(t, err)
		require.Empty(t, proof)
		require.Equal(t, 1, sends)
	}
	_, err := NewReader(nil, "api.example.invalid", "fixture-v1", strings.Repeat("a", 64), time.Now)
	require.Error(t, err, "never fall back to default live transport")
}
