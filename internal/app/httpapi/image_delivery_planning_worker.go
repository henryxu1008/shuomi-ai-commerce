package httpapi

import (
	"context"
	"errors"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	imagetemporal "github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/temporal"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

type productImagePlanningQueue interface {
	Start(context.Context, imagetemporal.ProductImagePlanningJob) error
	Read(context.Context, imagetemporal.ProductImagePlanningJob) (imagetemporal.ProductImagePlanningState, error)
}

type imagePlanningWorkerJobKey struct{}

var errWorkerImagePlanningRetry = errors.New("product image planning is waiting for the original task")

func productImagePlanningJob(task aiworkbench.BusinessTask, intent aiworkbench.ImageTaskIntent) imagetemporal.ProductImagePlanningJob {
	return imagetemporal.ProductImagePlanningJob{
		OrganizationID: task.Scope.OrganizationID, ActorID: task.Scope.ActorID,
		TaskID: task.ID, IntentDigest: task.ExecutionRequestDigest, ExpiresUnix: intent.Autonomous.ExpiresUnix,
	}
}

func (r *autonomousImageRuntime) processWorkerImagePlanning(ctx context.Context, job imagetemporal.ProductImagePlanningJob) (imagetemporal.ProductImagePlanningState, error) {
	if !r.available() || r.authorizeDirectPlanning == nil || r.authorizePlanningWorker == nil {
		return imagetemporal.ProductImagePlanningBlocked, nil
	}
	scope := aiworkbench.Scope{OrganizationID: job.OrganizationID, ActorID: job.ActorID}
	task, err := r.app.imageTasks.store.ReadImageTask(ctx, scope, job.TaskID)
	if errors.Is(err, aiworkbench.ErrNotFound) || errors.Is(err, aiworkbench.ErrInvalid) {
		return imagetemporal.ProductImagePlanningBlocked, nil
	}
	if err != nil {
		return "", errWorkerImagePlanningRetry
	}
	intent, _, err := aiworkbench.DecodeImageTaskIntent(task.ExecutionRequest)
	if err != nil || intent.Autonomous == nil || !intent.Autonomous.UsesDirectSettlement() ||
		job != productImagePlanningJob(task, intent) || time.Now().Unix() >= job.ExpiresUnix {
		return imagetemporal.ProductImagePlanningBlocked, nil
	}
	ctx, cancel := context.WithDeadline(ctx, time.Unix(job.ExpiresUnix, 0))
	defer cancel()
	ctx = authidentity.WithAuthenticatedIdentity(ctx, authidentity.AuthenticatedIdentity{
		TenantID: scope.OrganizationID, EffectiveOrganizationID: scope.OrganizationID,
		UserID: scope.ActorID, EffectiveMemberID: intent.MemberID,
	})
	ctx = context.WithValue(ctx, imagePlanningWorkerJobKey{}, job)
	if err := r.checkPlanning(ctx, task, intent, false); err != nil {
		return imagePlanningWorkerFailure(err)
	}

	receipt, err := r.app.imageTasks.store.ReadImagePlanningReceipt(ctx, task)
	if errors.Is(err, aiworkbench.ErrNotFound) {
		modelErr := r.runPlanning(ctx, task, intent, false)
		receipt, err = r.app.imageTasks.store.ReadImagePlanningReceipt(ctx, task)
		if errors.Is(err, aiworkbench.ErrNotFound) {
			if fact, ok := r.imagePlanningInvocation(ctx, task, intent, aiworkbench.ImagePlanningInvocationID(task.ID)); ok && imagePlanningPointsRejected(fact) {
				return imagetemporal.ProductImagePlanningNoPoints, nil
			}
			if r.planningStopped(ctx, task, intent) {
				return imagetemporal.ProductImagePlanningBlocked, nil
			}
			if modelErr != nil {
				return imagePlanningWorkerFailure(modelErr)
			}
		}
	}
	if err != nil {
		return "", errWorkerImagePlanningRetry
	}
	plan, err := receipt.DecodePlan(*intent.Autonomous)
	if err != nil {
		return imagetemporal.ProductImagePlanningBlocked, nil
	}
	spent, err := r.imagePlanningCostForTask(ctx, task, intent, receipt)
	if err != nil {
		return "", errWorkerImagePlanningRetry
	}
	if err = intent.CheckAuthorizedSingleFill(plan); err != nil {
		return imagetemporal.ProductImagePlanningBlocked, nil
	}
	if len(plan.GenerationSlots()) == 0 {
		return imagetemporal.ProductImagePlanningHandedOff, nil
	}
	if err = r.checkPlanning(ctx, task, intent, false); err != nil {
		return imagePlanningWorkerFailure(err)
	}
	_, err = r.startMissingImages(ctx, task, intent, receipt, spent)
	if err != nil {
		return imagePlanningWorkerFailure(err)
	}
	return imagetemporal.ProductImagePlanningHandedOff, nil
}

func imagePlanningWorkerFailure(err error) (imagetemporal.ProductImagePlanningState, error) {
	switch {
	case errors.Is(err, asset.ErrDeliveryPointsInsufficient), errors.Is(err, imageagent.ErrAutonomousImagePointsInsufficient), pointsUnavailable(err):
		return imagetemporal.ProductImagePlanningNoPoints, nil
	case errors.Is(err, aicapability.ErrSharedPlatformSendPending):
		// The original workflow deadline also bounds this wait. The gate
		// could not claim a new invocation while the payer was busy.
		return "", errWorkerImagePlanningRetry
	case errors.Is(err, collection.ErrForbidden), errors.Is(err, asset.ErrSourceApprovalForbidden),
		errors.Is(err, imageagent.ErrCommandBlocked), errors.Is(err, imageagent.ErrRevisionConflict), errors.Is(err, governed.ErrNotDispatched):
		return imagetemporal.ProductImagePlanningBlocked, nil
	default:
		// Temporal retries transient reads, claims with lost acknowledgements,
		// and Image Run handoff on this same task. Invocation claims prevent a
		// second provider send, including when the first result is unknown.
		return "", errWorkerImagePlanningRetry
	}
}

func (r *autonomousImageRuntime) workerPlanningAttention(ctx context.Context, task aiworkbench.BusinessTask, intent aiworkbench.ImageTaskIntent) string {
	if r.planningWorkerQueue == nil {
		return "图片任务暂时无法继续，请稍后查看原任务。"
	}
	readCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	state, err := r.planningWorkerQueue.Read(readCtx, productImagePlanningJob(task, intent))
	if err != nil {
		return ""
	}
	switch state {
	case imagetemporal.ProductImagePlanningNoPoints:
		return imageDeliveryPointsMessage
	case imagetemporal.ProductImagePlanningBlocked:
		return "图片任务暂时无法继续，请核对商品资料、授权或图片渠道。"
	default:
		return ""
	}
}
