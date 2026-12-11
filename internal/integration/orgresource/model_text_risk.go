package orgresourceadapter

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const modelTextRiskControlID = "responses-estimated-text"

// Each control row serializes its own risk decisions, including in-flight
// exposure carried across publications and policy revisions.
type modelTextRiskControlRow struct {
	ID              string `gorm:"primaryKey;size:64"`
	PolicyVersion   string `gorm:"size:128;not null"`
	Scope           string `gorm:"size:128;not null"`
	HoldMicropoints int64  `gorm:"not null;check:chk_text_risk_hold,hold_micropoints > 0"`
	PlatformLimit   int64  `gorm:"not null;check:chk_text_risk_platform,platform_limit > 0"`
	ScopeLimit      int64  `gorm:"not null;check:chk_text_risk_scope,scope_limit > 0"`
	WindowSeconds   int64  `gorm:"not null;check:chk_text_risk_window,window_seconds > 0"`
	Enabled         bool   `gorm:"not null;default:false"`
	Tripped         bool   `gorm:"not null;default:false"`
}

func (modelTextRiskControlRow) TableName() string { return "saas_model_text_risk_controls" }

type modelTextRiskHoldRow struct {
	OrganizationID      string     `gorm:"primaryKey;size:128"`
	ReservationID       string     `gorm:"primaryKey;size:128"`
	DispatchFingerprint string     `gorm:"size:64;not null"`
	PolicyVersion       string     `gorm:"size:128;not null"`
	Scope               string     `gorm:"size:128;not null;index:idx_text_risk_scope_close,priority:1"`
	HoldMicropoints     int64      `gorm:"not null;check:chk_text_risk_reservation,hold_micropoints > 0"`
	PlatformMicropoints int64      `gorm:"not null;default:0;check:chk_text_risk_deviation,platform_micropoints >= 0"`
	ClosedAt            *time.Time `gorm:"index:idx_text_risk_scope_close,priority:2;index:idx_text_risk_close"`
}

func (modelTextRiskHoldRow) TableName() string { return "saas_model_text_risk_holds" }

func modelTextRiskControlFor(estimate aicapability.TextEstimate) string {
	if estimate.AllocationVersion == aicapability.GRSaiPublicProductImageAllocationV1 {
		return aicapability.GRSaiPublicProductImageRiskScope
	}
	return modelTextRiskControlID
}

func lockModelTextRisk(tx *gorm.DB, estimate aicapability.TextEstimate) (modelTextRiskControlRow, error) {
	var control modelTextRiskControlRow
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", modelTextRiskControlFor(estimate)).Take(&control).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return control, orgresource.ErrOwnerNotReservable
	}
	return control, err
}

func (c modelTextRiskControlRow) admits(estimate aicapability.TextEstimate, now time.Time) bool {
	p := estimate.Capacity.EstimatePolicy
	visual := c.ID == aicapability.GRSaiPublicProductImageRiskScope
	return c.ID == modelTextRiskControlFor(estimate) && visual == (p.Scope == aicapability.GRSaiPublicProductImageRiskScope) &&
		c.Enabled && !c.Tripped && c.PolicyVersion == p.Version && c.Scope == p.Scope && c.HoldMicropoints == p.HoldMicropoints &&
		c.WindowSeconds > 0 && c.WindowSeconds <= 30*24*60*60 && c.PlatformLimit >= c.HoldMicropoints && c.ScopeLimit >= c.HoldMicropoints &&
		estimate.Capacity.CurrentAt(now)
}

func textRiskClock(tx *gorm.DB, localNow time.Time) (time.Time, error) {
	if tx.Dialector.Name() != "postgres" {
		return localNow, nil
	}
	var now time.Time
	err := tx.Raw("SELECT clock_timestamp()").Scan(&now).Error
	return now.UTC(), err
}

func withinTextRiskLimit(query *gorm.DB, limit int64) (bool, error) {
	var within bool
	err := query.Select("COALESCE(SUM(platform_micropoints), 0) <= ?", limit).Scan(&within).Error
	return within, err
}

