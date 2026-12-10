package aiworkbench

import (
	"crypto/sha256"
	"encoding/hex"
	"reflect"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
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
	GenerationKey string                         `json:"generationKey"`
	Goals         []imageagent.ProductImageGoal  `json:"goals"`
	ProfileDigest string                         `json:"profileDigest"`
	ModeRevision  string                         `json:"modeRevision"`
	Route         imageagent.ImageRouteSelection `json:"route"`
	ExpiresUnix   int64                          `json:"expiresUnix"`
}

func (a AutonomousImageExecution) valid(count int) bool {
	_, modeErr := agentconfig.ParseModeRevision(a.ModeRevision)
	basis := imageagent.ProductImagePlanningBasis{Goals: a.Goals, Originals: []imageagent.PlanningOriginal{{ID: "validate-goals"}}}
	return len(a.Goals) == count && basis.Valid() && modeErr == nil && agentconfig.UUID(a.GenerationKey) &&
		agentconfig.ImageDigest(a.ProfileDigest) && a.Route.Valid() && a.ExpiresUnix > 0
}

type ImagePlanningReceipt struct {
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
	_, err := imageagent.DecodeProductImagePlan([]byte(r.Output), r.Basis)
	return err == nil
}

func ImagePlanningInvocationID(taskID string) string {
	parsed, err := uuid.Parse(taskID)
	if err != nil || parsed == uuid.Nil {
		return ""
	}
	return uuid.NewSHA1(parsed, []byte("product-image-planning-invocation-v1")).String()
}
