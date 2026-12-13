package aiworkbench

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"reflect"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
)

const AutonomousImageTaskIntentVersion = "workbench-autonomous-product-image-v1"

// Purpose-bound tasks require the enterprise purpose authority at every new send.
const PurposeBoundImageTaskIntentVersion = "workbench-purpose-bound-product-image-v1"
const ImagePlanningReceiptVersion = "workbench-product-image-plan-v1"

// Consent is supplied on task start. New guided tasks authorize use of
// available points. Older tasks keep their explicit authorization amount.
type AutonomousImageConsent struct {
	MaximumMicropoints int64  `json:"maximumMicropoints,string,omitempty"`
	UseAvailablePoints bool   `json:"useAvailablePoints,omitempty"`
	ReusePriorPlanning bool   `json:"reusePriorPlanning,omitempty"`
	Brief              string `json:"brief,omitempty"`
	SingleFill         bool   `json:"singleFill,omitempty"`
}

func (c AutonomousImageConsent) Valid() bool {
	validAmount := c.UseAvailablePoints && c.MaximumMicropoints == 0 ||
		!c.UseAvailablePoints && c.MaximumMicropoints > 0
	return validAmount && (!c.ReusePriorPlanning || c.UseAvailablePoints) && agentconfig.ValidSetText(c.Brief, agentconfig.MaxSetBriefBytes) &&
		(!c.SingleFill || c.UseAvailablePoints && !c.ReusePriorPlanning && imageagent.ValidAuthorizedImageScene(c.Brief))
}

type AutonomousImageExecution struct {
	PlatformPlanningDefault bool                                 `json:"platformPlanningDefault,omitempty"`
	SettlementVersion       string                               `json:"settlementVersion,omitempty"`
	AvailablePointCeiling   int64                                `json:"availablePointCeiling,string,omitempty"`
	ExistingFill            *imageagent.ProductImageExistingFill `json:"existingFill,omitempty"`
	PriorPlanningTaskID     string                               `json:"priorPlanningTaskId,omitempty"`
	GenerationKey           string                               `json:"generationKey"`
	Goals                   []imageagent.ProductImageGoal        `json:"goals"`
	PlanningAdapterPolicy   string                               `json:"planningAdapterPolicy,omitempty"`
	PlanningOutputVersion   string                               `json:"planningOutputVersion,omitempty"`
	ProfileDigest           string                               `json:"profileDigest"`
	ModeRevision            string                               `json:"modeRevision"`
	Route                   imageagent.ImageRouteSelection       `json:"route"`
	ExpiresUnix             int64                                `json:"expiresUnix"`
}

// AuthorizedImageMicropoints reads the frozen balance-based ceiling or the
// original explicit amount. The browser never supplies the frozen ceiling.
func (i ImageTaskIntent) AuthorizedImageMicropoints() int64 {
	if i.Input.Consent == nil {
		return 0
	}
	if i.Input.Consent.UseAvailablePoints {
		if i.Autonomous == nil {
			return 0
		}
		return i.Autonomous.AvailablePointCeiling
	}
	return i.Input.Consent.MaximumMicropoints
}

func (a AutonomousImageExecution) UsesDirectSettlement() bool {
	return a.SettlementVersion == imageagent.ImageGenerationDirectSettlementV1
}

