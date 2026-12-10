package aiworkbenchpersistence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
)

const imageTaskSourceKind = "PRODUCT_IMAGE_REQUEST"

type imageTaskActionRow struct {
	Base         taskActionRow   `gorm:"embedded"`
	ImagePayload json.RawMessage `gorm:"type:jsonb"`
}

func (imageTaskActionRow) TableName() string { return (taskActionRow{}).TableName() }

func decodeImageTask(row taskRow) (aiworkbench.BusinessTask, error) {
	scope := aiworkbench.Scope{OrganizationID: row.OrganizationID, ActorID: row.OwnerUserID}
	intent, canonical, err := aiworkbench.DecodeImageTaskIntent(row.ExecutionRequest)
	var configuration agent.ConfigurationSnapshotRef
	var contextRef agent.ContextSnapshotRef
	if err != nil || !validScope(scope) || !validKey(row.ID) || row.CreatedAt.IsZero() ||
		row.Kind != aiworkbench.ImageTaskKind || row.AgentID != agentconfig.ImageAgentID || row.AgentVersion != agentconfig.ImageAgentVersion ||
		row.ScheduledOccurrenceID != nil || row.ConversationID != "" || row.SourceMessageID != "" || row.ProposalID != "" || row.ProposalDigest != "" ||
		row.OperationID != intent.Input.Source.ItemID || row.ProductKey != intent.ProductKey || row.TargetPlatform != intent.Input.Source.TargetPlatform ||
		row.ExecutionRequestKey != intent.Key || row.ConfirmationFingerprint != digest(intent.Input) ||
		row.ExecutionRequestDigest != digest(json.RawMessage(canonical)) ||
		json.Unmarshal(row.ConfigurationSnapshotRef, &configuration) != nil || !configuration.Absent() ||
		json.Unmarshal(row.ContextSnapshotRef, &contextRef) != nil || !contextRef.Absent() {
		return aiworkbench.BusinessTask{}, aiworkbench.ErrUnavailable
	}
	return aiworkbench.BusinessTask{
		ID: row.ID, Scope: scope, Kind: row.Kind, Title: row.Title, GoalSummary: row.GoalSummary,
		OperationID: row.OperationID, ProductKey: row.ProductKey, TargetPlatform: row.TargetPlatform,
		AgentID: row.AgentID, AgentVersion: row.AgentVersion, ExecutionRequest: canonical,
		ExecutionRequestKey: row.ExecutionRequestKey, ExecutionRequestDigest: row.ExecutionRequestDigest,
		ConfirmationFingerprint: row.ConfirmationFingerprint, CreatedAt: row.CreatedAt.UTC(),
	}, nil
}

