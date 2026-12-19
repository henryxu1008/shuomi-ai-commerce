package routeconfiguration

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
)

func providerFixture(t *testing.T) (*ModelQuery, *queryCredentials) {
	cmd, err := credential.NewRegistrationCommand("org-a", "admin", "test", credential.RegistrationInput{Template: credential.OfficialMiniTemplate, Name: "Official", APIKey: "fixture-only"})
	require.NoError(t, err)
	s := &queryCredentials{row: (credential.Metadata{OrganizationID: cmd.OrganizationID, ConnectionID: cmd.ConnectionID, Provider: cmd.Provider, Channel: cmd.Channel, Account: cmd.Account, Region: cmd.Region, BaseURL: cmd.BaseURL, Revision: 2, Enabled: true, KeyPresent: true}).WithIdentity()}
	s.resolve = func() credential.Secret { return credential.Secret{Metadata: s.row, APIKey: cmd.Secret} }
	q := NewModelQuery(&Catalog{}, s, s).WithManagedDefinitions(&ManagedDefinitions{Registrations: platformImageRegistrations{registration: cmd.Registration}})
	return q, s
}

func directoryGrant(s *queryCredentials) OfficialModelDirectoryGrant {
	return OfficialModelDirectoryGrant{Scope: "enterprise", OrganizationID: s.row.OrganizationID, ConnectionID: s.row.ConnectionID, Template: credential.OfficialMiniTemplate, Revision: s.row.Revision}
}