func (a AutonomousImageExecution) valid(count int) bool {
	if a.SettlementVersion != "" && (!a.UsesDirectSettlement() || a.AvailablePointCeiling != 0 ||
		a.PlanningAdapterPolicy != aicapability.BailianProductVisionPolicy || !a.PlatformPlanningDefault ||
		a.ExistingFill != nil || a.PriorPlanningTaskID != "") {
		return false
	}
	_, modeErr := agentconfig.ParseModeRevision(a.ModeRevision)
	basis := imageagent.ProductImagePlanningBasis{Goals: a.Goals, Originals: []imageagent.PlanningOriginal{{ID: "validate-goals"}}}
	if len(a.Goals) != count || !basis.Valid() || modeErr != nil ||
		!agentconfig.ImageDigest(a.ProfileDigest) || a.ExpiresUnix <= 0 {
		return false
	}
	if a.PlanningAdapterPolicy != "" && (a.PlanningAdapterPolicy != aicapability.BailianProductVisionPolicy ||
		!a.PlatformPlanningDefault || a.PlanningOutputVersion != aicapability.ProductImageEvidenceSchemaVersion) {
		return false
	}
	if a.PlatformPlanningDefault && (a.PlanningOutputVersion == imageagent.ProductImageObservationPlanVersion || a.PriorPlanningTaskID != "" || a.ExistingFill != nil) {
		return false
	}
	if a.PriorPlanningTaskID != "" && (a.ExistingFill != nil || !agentconfig.UUID(a.PriorPlanningTaskID) ||
		a.PlanningOutputVersion != imageagent.ProductImageObservationPlanVersion) {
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

func (a AutonomousImageExecution) AllowsPublicPlanningRetry() bool {
	return a.PlatformPlanningDefault && a.PlanningAdapterPolicy == "" && a.ExpectedPlanningOutputVersion() == aicapability.ProductImageEvidenceSchemaVersion &&
		a.ExistingFill == nil && a.PriorPlanningTaskID == ""
}

const imagePlanningRetryGrantVersion = "workbench-public-image-retry-grant-v1"

// PublicImagePlanningRetryGrant authorizes the one fixed retry on the existing
// task. The request digest retains the original scope, images, and point limit.
type PublicImagePlanningRetryGrant struct {
	Version       string `json:"version"`
	IntentHash    string `json:"intentHash"`
	MemberID      string `json:"memberId"`
	RejectionHash string `json:"rejectionHash"`
	GrantedUnix   int64  `json:"grantedUnix"`
	ExpiresUnix   int64  `json:"expiresUnix"`
}

func NewPublicImagePlanningRetryGrant(task BusinessTask, intent ImageTaskIntent, rejectionHash string, now time.Time) PublicImagePlanningRetryGrant {
	expiry := intent.Autonomous.ExpiresUnix
	if now.Unix() >= expiry {
		expiry = now.Add(30 * time.Minute).Unix()
	}
	return PublicImagePlanningRetryGrant{Version: imagePlanningRetryGrantVersion, IntentHash: task.ExecutionRequestDigest,
		MemberID: intent.MemberID, RejectionHash: rejectionHash, GrantedUnix: now.Unix(), ExpiresUnix: expiry}
}

func (g PublicImagePlanningRetryGrant) ValidFor(task BusinessTask, intent ImageTaskIntent) bool {
	return intent.Autonomous != nil && intent.Autonomous.AllowsPublicPlanningRetry() &&
		agentconfig.ImageDigest(g.RejectionHash) && agentconfig.ImageDigest(task.ExecutionRequestDigest) &&
		!task.CreatedAt.IsZero() && g.GrantedUnix >= task.CreatedAt.Unix() && g.ExpiresUnix > g.GrantedUnix &&
		g == NewPublicImagePlanningRetryGrant(task, intent, g.RejectionHash, time.Unix(g.GrantedUnix, 0))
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
	return r.ValidateFor(task, intent) == nil
}

// ValidateFor also preserves the plan validation failure for the worker's diagnostics.
func (r ImagePlanningReceipt) ValidateFor(task BusinessTask, intent ImageTaskIntent) error {
	if r.Version != ImagePlanningReceiptVersion || !agentconfig.ImageDigest(r.InputHash) ||
		r.IntentHash != task.ExecutionRequestDigest || intent.Autonomous == nil ||
		!reflect.DeepEqual(r.Basis.Goals, intent.Autonomous.Goals) || len(r.SourceContentSHA256) != len(r.Basis.Originals) {
		return ErrInvalid
	}
	for _, hash := range r.SourceContentSHA256 {
		if !agentconfig.ImageDigest(hash) {
			return ErrInvalid
		}
	}
	if fill := intent.Autonomous.ExistingFill; fill != nil &&
		(r.InvocationID != "" || !slices.Equal(r.SourceContentSHA256, fill.OriginalSHA256)) {
		return ErrInvalid
	}
	if r.InvocationID != "" && (r.InvocationID != ImagePlanningRetryInvocationID(task.ID) ||
		intent.Autonomous.ExpectedPlanningOutputVersion() != imageagent.ProductImageObservationPlanVersion && !intent.Autonomous.AllowsPublicPlanningRetry()) {
		return ErrInvalid
	}
	if _, err := r.DecodePlan(*intent.Autonomous); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	return nil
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