// CreateImageTask atomically records the authorized intent and its completed
// deterministic planning action. prepare may only read existing facts.
func (s *Store) CreateImageTask(ctx context.Context, scope aiworkbench.Scope, key, memberID string, input aiworkbench.ImageTaskInput,
	prepare func(context.Context) (aiworkbench.ImageTaskIntent, error)) (aiworkbench.BusinessTask, bool, error) {
	if s == nil || s.db == nil || ctx == nil || !validScope(scope) || !validKey(key) || !validName(memberID) ||
		!input.Valid() || prepare == nil {
		return aiworkbench.BusinessTask{}, false, aiworkbench.ErrInvalid
	}
	fingerprint := digest(input)
	prior, found, err := s.lookupTaskKey(s.db.WithContext(ctx), scope, key, fingerprint)
	if err != nil {
		return aiworkbench.BusinessTask{}, false, err
	}
	if found {
		return verifyImageTaskReplay(prior, memberID)
	}
	prepared, err := prepare(ctx)
	if err != nil {
		return aiworkbench.BusinessTask{}, false, err
	}
	if prepared.Key != key || prepared.MemberID != memberID || digest(prepared.Input) != fingerprint {
		return aiworkbench.BusinessTask{}, false, aiworkbench.ErrInvalid
	}
	raw, err := json.Marshal(prepared)
	if err != nil {
		return aiworkbench.BusinessTask{}, false, aiworkbench.ErrInvalid
	}
	_, canonical, err := aiworkbench.DecodeImageTaskIntent(raw)
	if err != nil {
		return aiworkbench.BusinessTask{}, false, err
	}
	var task aiworkbench.BusinessTask
	var replay bool
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.lockTaskKey(tx, scope, key); err != nil {
			return err
		}
		prior, found, err := s.lookupTaskKey(tx, scope, key, fingerprint)
		if err != nil {
			return err
		}
		if found {
			task, replay, err = verifyImageTaskReplay(prior, memberID)
			return err
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		title, goal := "整理商品图片", fmt.Sprintf("整理 %d 张已有图片", input.Count)
		if prepared.Autonomous != nil {
			title, goal = "准备商品图片", fmt.Sprintf("准备 %d 张商品图片", input.Count)
		}
		row := taskRow{ID: uuid.NewString(), OrganizationID: scope.OrganizationID, OwnerUserID: scope.ActorID,
			SourceKind: imageTaskSourceKind, ConfirmationFingerprint: fingerprint, Kind: aiworkbench.ImageTaskKind,
			Title: title, GoalSummary: goal, OperationID: input.Source.ItemID,
			ProductKey: prepared.ProductKey, TargetPlatform: input.Source.TargetPlatform, AgentID: agentconfig.ImageAgentID,
			AgentVersion: agentconfig.ImageAgentVersion, ExecutionRequestKey: key, ConfigurationSnapshotRef: json.RawMessage("{}"),
			ContextSnapshotRef: json.RawMessage("{}"), ExecutionRequestDigest: digest(json.RawMessage(canonical)),
			ExecutionRequest: canonical, CreatedAt: now}
		task, err = decodeImageTask(row)
		if err != nil {
			return err
		}
		startPayload, err := json.Marshal(struct {
			Version      string `json:"version"`
			IntentDigest string `json:"intentDigest"`
		}{prepared.Version, row.ExecutionRequestDigest})
		if err != nil {
			return err
		}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		return tx.Create(&imageTaskActionRow{Base: taskActionRow{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID,
			IdempotencyKey: key, TaskID: row.ID, Action: string(aiworkbench.TaskActionStart),
			RequestFingerprint: fingerprint, State: string(aiworkbench.TaskActionComplete), CreatedAt: now, FinishedAt: &now},
			ImagePayload: startPayload}).Error
	})
	if err != nil {
		if errors.Is(err, aiworkbench.ErrInvalid) || errors.Is(err, aiworkbench.ErrNotFound) || errors.Is(err, aiworkbench.ErrIdempotencyConflict) {
			return aiworkbench.BusinessTask{}, false, err
		}
		return aiworkbench.BusinessTask{}, false, unavailable(err)
	}
	return task, replay, nil
}

func verifyImageTaskReplay(prior aiworkbench.BusinessTask, memberID string) (aiworkbench.BusinessTask, bool, error) {
	if prior.Kind != aiworkbench.ImageTaskKind {
		return aiworkbench.BusinessTask{}, false, aiworkbench.ErrIdempotencyConflict
	}
	intent, _, err := aiworkbench.DecodeImageTaskIntent(prior.ExecutionRequest)
	if err != nil {
		return aiworkbench.BusinessTask{}, false, aiworkbench.ErrUnavailable
	}
	if intent.MemberID != memberID {
		return aiworkbench.BusinessTask{}, false, aiworkbench.ErrNotFound
	}
	return prior, true, nil
}

type imageReviewPayload struct {
	Version        string   `json:"version"`
	IntentDigest   string   `json:"intentDigest"`
	FileActionID   string   `json:"fileActionId"`
	PreviewDigests []string `json:"previewDigests"`
}

type ImageTaskReview struct {
	Action         aiworkbench.TaskActionReceipt
	FileActionID   string
	PreviewDigests []string
}