// Vision uses a reserved, immutable scope. All existing text scopes remain
// in the original pool so rotating a text policy cannot discard exposure.
func (c modelTextRiskControlRow) holds(tx *gorm.DB) *gorm.DB {
	rows := tx.Model(&modelTextRiskHoldRow{})
	if c.ID == aicapability.GRSaiPublicProductImageRiskScope {
		return rows.Where("scope = ?", aicapability.GRSaiPublicProductImageRiskScope)
	}
	return rows.Where("scope <> ?", aicapability.GRSaiPublicProductImageRiskScope)
}

func (c modelTextRiskControlRow) withinWindow(tx *gorm.DB, now time.Time, committedScope string, newDebit int64) (bool, error) {
	if newDebit > c.PlatformLimit || committedScope == c.Scope && newDebit > c.ScopeLimit {
		return false, nil
	}
	windowStart := now.Add(-time.Duration(c.WindowSeconds) * time.Second)
	window := c.holds(tx).Where("closed_at > ? AND platform_micropoints > 0", windowStart)
	within, err := withinTextRiskLimit(window.Session(&gorm.Session{}), c.PlatformLimit-newDebit)
	if err != nil || !within || committedScope != c.Scope {
		return within, err
	}
	return withinTextRiskLimit(window.Where("scope = ?", c.Scope), c.ScopeLimit-newDebit)
}

func (c modelTextRiskControlRow) mayHold(tx *gorm.DB, estimate aicapability.TextEstimate, now time.Time) error {
	if !c.admits(estimate, now) {
		return orgresource.ErrOwnerNotReservable
	}
	// Each pool allows one in flight across all consuming enterprises.
	// Unknown holds remain active regardless of their age or policy version.
	var active int64
	if err := c.holds(tx).Where("closed_at IS NULL").Count(&active).Error; err != nil {
		return err
	}
	if active != 0 {
		return orgresource.ErrOwnerNotReservable
	}
	within, err := c.withinWindow(tx, now, c.Scope, c.HoldMicropoints)
	if err != nil {
		return err
	}
	if !within {
		return orgresource.ErrOwnerNotReservable
	}
	return nil
}

// GRSaiProductImageRiskPolicy supplies terms from the Resource control used
// at reserve and dispatch, independently of the public model selection.
func (repository *GormRepository) GRSaiProductImageRiskPolicy(ctx context.Context) (aicapability.TextEstimatePolicy, error) {
	scope := aicapability.GRSaiPublicProductImageRiskScope
	var row modelTextRiskControlRow
	if err := repository.db.WithContext(ctx).Where("id = ?", scope).Take(&row).Error; err != nil {
		return aicapability.TextEstimatePolicy{}, err
	}
	if row.Scope != scope || !row.Enabled || row.Tripped || row.HoldMicropoints <= 0 ||
		row.PlatformLimit < row.HoldMicropoints || row.ScopeLimit < row.HoldMicropoints ||
		row.WindowSeconds <= 0 || row.WindowSeconds > 30*24*60*60 {
		return aicapability.TextEstimatePolicy{}, orgresource.ErrOwnerNotReservable
	}
	return aicapability.TextEstimatePolicy{Version: row.PolicyVersion, Scope: row.Scope, HoldMicropoints: row.HoldMicropoints,
		InputMarginBPS: 10_000, InputUsageMatchesCapacity: true}, nil
}

// PreviewEstimatedTextRisk reads the same current availability that the
// dispatch transaction will enforce again. It does not acquire a hold.
func (repository *GormRepository) PreviewEstimatedTextRisk(ctx context.Context, estimate aicapability.TextEstimate) error {
	return repository.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var control modelTextRiskControlRow
		if err := tx.Where("id = ?", modelTextRiskControlFor(estimate)).Take(&control).Error; err != nil {
			return err
		}
		now, err := textRiskClock(tx, time.Now().UTC())
		if err != nil {
			return err
		}
		return control.mayHold(tx, estimate, now)
	}, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
}

func newModelTextRiskHold(fact aicapability.InvocationRecord, row organizationResourceReservationRow) modelTextRiskHoldRow {
	p := fact.TextEstimate.Capacity.EstimatePolicy
	return modelTextRiskHoldRow{OrganizationID: row.OrganizationID, ReservationID: row.ReservationID,
		DispatchFingerprint: row.RequestFingerprint, PolicyVersion: p.Version, Scope: p.Scope, HoldMicropoints: p.HoldMicropoints}
}

