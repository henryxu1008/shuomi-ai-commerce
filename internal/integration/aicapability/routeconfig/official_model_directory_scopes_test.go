package routeconfiguration

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
)

type scopedDirectoryAccount struct {
	reg   credential.Registration
	meta  credential.Metadata
	key   string
	reads atomic.Int32
}

type scopedDirectoryStore map[string]*scopedDirectoryAccount

func (s scopedDirectoryStore) Metadata(_ context.Context, owner, conn string) (credential.Metadata, error) {
	if account := s[owner]; account != nil && conn == account.meta.ConnectionID {
		return account.meta, nil
	}
	return credential.Metadata{}, credential.ErrNotFound
}

func (s scopedDirectoryStore) Registration(_ context.Context, owner, conn string) (credential.Registration, error) {
	if account := s[owner]; account != nil && conn == account.reg.ConnectionID {
		return account.reg, nil
	}
	return credential.Registration{}, credential.ErrNotFound
}

func (s scopedDirectoryStore) Registrations(context.Context, string) ([]credential.Registration, error) {
	return nil, errors.New("provider directory must not enumerate stored registrations")
}

func (s scopedDirectoryStore) Resolve(_ context.Context, owner, conn, ref string) (credential.Secret, error) {
	if account := s[owner]; account != nil && conn == account.meta.ConnectionID && ref == account.meta.Reference {
		account.reads.Add(1)
		return credential.Secret{Metadata: account.meta, APIKey: account.key}, nil
	}
	return credential.Secret{}, errors.New("unexpected stored credential scope")
}

func TestOfficialDirectoryScopesDoNotBorrowKeysOrRateLimits(t *testing.T) {
	const org = "both-roles"
	const cid = "uc-11111111-1111-8111-8111-111111111111"
	const pid = "uc-22222222-2222-8222-8222-222222222222"
	account := func(owner, id, key string) *scopedDirectoryAccount {
		return &scopedDirectoryAccount{reg: credential.Registration{OrganizationID: owner, ConnectionID: id, Template: credential.OfficialMiniTemplate, Revision: 1},
			meta: (credential.Metadata{OrganizationID: owner, ConnectionID: id, Provider: "openai", Channel: credential.OfficialOpenAIChannel, BaseURL: credential.OfficialOpenAIBaseURL, Region: "global", Account: "fixture", Enabled: true, KeyPresent: true, Revision: 2}).WithIdentity(), key: key}
	}
	enterprise, platform := account(org, cid, "synthetic-enterprise"), account(credential.PlatformOwner, pid, "synthetic-platform")
	store := scopedDirectoryStore{org: enterprise, credential.PlatformOwner: platform}
	managed := &ManagedDefinitions{Registrations: store, Metadata: store}
	q := managed.LocalProviderCheck()
	ent := OfficialModelDirectoryGrant{Scope: "enterprise", OrganizationID: org, ConnectionID: cid, Revision: 2, Template: credential.OfficialMiniTemplate}
	pf := OfficialModelDirectoryGrant{Scope: "platform", OrganizationID: org, ConnectionID: pid, Revision: 2, Template: credential.OfficialMiniTemplate}
	// Load platform first to ensure startup behavior does not depend on setter order.
	require.NoError(t, q.SetOfficialModelDirectory(pf, store))
	collision := ent
	collision.ConnectionID = pid
	require.ErrorIs(t, q.SetOfficialModelDirectory(collision, store), credential.ErrInvalid)
	require.NoError(t, q.SetOfficialModelDirectory(ent, store))
	require.ErrorIs(t, q.SetOfficialModelDirectory(ent, store), credential.ErrInvalid)
	require.ErrorIs(t, q.SetOfficialModelDirectory(pf, store), credential.ErrInvalid)
	require.Nil(t, q.Target(credential.ManagedConnection{}))

	entered := make(chan struct{})
	release := make(chan struct{})
	unblocked := false
	defer func() {
		if !unblocked {
			close(release)
		}
	}()
	transport := func(wantKey, model string, wait bool) http.RoundTripper {
		return sharedBailianTransport(func(req *http.Request) (*http.Response, error) {
			if req.Method != "GET" || req.URL.String() != "https://api.openai.com/v1/models" || req.Header.Get("Authorization") != "Bearer "+wantKey || req.Body != nil {
				return nil, errors.New("unexpected cross-scope directory request")
			}
			if wait {
				close(entered)
				select {
				case <-release:
				case <-req.Context().Done():
					return nil, req.Context().Err()
				}
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}},
				Body: io.NopCloser(strings.NewReader("{\"object\":\"list\",\"data\":[{\"object\":\"model\",\"id\":\"" + model + "\"}]}"))}, nil
		})
	}
	q.directory.transport = transport(enterprise.key, "gpt-5.3-codex", true)
	q.platformDirectory.transport = transport(platform.key, "gpt-5.4-mini-2026-03-17", false)
	const entProvider = "gpt-5.3-codex"
	const pfProvider = "gpt-5.4-mini-2026-03-17"
	ctx := context.Background()
	allow := func(context.Context) bool { return true }
	deny := func(context.Context) bool { return false }

	for _, scope := range [][3]string{{org, org, pid}, {org, credential.PlatformOwner, cid}, {"other-org", credential.PlatformOwner, pid},
		{credential.PlatformOwner, credential.PlatformOwner, pid}, {org, "other-owner", pid}} {
		result, err := q.InspectProvider(ctx, scope[0], scope[1], scope[2], 2, true, allow)
		require.NoError(t, err)
		require.Equal(t, "unsupported", result.Status)
		require.Empty(t, result.Models)
	}
	_, err := q.InspectProvider(ctx, org, credential.PlatformOwner, pid, 1, true, allow)
	require.ErrorIs(t, err, credential.ErrConflict)
	_, err = q.InspectProvider(ctx, org, credential.PlatformOwner, pid, 2, true, deny)
	require.ErrorIs(t, err, ErrModelQueryForbidden)
	require.Zero(t, platform.reads.Load())
	require.Zero(t, enterprise.reads.Load())

	type complete struct {
		result ProviderResult
		err    error
	}
	done := make(chan complete, 1)
	go func() {
		result, err := q.InspectProvider(ctx, org, org, cid, 2, true, allow)
		done <- complete{result, err}
	}()
	select {
	case <-entered:
	case <-time.After(4 * time.Second):
		t.Fatal("synthetic enterprise transport did not start")
	}
	other, err := q.InspectProvider(ctx, org, credential.PlatformOwner, pid, 2, true, allow)
	require.NoError(t, err)
	require.Equal(t, "listed", other.Status)
	require.Equal(t, []string{pfProvider}, other.Models)
	denied, err := q.InspectProvider(ctx, org, org, cid, 2, true, allow)
	require.NoError(t, err)
	require.Equal(t, "throttled", denied.Status)
	require.Empty(t, denied.Models)
	close(release)
	unblocked = true
	reply := <-done
	require.NoError(t, reply.err)
	require.Equal(t, []string{entProvider}, reply.result.Models)
	require.EqualValues(t, 1, enterprise.reads.Load())
	require.EqualValues(t, 1, platform.reads.Load())

	// A key rotation cannot silently transfer the approved platform scope.
	platform.meta.Revision++
	platform.meta = platform.meta.WithIdentity()
	rotated, err := q.InspectProvider(ctx, org, credential.PlatformOwner, pid, platform.meta.Revision, true, allow)
	require.NoError(t, err)
	require.Equal(t, "directory-authorization-stale", rotated.Status)
	require.Empty(t, rotated.Models)
	require.EqualValues(t, 1, platform.reads.Load())
}
