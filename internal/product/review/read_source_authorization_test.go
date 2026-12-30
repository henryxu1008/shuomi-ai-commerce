package review

import (
	"context"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

type protectedViewStore struct {
	Store
	record Record
	reads  int
}

func (s *protectedViewStore) Read(context.Context, Scope, string) (Record, error) {
	s.reads++
	return s.record, nil
}
func (s *protectedViewStore) List(context.Context, Scope, PageRequest) (Page, error) {
	s.reads++
	return Page{Items: []CollectionItem{{ID: s.record.ID, ProductKey: s.record.Input.ProductKey, BaseVersion: 1, Revision: 1, State: "pending"}}}, nil
}
func (s *protectedViewStore) FindAgentReviewID(context.Context, Scope, string) (string, bool, error) {
	s.reads++
	return s.record.ID, true, nil
}

func TestReviewReadEntrypointsRecheckSourceAuthorizationBeforeProtectedRead(t *testing.T) {
	for _, entry := range []string{"get", "agent-view", "list"} {
		t.Run(entry, func(t *testing.T) {
			record := contentRecordFixture(t)
			store := &protectedViewStore{record: record}
			auth, err := authz.NewListingKitAuthorizer(nil, nil)
			require.NoError(t, err)
			source := &sourcePublicationReaderStub{err: sourcing.ErrPublicationForbidden}
			service := &Service{store: store, auth: auth, sourceReader: source}
			ctx := authidentity.WithAuthenticatedIdentity(context.Background(), authidentity.AuthenticatedIdentity{UserID: record.Owner, TenantID: record.Org, EffectiveOrganizationID: record.Org, Roles: []string{"listingkit_admin"}, TokenExpiresAt: time.Now().Add(time.Hour)})
			switch entry {
			case "get":
				_, err = service.Get(ctx, record.ID)
			case "agent-view":
				_, _, err = service.FindAgentReview(ctx, record.Execution.RunID)
			case "list":
				_, err = service.List(ctx, PageRequest{Limit: 20})
			}
			require.ErrorIs(t, err, ErrForbidden)
			require.Zero(t, store.reads, "source revocation must prevent disclosure of both content and metadata")
		})
	}
}

type sourceReadFailure struct {
	*sourcePublicationReaderStub
	calls, failures int
}

func (s *sourceReadFailure) AuthorizeRead(ctx context.Context) (context.Context, error) {
	s.calls++
	if s.calls <= s.failures {
		return ctx, sourcing.ErrReadAccessUnavailable
	}
	return ctx, nil
}

func TestReviewReadEntrypointsOnlyRecoverKnownAccessReadsOnce(t *testing.T) {
	record := contentRecordFixture(t)
	auth, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), authidentity.AuthenticatedIdentity{
		UserID: record.Owner, TenantID: record.Org, EffectiveOrganizationID: record.Org, Roles: []string{"listingkit_admin"}, TokenExpiresAt: time.Now().Add(time.Hour),
	})
	for _, entry := range []string{"get", "agent-view", "list"} {
		t.Run(entry, func(t *testing.T) {
			for _, failures := range []int{1, 2} {
				store := &protectedViewStore{record: record}
				source := &sourceReadFailure{sourcePublicationReaderStub: &sourcePublicationReaderStub{}, failures: failures}
				service := &Service{store: store, auth: auth, sourceReader: source}
				var err error
				switch entry {
				case "get":
					_, err = service.Get(ctx, record.ID)
				case "agent-view":
					var found bool
					_, found, err = service.FindAgentReview(ctx, record.Execution.RunID)
					require.Equal(t, failures == 1, found)
				case "list":
					_, err = service.List(ctx, PageRequest{Limit: 20})
				}
				require.Equal(t, 2, source.calls)
				if failures == 1 {
					require.NoError(t, err)
					require.Positive(t, store.reads)
				} else {
					require.ErrorIs(t, err, ErrAccessUnavailable)
					require.Zero(t, store.reads)
				}
			}
		})
	}
}

type unavailableReviewPolicy struct{ calls int }

func (p *unavailableReviewPolicy) RoleModules(context.Context, string, []string) (map[string][]string, error) {
	p.calls++
	return nil, authz.ErrRolePolicyUnavailable
}
func TestReviewRolePolicyErrorReachesTaskReaderWithoutRetry(t *testing.T) {
	record := contentRecordFixture(t)
	auth, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	policy := &unavailableReviewPolicy{}
	auth.SetRolePolicyReader(policy)
	store := &protectedViewStore{record: record}
	service := &Service{store: store, auth: auth}
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), authidentity.AuthenticatedIdentity{
		UserID: record.Owner, TenantID: record.Org, EffectiveOrganizationID: record.Org,
		Roles: []string{authz.EnterpriseRoleKey(record.Org, 1)}, TokenExpiresAt: time.Now().Add(time.Minute),
	})
	_, _, err = service.FindAgentReview(ctx, record.Execution.RunID)
	require.Equal(t, ErrAccessCheckFailed, err)
	_, _, err = service.FindAgentTaskReviewMetadata(ctx, record.Execution.RunID)
	require.Equal(t, ErrAccessCheckFailed, err)
	_, _, err = service.FindAgentTaskReviewState(ctx, record.Execution.RunID)
	require.Equal(t, ErrAccessCheckFailed, err)
	require.Equal(t, 3, policy.calls)
	require.Zero(t, store.reads)
}
