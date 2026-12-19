package routeconfiguration

import (
	"context"
	"crypto/tls"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
)

func compatibleFixture(t *testing.T, transport http.RoundTripper) (*ModelQuery, *queryCredentials) {
	t.Helper()
	q, s := providerFixture(t)
	s.row.Channel = credential.CompatibleOpenAIChannel
	s.row.BaseURL = "https://compat.fixture.test/v1"
	s.row = s.row.WithIdentity()
	q.managed.Registrations = platformImageRegistrations{registration: credential.Registration{OrganizationID: s.row.OrganizationID, ConnectionID: s.row.ConnectionID, Name: "fixture", Revision: 1, Template: credential.CompatibleMiniTemplate}}
	g := CompatibleModelDirectoryGrant{ConnectionID: s.row.ConnectionID, Revision: s.row.Revision}
	require.NoError(t, q.SetCompatibleModelDirectory("org-a", g, s, transport))
	require.Error(t, q.SetCompatibleModelDirectory("org-a", g, s, transport))
	return q, s
}

func TestCompatibleDirectoryFixedReadAndStatuses(t *testing.T) {
	const listed = `{"object":"list","data":[{"id":"org/alpha","object":"model","owned_by":"private"},{"id":"beta","object":"model"},{"id":"org/alpha","object":"model"}],"has_more":false}`
	for _, tc := range []struct {
		code         int
		body, status string
	}{
		{200, listed, "listed"}, {200, `{"object":"list","data":[]}`, "empty"},
		{200, `{"object":"list","data":[],"has_more":true}`, "unconfirmed"},
		{200, `{"object":"list","data":[],"next":"yes"}`, "unconfirmed"},
		{200, `{"object":"list","data":null}`, "unconfirmed"},
		{200, `{"object":"list","data":[{"id":"missing-object"}]}`, "unconfirmed"},
		{200, `{"object":"list","data":[{"id":"x","id":"y","object":"model"}]}`, "unconfirmed"},
		{200, `{"object":"list","data":[{"id":"x","object":"model"},{"id":"wrong id","object":"model"}]}`, "unconfirmed"},
		{200, `{"object":"list","data":[{"id":"fixture-only","object":"model"}]}`, "unconfirmed"},
		{200, `{"object":"list","data":[]}` + strings.Repeat(" ", directoryLimit), "unconfirmed"},
		{200, `{"object":"list","data":[],"has_more":null}`, "unconfirmed"},
		{200, `{"object":"list","data":[],"error":"failed"}`, "unconfirmed"},
		{200, `{"data":[]}`, "unconfirmed"},
		{404, "", "unsupported"}, {405, "", "unsupported"}, {501, "", "unsupported"},
		{401, "", "denied"}, {403, "", "denied"}, {429, "", "throttled"},
		{500, "", "unavailable"}, {307, "", "unavailable"}, {0, "", "timeout"},
	} {
		calls := 0
		q, s := compatibleFixture(t, sharedBailianTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			require.Equal(t, "GET", r.Method)
			require.Equal(t, "https://compat.fixture.test/v1/models", r.URL.String())
			require.Nil(t, r.Body)
			require.Equal(t, "Bearer fixture-only", r.Header.Get("Authorization"))
			require.Equal(t, "application/json", r.Header.Get("Accept"))
			if tc.code == 0 {
				return nil, context.DeadlineExceeded
			}
			return &http.Response{StatusCode: tc.code, Header: http.Header{"Content-Type": {"application/json"}, "Retry-After": {"300"}, "Location": {"https://elsewhere.invalid"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		}))
		inspect := func() (ProviderResult, error) {
			return q.ListCompatibleDirectory(context.Background(), "org-a", s.row.ConnectionID, 2, func(context.Context) bool { return true })
		}
		result, err := inspect()
		require.NoError(t, err)
		require.Equal(t, tc.status, result.Status, "HTTP %d", tc.code)
		require.False(t, result.CheckedAt.IsZero())
		if tc.status == "listed" {
			require.Equal(t, []string{"org/alpha", "beta"}, result.Models)
		} else {
			require.Nil(t, result.Models)
		}
		if tc.code == 429 {
			require.Equal(t, time.Minute, result.RetryAfter.Sub(result.CheckedAt))
		}
		again, err := inspect()
		require.NoError(t, err)
		require.Equal(t, "throttled", again.Status)
		require.Equal(t, 1, calls)
	}
}

func TestCompatibleDirectoryAmbiguousEmptyPageCannotEnableManualEntry(t *testing.T) {
	for name, value := range map[string]string{"Content-Range": "items */20", "Link": "</v1/models?page=2>; rel=next", "X-Next-Page": "2"} {
		q, s := compatibleFixture(t, sharedBailianTransport(func(*http.Request) (*http.Response, error) {
			h := http.Header{"Content-Type": {"application/json"}}
			h.Set(name, value)
			return &http.Response{StatusCode: 200, Header: h, Body: io.NopCloser(strings.NewReader(`{"object":"list","data":[]}`))}, nil
		}))
		result, err := q.ListCompatibleDirectory(context.Background(), "org-a", s.row.ConnectionID, 2, func(context.Context) bool { return true })
		require.NoError(t, err)
		require.Equal(t, "unconfirmed", result.Status, name)
	}
}

func TestCompatibleDirectoryScopeAndRechecks(t *testing.T) {
	q, s := compatibleFixture(t, nil)
	transport := q.compatibleDirectory.transport.(*http.Transport)
	require.Nil(t, transport.Proxy)
	require.True(t, transport.DisableKeepAlives)
	require.True(t, transport.DisableCompression)
	require.Equal(t, uint16(tls.VersionTLS12), transport.TLSClientConfig.MinVersion)
	id := s.row.ConnectionID
	yes := func(context.Context) bool { return true }
	s.resolve = func() credential.Secret { t.Fatal("read an unauthorized key"); return credential.Secret{} }
	for _, org := range []string{"org-b", credential.PlatformOwner} {
		_, e := q.ListCompatibleDirectory(context.Background(), org, id, 2, yes)
		require.ErrorIs(t, e, ErrModelQueryForbidden)
	}
	_, e := q.ListCompatibleDirectory(context.Background(), "org-a", id, 3, yes)
	require.ErrorIs(t, e, ErrModelQueryForbidden)
	_, e = q.ListCompatibleDirectory(context.Background(), "org-a", id, 2, func(context.Context) bool { return false })
	require.ErrorIs(t, e, ErrModelQueryForbidden)
	for _, change := range []func(*credential.Metadata){
		func(m *credential.Metadata) { m.Enabled = false }, func(m *credential.Metadata) { m.KeyPresent = false },
		func(m *credential.Metadata) { m.Revision++ }, func(m *credential.Metadata) { m.BaseURL = credential.OfficialOpenAIBaseURL },
		func(m *credential.Metadata) { m.BaseURL = "https://unsafe.local/v1" }, func(m *credential.Metadata) { m.OrganizationID = "other" },
	} {
		saved := s.row
		change(&s.row)
		s.row = s.row.WithIdentity()
		_, e = q.ListCompatibleDirectory(context.Background(), "org-a", id, 2, yes)
		require.Error(t, e)
		s.row = saved
	}
	for _, phase := range []string{"before", "after", "revoked"} {
		calls := 0
		live := true
		var current *queryCredentials
		query, store := compatibleFixture(t, sharedBailianTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			if phase == "after" {
				current.row.Revision++
			} else {
				live = false
			}
			return &http.Response{StatusCode: 404, Body: http.NoBody}, nil
		}))
		current = store
		resolve := store.resolve
		store.resolve = func() credential.Secret {
			secret := resolve()
			if phase == "before" {
				store.row.Revision++
			}
			return secret
		}
		result, e := query.ListCompatibleDirectory(context.Background(), "org-a", id, 2, func(context.Context) bool { return live })
		require.Error(t, e)
		require.Empty(t, result.Status)
		if phase == "before" {
			require.Zero(t, calls)
		} else {
			require.Equal(t, 1, calls)
		}
	}
}
