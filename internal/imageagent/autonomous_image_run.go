package imageagent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
)

// AutonomousImageGrant points to the original Workbench consent and validated
// result. It is stored in the Image Run plan and is never accepted from HTTP.
type AutonomousImageGrant struct {
	PlatformTrial        bool   `json:",omitempty"`
	GenerationKey        string `json:"generationKey"`
	TaskID               string `json:"taskId"`
	IntentDigest         string `json:"intentDigest"`
	PlanOutputDigest     string `json:"planOutputDigest"`
	RemainingMicropoints int64  `json:"remainingMicropoints,string"`
	ExpiresUnix          int64  `json:"expiresUnix"`
	SettlementVersion    string `json:"settlementVersion,omitempty"`
}

func (g AutonomousImageGrant) UsesDirectSettlement() bool {
	return g.SettlementVersion == ImageGenerationDirectSettlementV1
}

func (g AutonomousImageGrant) valid() bool {
	validBudget := g.SettlementVersion == "" && g.RemainingMicropoints > 0 ||
		g.UsesDirectSettlement() && !g.PlatformTrial && g.RemainingMicropoints == 0
	return agentconfig.UUID(g.TaskID) && agentconfig.UUID(g.GenerationKey) && g.GenerationKey != g.TaskID && agentconfig.ImageDigest(g.IntentDigest) && agentconfig.ImageDigest(g.PlanOutputDigest) &&
		validBudget && g.ExpiresUnix > 0
}

func (g AutonomousImageGrant) RequestID() string {
	return g.GenerationKey
}

func (g AutonomousImageGrant) ConfirmActionID() string {
	return g.childID("product-image-generation-confirm-v1")
}

func (g AutonomousImageGrant) childID(purpose string) string {
	id, err := uuid.Parse(g.GenerationKey)
	if err != nil || id == uuid.Nil {
		return ""
	}
	return uuid.NewSHA1(id, []byte(purpose)).String()
}

var ErrAutonomousImagePointsInsufficient = errors.New("insufficient AI points for autonomous image generation")

// CheckQuote verifies the whole generation plan before any image is sent.
func (g AutonomousImageGrant) CheckQuote(quotedMicropoints int64) error {
	if !g.valid() || quotedMicropoints <= 0 {
		return ErrCommandBlocked
	}
	if !g.UsesDirectSettlement() && quotedMicropoints > g.RemainingMicropoints {
		return errors.Join(ErrCommandBlocked, ErrAutonomousImagePointsInsufficient)
	}
	return nil
}

// AutonomousRemainingImageBudget is applied only to consumption proven by
// the original settlement owner. An unresolved visual invocation blocks use
// of the tail of the same budget.
func AutonomousRemainingImageBudget(authorized, live, spent int64, settled bool) (int64, error) {
	ceiling := min(authorized, live)
	if !settled || spent < 0 || ceiling <= spent {
		return 0, ErrCommandBlocked
	}
	return ceiling - spent, nil
}

type AutonomousImageRunAuthorizer interface {
	AuthorizeAutonomousImageRun(context.Context, ExecutionIdentity, RunProjection) error
}

func CheckAutonomousImageRun(ctx context.Context, authority AutonomousImageRunAuthorizer, identity ExecutionIdentity, projection RunProjection, now time.Time) error {
	if projection.Plan.Set == nil || projection.Plan.Set.Autonomous == nil {
		return nil
	}
	bound := projection.Plan.Set.Autonomous
	if bound.PlatformTrial && len(projection.Plan.Slots) != 1 {
		return ErrCommandBlocked
	}
	if authority == nil || now.Unix() >= bound.ExpiresUnix || bound.CheckQuote(projection.Plan.Set.MaxPoints) != nil ||
		identity.TenantID != projection.Run.TenantID || identity.UserID != projection.Run.UserID ||
		identity.MemberID != projection.Run.MemberID || identity.RunID != projection.Run.ID ||
		identity.BusinessTaskID != projection.Run.BusinessTaskID ||
		projection.Run.IdempotencyKey != bound.RequestID() || projection.Plan.IdempotencyKey != bound.RequestID() {
		return ErrCommandBlocked
	}
	if admission := projection.Run.ImageAdmission; admission != nil && admission.Command.ConfirmActionID != bound.ConfirmActionID() {
		return ErrCommandBlocked
	}
	return authority.AuthorizeAutonomousImageRun(ctx, identity, projection)
}

