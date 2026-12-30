package httpapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
)

type reviewHistoryFailure struct{ err error }

func (r reviewHistoryFailure) ReadPublished(context.Context, string) (sourcing.PublishedAcquisition, error) {
	return sourcing.PublishedAcquisition{}, r.err
}
func (r reviewHistoryFailure) ReadItem(context.Context, string) (collection.ItemDetail, error) {
	return collection.ItemDetail{}, r.err
}
func (r reviewHistoryFailure) Resolve(context.Context, httproute.OrganizationAccessPolicy, workbenchcontext.ResolveInput) (authidentity.AuthenticatedIdentity, error) {
	return authidentity.AuthenticatedIdentity{}, r.err
}

func TestReviewProductHistoryOnlyPreservesAccessOutages(t *testing.T) {
	for _, tc := range []struct {
		kind        string
		cause, want error
	}{
		{"own_product", collection.ErrReadAccessUnavailable, review.ErrAccessUnavailable},
		{"acquisition", sourcing.ErrReadAccessUnavailable, review.ErrAccessUnavailable},
		{"acquisition", context.DeadlineExceeded, context.DeadlineExceeded},
		{"own_product", context.Canceled, context.Canceled},
		{"own_product", collection.ErrForbidden, review.ErrNotFound},
		{"acquisition", sourcing.ErrPublicationForbidden, review.ErrNotFound},
		{"own_product", collection.ErrUnavailable, review.ErrNotFound},
		{"acquisition", sourcing.ErrSourcePublicationUnavailable, review.ErrNotFound},
		{"own_product", errors.Join(collection.ErrReadAccessUnavailable, collection.ErrForbidden), review.ErrNotFound},
	} {
		selected := &aiworkbench.TaskSelection{Subject: aiworkbench.Subject{Kind: tc.kind, ID: uuid.NewString(), CatalogVersion: "1", PublicationID: "source1"}, Capability: aiworkbench.ContentTaskKind, Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true}}
		require.True(t, selected.Valid())
		a := productAgentApplication{receipts: reviewHistoryFailure{tc.cause}, ownProducts: reviewHistoryFailure{tc.cause}}
		_, err := a.workbenchProductSnapshot(context.Background(), authidentity.AuthenticatedIdentity{UserID: "u", TenantID: "o"}, selected)
		require.Error(t, err)
		require.Equal(t, tc.want, reviewHistoryError(err, review.ErrNotFound), tc.kind)
	}
}

func TestReviewScopeIdentityHidesRealDenial(t *testing.T) {
	id := authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", EffectiveMemberID: "member", TokenExpiresAt: time.Now().Add(time.Minute)}
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), id)
	ctx = context.WithValue(ctx, productReviewCapabilityContextKey{}, productReviewRequestCapability{actorID: id.UserID, effectiveOrganizationID: id.TenantID, tokenExpiresAt: id.TokenExpiresAt})
	auth, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	for _, tc := range []struct{ cause, want error }{
		{workbenchcontext.ErrAuthorizationReadFailed, review.ErrAccessUnavailable},
		{workbenchcontext.ErrOrganizationAccessRevoked, aiworkbench.ErrNotFound},
		{workbenchcontext.ErrOrganizationAccessDenied, aiworkbench.ErrNotFound},
	} {
		a := aiWorkbenchApplication{resolver: reviewHistoryFailure{tc.cause}, authorizer: auth, allowedOrganizationIDs: []string{"org"}}
		scope := aiworkbench.Scope{OrganizationID: id.TenantID, ActorID: id.UserID}
		fresh, err := a.scopeIdentity(ctx, scope, authz.PermissionWorkbenchTaskRead)
		require.Equal(t, tc.want, err)
		require.Nil(t, fresh)
		scope.OrganizationID = "other"
		fresh, err = a.scopeIdentity(ctx, scope, authz.PermissionWorkbenchTaskRead)
		require.ErrorIs(t, err, aiworkbench.ErrNotFound)
		require.Nil(t, fresh)
	}
}

func TestWorkbenchReviewActionsSeparateLookupFailureFromUnknownWrite(t *testing.T) {
	for _, action := range []string{"review", "review-receipt", "restore-copy", "restore-copy-receipt", "start", "resume"} {
		t.Run(action, func(t *testing.T) {
			for _, tc := range []struct {
				err    error
				status int
				code   string
			}{
				{review.ErrAccessUnavailable, 503, "DEPENDENCY_UNAVAILABLE"},
				{context.DeadlineExceeded, 504, "DEADLINE_EXCEEDED"},
				{context.Canceled, 504, "DEADLINE_EXCEEDED"},
				{aiworkbench.ErrTaskOutcomeUnknown, 503, "TASK_OUTCOME_UNKNOWN"},
				{aiworkbench.ErrNotFound, 404, "NOT_FOUND"},
				{review.ErrForbidden, 403, "FORBIDDEN"},
			} {
				if tc.status == 504 && (action == "start" || action == "resume") {
					tc.status, tc.code = 503, "DEPENDENCY_UNAVAILABLE"
				}
				router := gin.New()
				router.POST(workbenchTaskBase+"/:task_id/"+action, func(c *gin.Context) {
					writeAIWorkbenchError(c, tc.err)
				})
				w := httptest.NewRecorder()
				router.ServeHTTP(w, httptest.NewRequest(http.MethodPost, workbenchTaskBase+"/"+uuid.NewString()+"/"+action, nil))
				require.Equal(t, tc.status, w.Code)
				require.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
				require.JSONEq(t, `{"code":"`+tc.code+`"}`, w.Body.String())
			}
		})
	}
	for _, replay := range []bool{false, true} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		replyCompletedTaskAction(c, workbenchTaskView{}, review.ErrAccessUnavailable, replay)
		require.Equal(t, 503, w.Code)
		require.JSONEq(t, `{"code":"TASK_OUTCOME_UNKNOWN"}`, w.Body.String())
	}
}
