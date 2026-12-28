//go:build integration

package referral

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	moneystore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/money"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/money"
	economics "github.com/henryxu1008/shuomi-ai-commerce/internal/referraleconomics"
)

func TestConcurrentSettlementNotifications(t *testing.T) {
	for _, tc := range []struct {
		name             string
		table            string
		distinctPayments int
	}{
		{"same payment", "public.referral_earning_claims", 1},
		{"first payments to one referrer", "public.referral_earnings_projection", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner, runtime := ownedDatabase(t)
			// Install the delivered money tables alongside the referral fixture,
			// using only the runtime grants needed by this path.
			schema, err := os.ReadFile("../../../../deployments/docker/database/referrals/referral-economics-schema.sql")
			require.NoError(t, err)
			require.NoError(t, owner.Exec(string(schema)).Error)
			require.NoError(t, owner.Exec(`GRANT SELECT, INSERT ON public.ledger_payment_settlements TO referral_runtime;
				GRANT USAGE, SELECT ON SEQUENCE public.referral_earnings_audit_events_id_seq TO referral_runtime`).Error)
			repo, err := New(t.Context(), runtime)
			require.NoError(t, err)
			ledger, err := moneystore.New(runtime)
			require.NoError(t, err)
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			now := time.Now().UTC().Truncate(time.Microsecond)
			intent := admitted(t, repo, "settlement", now)
			require.NoError(t, repo.Created(ctx, intent.ID))
			_, err = repo.Consume(ctx, intent, now)
			require.NoError(t, err)

			// Canonical commit and notification are separate transactions. Isolate
			// the observer race by committing each money fact before either retry.
			var payments []money.PaymentSettlement
			var pending int64
			for i := range tc.distinctPayments {
				amount := int64(i+1) * 10000
				p := money.PaymentSettlement{PaymentID: uuid.NewString(), PayerUserID: intent.Subject, Currency: "CNY",
					GrossAmountMinor: amount, CommissionableAmountMinor: amount, Status: money.PaymentSettled,
					SettledAt: now.Add(time.Duration(i) * time.Second), ProviderReference: uuid.NewString(), Version: 1}
				require.NoError(t, ledger.RecordPaymentSettlement(ctx, p))
				payments = append(payments, p)
				pending += amount / 10
			}
			// SHARE permits SELECT (including FOR UPDATE) but blocks INSERT.
			// Release only after both transactions reach the first-insert race.
			blocker := owner.WithContext(ctx).Begin()
			require.NoError(t, blocker.Error)
			defer blocker.Rollback()
			require.NoError(t, blocker.Exec("LOCK TABLE "+tc.table+" IN SHARE MODE").Error)
			done := make(chan error, 2)
			for i := range 2 {
				go func() {
					done <- ledger.RecordPaymentSettlementAndNotify(ctx, payments[i%len(payments)], repo)
				}()
			}
			require.Eventually(t, func() bool {
				var blocked int
				err := owner.WithContext(ctx).Raw(`SELECT count(*) FROM pg_locks
					WHERE relation = ?::regclass AND mode = 'RowExclusiveLock' AND NOT granted`, tc.table).Scan(&blocked).Error
				return err == nil && blocked == 2
			}, 20*time.Second, 10*time.Millisecond)
			require.NoError(t, blocker.Commit().Error)
			first, second := <-done, <-done
			require.NoError(t, first)
			require.NoError(t, second)

			for _, p := range payments {
				require.NoError(t, ledger.RecordPaymentSettlementAndNotify(ctx, p, repo))
				changed := p
				changed.CommissionableAmountMinor--
				require.ErrorIs(t, ledger.RecordPaymentSettlementAndNotify(ctx, changed, repo), money.ErrConflict)
				require.ErrorIs(t, repo.RecordSettledPayment(ctx, changed), economics.ErrInvalid)
				var claim earningClaim
				require.NoError(t, runtime.Where("payment_id=?", p.PaymentID).Take(&claim).Error)
				require.Equal(t, "PENDING", claim.State)
				require.Equal(t, p.CommissionableAmountMinor/10, claim.CommissionMinor)
				require.True(t, claim.AvailableAt.Equal(p.SettledAt.Add(30*24*time.Hour)))
				var entries []earningLedgerEntry
				require.NoError(t, runtime.Where("payment_id=?", p.PaymentID).Find(&entries).Error)
				require.Len(t, entries, 1)
				require.Equal(t, "COMMISSION", entries[0].EntryType)
				require.Equal(t, claim.CommissionMinor, entries[0].AmountMinor)
				var events []economicsAuditRow
				require.NoError(t, runtime.Where("object_reference=?", p.PaymentID).Find(&events).Error)
				require.Len(t, events, 1)
				require.Equal(t, "commission_pending", events[0].Operation)
				require.Equal(t, claim.CommissionMinor, events[0].AmountMinor)
			}
			var balance earningProjection
			require.NoError(t, runtime.Where("referrer=? AND currency='CNY'", intent.Referrer).Take(&balance).Error)
			require.EqualValues(t, tc.distinctPayments, balance.Version)
			require.Equal(t, pending, balance.PendingMinor)
			require.Zero(t, balance.AvailableMinor)
		})
	}
}
