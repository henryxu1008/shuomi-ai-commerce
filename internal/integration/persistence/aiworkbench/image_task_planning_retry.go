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

func (s *Store) ReadPublicImagePlanningRetryGrant(ctx context.Context, task aiworkbench.BusinessTask) (aiworkbench.PublicImagePlanningRetryGrant, error) {
	var grant aiworkbench.PublicImagePlanningRetryGrant
	intent, _, err := aiworkbench.DecodeImageTaskIntent(task.ExecutionRequest)
	if err != nil || task.Kind != aiworkbench.ImageTaskKind || !validKey(task.ID) || !validScope(task.Scope) ||
		intent.Autonomous == nil || !intent.Autonomous.AllowsPublicPlanningRetry() {
		return grant, aiworkbench.ErrInvalid
	}
	var row imageTaskActionRow
	err = s.db.WithContext(ctx).Where("organization_id = ? AND actor_id = ? AND idempotency_key = ? AND task_id = ?",
		task.Scope.OrganizationID, task.Scope.ActorID, imagePlanningRetryGrantID(task.ID), task.ID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return grant, aiworkbench.ErrNotFound
	}
	if err != nil {
		return grant, unavailable(err)
	}
	if row.Base.Action != string(aiworkbench.TaskActionStart) || row.Base.State != string(aiworkbench.TaskActionComplete) ||
		json.Unmarshal(row.ImagePayload, &grant) != nil || !grant.ValidFor(task, intent) || row.Base.RequestFingerprint != digest(grant) ||
		row.Base.CreatedAt.Unix() != grant.GrantedUnix || row.Base.FinishedAt == nil {
		return aiworkbench.PublicImagePlanningRetryGrant{}, aiworkbench.ErrUnavailable
	}
	return grant, nil
}

// AuthorizePublicImagePlanningRetry is called only by the explicit original
// task action. Concurrent repeats read the same grant and expiry.
func (s *Store) AuthorizePublicImagePlanningRetry(ctx context.Context, task aiworkbench.BusinessTask, rejectionHash string) (aiworkbench.PublicImagePlanningRetryGrant, error) {
	var empty aiworkbench.PublicImagePlanningRetryGrant
	stored, err := s.ReadTask(ctx, task.Scope, task.ID)
	if err != nil {
		return empty, err
	}
	intent, _, err := aiworkbench.DecodeImageTaskIntent(stored.ExecutionRequest)
	if err != nil || stored.Kind != aiworkbench.ImageTaskKind || stored.ExecutionRequestDigest != task.ExecutionRequestDigest ||
		intent.Autonomous == nil || !intent.Autonomous.AllowsPublicPlanningRetry() {
		return empty, aiworkbench.ErrInvalid
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	grant := aiworkbench.NewPublicImagePlanningRetryGrant(stored, intent, rejectionHash, now)
	if !grant.ValidFor(stored, intent) {
		return empty, aiworkbench.ErrInvalid
	}
	raw, err := json.Marshal(grant)
	if err != nil {
		return empty, aiworkbench.ErrInvalid
	}
	row := imageTaskActionRow{Base: taskActionRow{OrganizationID: task.Scope.OrganizationID, ActorID: task.Scope.ActorID,
		IdempotencyKey: imagePlanningRetryGrantID(task.ID), TaskID: task.ID, Action: string(aiworkbench.TaskActionStart),
		RequestFingerprint: digest(grant), State: string(aiworkbench.TaskActionComplete), CreatedAt: now, FinishedAt: &now},
		ImagePayload: raw}
	if err := s.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		return empty, unavailable(err)
	}
	saved, err := s.ReadPublicImagePlanningRetryGrant(ctx, stored)
	if err != nil {
		return empty, err
	}
	if saved.RejectionHash != rejectionHash {
		return empty, aiworkbench.ErrIdempotencyConflict
	}
	return saved, nil
}

func imagePlanningRetryGrantID(taskID string) string {
	return uuid.NewSHA1(uuid.MustParse(taskID), []byte("product-image-public-retry-grant-v1")).String()
}
