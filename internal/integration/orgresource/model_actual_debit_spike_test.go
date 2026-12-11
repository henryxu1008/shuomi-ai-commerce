package orgresourceadapter

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Isolated transaction proof only. It is not wired to a production invocation
// or admission route. In particular it does not implement recovery scheduling
// or decide production risk limits.
func TestActualModelDebitWithoutReservationSpike(t *testing.T) {
	for _, tc := range []struct {
		name string
		open func(*testing.T) (*gorm.DB, *gorm.DB)
	}{
		{"sqlite", func(t *testing.T) (*gorm.DB, *gorm.DB) {
			return openSQLiteStore(t), openSQLiteStore(t)
		}},
		{"postgres", rejectionPostgresDatabases},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Date(2026, 9, 30, 23, 59, 0, 0, time.UTC)
			resource, native := tc.open(t)
			db, recorder, repo, _, template := modelPointFixtureWithDatabases(t, resource, native, now)
			ctx := t.Context()
			require.NoError(t, db.Model(&organizationResourceBucketRow{}).
				Where("organization_id = ? AND resource_type = ?", template.TenantID, orgresource.ResourceAIPoint).
				Update("available", 10).Error)

			// Persist immutable terminal facts using the original Invocation
			// owner, but do not invoke the old reservation-only settlement.
			recorder.SetUsageSettler(nil)
			facts := []aicapability.InvocationRecord{template, template, template}
			for i := range facts {
				fact := &facts[i]
				if i > 0 {
					fact.InvocationID += []string{"", "-second", "-third"}[i]
					fact.InputHash += fact.InvocationID
					acquired, err := recorder.ClaimInvocation(ctx, *fact)
					require.NoError(t, err)
					require.True(t, acquired)
				}
				fact.Outcome, fact.UsageKnown = aicapability.InvocationUsageObservedFailed, true
				fact.FinishedAt = fact.StartedAt.Add(2 * time.Minute)
				fact.PromptTokens, fact.CompletionTokens, fact.TotalTokens = 3, 2, 5
				fact.BillableUsage = syntheticUncachedUsage(3, 2)
				require.NoError(t, recorder.RecordInvocation(ctx, *fact))
			}
			// Demonstrate why the old reservation scanner alone cannot
			// recover a terminal fact in a no-reservation system.
			completed, err := repo.RecoverDue(ctx)
			require.NoError(t, err)
			require.Zero(t, completed)

			type receipt struct {
				Actual, Charged, Platform int64
			}
			debit := func(id string) (receipt, error) {
				var result receipt
				fact, err := recorder.ReadModelInvocation(ctx, template.TenantID, id)
				if err != nil {
					return result, err
				}
				actual, noSend, err := modelPointTerminal(fact)
				if err != nil {
					return result, err
				}
				if noSend {
					return result, orgresource.ErrInvalidOwnerProof
				}
				proof := modelPointFactHash(fact)
				err = repo.runner.run(ctx, func(tx *gorm.DB) error {
					op, err := lockFixedResourceOperation(tx, fact.TenantID,
						modelPointKey("finalize", id), "model_point_actual_debit_spike", proof)
					if err != nil {
						return err
					}
					if op.State == "succeeded" {
						return json.Unmarshal([]byte(op.ImmutableResult), &result)
					}
					if op.State != "processing" {
						return orgresource.ErrIdempotencyKeyConflict
					}
					var limit memberAIPointLimitRow
					if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
						Where("organization_id = ? AND member_id = ?", fact.TenantID, fact.MemberID).Take(&limit).Error; err != nil {
						return err
					}
					month, err := lockMemberMonth(tx, fact.TenantID, fact.MemberID, orgresource.AIPointMonthStart(fact.StartedAt))
					if err != nil {
						return err
					}
					var bucket organizationResourceBucketRow
					if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
						Where("organization_id = ? AND resource_type = ?", fact.TenantID, orgresource.ResourceAIPoint).Take(&bucket).Error; err != nil {
						return err
					}
					room := max(int64(0), limit.MonthlyLimit-month.Consumed-month.Reserved)
					charged := min(actual, bucket.Available, room)
					result = receipt{Actual: actual, Charged: charged, Platform: actual - charged}
					bucket.Available -= charged
					bucket.Consumed += charged
					month.Consumed += charged
					if err := tx.Save(&month).Error; err != nil {
						return err
					}
					if err := updateConsumerBucket(tx, bucket, now); err != nil {
						return err
					}
					if charged > 0 {
						event := organizationResourceEventRow{
							QuantityUnit: resourceQuantityUnit("ai_point"), EventID: uuid.NewString(),
							OrganizationID: fact.TenantID, OperationID: op.OperationID,
							ResourceType: "ai_point", Quantity: charged, AvailableDelta: -charged,
							ConsumedDelta: charged, Reason: "model_point_committed",
							SourceType: modelPointOwner, SourceIdentity: id, BalanceAfter: bucket.Available,
							AvailableAfter: bucket.Available, AllocatedAfter: bucket.Allocated,
							ReservedAfter: bucket.Reserved, ConsumedAfter: bucket.Consumed, CreatedAt: now,
						}
						if err := tx.Create(&event).Error; err != nil {
							return err
						}
					}
					payload, err := json.Marshal(result)
					if err != nil {
						return err
					}
					if err := tx.Create(&organizationResourceAuditLogRow{
						OrganizationID: fact.TenantID, OperationID: op.OperationID,
						Action: "model_point_actual_debit_spike", ActorID: fact.UserID,
						Payload: string(payload), CreatedAt: now,
					}).Error; err != nil {
						return err
					}
					return completeImageOperation(tx, op, string(payload), now)
				})
				return result, err
			}
			// Two already-observed invocations compete for ten available
			// micro-points. PostgreSQL exercises the existing row locks.
			type outcome struct {
				receipt receipt
				err error
			}
			results := make(chan outcome, 2)
			begin := make(chan struct{})
			for _, fact := range facts[:2] {
				go func() {
					<-begin
					res, err := debit(fact.InvocationID)
					results <- outcome{res, err}
				}()
			}
			close(begin)
			first, second := <-results, <-results
			require.NoError(t, first.err)
			require.NoError(t, second.err)
			require.EqualValues(t, 14, first.receipt.Actual+second.receipt.Actual)
			require.EqualValues(t, 10, first.receipt.Charged+second.receipt.Charged)
			require.EqualValues(t, 4, first.receipt.Platform+second.receipt.Platform)
			// Lost receipt and duplicate settlement must return the same
			// result, not use a later balance or charge again.
			for _, fact := range facts[:2] {
				replay, err := debit(fact.InvocationID)
				require.NoError(t, err)
				require.EqualValues(t, 7, replay.Actual)
				require.Contains(t, []int64{3, 7}, replay.Charged)
			}
			zero, err := debit(facts[2].InvocationID)
			require.NoError(t, err)
			require.Equal(t, receipt{Actual: 7, Platform: 7}, zero)
			var bucket organizationResourceBucketRow
			require.NoError(t, db.Take(&bucket).Error)
			require.Zero(t, bucket.Available)
			require.Zero(t, bucket.Reserved)
			require.EqualValues(t, 10, bucket.Consumed)
			var month memberAIPointMonthRow
			require.NoError(t, db.Take(&month).Error)
			require.Equal(t, orgresource.AIPointMonthStart(now), month.MonthStart.UTC())
			require.EqualValues(t, 10, month.Consumed)
			require.Zero(t, month.Reserved)
			var count int64
			require.NoError(t, db.Model(&organizationResourceReservationRow{}).Count(&count).Error)
			require.Zero(t, count)
			var events []organizationResourceEventRow
			require.NoError(t, db.Where("source_type = ?", modelPointOwner).Find(&events).Error)
			require.Len(t, events, 2)
			for _, event := range events {
				require.Nil(t, event.ReservationID)
				require.Zero(t, event.ReservedDelta)
				require.Positive(t, event.ConsumedDelta)
			}
		})
	}
}
