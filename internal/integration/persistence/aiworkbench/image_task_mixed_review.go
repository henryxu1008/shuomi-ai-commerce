package aiworkbenchpersistence

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const mixedImageReviewVersion = "workbench-autonomous-image-review-v1"

type MixedImageReview struct {
	ActionKey    string                      `json:"-"`
	State        aiworkbench.TaskActionState `json:"-"`
	Stale        bool                        `json:"-"`
	Revision     int64                       `json:"-"`
	FileActionID string                      `json:"fileActionId"`
	Partial      bool                        `json:"partial,omitempty"`
	Version      string                      `json:"version"`
	IntentDigest string                      `json:"intentDigest"`
	Selection    asset.DeliverySelection     `json:"selection"`
	Files        []asset.DeliveryFile        `json:"files"`
	Approval     *asset.ImageSetCommand      `json:"approval,omitempty"`
}

func mixedImageReviewID(taskID string) string {
	return uuid.NewSHA1(uuid.MustParse(taskID), []byte("autonomous-image-review-v1")).String()
}

func validMixedImageReview(task aiworkbench.BusinessTask, intent aiworkbench.ImageTaskIntent, review MixedImageReview) bool {
	if review.Version != mixedImageReviewVersion || review.IntentDigest != task.ExecutionRequestDigest || intent.Autonomous == nil ||
		review.Selection.Source != intent.Input.Source || review.Selection.Spec != asset.ImageDeliveryBatchSpec ||
		len(review.Files) != len(review.Selection.Slots) || len(review.Files) < 1 || len(review.Files) > intent.Input.Count ||
		review.Partial != (len(review.Files) < intent.Input.Count) || !validKey(review.FileActionID) || review.FileActionID == task.ID {
		return false
	}
	generated, existing := 0, 0
	for i, f := range review.Files {
		if !validDigest(f.InputSHA256) || !validDigest(f.OutputSHA256) || !validDigest(f.PreviewDigest) || f.Bytes <= 0 {
			return false
		}
		slot := review.Selection.Slots[i]
		if slot.Material.Candidate != nil {
			generated++
		}
		if slot.Material.ExistingTaskID != "" {
			fill := intent.Autonomous.ExistingFill
			if fill == nil || slot.Material.ExistingTaskID != task.ID || f.InputSHA256 != fill.Media.Hash ||
				slot.Edit.Operation != asset.DeliveryDirect || review.Partial || intent.Autonomous.Goals[i].ID != fill.GoalID {
				return false
			}
			existing++
		}
	}
	if intent.Autonomous.ExistingFill != nil && (generated != 0 || existing > 1) {
		return false
	}
	if generated == 0 {
		return review.Approval == nil
	}
	return review.Approval != nil && validKey(review.Approval.ActionID) &&
		review.Approval.ActionID != review.FileActionID && review.Approval.ActionID != task.ID &&
		review.Approval.Source == review.Selection.Source && validDigest(review.Approval.SelectionDigest)
}

// LastReviewedOriginalImageTask locates the last reviewed task with the same
// input and style. Product Asset still decides whether its file is ready and
// whether the authorized originals are the same bytes.
func (s *Store) LastReviewedOriginalImageTask(ctx context.Context, scope aiworkbench.Scope, wanted aiworkbench.ImageTaskIntent) (aiworkbench.BusinessTask, error) {
	if s == nil || s.db == nil || ctx == nil || !validScope(scope) || !wanted.Input.Valid() || wanted.Input.Consent == nil {
		return aiworkbench.BusinessTask{}, aiworkbench.ErrInvalid
	}
	source, err := json.Marshal(wanted.Input.Source)
	if err != nil {
		return aiworkbench.BusinessTask{}, aiworkbench.ErrInvalid
	}
	style, err := json.Marshal(wanted.Style)
	if err != nil {
		return aiworkbench.BusinessTask{}, aiworkbench.ErrInvalid
	}
	var row taskRow
	err = s.db.WithContext(ctx).
		Where("organization_id = ? AND owner_user_id = ? AND operation_id = ? AND product_key = ? AND source_kind = ?",
			scope.OrganizationID, scope.ActorID, wanted.Input.Source.ItemID, wanted.ProductKey, imageTaskSourceKind).
		Where("execution_request->>'version' IN ? AND execution_request->>'memberId' = ?",
			[]string{aiworkbench.AutonomousImageTaskIntentVersion, aiworkbench.PurposeBoundImageTaskIntentVersion}, wanted.MemberID).
		Where("execution_request#>'{input,source}' = CAST(? AS jsonb) AND execution_request#>>'{input,count}' = ?",
			string(source), strconv.Itoa(wanted.Input.Count)).
		Where("coalesce(execution_request->'style', 'null'::jsonb) = CAST(? AS jsonb) AND coalesce(execution_request#>>'{input,consent,brief}', '') = ?",
			string(style), wanted.Input.Consent.Brief).
		Where(`EXISTS (SELECT 1 FROM ai_workbench.task_action_receipts AS review
			WHERE review.organization_id = business_tasks.organization_id AND review.actor_id = business_tasks.owner_user_id
			AND review.task_id = business_tasks.id AND review.action = ? AND review.image_payload->>'version' = ?
			AND review.state <> ? AND review.image_payload->'approval' IS NULL
			AND coalesce(review.image_payload->>'partial', 'false') = 'false')`,
			aiworkbench.TaskActionReview, mixedImageReviewVersion, aiworkbench.TaskActionFailed).
		Order("created_at DESC, id DESC").Take(&row).Error
	if err != nil {
		return aiworkbench.BusinessTask{}, missing(err)
	}
	return decodeImageTask(row)
}

