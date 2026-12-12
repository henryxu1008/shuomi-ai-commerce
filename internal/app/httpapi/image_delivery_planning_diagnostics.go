package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/sirupsen/logrus"
)

func logImagePlanningReceiptFailure(ctx context.Context, logger *logrus.Entry, taskID, invocationID string, err error) {
	var planErr *imageagent.ImagePlanValidationError
	switch {
	case errors.As(err, &planErr):
		field, reason, slot := planErr.Diagnostic()
		logImagePlanningDiagnostic(ctx, logger, taskID, invocationID, "plan_validation", field, reason, slot)
	case errors.Is(err, imageagent.ErrValidation):
		logImagePlanningDiagnostic(ctx, logger, taskID, invocationID, "plan_validation", "output", "invalid_plan", 0)
	case errors.Is(err, aiworkbench.ErrInvalid):
		logImagePlanningDiagnostic(ctx, logger, taskID, invocationID, "receipt_validation", "", "invalid_receipt", 0)
	case errors.Is(err, aiworkbench.ErrIdempotencyConflict):
		logImagePlanningDiagnostic(ctx, logger, taskID, invocationID, "receipt_store", "", "receipt_conflict", 0)
	default:
		logImagePlanningDiagnostic(ctx, logger, taskID, invocationID, "receipt_store", "", "store_error", 0)
	}
}

func logImagePlanningDiagnostic(ctx context.Context, logger *logrus.Entry, taskID, invocationID, stage, field, reason string, slot int) {
	if logger == nil {
		return
	}
	// Use the same invocation hash as the provider executor for correlation.
	taskHash := sha256.Sum256([]byte(taskID))
	invocationHash := sha256.Sum256([]byte(invocationID))
	fields := logrus.Fields{"task_id_hash": hex.EncodeToString(taskHash[:]), "invocation_id_hash": hex.EncodeToString(invocationHash[:]),
		"stage": stage, "reason": reason}
	if field != "" {
		fields["field"] = field
	}
	if slot != 0 {
		fields["slot"] = slot
	}
	logger.WithContext(ctx).WithFields(fields).Warn("product_image_planning_diagnostic")
}
