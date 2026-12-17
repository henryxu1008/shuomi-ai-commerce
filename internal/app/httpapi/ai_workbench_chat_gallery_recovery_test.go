package httpapi

import (
	"context"
	"encoding/json"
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

type galleryRecoveryReadProof struct {
	asset.GalleryProofs
	err error
	got []asset.GallerySource
}

func (p *galleryRecoveryReadProof) AuthorizeGalleryRecovery(_ context.Context, source asset.GallerySource) error {
	p.got = append(p.got, source)
	return p.err
}
func TestGalleryReadableReceiptProjectsOnlyAuthorizedOriginalPending(t *testing.T) {
	proof := &galleryRecoveryReadProof{}
	svc := &asset.GalleryDelivery{Proofs: proof}
	record := asset.GalleryRecord{Source: asset.GallerySource{ProductKey: "old-original", Version: 2}, GalleryReceipt: asset.GalleryReceipt{ActionID: "original-action", State: asset.GalleryPending}}
	wire := func() map[string]any {
		t.Helper()
		raw, err := json.Marshal(chatGalleryReadableReceipt(t.Context(), svc, record))
		require.NoError(t, err)
		var got map[string]any
		require.NoError(t, json.Unmarshal(raw, &got))
		require.Equal(t, record.ActionID, got["actionId"])
		return got
	}
	require.Equal(t, true, wire()["recoveryAllowed"])
	require.Equal(t, []asset.GallerySource{record.Source}, proof.got)
	for _, err := range []error{asset.ErrGalleryNotFound, errors.New("authority unavailable")} {
		proof.err = err
		require.NotContains(t, wire(), "recoveryAllowed")
	}
	record.State = asset.GalleryReady
	require.NotContains(t, wire(), "recoveryAllowed")
	require.Len(t, proof.got, 3)
}
