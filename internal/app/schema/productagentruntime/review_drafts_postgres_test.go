package productagentruntime

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReviewDraftPreparationIsExplicitAndPrivate(t *testing.T) {
	ctx := context.Background()
	f := newPrepareFixture(t, "review")
	_, err := PrepareReviewDrafts(ctx, f.db, false)
	require.Error(t, err, "the six existing grants must already be ready")
	require.False(t, f.db.Migrator().HasTable("product_review_drafts"))
	_, err = PrepareReview(ctx, f.db)
	require.NoError(t, err)
	check := func(want string) {
		t.Helper()
		// The retained installation preflight uses a read-only owner connection.
		db := f.db.WithContext(ctx)
		pool, e := db.DB()
		require.NoError(t, e)
		pool.SetMaxOpenConns(1)
		require.NoError(t, db.Exec("SET default_transaction_read_only=on").Error)
		got, e := PrepareReviewDrafts(ctx, db, true)
		require.NoError(t, db.Exec("SET default_transaction_read_only=off").Error)
		require.NoError(t, e)
		require.Equal(t, want, got.Outcome)
		require.Equal(t, ReviewDraftsCheckTarget, got.Target)
	}
	check("ABSENT")
	require.False(t, f.db.Migrator().HasTable("product_review_drafts"))
	prepared, err := PrepareReviewDrafts(ctx, f.db, false)
	require.NoError(t, err)
	require.Equal(t, Result{Target: ReviewDraftsTarget, Outcome: "CREATED", Database: f.name, Tables: []string{"product_review_drafts"}, Roles: []string{"product_review_runtime"}}, prepared)
	runtime := f.role(t, "product_review_runtime")
	require.NoError(t, runtime.Exec("INSERT INTO public.product_review_drafts VALUES ('o','a','m','p',1,gen_random_uuid(),?)", []byte("{}")).Error)
	require.NoError(t, runtime.Exec("UPDATE public.product_review_drafts SET draft_version=2,mutation_id=gen_random_uuid(),payload=?", []byte("body")).Error)
	for _, query := range []string{
		"UPDATE public.product_review_drafts SET member_id='b'",
		"UPDATE public.product_review_drafts SET draft_version=0",
		"UPDATE public.product_review_drafts SET payload=repeat('x',262145)::bytea",
		"DELETE FROM public.product_review_drafts",
		"TRUNCATE public.product_review_drafts",
	} {
		require.Error(t, runtime.Exec(query).Error)
	}
	check("ALREADY_READY")
	result, err := PrepareReviewDrafts(ctx, f.db, false)
	require.NoError(t, err)
	require.Equal(t, "ALREADY_READY", result.Outcome)
	_, err = PrepareReview(ctx, f.db)
	require.NoError(t, err)
	for _, sql := range []string{
		"GRANT SELECT(payload) ON public.product_review_drafts TO PUBLIC",
		"REVOKE SELECT(payload) ON public.product_review_drafts FROM PUBLIC; REVOKE UPDATE(payload) ON public.product_review_drafts FROM product_review_runtime",
		"SET ROLE acquisition_owner; GRANT UPDATE(payload) ON public.product_review_drafts TO product_review_runtime; ALTER TABLE public.product_review_drafts ADD COLUMN stray text; RESET ROLE",
	} {
		require.NoError(t, f.db.Exec(sql).Error)
		for _, dry := range []bool{true, false} {
			_, err = PrepareReviewDrafts(ctx, f.db, dry)
			require.Error(t, err, "drift must not be automatically repaired")
		}
	}
	var n int
	require.NoError(t, runtime.Raw("SELECT draft_version FROM public.product_review_drafts").Scan(&n).Error)
	require.Equal(t, 2, n)
}
