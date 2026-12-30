package review

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/stretchr/testify/require"
)

func TestDraftAdmitsOnlyTheOriginalEditableFields(t *testing.T) {
	r := contentRecordFixture(t)
	allowed := func(scope, key string, want bool) {
		t.Helper()
		require.Equal(t, want, r.allowsDraft(scope, map[string]string{key: ""}), "%s / %s", scope, key)
	}
	allowed("all", "description", true)
	allowed("description", "title", false)
	allowed("all", "price", false)
	allowed("", "title", false)
	allowed("all", "seo_keywords", false)
	allowed("all", "point-1", false)
	r.Content.Selection.SellingPoints = true
	r.Content.After = append(r.Content.After, ContentValue{"selling_points", `["a","b"]`})
	allowed("point-2", "point-2", true)
	allowed("point-1", "point-2", false)
	allowed("point-3", "point-3", false)
	allowed("all", "point-2", false)
	r.Content.Selection.SellingPointPosition = 2
	allowed("point-2", "point-2", true)
	allowed("point-1", "point-1", false)
	allowed("all", "selling_points", false)
	r.Content.Selection.SellingPointPosition = 0
	r.Restoration = &Restoration{Source: CopySource{Targets: CopyTargets{Title: true, Positions: []int{1}}}}
	allowed("all", "point-1", true)
	allowed("all", "point-2", false)
	allowed("all", "selling_points", false)
	allowed("point-1", "point-1", false)
	allowed("all", "title", true)
	allowed("all", "description", false)
	r = Record{Policy: "title-review-v1"}
	allowed("", "title", true)
	allowed("all", "title", false)
	allowed("", "description", false)
}

func TestDraftRejectsInvalidSyncCommands(t *testing.T) {
	good := DraftInput{Action: "save", ProductKey: "product", ExpectedRevision: "1", ExpectedState: "pending", BaseVersion: "1", DraftVersion: "0", MutationID: uuid.NewString(), Values: map[string]string{"title": " "}}
	require.NoError(t, good.validate())
	for _, change := range []func(*DraftInput){
		func(in *DraftInput) { in.DraftVersion = "00" },
		func(in *DraftInput) { in.DraftVersion = "9223372036854775808" },
		func(in *DraftInput) { in.ExpectedRevision = "0" },
		func(in *DraftInput) { in.BaseVersion = "01" },
		func(in *DraftInput) { in.MutationID = "not-a-uuid" },
		func(in *DraftInput) { in.Action = "clear" },
		func(in *DraftInput) { in.Action = "read" },
		func(in *DraftInput) { in.Values = nil },
	} {
		in := good
		change(&in)
		require.ErrorIs(t, in.validate(), ErrInvalid)
	}
	good.Values["title"] = strings.Repeat("x", MaxDraftBytes)
	require.ErrorIs(t, good.validate(), ErrTooLarge)
}

func TestDraftRequiresLiveMemberAndSourceBeforeReading(t *testing.T) {
	r := contentRecordFixture(t)
	store := &protectedViewStore{record: r}
	auth, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	source := &sourcePublicationReaderStub{err: sourcing.ErrPublicationForbidden}
	svc := &Service{store: store, auth: auth, sourceReader: source}
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), authidentity.AuthenticatedIdentity{UserID: r.Owner, TenantID: r.Org, EffectiveOrganizationID: r.Org, EffectiveMemberID: "member", Roles: []string{"listingkit_admin"}, TokenExpiresAt: time.Now().Add(time.Hour)})
	for _, member := range []string{"", "another", "member"} {
		_, err = svc.Draft(ctx, r.ID, member, DraftInput{Action: "read", ProductKey: "product", ExpectedRevision: "1", ExpectedState: "pending", BaseVersion: "1"})
		require.ErrorIs(t, err, ErrForbidden)
	}
	require.Zero(t, store.reads)
}
