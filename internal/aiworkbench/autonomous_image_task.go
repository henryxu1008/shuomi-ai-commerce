package aiworkbench

import (
	"crypto/sha256"
	"encoding/hex"
	"reflect"
	"slices"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
)

const AutonomousImageTaskIntentVersion = "workbench-autonomous-product-image-v1"
const ImagePlanningReceiptVersion = "workbench-product-image-plan-v1"

// Consent is supplied by the user on the original task start. Paid vision
// and image generation draw from this single amount expressed in AI micropoints.
type AutonomousImageConsent struct {
	MaximumMicropoints int64  `json:"maximumMicropoints,string"`
	Brief              string `json:"brief,omitempty"`
}

func (c AutonomousImageConsent) Valid() bool {
	return c.MaximumMicropoints > 0 && agentconfig.ValidSetText(c.Brief, agentconfig.MaxSetBriefBytes)
}

type AutonomousImageExecution struct {
	ExistingFill          *imageagent.ProductImageExistingFill `json:"existingFill,omitempty"`
	GenerationKey         string                               `json:"generationKey"`
	Goals                 []imageagent.ProductImageGoal        `json:"goals"`
	PlanningOutputVersion string                               `json:"planningOutputVersion,omitempty"`
	ProfileDigest         string                               `json:"profileDigest"`
	ModeRevision          string                               `json:"modeRevision"`
	Route                 imageagent.ImageRouteSelection       `json:"route"`
	ExpiresUnix           int64                                `json:"expiresUnix"`
}

func (a AutonomousImageExecution) valid(count int) bool {
	_, modeErr := agentconfig.ParseModeRevision(a.ModeRevision)
	basis := imageagent.ProductImagePlanningBasis{Goals: a.Goals, Originals: []imageagent.PlanningOriginal{{ID: "validate-goals"}}}
	if len(a.Goals) != count || !basis.Valid() || modeErr != nil ||
		!agentconfig.ImageDigest(a.ProfileDigest) || a.ExpiresUnix <= 0 {
		return false
	}
	if a.ExistingFill != nil {
		return a.PlanningOutputVersion == imageagent.ProductImageObservationPlanVersion &&
			a.GenerationKey == "" && a.Route == (imageagent.ImageRouteSelection{}) && a.ExistingFill.ValidFor(a.Goals)
	}
	return agentconfig.UUID(a.GenerationKey) && a.Route.Valid() &&
		(a.PlanningOutputVersion == "" || a.PlanningOutputVersion == imageagent.ProductImageEvidencePlanVersion ||
			a.PlanningOutputVersion == imageagent.ProductImageObservationPlanVersion)
}

// ExpectedPlanningOutputVersion interprets an older intent using its original schema.
func (a AutonomousImageExecution) ExpectedPlanningOutputVersion() string {
	if a.PlanningOutputVersion == "" {
		return aicapability.ProductImagePlanningSchemaVersion
	}
	return a.PlanningOutputVersion
}

type ImagePlanningReceipt struct {
	InvocationID        string                               `json:"invocationId,omitempty"`
	SourceContentSHA256 []string                             `json:"sourceContentSha256"`
	Version             string                               `json:"version"`
	InputHash           string                               `json:"inputHash"`
	IntentHash          string                               `json:"intentHash"`
	Basis               imageagent.ProductImagePlanningBasis `json:"basis"`
	Output              string                               `json:"output"`
}

func (r ImagePlanningReceipt) OutputDigest() string {
	digest := sha256.Sum256([]byte(r.Output))
	return hex.EncodeToString(digest[:])
}

func (r ImagePlanningReceipt) ValidFor(task BusinessTask, intent ImageTaskIntent) bool {
	if r.Version != ImagePlanningReceiptVersion || !agentconfig.ImageDigest(r.InputHash) ||
		r.IntentHash != task.ExecutionRequestDigest || intent.Autonomous == nil ||
		!reflect.DeepEqual(r.Basis.Goals, intent.Autonomous.Goals) || len(r.SourceContentSHA256) != len(r.Basis.Originals) {
		return false
	}
	for _, hash := range r.SourceContentSHA256 {
		if !agentconfig.ImageDigest(hash) {
			return false
		}
	}
	if fill := intent.Autonomous.ExistingFill; fill != nil &&
		(r.InvocationID != "" || !slices.Equal(r.SourceContentSHA256, fill.OriginalSHA256)) {
		return false
	}
	if r.InvocationID != "" && (intent.Autonomous.ExpectedPlanningOutputVersion() != imageagent.ProductImageObservationPlanVersion ||
		r.InvocationID != ImagePlanningRetryInvocationID(task.ID)) {
		return false
	}
	_, err := r.DecodePlan(*intent.Autonomous)
	return err == nil
}

func (r ImagePlanningReceipt) DecodePlan(execution AutonomousImageExecution) (imageagent.ProductImagePlan, error) {
	return imageagent.DecodeProductImagePlanForVersion([]byte(r.Output), r.Basis, execution.ExpectedPlanningOutputVersion())
}

func ImagePlanningInvocationID(taskID string) string {
	return imagePlanningAttemptID(taskID, "product-image-planning-invocation-v1")
}

func ImagePlanningRetryInvocationID(taskID string) string {
	return imagePlanningAttemptID(taskID, "product-image-planning-continuation-v1")
}

func imagePlanningAttemptID(taskID, key string) string {
	parsed, err := uuid.Parse(taskID)
	if err != nil || parsed == uuid.Nil {
		return ""
	}
	return uuid.NewSHA1(parsed, []byte(key)).String()
}
