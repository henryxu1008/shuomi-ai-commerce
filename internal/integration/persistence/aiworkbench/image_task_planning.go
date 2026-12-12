package aiworkbenchpersistence

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (s *Store) ReadImagePlanningReceipt(ctx context.Context, task aiworkbench.BusinessTask) (aiworkbench.ImagePlanningReceipt, error) {
	var receipt aiworkbench.ImagePlanningReceipt
	intent, _, err := aiworkbench.DecodeImageTaskIntent(task.ExecutionRequest)
	if err != nil || task.Kind != aiworkbench.ImageTaskKind || intent.Autonomous == nil || !validKey(task.ID) || !validScope(task.Scope) {
		return receipt, aiworkbench.ErrInvalid
	}
	var row imageTaskActionRow
	err = s.db.WithContext(ctx).Where("organization_id = ? AND actor_id = ? AND idempotency_key = ? AND task_id = ?",
		task.Scope.OrganizationID, task.Scope.ActorID, imagePlanningActionID(task.ID), task.ID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return receipt, aiworkbench.ErrNotFound
	}
	if err != nil {
		return receipt, unavailable(err)
	}
	if row.Base.Action != string(aiworkbench.TaskActionStart) || row.Base.State != string(aiworkbench.TaskActionComplete) ||
		json.Unmarshal(row.ImagePayload, &receipt) != nil || !receipt.ValidFor(task, intent) || row.Base.RequestFingerprint != digest(receipt) {
		return aiworkbench.ImagePlanningReceipt{}, aiworkbench.ErrUnavailable
	}
	return receipt, nil
}

// BindImagePlanningReceipt is called by the existing executor while validating
// the model result. This immutable proposal alone cannot authorize generation.
// The application must also verify the original invocation and settlement.
func (s *Store) BindImagePlanningReceipt(ctx context.Context, task aiworkbench.BusinessTask, receipt aiworkbench.ImagePlanningReceipt) error {
	stored, err := s.ReadTask(ctx, task.Scope, task.ID)
	if err != nil {
		return err
	}
	intent, _, err := aiworkbench.DecodeImageTaskIntent(stored.ExecutionRequest)
	if err != nil || stored.Kind != aiworkbench.ImageTaskKind || stored.ExecutionRequestDigest != task.ExecutionRequestDigest {
		return aiworkbench.ErrInvalid
	}
	if err := receipt.ValidateFor(stored, intent); err != nil {
		return err
	}
	raw, err := json.Marshal(receipt)
	if err != nil || len(raw) > 22<<10 {
		return aiworkbench.ErrInvalid
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	row := imageTaskActionRow{Base: taskActionRow{OrganizationID: task.Scope.OrganizationID, ActorID: task.Scope.ActorID,
		IdempotencyKey: imagePlanningActionID(task.ID), TaskID: task.ID, Action: string(aiworkbench.TaskActionStart),
		RequestFingerprint: digest(receipt), State: string(aiworkbench.TaskActionComplete), CreatedAt: now, FinishedAt: &now},
		ImagePayload: raw}
	if err := s.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		return unavailable(err)
	}
	got, err := s.ReadImagePlanningReceipt(ctx, stored)
	if err != nil {
		return err
	}
	if digest(got) != digest(receipt) {
		return aiworkbench.ErrIdempotencyConflict
	}
	return nil
}

func imagePlanningActionID(taskID string) string {
	return uuid.NewSHA1(uuid.MustParse(taskID), []byte("product-image-planning-validated-result-v1")).String()
}
