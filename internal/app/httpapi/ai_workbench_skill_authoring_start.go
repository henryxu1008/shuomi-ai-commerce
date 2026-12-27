package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	wbstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/skill"
)

func authoringProfileFormat(profile aicapability.ModelProfile) int {
	switch {
	case profile.PromptVersion == "ai-workbench-skill-authoring-v1" && profile.OutputSchemaVersion == "personal-title-skill-draft-v1":
		return 1
	case profile.PromptVersion == "ai-workbench-skill-authoring-v2" && profile.OutputSchemaVersion == "personal-title-skill-draft-v2":
		return 2
	default:
		return 0
	}
}

func authoringReleaseFormat(version uint64) int {
	switch version {
	case 1:
		return 1
	case 2, skill.GeneralAuthoringVersion:
		return 2
	default:
		return 0
	}
}

type authoringStartInput struct {
	Requirement  string           `json:"requirement"`
	SkillVersion uint64           `json:"skillVersion"`
	SkillDigest  string           `json:"skillDigest"`
	Root         string           `json:"root,omitempty"`
	BaseRevision string           `json:"baseRevision,omitempty"`
	Snapshot     *titleSkillDraft `json:"snapshot,omitempty"`
}

const authoringRequestLifetime = 5 * time.Minute

// The server-issued Chat action key fixes its preparation deadline.
func authoringRequestDeadline(key string) (time.Time, error) {
	id, err := uuid.Parse(key)
	if err != nil || id.Version() != 7 || id.Variant() != uuid.RFC4122 || id.String() != key {
		return time.Time{}, aiworkbench.ErrInvalid
	}
	seconds, nanos := id.Time().UnixTime()
	return time.Unix(seconds, nanos).UTC().Add(authoringRequestLifetime), nil
}

type authoringSaveInput struct {
	Revision string          `json:"revision"`
	Draft    titleSkillDraft `json:"draft"`
}

func newAuthoringRequest(input authoringStartInput, conversation, member, key string, scope aiworkbench.Scope) (wbstore.AuthoringDraft, error) {
	if !acquisitionHTTPUUID(conversation) || !acquisitionHTTPUUID(key) || strings.TrimSpace(input.Requirement) == "" ||
		len(input.Requirement) > 8192 || authoringReleaseFormat(input.SkillVersion) == 0 || len(input.SkillDigest) != 64 {
		return wbstore.AuthoringDraft{}, aiworkbench.ErrInvalid
	}
	row := wbstore.AuthoringDraft{
		OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, ConversationID: conversation, Key: key, MemberID: member,
		Requirement: input.Requirement, SkillVersion: input.SkillVersion, SkillDigest: input.SkillDigest,
		InvocationID: authoringInvocation(scope, conversation, key), FormatVersion: authoringReleaseFormat(input.SkillVersion),
	}
	if input.Root == "" && input.BaseRevision == "" && input.Snapshot == nil {
		return row, nil
	}
	if !acquisitionHTTPUUID(input.Root) || !acquisitionHTTPUUID(input.BaseRevision) || input.Root == key ||
		input.Snapshot == nil || row.FormatVersion != 2 || (input.SkillVersion == skill.GeneralAuthoringVersion && input.Snapshot.Script != nil) {
		return row, aiworkbench.ErrInvalid
	}
	// Revision prompts may include an unfinished manually edited snapshot.
	// The confirmed output and save still require a valid complete package.
	if s := input.Snapshot.Script; s != nil && (len(s.Source) > skill.MaxFileBytes || len(s.Description) > 1536) {
		return row, aiworkbench.ErrInvalid
	}
	raw, err := json.Marshal(input.Snapshot)
	if err != nil || len(raw) > 65536 {
		return row, aiworkbench.ErrInvalid
	}
	row.RootKey, row.BaseRevision, row.InputSnapshot = &input.Root, &input.BaseRevision, string(raw)
	return row, nil
}

