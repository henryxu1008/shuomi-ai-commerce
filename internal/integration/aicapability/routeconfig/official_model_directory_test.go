package routeconfiguration

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
)

func officialFixture(t *testing.T, platform bool) (*ModelQuery, *queryCredentials, OfficialModelDirectoryGrant, credential.ManagedConnection) {
	t.Helper()
	q, s := providerFixture(t)
	grant := directoryGrant(s)
	if platform {
		grant.Scope = "platform"
		grant.Template = credential.OpenAIResponsesTemplate
		s.row.OrganizationID = credential.PlatformOwner
		s.row = s.row.WithIdentity()
	}
	reg := credential.Registration{OrganizationID: s.row.OrganizationID, ConnectionID: s.row.ConnectionID, Template: grant.Template, Name: "test", Revision: 1}
	q.managed.Registrations = platformImageRegistrations{registration: reg}
	q.managed.Metadata = s
	c := credential.ManagedConnection{OrganizationID: s.row.OrganizationID, ConnectionID: s.row.ConnectionID, Registration: &reg, Revision: s.row.Revision, Enabled: true, KeyPresent: true, Provider: s.row.Provider, Channel: s.row.Channel, BaseURL: s.row.BaseURL, Region: s.row.Region}
	return q.managed.LocalProviderCheck(), s, grant, c
}

func TestDirectoryGrantOnlyExactAccountAndRevision(t *testing.T) {
	ctx := context.Background()
	for _, platform := range []bool{false, true} {
		q, s, g, c := officialFixture(t, platform)
		owner := s.row.OrganizationID
		allow := func(context.Context) bool { return true }
		s.resolve = func() credential.Secret { t.Fatal("ineligible request tried to read key"); return credential.Secret{} }
		require.False(t, q.DirectoryTarget("org-a", owner, c))
		require.Nil(t, q.Target(c))
		require.NoError(t, q.SetOfficialModelDirectory(g, s))
		require.Error(t, q.SetOfficialModelDirectory(g, s))
		require.True(t, q.DirectoryTarget("org-a", owner, c))
		require.False(t, q.DirectoryTarget("other-org", owner, c))
		require.False(t, q.DirectoryTarget("org-a", "other-org", c))
		require.Nil(t, q.Target(c))
		q.directoryForOwner(c.OrganizationID).transport = sharedBailianTransport(func(*http.Request) (*http.Response, error) { t.Fatal("ineligible outbound request"); return nil, nil })
		for _, change := range []func(*credential.ManagedConnection){
			func(v *credential.ManagedConnection) { v.Enabled = false },
			func(v *credential.ManagedConnection) { v.KeyPresent = false },
			func(v *credential.ManagedConnection) { v.Region = "different" },
			func(v *credential.ManagedConnection) { v.Revision++ },
			func(v *credential.ManagedConnection) { v.BaseURL = "https://example.invalid/v1" },
			func(v *credential.ManagedConnection) { v.ConnectionID = "uc-11111111-1111-8111-8111-111111111111" },
		} {
			other := c
			change(&other)
			require.False(t, q.DirectoryTarget("org-a", owner, other))
		}
		// Another connection of the same template, another maintainer, another scope, and a stale caller.
		for _, scope := range [][3]string{{"org-a", owner, "uc-11111111-1111-8111-8111-111111111111"}, {"org-b", owner, c.ConnectionID}, {"org-a", "org-b", c.ConnectionID}, {credential.PlatformOwner, owner, c.ConnectionID}} {
			r, err := q.InspectProvider(ctx, scope[0], scope[1], scope[2], 2, true, allow)
			require.NoError(t, err)
			require.Equal(t, "unsupported", r.Status)
		}
		_, err := q.InspectProvider(ctx, "org-a", owner, c.ConnectionID, 1, true, allow)
		require.ErrorIs(t, err, credential.ErrConflict)
		s.row.Revision++
		s.row = s.row.WithIdentity()
		r, err := q.InspectProvider(ctx, "org-a", owner, c.ConnectionID, s.row.Revision, true, allow)
		require.NoError(t, err)
		if platform {
			require.Equal(t, "directory-authorization-stale", r.Status)
			c.Revision = s.row.Revision
			require.True(t, q.DirectoryNeedsMaintenance("org-a", owner, c))
			require.False(t, q.DirectoryNeedsMaintenance("org-b", owner, c))
			require.False(t, q.DirectoryNeedsMaintenance("org-a", "org-a", c))
		} else {
			require.Equal(t, "unsupported", r.Status)
			require.False(t, q.DirectoryNeedsMaintenance("org-a", owner, c))
		}
	}
}

