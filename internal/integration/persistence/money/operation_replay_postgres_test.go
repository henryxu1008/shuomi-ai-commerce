//go:build integration

package money

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	m "github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/money"
)

// Hold the first write in an isolated database until both requests are waiting.
// Before serialization both pass the receipt lookup. With serialization the
// second waits for the first request instead of reaching the write.
func overlapMoneyWrites[T any](t *testing.T, db *gorm.DB, barrier string, write func(int) (T, error)) [2]T {
	t.Helper()
	tx := db.Begin()
	require.NoError(t, tx.Error)
	defer tx.Rollback()
	require.NoError(t, tx.Exec(barrier).Error)
	type result struct {
		value T
		err   error
	}
	done := make(chan result, 2)
	for i := range 2 {
		go func() { v, err := write(i); done <- result{v, err} }()
	}
	require.Eventually(t, func() bool {
		var blocked int
		err := db.Raw("SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND wait_event_type='Lock'").Scan(&blocked).Error
		return err == nil && blocked == 2
	}, 15*time.Second, 10*time.Millisecond)
	require.NoError(t, tx.Commit().Error)
	var got [2]T
	for i := range got {
		select {
		case result := <-done:
			require.NoError(t, result.err)
			got[i] = result.value
		case <-time.After(15 * time.Second):
			t.Fatal("concurrent operation did not finish")
		}
	}
	return got
}

func TestWalletFinishConcurrentReplayPostgres(t *testing.T) {
	ctx, db, r, _ := newMoneyPostgresRuntime(t)
	for _, commit := range []bool{true, false} {
		name := "release"
		if commit {
			name = "commit"
		}
		t.Run(name, func(t *testing.T) {
			org, order := "org-"+name, "order-"+name
			require.NoError(t, db.Create(&organizationWalletRow{OrganizationID: org, Currency: "CNY", AvailableMinor: 1000, LifetimeTopUpMinor: 1000, Version: 1, UpdatedAt: time.Now().UTC()}).Error)
			held, err := r.ReserveCommercialPurchase(ctx, m.ReserveWalletFundsInput{OrganizationID: org, CommercialOrderID: order, OperationID: "reserve-" + name, Currency: "CNY", AmountMinor: 400})
			require.NoError(t, err)
			finish := func(key string, spend bool) (m.WalletReservation, error) {
				if spend {
					return r.CommitCommercialPurchase(ctx, m.CommitWalletReservationInput{OrganizationID: org, CommercialOrderID: order, OperationID: key, ReservationID: held.ReservationID})
				}
				return r.ReleaseCommercialPurchase(ctx, m.ReleaseWalletReservationInput{OrganizationID: org, CommercialOrderID: order, OperationID: key, ReservationID: held.ReservationID, Reason: "cancelled"})
			}
			key := "finish-" + name
			pair := overlapMoneyWrites(t, db, "LOCK TABLE ledger_organization_wallet_reservations IN EXCLUSIVE MODE", func(int) (m.WalletReservation, error) { return finish(key, commit) })
			require.Equal(t, pair[0], pair[1])
			require.Equal(t, held.ReservationID, pair[0].ReservationID)
			_, err = finish(key, !commit)
			require.ErrorIs(t, err, m.ErrWalletReservationConflict)
			_, err = finish(key+"-other", commit)
			require.ErrorIs(t, err, m.ErrWalletReservationConflict)
			wallet, err := r.ReadOrganizationWallet(ctx, org, "CNY")
			require.NoError(t, err)
			require.Zero(t, wallet.ReservedMinor)
			if commit {
				require.Equal(t, m.WalletReservationCommitted, pair[0].State)
				require.EqualValues(t, 600, wallet.AvailableMinor)
				require.EqualValues(t, 400, wallet.LifetimeSpendMinor)
			} else {
				require.Equal(t, m.WalletReservationReleased, pair[0].State)
				require.EqualValues(t, 1000, wallet.AvailableMinor)
				require.Zero(t, wallet.LifetimeSpendMinor)
			}
			var entries int64
			require.NoError(t, db.Model(&organizationWalletEntryRow{}).Where("organization_id = ?", org).Count(&entries).Error)
			require.EqualValues(t, 2, entries, "one reserve and one completion")
		})
	}
}

func TestPaymentSettlementConcurrentReplayPostgres(t *testing.T) {
	ctx, db, r, _ := newMoneyPostgresRuntime(t)
	payment := m.PaymentSettlement{PaymentID: "payment-1", PayerUserID: "user-1", Currency: "CNY", GrossAmountMinor: 1000, CommissionableAmountMinor: 1000, Status: m.PaymentSettled, SettledAt: time.Now().UTC(), ProviderReference: "provider-1", Version: 1}
	overlapMoneyWrites(t, db, "LOCK TABLE ledger_payment_settlements IN SHARE MODE", func(int) (string, error) {
		return payment.PaymentID, r.RecordPaymentSettlement(ctx, payment)
	})
	payment.PayerUserID = "user-2"
	require.ErrorIs(t, r.RecordPaymentSettlement(ctx, payment), m.ErrConflict)
	var rows []paymentRow
	require.NoError(t, db.Find(&rows).Error)
	require.Len(t, rows, 1)
	require.Equal(t, "user-1", rows[0].PayerUserID)
}

func TestPayoutMethodConcurrentReplayPostgres(t *testing.T) {
	ctx, db, r, _ := newMoneyPostgresRuntime(t)
	require.NoError(t, db.Exec("GRANT SELECT, INSERT ON ledger_payout_methods, ledger_payout_method_operations TO money_owner_runtime").Error)
	now := time.Now().UTC().Truncate(time.Microsecond).Add(123 * time.Nanosecond)
	method := m.PayoutMethod{MethodID: "method-1", SubjectUserID: "user-1", Type: m.PayoutAlipay, DisplayName: "Alipay", MaskedDestination: "a***@example.com", SecureReference: []byte("synthetic"), EncryptionKeyID: "key-1", Status: m.PayoutMethodActive, CreatedAt: now, UpdatedAt: now, Version: 1}
	pair := overlapMoneyWrites(t, db, "LOCK TABLE ledger_payout_methods IN SHARE MODE", func(i int) (m.PayoutMethod, error) {
		candidate := method
		if i == 1 {
			candidate.MethodID = "method-2"
		}
		return r.CreatePayoutMethodIdempotent(ctx, candidate, "key", "intent")
	})
	require.NotEmpty(t, pair[0].MethodID)
	require.Equal(t, pair[0], pair[1])
	_, err := r.CreatePayoutMethodIdempotent(ctx, method, "key", "different")
	require.ErrorIs(t, err, m.ErrConflict)
	var count int64
	require.NoError(t, db.Model(&payoutMethodRow{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
	require.NoError(t, db.Model(&payoutMethodOperationRow{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
}