func (s *Store) ReadMixedImageReview(ctx context.Context, task aiworkbench.BusinessTask) (MixedImageReview, error) {
	return s.ReadMixedImageReviewBefore(ctx, task, 0)
}

// ReadMixedImageReviewBefore recovers an earlier confirmation when its fixed
// file key won a race with a newer review of changed previews.
func (s *Store) ReadMixedImageReviewBefore(ctx context.Context, task aiworkbench.BusinessTask, before int64) (MixedImageReview, error) {
	var review MixedImageReview
	intent, _, err := aiworkbench.DecodeImageTaskIntent(task.ExecutionRequest)
	if err != nil || task.Kind != aiworkbench.ImageTaskKind || intent.Autonomous == nil || !validKey(task.ID) || !validScope(task.Scope) {
		return review, aiworkbench.ErrInvalid
	}
	var row imageTaskActionRow
	query := s.db.WithContext(ctx).Where("organization_id = ? AND actor_id = ? AND task_id = ? AND action = ? AND image_payload->>'version' = ?",
		task.Scope.OrganizationID, task.Scope.ActorID, task.ID, aiworkbench.TaskActionReview, mixedImageReviewVersion)
	if before > 0 {
		query = query.Where("expected_revision < ?", before)
	}
	err = query.Order("expected_revision DESC").Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return review, aiworkbench.ErrNotFound
	}
	if err != nil {
		return review, unavailable(err)
	}
	if row.Base.Action != string(aiworkbench.TaskActionReview) ||
		json.Unmarshal(row.ImagePayload, &review) != nil || !validMixedImageReview(task, intent, review) || row.Base.RequestFingerprint != digest(review) {
		return MixedImageReview{}, aiworkbench.ErrUnavailable
	}
	review.ActionKey, review.Revision = row.Base.IdempotencyKey, row.Base.ExpectedRevision
	review.State = aiworkbench.TaskActionState(row.Base.State)
	review.Stale = review.State == aiworkbench.TaskActionFailed && row.Base.ErrorCode != nil && *row.Base.ErrorCode == "REVISION_MISMATCH"
	return review, nil
}

func (s *Store) BindMixedImageReview(ctx context.Context, task aiworkbench.BusinessTask, review MixedImageReview) (MixedImageReview, error) {
	stored, err := s.ReadTask(ctx, task.Scope, task.ID)
	if err != nil {
		return MixedImageReview{}, err
	}
	intent, _, err := aiworkbench.DecodeImageTaskIntent(stored.ExecutionRequest)
	review.Version, review.IntentDigest = mixedImageReviewVersion, task.ExecutionRequestDigest
	actionKey, revision := mixedImageReviewID(task.ID), int64(1)
	if review.ActionKey != "" {
		previous, err := s.ReadMixedImageReview(ctx, stored)
		if err != nil || previous.ActionKey != review.ActionKey || !previous.Stale || previous.FileActionID != review.FileActionID {
			return MixedImageReview{}, aiworkbench.ErrIdempotencyConflict
		}
		actionKey = uuid.NewSHA1(uuid.MustParse(previous.ActionKey), []byte("renew-reviewed-image-previews")).String()
		revision = previous.Revision + 1
	}
	if err != nil || stored.Kind != aiworkbench.ImageTaskKind || stored.ExecutionRequestDigest != task.ExecutionRequestDigest || !validMixedImageReview(stored, intent, review) {
		return MixedImageReview{}, aiworkbench.ErrInvalid
	}
	raw, err := json.Marshal(review)
	if err != nil || len(raw) > 22<<10 {
		return MixedImageReview{}, aiworkbench.ErrInvalid
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	row := imageTaskActionRow{Base: taskActionRow{OrganizationID: task.Scope.OrganizationID, ActorID: task.Scope.ActorID,
		IdempotencyKey: actionKey, TaskID: task.ID, Action: string(aiworkbench.TaskActionReview), ExpectedRevision: revision,
		RequestFingerprint: digest(review), State: string(aiworkbench.TaskActionClaimed), CreatedAt: now}, ImagePayload: raw}
	if err := s.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		return MixedImageReview{}, unavailable(err)
	}
	got, err := s.ReadMixedImageReview(ctx, stored)
	if err != nil {
		return MixedImageReview{}, err
	}
	if !reflect.DeepEqual(got.Selection, review.Selection) || !reflect.DeepEqual(got.Files, review.Files) || got.Partial != review.Partial {
		return MixedImageReview{}, aiworkbench.ErrIdempotencyConflict
	}
	return got, nil
}