func TestDirectoryUsesFixedTLSAndHidesPrivateModels(t *testing.T) {
	for _, test := range []struct {
		status int
		want   string
	}{{200, "listed"}, {301, "unavailable"}, {401, "directory-authentication-rejected"},
		{403, "directory-permission-denied"}, {429, "throttled"}} {
		t.Run(fmt.Sprint(test.status), func(t *testing.T) {
			q, s, g, c := officialFixture(t, true)
			require.NoError(t, q.SetOfficialModelDirectory(g, s))
			var calls, resolves atomic.Int32
			key := s.resolve
			s.resolve = func() credential.Secret { resolves.Add(1); return key() }
			fixture := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Host != "api.openai.com" || r.RequestURI != "/v1/models" || r.Method != "GET" || r.Header.Get("Authorization") != "Bearer fixture-only" ||
					r.Header.Get("Cookie") != "" || r.Header.Get("Accept") != "application/json" || r.ContentLength != 0 || r.TLS == nil || r.ProtoMajor != 1 {
					t.Error("wrong request shape")
				}
				w.Header().Set("Location", "https://api.openai.com/v1/unexpected")
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.Header().Set("Retry-After", "500")
				w.WriteHeader(test.status)
				fmt.Fprint(w, `{"object":"list","data":[
     {"object":"model","id":"gpt-5.4-mini-2026-03-17","owned_by":"openai","created":123,"shutdown_date":null},
     {"object":"model","id":"ft:private-name","owned_by":"openai"},
     {"object":"model","id":"private-name","owned_by":"organization-owner"},
     {"object":"other","id":"wrong-object","owned_by":"openai"},
     {"object":"model","id":"gpt-5.3-codex","owned_by":"openai"},
     {"object":"model","id":"gpt-6.3-astra-internal","owned_by":"openai"},
     {"object":"model","id":"future.model","owned_by":"openai","extra":"secret data"}]}`)
			}))
			defer fixture.Close()
			transport := q.directoryForOwner(c.OrganizationID).transport.(*http.Transport)
			require.Nil(t, transport.Proxy)
			require.True(t, transport.DisableKeepAlives)
			require.False(t, transport.ForceAttemptHTTP2)
			require.True(t, transport.DisableCompression)
			require.GreaterOrEqual(t, transport.TLSClientConfig.MinVersion, uint16(tls.VersionTLS12))
			require.False(t, transport.TLSClientConfig.InsecureSkipVerify)
			transport.TLSClientConfig.RootCAs = fixture.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
			transport.TLSClientConfig.ServerName = "example.com"
			transport.DialContext = func(ctx context.Context, _, addr string) (net.Conn, error) {
				if addr != "api.openai.com:443" {
					return nil, fmt.Errorf("unexpected target")
				}
				return (&net.Dialer{}).DialContext(ctx, "tcp", fixture.Listener.Addr().String())
			}
			goRead := func() (ProviderResult, error) {
				return q.InspectProvider(context.Background(), g.OrganizationID, c.OrganizationID, c.ConnectionID, c.Revision, true, func(context.Context) bool { return true })
			}
			reply, err := goRead()
			require.NoError(t, err)
			require.Equal(t, test.want, reply.Status)
			if test.status == 200 {
				require.Equal(t, []string{"gpt-5.4-mini-2026-03-17", "gpt-5.3-codex"}, reply.Models)
			} else {
				require.Empty(t, reply.Models)
			}
			if test.status == 429 {
				require.Equal(t, reply.CheckedAt.Add(time.Minute), *reply.RetryAfter)
			}
			data, err := json.Marshal(reply)
			require.NoError(t, err)
			for _, bad := range strings.Fields("fixture-only owner private-name secret wrong-object created future.model gpt-6.3-astra-internal") {
				require.NotContains(t, string(data), bad)
			}
			denied, err := goRead()
			require.NoError(t, err)
			require.Equal(t, "throttled", denied.Status)
			require.Empty(t, denied.Models)
			require.EqualValues(t, 1, resolves.Load())
			require.EqualValues(t, 1, calls.Load())
		})
	}
}

func TestPlatformDirectoryTransportFailureDoesNotInventAnAccessDenial(t *testing.T) {
	q, s, g, c := officialFixture(t, true)
	require.NoError(t, q.SetOfficialModelDirectory(g, s))
	calls := 0
	q.directoryForOwner(c.OrganizationID).transport = sharedBailianTransport(func(*http.Request) (*http.Response, error) {
		calls++
		return nil, fmt.Errorf("synthetic upstream details must not appear")
	})
	reply, err := q.InspectProvider(t.Context(), g.OrganizationID, c.OrganizationID, c.ConnectionID, c.Revision, true, func(context.Context) bool { return true })
	require.NoError(t, err)
	require.Equal(t, "directory-network-error", reply.Status)
	require.Equal(t, 1, calls)
	raw, err := json.Marshal(reply)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "synthetic upstream")
	require.Empty(t, reply.Models)
}

