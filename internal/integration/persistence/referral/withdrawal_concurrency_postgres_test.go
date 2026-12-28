//go:build integration

package referral

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	economics "github.com/henryxu1008/shuomi-ai-commerce/internal/referraleconomics"
)

func TestConcurrentWithdrawalReceiptPrecedesVersionCheck(t *testing.T) {
	owner, runtime := ownedDatabase(t)
	// The original read-only replay fixture does not write audit events.
	require.NoError(t, owner.Exec("GRANT USAGE ON SEQUENCE public.referral_earnings_audit_events_id_seq TO referral_runtime").Error)
	repo, err := New(t.Context(), runtime)
	require.NoError(t, err)
	const amount = economics.MinimumWithdrawalMinor
	for _, action := range []economics.WithdrawalStatus{
		economics.WithdrawalRequested, economics.WithdrawalCanceled, economics.WithdrawalApproved,
		economics.WithdrawalRejected, economics.WithdrawalPaid,
	} {
		t.Run(string(action), func(t *testing.T) {
			ctx := t.Context()
			key, subject := uuid.NewString(), uuid.NewString()
			request := economics.RequestWithdrawal{IdempotencyKey: key, Referrer: subject, Currency: economics.CurrencyCNY,
				AmountMinor: amount, Method: economics.MethodAlipay, PayoutMethodID: "method", ExpectedVersion: 7}
			projection := earningProjection{Referrer: subject, Currency: request.Currency, Version: request.ExpectedVersion,
				AvailableMinor: amount, UpdatedAt: time.Now().UTC()}
			require.NoError(t, owner.Create(&projection).Error)
			call := func(ctx context.Context) (economics.Withdrawal, error) { return repo.RequestWithdrawal(ctx, request) }
			wantVersion, wantProjection := int64(1), int64(8)
			wantAvailable, wantReserved := int64(0), int64(amount)
			var transition economics.ReviewWithdrawal
			if action != economics.WithdrawalRequested {
				initial := request
				initial.IdempotencyKey = uuid.NewString()
				original, err := repo.RequestWithdrawal(ctx, initial)
				require.NoError(t, err)
				transition = economics.ReviewWithdrawal{WithdrawalID: original.ID, ExpectedVersion: original.Version,
					IdempotencyKey: key, Actor: "reviewer", Action: action}
				call = func(ctx context.Context) (economics.Withdrawal, error) { return repo.ReviewWithdrawal(ctx, transition) }
				if action == economics.WithdrawalCanceled {
					call = func(ctx context.Context) (economics.Withdrawal, error) {
						return repo.CancelWithdrawal(ctx, original.ID, subject, original.Version, key)
					}
				}
				if action == economics.WithdrawalPaid {
					approve := transition
					approve.Action, approve.IdempotencyKey = economics.WithdrawalApproved, uuid.NewString()
					approved, err := repo.ReviewWithdrawal(ctx, approve)
					require.NoError(t, err)
					transition.ExpectedVersion = approved.Version
					transition.ExternalPaymentReference = "test-transfer"
					wantReserved = 0
					wantProjection++
				}
				if action == economics.WithdrawalCanceled || action == economics.WithdrawalRejected {
					wantAvailable, wantReserved = amount, 0
					wantProjection++
				}
				wantVersion = transition.ExpectedVersion + 1
			}

			got := overlapWithdrawals(t, owner, subject, transition.WithdrawalID, call)
			require.NotEmpty(t, got.ID)
			require.Equal(t, subject, got.Referrer)
			require.Equal(t, action, got.Status)
			require.Equal(t, wantVersion, got.Version)
			require.Equal(t, transition.ExternalPaymentReference, got.PayoutReference)
			if action == economics.WithdrawalRequested {
				changed := request
				changed.AmountMinor++
				_, err := repo.RequestWithdrawal(ctx, changed)
				require.ErrorIs(t, err, economics.ErrIdempotencyConflict)
				changed = request
				changed.Referrer = "other"
				_, err = repo.RequestWithdrawal(ctx, changed)
				require.ErrorIs(t, err, economics.ErrIdempotencyConflict)
				changed = request
				changed.IdempotencyKey = uuid.NewString()
				_, err = repo.RequestWithdrawal(ctx, changed)
				require.ErrorIs(t, err, economics.ErrConflict)
			} else if action == economics.WithdrawalCanceled {
				_, err := repo.CancelWithdrawal(ctx, got.ID, "other", transition.ExpectedVersion, key)
				require.ErrorIs(t, err, economics.ErrConflict)
			} else {
				changed := transition
				changed.ExpectedVersion++
				_, err := repo.ReviewWithdrawal(ctx, changed)
				require.ErrorIs(t, err, economics.ErrIdempotencyConflict)
			}
			var balance earningProjection
			require.NoError(t, owner.Where("referrer=?", subject).Take(&balance).Error)
			require.Equal(t, wantProjection, balance.Version)
			require.Equal(t, wantAvailable, balance.AvailableMinor)
			require.Equal(t, wantReserved, balance.ReservedMinor)
			var count int64
			require.NoError(t, owner.Model(&withdrawalRow{}).Where("referrer=?", subject).Count(&count).Error)
			require.EqualValues(t, 1, count)
			require.NoError(t, owner.Model(&withdrawalOperationRow{}).Where("withdrawal_id=?", got.ID).Count(&count).Error)
			require.Equal(t, wantVersion, count)
			require.NoError(t, owner.Model(&economicsAuditRow{}).Where("object_reference=?", got.ID).Count(&count).Error)
			require.Equal(t, wantVersion, count)
		})
	}
}

// Hold the business row until both runtime transactions are blocked. Before
// serialization both readers had already missed the receipt. With serialization
// the second transaction waits on the first, before deciding whether to write.
func overlapWithdrawals(t *testing.T, owner *gorm.DB, subject, id string, call func(context.Context) (economics.Withdrawal, error)) economics.Withdrawal {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	blocker := owner.WithContext(ctx).Begin()
	require.NoError(t, blocker.Error)
	defer blocker.Rollback()
	if id == "" {
		require.NoError(t, blocker.Exec("SELECT 1 FROM public.referral_earnings_projection WHERE referrer=? FOR UPDATE", subject).Error)
	} else {
		require.NoError(t, blocker.Exec("SELECT 1 FROM public.referral_withdrawals WHERE id=? FOR UPDATE", id).Error)
	}
	type outcome struct {
		row economics.Withdrawal
		err error
	}
	done := make(chan outcome, 2)
	for range 2 {
		go func() { row, err := call(ctx); done <- outcome{row, err} }()
	}
	require.Eventually(t, func() bool {
		var blocked int
		err := owner.WithContext(ctx).Raw(`SELECT count(*) FROM pg_stat_activity
            WHERE datname=current_database() AND usename='referral_runtime'
            AND cardinality(pg_blocking_pids(pid))>0`).Scan(&blocked).Error
		return err == nil && blocked == 2
	}, 20*time.Second, 10*time.Millisecond)
	require.NoError(t, blocker.Commit().Error)
	first, second := <-done, <-done
	require.NoError(t, first.err)
	require.NoError(t, second.err)
	require.Equal(t, first.row.ID, second.row.ID)
	require.Equal(t, first.row.Status, second.row.Status)
	require.Equal(t, first.row.Version, second.row.Version)
	return first.row
}
