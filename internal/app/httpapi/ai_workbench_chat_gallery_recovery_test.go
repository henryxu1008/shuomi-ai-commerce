package httpapi

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/stretchr/testify/require"
)

func TestChatGalleryRecoveryRequiresEveryCurrentWritePermissionAndExactMember(t *testing.T) {
	scope := asset.GalleryScope{TenantID: "org", ActorID: "seller", MemberID: "member", ConversationID: uuid.NewString(), MessageID: uuid.NewString()}
	identity := authidentity.AuthenticatedIdentity{UserID: scope.ActorID, EffectiveOrganizationID: scope.TenantID, EffectiveMemberID: scope.MemberID}
	ctx := authidentity.WithAuthenticatedIdentity(t.Context(), identity)
	required := []string{authz.PermissionWorkbenchChatUse, authz.PermissionWorkbenchCollectionManage, authz.PermissionImageAgentWrite}
	for _, blocked := range append([]string{""}, required...) {
		t.Run(blocked, func(t *testing.T) {
			seen := map[string]bool{}
			verify := func(ctx context.Context, owner aiworkbench.Scope, permit string) (context.Context, error) {
				require.Equal(t, aiworkbench.Scope{ActorID: scope.ActorID, OrganizationID: scope.TenantID}, owner)
				seen[permit] = true
				if permit == blocked {
					return nil, errors.New("selected permission withdrawn")
				}
				return ctx, nil
			}
			_, err := galleryRecoveryContext(ctx, scope, verify)
			if blocked != "" {
				require.ErrorIs(t, err, asset.ErrGalleryNotFound)
				require.True(t, seen[blocked])
				return
			}
			require.NoError(t, err)
			for _, permit := range required {
				require.True(t, seen[permit])
			}
			wrong := identity
			wrong.EffectiveMemberID = "different membership"
			_, err = galleryRecoveryContext(authidentity.WithAuthenticatedIdentity(t.Context(), wrong), scope, verify)
			require.ErrorIs(t, err, asset.ErrGalleryNotFound)
		})
	}
}
