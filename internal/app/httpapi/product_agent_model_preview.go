package httpapi

import (
	"context"
	"strings"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

const productModelPreviewPath = "/model-preview"

func productAgentRequestTimeout(path string) time.Duration {
	if strings.HasSuffix(path, productModelPreviewPath) {
		return 15 * time.Second
	}
	return 2 * time.Minute
}

// The member supplies only the business selection. Templates, skills and
// knowledge do not choose the route and are not read to display it.
type productModelInput struct {
	ExpectedModeRevision string                           `json:"expectedModeRevision,omitempty"`
	TargetPlatform       string                           `json:"targetPlatform,omitempty"`
	OwnSource            *ownSourceSelection              `json:"ownSource,omitempty"`
	ContentSelection     *reviewproposal.ContentSelection `json:"contentSelection,omitempty"`
}

func (in productModelInput) valid(content, own bool) bool {
	return (in.OwnSource != nil) == own && (!own || in.TargetPlatform == "product") &&
		(in.ContentSelection != nil) == content &&
		(!content || in.ContentSelection.Valid() && in.ContentSelection.SellingPointsCount == 0)
}

func (in productModelInput) selection() reviewproposal.ContentSelection {
	if in.ContentSelection == nil {
		return reviewproposal.ContentSelection{}
	}
	return *in.ContentSelection
}

type productModelPreview struct {
	ModelID     string                        `json:"modelId"`
	BillingMode aicapability.ModelBillingMode `json:"billingMode"`
	Digest      string                        `json:"digest"`
}

// This precondition does not confer authority. Check the exact profile going
// into the snapshot, including account, credential, price and token limits.
// AgentConfig may tighten task-level limits (e.g. one direct title call);
// those are not part of the selected model and cannot identify a replay.
func productModelDigest(identity agent.ExecutionIdentity, agentID, revision string, binding agent.Binding, selection reviewproposal.ContentSelection, profile aicapability.ModelProfile) string {
	return collection.Digest(struct {
		Identity              agent.ExecutionIdentity
		AgentID, ModeRevision string
		Binding               agent.Binding
		Selection             reviewproposal.ContentSelection
		Profile               aicapability.ModelProfile
	}{identity, agentID, revision, binding, selection, profile})
}

// For a validated execution profile, only usage_only bypasses enterprise
// points. The text executor also charges costed profiles with no explicit mode.
func productModelBilling(profile aicapability.ModelProfile) aicapability.ModelBillingMode {
	if profile.BillingMode == aicapability.ModelUsageOnly {
		return aicapability.ModelUsageOnly
	}
	return aicapability.ModelPlatformPoints
}

func (a *productAgentApplication) previewModel(ctx context.Context, i authidentity.AuthenticatedIdentity, id string, in productModelInput) (productModelPreview, error) {
	var out productModelPreview
	selection := in.selection()
	if err := a.checkContentTitleSelection(selection); err != nil {
		return out, err
	}
	if a.configuration == nil || a.titleRoutes == nil {
		return out, agent.ErrUnavailable
	}
	var binding agent.Binding
	var err error
	if in.OwnSource != nil {
		binding, err = a.currentOwnBinding(ctx, i, id, *in.OwnSource)
	} else {
		binding, err = a.currentAcquisitionBinding(ctx, i, id, in.TargetPlatform)
	}
	if err != nil {
		return out, err
	}
	identity := agent.ExecutionIdentity{OrganizationID: i.TenantID, ActorID: i.UserID, MemberID: i.EffectiveMemberID}
	scope := agent.Scope{OrganizationID: identity.OrganizationID, ActorID: identity.ActorID}
	config, err := a.configuration.ReadAgent(ctx, scope, a.definition.ID)
	if err != nil {
		return out, err
	}
	if config.Activation != "ENABLED" {
		return out, agentconfig.ErrNotEnabled
	}
	mode, err := a.configuration.ReadExecutionMode(ctx, identity, a.modeSubject())
	if err != nil {
		return out, err
	}
	if mode.Revision != in.ExpectedModeRevision {
		return out, agentconfig.ErrChanged
	}
	var profile aicapability.ModelProfile
	if a.definition.ID == agentconfig.ContentAgentID {
		profile, err = a.titleRoutes.ProductContentProfile(ctx, i.TenantID, agentconfig.ContentPurpose(selection))
	} else {
		profile, err = a.titleRoutes.ProductTitleProfile(ctx, i.TenantID)
	}
	if err != nil || profile.Validate() != nil {
		return out, agent.ErrUnavailable
	}
	out.ModelID, out.BillingMode = profile.ModelID, productModelBilling(profile)
	out.Digest = productModelDigest(identity, a.definition.ID, mode.Revision, binding, selection, profile)
	return out, nil
}