func (a *aiWorkbenchApplication) startSkillAuthoring(c *gin.Context, ctx context.Context, scope aiworkbench.Scope, conversation, member string) (wbstore.AuthoringDraft, error) {
	var input authoringStartInput
	if workbenchJSONLimit(c, &input, skill.MaxRequestBytes) != nil {
		return wbstore.AuthoringDraft{}, aiworkbench.ErrInvalid
	}
	key, err := workbenchKey(c)
	if err != nil || key != c.Param("authoring_key") {
		return wbstore.AuthoringDraft{}, aiworkbench.ErrInvalid
	}
	row, err := newAuthoringRequest(input, conversation, member, key, scope)
	if err != nil {
		return row, err
	}
	original, err := a.store.AuthoringDraft(ctx, scope, conversation, key)
	if err == nil {
		if !original.MatchesAuthoringInput(row) {
			return row, aiworkbench.ErrIdempotencyConflict
		}
		return a.readStartedSkill(ctx, scope, original)
	}
	if !errors.Is(err, aiworkbench.ErrNotFound) {
		return row, err
	}
	model, quote, points, version, err := a.prepareSkillAuthoring(ctx, scope, row, nil)
	now := time.Now().UTC().Truncate(time.Microsecond)
	row.ExpiresAt = now.Add(authoringRequestLifetime)
	if errors.Is(err, aicapability.ErrTextBudgetInsufficient) &&
		(model.Profile.SupportsMiniTextAllocation() || model.Profile.RequiresWorkbenchSkillBudget() && authoredTarget(row.SkillVersion) == skill.TitleTarget) {
		wire, wireErr := json.Marshal(model)
		profileDigest, profileErr := model.Profile.Digest()
		if wireErr != nil || profileErr != nil {
			return row, aiworkbench.ErrUnavailable
		}
		digest := sha256.Sum256(append([]byte("skill-authoring-budget-rejected-v1\x00"), wire...))
		row.InputHash, row.ProfileDigest = hex.EncodeToString(digest[:]), profileDigest
		stored, storeErr := a.store.RejectAuthoringBudget(ctx, scope, row)
		if storeErr != nil {
			return row, storeErr
		}
		return a.readStartedSkill(ctx, scope, stored)
	}
	if err != nil {
		return row, err
	}
	row.InputHash, row.ProfileDigest, row.MaximumPoints = quote.InputHash, quote.ProfileDigest, points
	deadline := now.Add(model.Profile.DeadlineBound).Truncate(time.Microsecond)
	row.Deadline = &deadline
	started, created, err := a.store.StartAuthoring(ctx, scope, row)
	if err != nil {
		return row, err
	}
	if !created {
		return a.readStartedSkill(ctx, scope, started)
	}
	var prepared *preparedSkillAuthoring
	if model.Budget.AllocationVersion == aicapability.MiniTextAllocationV1 ||
		model.Budget.AllocationVersion == aicapability.WorkbenchSkillEstimateV1 {
		prepared = &preparedSkillAuthoring{input: model, quote: quote, points: points, version: version}
	}
	return a.generateSkillAuthoring(ctx, scope, started, nil, prepared)
}

func (a *aiWorkbenchApplication) readStartedSkill(ctx context.Context, scope aiworkbench.Scope, row wbstore.AuthoringDraft) (wbstore.AuthoringDraft, error) {
	switch row.State {
	case "QUOTED":
		return row, aiworkbench.ErrProposalStale
	case "READY", "UNKNOWN":
		return a.readSkillGeneration(ctx, scope, row, time.Now().UTC())
	default:
		return row, nil
	}
}

// Only an absent row in this exact scope is a clean miss. Membership checks
// and recovery of an existing row can also return ErrNotFound.
func (a *aiWorkbenchApplication) recoverSkillGeneration(c *gin.Context, ctx context.Context, scope aiworkbench.Scope, conversation, member string) (wbstore.AuthoringDraft, bool, error) {
	key := c.Param("authoring_key")
	if workbenchEmptyBody(c) != nil || !acquisitionHTTPUUID(key) {
		return wbstore.AuthoringDraft{}, false, aiworkbench.ErrInvalid
	}
	row, err := a.store.AuthoringDraft(ctx, scope, conversation, key)
	if errors.Is(err, aiworkbench.ErrNotFound) {
		_, current, accessErr := a.authoringAccess(ctx, scope, conversation, true)
		if accessErr != nil {
			return row, false, accessErr
		}
		if current != member {
			return row, false, aiworkbench.ErrNotFound
		}
		return row, true, nil
	}
	if err != nil {
		return row, false, err
	}
	if row.MemberID != member {
		return row, false, aiworkbench.ErrNotFound
	}
	row, err = a.readStartedSkill(ctx, scope, row)
	return row, false, err
}

func (a *aiWorkbenchApplication) freezeSkillPackage(c *gin.Context, ctx context.Context, scope aiworkbench.Scope, row wbstore.AuthoringDraft) (wbstore.AuthoringDraft, error) {
	var input authoringSaveInput
	key, err := workbenchKey(c)
	if err != nil || workbenchJSONLimit(c, &input, skill.MaxRequestBytes) != nil || !acquisitionHTTPUUID(input.Revision) ||
		row.RootKey != nil || row.State != "COMPLETE" || (row.FormatVersion != 2 && input.Draft.Script != nil && row.CurrentRevision == nil) {
		return row, aiworkbench.ErrInvalid
	}
	pkg, err := input.Draft.skillPackageFor(authoredTarget(row.SkillVersion))
	if err != nil {
		return row, err
	}
	files, err := json.Marshal(pkg.Files)
	if err != nil {
		return row, aiworkbench.ErrInvalid
	}
	return a.store.FreezeAuthoringPackage(ctx, scope, row, input.Revision, key, pkg.Digest, string(files), 2)
}

func authoringRootKey(row wbstore.AuthoringDraft) string {
	if row.RootKey != nil {
		return *row.RootKey
	}
	return row.Key
}