// PrepareAutonomousImageSet reuses the existing preparation path. Raw model
// output is checked against the exact goal and source set before it may select
// any generation slots. A live owner check still guards its eventual use.
func (s *Service) PrepareAutonomousImageSet(ctx context.Context, input PrepareImageSetInput, grant AutonomousImageGrant,
	raw []byte, basis ProductImagePlanningBasis, expectedVersion string) (PreparedImageSet, error) {
	digest := sha256.Sum256(raw)
	if hex.EncodeToString(digest[:]) != grant.PlanOutputDigest || !input.ContextKind.SupportsProductDelivery() ||
		input.Target != (ImageTargetSelection{Platform: "product"}) ||
		input.ColorImages != nil || input.ColorRework != nil || input.RegenerateFromRunID != "" ||
		len(input.OfficialPlacements) != 0 {
		return PreparedImageSet{}, ErrCommandBlocked
	}
	plan, err := DecodeProductImagePlanForVersion(raw, basis, expectedVersion)
	if err != nil {
		return PreparedImageSet{}, err
	}
	if basis.Goals[0].Flexible() || expectedVersion == ProductImageObservationPlanVersion && input.Template == nil {
		if input.Template != nil || input.Method != nil {
			return PreparedImageSet{}, ErrCommandBlocked
		}
		derived, _, err := plan.DerivedParameters(grant.PlanOutputDigest)
		if err != nil {
			return PreparedImageSet{}, err
		}
		input.autonomousParameters = &derived
	} else if input.Template == nil {
		return PreparedImageSet{}, ErrCommandBlocked
	}
	input, err = plan.bindMissingImages(input, grant)
	if err != nil {
		return PreparedImageSet{}, err
	}
	return s.PrepareImageSet(ctx, input)
}

func (p ProductImagePlan) bindMissingImages(input PrepareImageSetInput, grant AutonomousImageGrant) (PrepareImageSetInput, error) {
	if !grant.valid() {
		return PrepareImageSetInput{}, ErrCommandBlocked
	}
	missing := p.GenerationSlots()
	if len(missing) == 0 {
		return PrepareImageSetInput{}, ErrCommandBlocked
	}
	input.RequestID = grant.RequestID()
	input.autonomous = &grant
	input.autonomousComposition = make(map[string]string, len(missing))
	input.PerSlot = &ImageSetSlotReferences{}
	input.SelectedTaskIDs = nil
	input.SharedOriginalIDs, input.CarouselOriginalIDs, input.DetailOriginalIDs = nil, nil, nil
	input.Text = &ImageTextSelection{Mode: "none"}
	for _, slot := range missing {
		if !validImageComposition(slot.Composition) {
			return PrepareImageSetInput{}, ErrValidation
		}
		input.SelectedTaskIDs = append(input.SelectedTaskIDs, slot.GoalID)
		input.PerSlot.Selections = append(input.PerSlot.Selections, imageSetSlotOriginal(slot.GoalID, "", slot.References))
		input.autonomousComposition[slot.GoalID] = slot.Composition
	}
	return input, nil
}

// ConfirmAutonomousImagePlan invokes the original confirmation. The manual
// entry point cannot confirm a plan tied to a Workbench grant.
func (s *Service) ConfirmAutonomousImagePlan(ctx context.Context, prepared PreparedImageSet) (RunProjection, error) {
	set := prepared.Projection.Plan.Set
	if set == nil || set.Autonomous == nil {
		return RunProjection{}, ErrCommandBlocked
	}
	return s.confirmImagePlan(ctx, ConfirmImagePlanInput{RunID: prepared.Projection.Run.ID, ActionID: set.Autonomous.ConfirmActionID(),
		PlanDigest: prepared.PlanDigest, QuoteDigest: prepared.QuoteDigest, ExpectedRevision: prepared.Projection.Plan.Revision}, true)
}