func TestDirectoryNeverSharesConcurrentResults(t *testing.T) {
	q, s, g, c := officialFixture(t, false)
	require.NoError(t, q.SetOfficialModelDirectory(g, s))
	entered, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	q.directoryForOwner(c.OrganizationID).transport = sharedBailianTransport(func(r *http.Request) (*http.Response, error) {
		close(entered)
		select {
		case <-release:
		case <-r.Context().Done():
		}
		return nil, context.DeadlineExceeded
	})
	get := func() (ProviderResult, error) {
		return q.InspectProvider(context.Background(), g.OrganizationID, c.OrganizationID, c.ConnectionID, c.Revision, true, func(context.Context) bool { return true })
	}
	done := make(chan ProviderResult, 1)
	go func() { res, _ := get(); done <- res }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("directory request never started")
	}
	blocked, err := get()
	require.NoError(t, err)
	require.Equal(t, "throttled", blocked.Status)
	require.Empty(t, blocked.Models)
	release <- struct{}{}
	require.Equal(t, "timeout", (<-done).Status)
}

func TestDirectoryRequiresOneJSONContentType(t *testing.T) {
	for _, values := range [][]string{nil, {"text/plain"}, {"application/json", "text/plain"}, {"application/json; charset=iso-8859-1"}} {
		q, s, g, c := officialFixture(t, true)
		require.NoError(t, q.SetOfficialModelDirectory(g, s))
		q.directoryForOwner(c.OrganizationID).transport = sharedBailianTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": values}, Body: io.NopCloser(strings.NewReader(`{"object":"list","data":[{"object":"model","id":"gpt-6.3-astra","owned_by":"openai"}]}`))}, nil
		})
		reply, err := q.InspectProvider(context.Background(), g.OrganizationID, c.OrganizationID, c.ConnectionID, c.Revision, true, func(context.Context) bool { return true })
		require.NoError(t, err)
		require.Equal(t, "unconfirmed", reply.Status)
		require.Empty(t, reply.Models)
	}
}

func TestDirectoryPublicCatalogUsesExactIDs(t *testing.T) {
	require.Len(t, publicDirectoryIDs, len(strings.Fields(openAIPublicationEvidence)))
	for id := range publicDirectoryIDs {
		require.Regexp(t, directoryModelID, id)
		require.NotContains(t, id, ":")
	}
	for _, id := range []string{"gpt-6.3-astra", "gpt-5.4-mini-2026-03-17", "gpt-5.3-codex", "gpt-6.2-sol"} {
		require.Contains(t, publicDirectoryIDs, id)
	}
	for _, id := range []string{"GPT-6.3-ASTRA", "future.model", "gpt-6.3-astra-2026-01-01", "gpt-6.3-astra-internal", "ft:gpt-6.3-astra"} {
		require.NotContains(t, publicDirectoryIDs, id)
	}
}

func TestDirectoryUsesPublicIDsNotOwnerLabels(t *testing.T) {
	for _, platform := range []bool{false, true} {
		t.Run(fmt.Sprintf("platform=%t", platform), func(t *testing.T) {
			q, s, g, c := officialFixture(t, platform)
			require.NoError(t, q.SetOfficialModelDirectory(g, s))
			q.directoryForOwner(c.OrganizationID).transport = sharedBailianTransport(func(req *http.Request) (*http.Response, error) {
				require.Equal(t, http.MethodGet, req.Method)
				require.Equal(t, "https://api.openai.com/v1/models", req.URL.String())
				require.Equal(t, "Bearer fixture-only", req.Header.Get("Authorization"))
				require.Nil(t, req.Body)
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"object":"list","data":[
    {"id":"gpt-5.4-mini-2026-03-17","object":"model","owned_by":"system"},
    {"id":"gpt-image-2.6-flare","object":"model","owned_by":"openai-internal-version-group"},
    {"id":"gpt-5.4-mini-2026-03-17","object":"model","owned_by":"system"},
    {"id":"future.model","object":"model","owned_by":"system"},
    {"id":"not-published","object":"model","owned_by":"openai"},
    {"id":"ft:gpt-5.4-mini-2026-03-17","object":"model","owned_by":"system"},
    {"id":"GPT-5.4-MINI-2026-03-17","object":"model","owned_by":"system"},
    {"id":"gpt-6.3-astra","object":"different","owned_by":"system"}]}`))}, nil
			})
			reply, err := q.InspectProvider(context.Background(), g.OrganizationID, c.OrganizationID, c.ConnectionID, c.Revision, true, func(context.Context) bool { return true })
			require.NoError(t, err)
			require.Equal(t, "listed", reply.Status)
			require.Equal(t, []string{"gpt-5.4-mini-2026-03-17", "gpt-image-2.6-flare"}, reply.Models)
			payload, err := json.Marshal(reply)
			require.NoError(t, err)
			for _, never := range []string{"owned_by", "system", "openai-internal-version-group", "future.model", "not-published", "ft:", "GPT-5.4", "gpt-6.3-astra"} {
				require.NotContains(t, string(payload), never)
			}
			require.Nil(t, q.Target(c), "discovery must never qualify a model for execution or the separate probe")
		})
	}
}