// ConfirmImageTaskSelection returns the same confirmed selection when a caller
// continues a review. The file action has a fixed identity scoped to the task.
func (s *Store) ConfirmImageTaskSelection(ctx context.Context, scope aiworkbench.Scope, taskID, memberID string, previews []string) (ImageTaskReview, error) {
	task, err := s.ReadTask(ctx, scope, taskID)
	if err != nil {
		return ImageTaskReview{}, err
	}
	if task.Kind != aiworkbench.ImageTaskKind {
		return ImageTaskReview{}, aiworkbench.ErrNotFound
	}
	intent, _, err := aiworkbench.DecodeImageTaskIntent(task.ExecutionRequest)
	if err != nil {
		return ImageTaskReview{}, err
	}
	if intent.MemberID != memberID {
		return ImageTaskReview{}, aiworkbench.ErrNotFound
	}
	if previews != nil && !validReviewDigests(previews, len(intent.Plan.Slots)) {
		return ImageTaskReview{}, aiworkbench.ErrInvalid
	}

	key := uuid.NewSHA1(uuid.MustParse(task.ID), []byte("workbench-image-review-v1")).String()
	var result ImageTaskReview
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		token := "ai-workbench-task-action:" + scope.OrganizationID + "\x1f" + scope.ActorID + "\x1f" + key
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", token).Error; err != nil {
			return err
		}
		var row imageTaskActionRow
		err := tx.Where("organization_id = ? AND actor_id = ? AND idempotency_key = ?", scope.OrganizationID, scope.ActorID, key).Take(&row).Error
		if err == nil {
			payload, err := readImageReviewPayload(row, task, len(intent.Plan.Slots))
			if err != nil {
				return err
			}
			if previews != nil && digest(payload.PreviewDigests) != digest(previews) {
				return aiworkbench.ErrIdempotencyConflict
			}
			receipt, err := actionReceipt(row.Base)
			result = ImageTaskReview{Action: receipt, FileActionID: payload.FileActionID, PreviewDigests: payload.PreviewDigests}
			return err
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if previews == nil {
			return aiworkbench.ErrNotFound
		}
		fileID, err := uuid.NewRandom()
		if err != nil {
			return err
		}
		payload := imageReviewPayload{Version: aiworkbench.ImageTaskIntentVersion,
			IntentDigest: task.ExecutionRequestDigest, FileActionID: fileID.String(), PreviewDigests: previews}
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		row = imageTaskActionRow{Base: taskActionRow{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, IdempotencyKey: key,
			TaskID: task.ID, Action: string(aiworkbench.TaskActionReview), RequestFingerprint: digest(payload),
			State: string(aiworkbench.TaskActionClaimed), CreatedAt: time.Now().UTC().Truncate(time.Microsecond)}, ImagePayload: raw}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		receipt, err := actionReceipt(row.Base)
		result = ImageTaskReview{Action: receipt, FileActionID: payload.FileActionID, PreviewDigests: payload.PreviewDigests}
		return err
	})
	return result, err
}

func readImageReviewPayload(row imageTaskActionRow, task aiworkbench.BusinessTask, count int) (imageReviewPayload, error) {
	var payload imageReviewPayload
	if row.Base.TaskID != task.ID || row.Base.Action != string(aiworkbench.TaskActionReview) ||
		json.Unmarshal(row.ImagePayload, &payload) != nil || payload.Version != aiworkbench.ImageTaskIntentVersion ||
		!validKey(payload.FileActionID) || payload.FileActionID == task.ID || payload.IntentDigest != task.ExecutionRequestDigest || row.Base.RequestFingerprint != digest(payload) ||
		!validReviewDigests(payload.PreviewDigests, count) {
		return imageReviewPayload{}, aiworkbench.ErrUnavailable
	}
	return payload, nil
}

func validReviewDigests(previews []string, count int) bool {
	if len(previews) == 0 || len(previews) != count {
		return false
	}
	for _, value := range previews {
		if !validDigest(value) || value != strings.ToLower(value) {
			return false
		}
	}
	return true
}