func readModelTextRiskHold(tx *gorm.DB, fact aicapability.InvocationRecord, row organizationResourceReservationRow) (modelTextRiskHoldRow, error) {
	var hold modelTextRiskHoldRow
	if err := tx.Where("organization_id = ? AND reservation_id = ?", row.OrganizationID, row.ReservationID).Take(&hold).Error; err != nil {
		return hold, err
	}
	if hold != newModelTextRiskHold(fact, row) {
		return hold, orgresource.ErrInvalidOwnerProof
	}
	return hold, nil
}

func closeModelTextRisk(tx *gorm.DB, control modelTextRiskControlRow, fact aicapability.InvocationRecord, row organizationResourceReservationRow, deviation int64, now time.Time) (bool, error) {
	hold, err := readModelTextRiskHold(tx, fact, row)
	if err != nil {
		return false, err
	}
	trip := deviation > hold.HoldMicropoints || fact.ErrorCode == aicapability.TextEstimatedUsageExceededCode
	if !trip && deviation > 0 {
		within, err := control.withinWindow(tx, now, hold.Scope, deviation)
		if err != nil {
			return false, err
		}
		trip = !within
	}
	newTrip := trip && !control.Tripped
	if newTrip {
		if err := tx.Model(&control).Update("tripped", true).Error; err != nil {
			return false, err
		}
	}
	return newTrip, tx.Model(&hold).Updates(map[string]any{"closed_at": now, "platform_micropoints": deviation}).Error
}

// AuthorizeEstimatedTextSend rechecks the original hold and current policy at
// the existing guard. It neither creates a new hold nor authorizes a replay.
func (r *GormModelInvocationRepository) AuthorizeEstimatedTextSend(ctx context.Context, expected aicapability.InvocationRecord) error {
	fact, err := r.readFact(ctx, expected.TenantID, expected.InvocationID)
	if err != nil || fact.TextEstimate == (aicapability.TextEstimate{}) || fact.Outcome != aicapability.InvocationDispatched ||
		modelPointFingerprint(fact) != modelPointFingerprint(expected) {
		return orgresource.ErrInvalidOwnerProof
	}
	if err := r.authorizer.AuthorizeModelInvocation(ctx, fact); err != nil {
		return err
	}
	return r.runner.run(ctx, func(tx *gorm.DB) error {
		var reserve organizationResourceOperationRow
		org, id := fact.TenantID, fact.InvocationID
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("organization_id = ? AND operation_id = ?", org, modelPointKey("reserve", id)).Take(&reserve).Error; err != nil {
			return err
		}
		if fact.TextEstimate.AllocationVersion == aicapability.ProductImageTrialAllocationV1 {
			_, held, err := readModelPointReservation(tx, fact, reserve, fact.TextEstimate.CustomerMicropoints)
			if err != nil || held.State != string(orgresource.ReservationReserved) || !fact.TextEstimate.Capacity.CurrentAt(r.now().UTC()) {
				return orgresource.ErrOwnerNotReservable
			}
			var bucket organizationResourceBucketRow
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("organization_id = ? AND resource_type = ?", org, orgresource.ResourceAIPoint).Take(&bucket).Error; err != nil {
				return err
			}
			return validateProductImageTrialFunds(tx, bucket)
		}
		control, err := lockModelTextRisk(tx, fact.TextEstimate)
		if err != nil {
			return err
		}
		now, err := textRiskClock(tx, r.now().UTC())
		if err != nil {
			return err
		}
		if !control.admits(fact.TextEstimate, now) {
			return orgresource.ErrOwnerNotReservable
		}
		within, err := control.withinWindow(tx, now, control.Scope, control.HoldMicropoints)
		if err != nil {
			return err
		}
		if !within {
			return orgresource.ErrOwnerNotReservable
		}
		_, row, err := readModelPointReservation(tx, fact, reserve, fact.TextEstimate.CustomerMicropoints)
		if err != nil {
			return err
		}
		if row.State != string(orgresource.ReservationReserved) {
			return orgresource.ErrOwnerNotReservable
		}
		_, err = readModelTextRiskHold(tx, fact, row)
		return err
	})
}
