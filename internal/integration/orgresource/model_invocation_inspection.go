package orgresourceadapter

import (
	"context"
	"encoding/json"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"gorm.io/gorm"
)

type ModelInvocationReservation struct {
	OrganizationID        string     `json:"organizationId"`
	InvocationID          string     `json:"invocationId"`
	MemberID              string     `json:"memberId"`
	ReservationID         string     `json:"reservationId"`
	DispatchFingerprint   string     `json:"dispatchFingerprint"`
	QuantityUnit          string     `json:"quantityUnit"`
	Quantity              int64      `json:"quantity"`
	MemberMonth           time.Time  `json:"memberMonth"`
	State                 string     `json:"state"`
	SettledAt             *time.Time `json:"settledAt,omitempty"`
	SettlementOperationID *string    `json:"settlementOperationId,omitempty"`
}

// InspectModelInvocationReservation reads the immutable original reservation
// and receipt. It has no reservation, recovery-scan or settlement side effects.
func (r *GormModelInvocationRepository) InspectModelInvocationReservation(ctx context.Context, org, invocationID string) (ModelInvocationReservation, error) {
	fact, err := r.readFact(ctx, org, invocationID)
	if err != nil {
		return ModelInvocationReservation{}, err
	}
	row, err := inspectModelPointReservation(r.db.WithContext(ctx), fact)
	if err != nil {
		return ModelInvocationReservation{}, err
	}
	return ModelInvocationReservation{
		OrganizationID: org, InvocationID: invocationID, MemberID: fact.MemberID, ReservationID: row.ReservationID,
		DispatchFingerprint: row.RequestFingerprint, QuantityUnit: row.QuantityUnit, Quantity: row.Quantity,
		MemberMonth: *row.MemberMonthStart, State: row.State, SettledAt: row.SettledAt, SettlementOperationID: row.SettlementOperationID,
	}, nil
}

func inspectModelPointReservation(tx *gorm.DB, fact aicapability.InvocationRecord) (organizationResourceReservationRow, error) {
	org, invocationID := fact.TenantID, fact.InvocationID
	fingerprint := modelPointFingerprint(fact)
	_, quantity, err := modelPointReserveTerms(fact)
	if err != nil {
		return organizationResourceReservationRow{}, orgresource.ErrInvalidOwnerProof
	}
	var operation organizationResourceOperationRow
	if err = tx.Where("organization_id = ? AND operation_id = ?", org, modelPointKey("reserve", invocationID)).Take(&operation).Error; err != nil {
		return organizationResourceReservationRow{}, err
	}
	var receipt modelPointReceipt
	if operation.State != "succeeded" || operation.OperationType != "model_point_reserve" || operation.RequestFingerprint != fingerprint || json.Unmarshal([]byte(operation.ImmutableResult), &receipt) != nil {
		return organizationResourceReservationRow{}, orgresource.ErrInvalidOwnerProof
	}
	var row organizationResourceReservationRow
	if err = tx.Where("organization_id = ? AND reservation_id = ?", org, receipt.ReservationID).Take(&row).Error; err != nil {
		return organizationResourceReservationRow{}, err
	}
	if !matchesModelPointReceipt(fact, fingerprint, quantity, receipt, row) {
		return organizationResourceReservationRow{}, orgresource.ErrInvalidOwnerProof
	}
	return row, nil
}

func (r *GormModelInvocationRepository) VerifyProviderRejectionReservation(ctx context.Context, fact aicapability.InvocationRecord) error {
	if aicapability.ValidateProviderRejection(fact) != nil {
		return orgresource.ErrInvalidOwnerProof
	}
	view, err := r.InspectModelInvocationReservation(ctx, fact.TenantID, fact.InvocationID)
	if err != nil {
		return err
	}
	p := fact.ProviderRejectionProof
	if view.MemberID != fact.MemberID || view.ReservationID != p.ReservationID || view.DispatchFingerprint != p.DispatchFingerprint || view.DispatchFingerprint != modelPointFingerprint(fact) ||
		view.Quantity != p.ReservedMicropoints || !view.MemberMonth.Equal(p.MemberMonth) || view.QuantityUnit != fact.OfficialTariff.UnitVersion || view.State != "reserved" && view.State != "reconciliation_required" && view.State != "committed" {
		return orgresource.ErrInvalidOwnerProof
	}
	return nil
}