func TestProviderCheckAndDirectory(t *testing.T) {
	ctx := context.Background()
	q, s := providerFixture(t)
	read := func(list bool) (ProviderResult, error) {
		return q.InspectProvider(ctx, "org-a", "org-a", s.row.ConnectionID, 2, list, func(context.Context) bool { return true })
	}
	key := s.resolve
	s.resolve = func() credential.Secret {
		t.Fatal("configuration check/disabled directory resolved a key")
		return credential.Secret{}
	}
	result, err := read(false)
	require.NoError(t, err)
	require.Equal(t, "metadata-only", result.Status)
	result, err = read(true)
	require.NoError(t, err)
	require.Equal(t, "unsupported", result.Status)
	s.resolve = key
	for _, tc := range []struct {
		code         int
		body, status string
	}{
		{200, `{"object":"list","data":[{"id":"tenant-alias","owned_by":"private","object":"model"},{"id":"gpt-5.4","owned_by":"openai","object":"model"},{"id":"GPT-5.4","owned_by":"openai","object":"model"},{"id":"gpt-5.4","owned_by":"openai","object":"model"}],"has_more":true}`, "partial"},
		{200, `{"object":"list","data":[]}`, "empty"},
		{200, `{"object":"list","data":[{"id":"gpt-6.3-astra-internal","object":"model","owned_by":"openai"}]}`, "empty"},
		{200, `{"object":"list","data":[{"id":"gpt-5.4-mini","object":"model","owned_by":"openai"}]}`, "listed"},
		{200, `{"object":"list","data":[],"has_more":null}`, "unconfirmed"},
		{0, "", "timeout"},
		{200, `{"object":"list","data":null}`, "unconfirmed"},
		{200, `{"object":"list","data":[{"id":"x","id":"y"}]}`, "unconfirmed"},
		{200, `{"object":"list","data":[{"id":"x"},{"id":"<b>","object":"model","owned_by":"openai"}]}`, "unconfirmed"},
		{200, `{"object":"list","data":[{"id":"fixture-only","object":"model","owned_by":"openai"}]}`, "unconfirmed"},
		{200, `{"object":"list","data":[` + strings.Repeat(`{"id":"x"},`, 1024) + `{"id":"z"}]}`, "unconfirmed"},
		{200, strings.Repeat(" ", 256<<10) + `{"object":"list","data":[]}`, "unconfirmed"},
		{401, "fixture-only", "denied"}, {403, "private-organization", "denied"}, {429, "", "throttled"}, {307, "", "unavailable"},
	} {
		calls := 0
		q.directory = nil
		require.NoError(t, q.SetOfficialModelDirectory(directoryGrant(s), s))
		q.directory.transport = sharedBailianTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			if tc.code == 0 {
				return nil, context.DeadlineExceeded
			}
			require.Equal(t, "GET", req.Method)
			require.Equal(t, "https://api.openai.com/v1/models", req.URL.String())
			require.Equal(t, "Bearer fixture-only", req.Header.Get("Authorization"))
			require.Nil(t, req.Body)
			return &http.Response{StatusCode: tc.code, Header: http.Header{"Content-Type": {"application/json"}, "Retry-After": {"30"}, "Location": {"https://example.invalid"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})
		result, err = read(true)
		require.NoError(t, err)
		require.Equal(t, 1, calls)
		require.Equal(t, tc.status, result.Status)
		if tc.status == "listed" {
			require.Equal(t, []string{"gpt-5.4-mini"}, result.Models)
		} else if tc.status == "partial" {
			require.Equal(t, []string{"gpt-5.4"}, result.Models)
		} else {
			require.Empty(t, result.Models)
		}
		if tc.code == 429 {
			require.NotNil(t, result.RetryAfter)
		}
	}
}

func TestProviderRejectsLateChanges(t *testing.T) {
	for _, when := range []string{"before", "secret", "after", "rotation", "template", "endpoint", "owner"} {
		q, s := providerFixture(t)
		calls, checks := 0, 0
		require.NoError(t, q.SetOfficialModelDirectory(directoryGrant(s), s))
		q.directory.transport = sharedBailianTransport(func(req *http.Request) (*http.Response, error) {
			calls++
			if when == "rotation" {
				s.row.Revision++
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"object":"list","data":[{"id":"gpt-6.3-astra","object":"model","owned_by":"openai"}]}`))}, nil
		})
		resolves := 0
		original := s.resolve
		s.resolve = func() credential.Secret { resolves++; return original() }
		switch when {
		case "endpoint":
			s.row.BaseURL = "https://example.invalid/v1"
			s.row = s.row.WithIdentity()
		case "template":
			s.row.Channel = credential.CompatibleOpenAIChannel
			s.row = s.row.WithIdentity()
		case "owner":
			s.row.OrganizationID = "org-b"
			s.row = s.row.WithIdentity()
		}
		result, err := q.InspectProvider(context.Background(), "org-a", "org-a", s.row.ConnectionID, 2, true, func(context.Context) bool {
			checks++
			return !(when == "before" && checks >= 2 || when == "secret" && resolves > 0 || when == "after" && calls > 0)
		})
		require.True(t, err != nil || result.Status == "mismatch")
		require.Empty(t, result.Models)
		if when == "after" || when == "rotation" {
			require.Equal(t, 1, calls)
		} else {
			require.Zero(t, calls)
			if when == "secret" {
				require.Equal(t, 1, resolves)
			} else {
				require.Zero(t, resolves)
			}
		}
	}
}

func TestProviderLocalCheckWithoutSecretsAndForeignEndpoints(t *testing.T) {
	q, s := providerFixture(t)
	q.managed.Metadata = s
	local := q.managed.LocalProviderCheck()
	check := func(want string) {
		result, err := local.InspectProvider(context.Background(), "org-a", "org-a", s.row.ConnectionID, 2, false, func(context.Context) bool { return true })
		require.NoError(t, err)
		require.Equal(t, want, result.Status)
	}
	s.row.KeyPresent = false
	check("missing-key")
	s.row.Enabled = false
	check("disabled")
	s.row.Enabled = true
	s.row.KeyPresent = true
	s.row.Channel = credential.CompatibleOpenAIChannel
	s.row = s.row.WithIdentity()
	registration, _ := q.managed.Registrations.Registration(context.Background(), "org-a", s.row.ConnectionID)
	registration.Template = credential.CompatibleMiniTemplate
	q.managed.Registrations = platformImageRegistrations{registration: registration}
	require.NoError(t, q.SetOfficialModelDirectory(directoryGrant(s), s))
	q.directory.transport = sharedBailianTransport(func(*http.Request) (*http.Response, error) { t.Fatal("ineligible template sent"); return nil, nil })
	result, err := q.InspectProvider(context.Background(), "org-a", "org-a", s.row.ConnectionID, 2, true, func(context.Context) bool { return true })
	require.NoError(t, err)
	require.Equal(t, "unsupported", result.Status)
}
