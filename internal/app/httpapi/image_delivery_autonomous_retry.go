package httpapi

import (
	"context"
	"errors"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
)

func (r *autonomousImageRuntime) publicPlanningRetryGrant(ctx context.Context, task aiworkbench.BusinessTask, original aicapability.InvocationRecord) (aiworkbench.PublicImagePlanningRetryGrant, error) {
	grant, err := r.app.imageTasks.store.ReadPublicImagePlanningRetryGrant(ctx, task)
	if err != nil {
		return grant, err
	}
	if original.ProviderRejectionProof == nil || original.ProviderRejectionProof.Digest != grant.RejectionHash {
		return aiworkbench.PublicImagePlanningRetryGrant{}, aiworkbench.ErrUnavailable
	}
	return grant, nil
}

func (r *autonomousImageRuntime) readPublicPlanningRetryIntent(ctx context.Context, task aiworkbench.BusinessTask, intent aiworkbench.ImageTaskIntent) aiworkbench.ImageTaskIntent {
	grant, err := r.app.imageTasks.store.ReadPublicImagePlanningRetryGrant(ctx, task)
	if err != nil {
		return intent
	}
	return imageIntentWithRetryExpiry(intent, grant.ExpiresUnix)
}

func imageIntentWithRetryExpiry(intent aiworkbench.ImageTaskIntent, expiry int64) aiworkbench.ImageTaskIntent {
	execution := *intent.Autonomous
	execution.ExpiresUnix = expiry
	intent.Autonomous = &execution
	return intent
}

func (r *autonomousImageRuntime) authorizePublicPlanningRetryIntent(ctx context.Context, task aiworkbench.BusinessTask, intent aiworkbench.ImageTaskIntent) (aiworkbench.ImageTaskIntent, error) {
	first, err := r.confirmPlanningRelease(ctx, task, intent)
	if err != nil {
		return intent, err
	}
	grant, err := r.publicPlanningRetryGrant(ctx, task, first)
	if errors.Is(err, aiworkbench.ErrNotFound) {
		now := time.Now()
		proposed := aiworkbench.NewPublicImagePlanningRetryGrant(task, intent, first.ProviderRejectionProof.Digest, now)
		if err = r.checkPlanning(ctx, task, imageIntentWithRetryExpiry(intent, proposed.ExpiresUnix), true); err != nil {
			return intent, err
		}
		route, err := r.modelRoute(ctx, task.Scope.OrganizationID)
		if err != nil {
			return intent, err
		}
		digest, err := route.Profile.Digest()
		if err != nil || digest != intent.Autonomous.ProfileDigest || !route.Profile.GRSaiPublicProductImageProfile() {
			return intent, aiworkbench.ErrUnavailable
		}
		grant, err = r.app.imageTasks.store.AuthorizePublicImagePlanningRetry(ctx, task, first.ProviderRejectionProof.Digest)
	}
	if err != nil {
		return intent, err
	}
	if time.Now().Unix() >= grant.ExpiresUnix {
		return intent, aiworkbench.ErrUnavailable
	}
	return imageIntentWithRetryExpiry(intent, grant.ExpiresUnix), nil
}
