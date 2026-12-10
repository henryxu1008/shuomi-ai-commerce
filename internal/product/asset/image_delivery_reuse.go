package asset

import "context"

// DeliveryReuseSource describes the evidence the user accepts for a generic
// file delivery. It does not imply that any image fits a new style or purpose.
type DeliveryReuseSource string

const (
	DeliveryReuseOriginals DeliveryReuseSource = "originals"
	DeliveryReuseApproved  DeliveryReuseSource = "approved"
)

type DeliveryReusePlan struct {
	Requested int            `json:"requested"`
	Slots     []DeliverySlot `json:"slots"`
}

type reusableDeliveryMaterials interface {
	ReadReusableDeliveryMaterials(context.Context, SourceSelection, DeliveryReuseSource) ([]DeliveryMaterial, error)
}

// PlanReuse selects existing images in the authoritative order, without
// fetching their contents, writing business state, or calling a model.
func (s *ImageDeliveryService) PlanReuse(ctx context.Context, input SourceSelectionRequest, basis DeliveryReuseSource, count int) (DeliveryReusePlan, error) {
	if count < 1 || count > ImageDeliveryBatchMaxFiles || basis != DeliveryReuseOriginals && basis != DeliveryReuseApproved {
		return DeliveryReusePlan{}, ErrDeliveryInput
	}
	if !s.BatchEnabled {
		return DeliveryReusePlan{}, ErrDeliveryBatchDisabled
	}
	materials, ok := s.Materials.(reusableDeliveryMaterials)
	if !ok {
		return DeliveryReusePlan{}, ErrRepositoryUnavailable
	}
	source, err := s.Materials.ReadDeliverySource(ctx, input)
	if err != nil {
		return DeliveryReusePlan{}, err
	}
	if err := s.Materials.VerifyDeliveryControl(ctx, source, DeliverySelection{Source: input, Spec: ImageDeliveryBatchSpec}); err != nil {
		return DeliveryReusePlan{}, err
	}
	eligible, err := materials.ReadReusableDeliveryMaterials(ctx, source, basis)
	if err != nil {
		return DeliveryReusePlan{}, err
	}
	plan := DeliveryReusePlan{Requested: count, Slots: make([]DeliverySlot, 0, min(count, len(eligible)))}
	seen := make(map[DeliveryMaterial]struct{}, cap(plan.Slots))
	for _, material := range eligible {
		if !material.valid() || material.Candidate != nil || (material.SourceID != "") != (basis == DeliveryReuseOriginals) {
			return DeliveryReusePlan{}, ErrSourceApprovalForbidden
		}
		if _, duplicate := seen[material]; duplicate {
			continue
		}
		seen[material] = struct{}{}
		plan.Slots = append(plan.Slots, DeliverySlot{Material: material, Edit: DeliveryEdit{Operation: DeliveryPad}})
		if len(plan.Slots) == count {
			break
		}
	}
	return plan, nil
}
