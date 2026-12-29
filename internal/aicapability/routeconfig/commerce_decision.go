package routeconfig

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
)

// The catalog receives only the already-selected, currently admitted base. It
// cannot choose another account, credential, payer or model for this purpose.
type commerceDecisionCatalog interface {
	QualifyCommerceDecision(context.Context, string, ModelQualification) (ModelQualification, error)
}

func (s *SharedModelService) qualifyCommerceDecision(ctx context.Context, org string, base ModelQualification) (ModelQualification, error) {
	c, ok := s.Catalog.(commerceDecisionCatalog)
	if !ok || !slices.Contains(s.EnabledPurposes(org), string(ai.OperationCommerceGoalDecision)) {
		base.Ready, base.Reason = false, "OPEN_CONSUMER_MISSING"
		return base, nil
	}
	q, err := c.QualifyCommerceDecision(ctx, org, base)
	if err != nil {
		return ModelQualification{}, err
	}
	if q.OrganizationID != org || q.Reference != base.Reference || q.Category != ModelCategoryText || q.CredentialOwner != base.CredentialOwner ||
		q.Source != base.Source || q.Model != base.Model || q.Channel != base.Channel || q.Price != base.Price {
		return ModelQualification{}, ErrInvalid
	}
	if q.Ready && q.CommerceConfiguration != nil {
		e := *q.CommerceConfiguration
		fx, fxVersion := base.CommerceFXMicros, base.CommerceFXVersion
		plan := base.TextProfiles[string(ai.OperationAIWorkbenchChatPlan)]
		// The proof contributes only the action contract. Everything identifying
		// the payer and its spend limits comes from the opened Chat base.
		q = base
		if !platformCommerceBase(base) || !e.Valid(time.Now()) || e.SchemaVersion != ai.CommerceDecisionSchemaV2 ||
			!ai.IsScopedCommandID("ability-", e.ReceiptProof) || e.Model != base.Model || e.ModelVersion != base.CommerceRegistrationVersion() ||
			e.ConnectionID != plan.ConnectionID || e.CredentialReference != plan.CredentialVersion || e.Capacity.Snapshot != base.Price.Model {
			q.Ready, q.Reason = false, "MODEL_EVIDENCE_MISSING"
			return q, nil
		}
		if c := e.Capacity; c.Bounded() {
			if c.Provider != plan.ProviderID || c.EndpointDigest != plan.EndpointIdentityDigest || c.Channel != base.Price.Channel || c.Currency != base.Price.Currency {
				q.Ready, q.Reason = false, "MODEL_EVIDENCE_MISSING"
				return q, nil
			}
			q.CommerceFXMicros, q.CommerceFXVersion = fx, fxVersion
		}
		q.CommerceConfiguration = &e
		q.PlainChatReady = false
		return q, nil
	}
	if q.Ready {
		p := q.TextProfiles[string(ai.OperationCommerceGoalDecision)]
		if base.Text == nil || p.ModelID != q.Model || p.ClientName != q.Reference.ID || p.ConnectionID != base.Text.ConnectionID ||
			p.CredentialVersion != base.Text.CredentialVersion || p.EndpointIdentityDigest != base.Text.EndpointIdentityDigest ||
			p.OfficialTariff != q.Price || p.BillingMode != base.Text.BillingMode || !p.CommerceDecisionShape() || p.Validate() != nil || !ValidFact(q.BoundEvidenceVersion, 128) {
			q.Ready, q.Reason = false, "MODEL_EVIDENCE_MISSING"
		}
	}
	return q, nil
}

// The platform Bailian draft owns the registration. Publishing its price
// advances the binding revision independently of the tested draft.
func (q ModelQualification) CommerceRegistrationVersion() string {
	if q.Source == "platform" && q.Channel == providerpreset.PlatformBailianTextSetup {
		return q.BoundEvidenceVersion
	}
	return q.Reference.Version
}

func platformCommerceBase(q ModelQualification) bool {
	p := q.TextProfiles[string(ai.OperationAIWorkbenchChatPlan)]
	return q.Source == "platform" && q.CredentialOwner == credential.PlatformOwner && q.OrganizationID != credential.PlatformOwner &&
		p.PlatformEnterpriseText() && p.ClientName == q.Reference.ID && p.ModelID == q.Model && p.OfficialTariff == q.Price
}

func actionSource(q ModelQualification) bool {
	return q.Source == "enterprise" && q.CredentialOwner == "" || platformCommerceBase(q)
}

type commerceExecutionDocuments interface {
	CommerceExecutionDocumentsCurrent(CommerceActionConfiguration) (CommerceActionConfiguration, string, bool)
}

// Only anonymous supplier facts may change. The receipt, account, registration,
// strict protocol and exact supplier snapshot still belong to the saved choice.
func currentCommerceDocuments(docs commerceExecutionDocuments, original CommerceActionConfiguration) (CommerceActionConfiguration, string, bool) {
	live, guide, ok := docs.CommerceExecutionDocumentsCurrent(original)
	now := time.Now()
	if !ok || !live.Valid(now) || !live.Capacity.CurrentAt(now) ||
		live.Capacity.Version != original.Capacity.Version || live.Capacity.Provider != original.Capacity.Provider ||
		live.Capacity.Channel != original.Capacity.Channel || live.Capacity.Currency != original.Capacity.Currency ||
		live.Capacity.EndpointDigest != original.Capacity.EndpointDigest || live.Capacity.InferenceDigest != original.Capacity.InferenceDigest ||
		live.Capacity.PublicModel != original.Capacity.PublicModel || live.Capacity.Snapshot != original.Capacity.Snapshot {
		return CommerceActionConfiguration{}, "", false
	}
	expected := original
	expected.Capacity, expected.PriceMaxInput = live.Capacity, live.PriceMaxInput
	expected.InputMicros, expected.OutputMicros, expected.CachedMicros = live.InputMicros, live.OutputMicros, live.CachedMicros
	return live, guide, expected == live
}

// ReadModelPurpose can return the selected, verified strict receipt even if
// its original model card lacked limits and the public cache is now cold.
func missingCommerceCapacity(q ModelQualification, err error) bool {
	return errors.Is(err, ErrNeedsConfiguration) && !q.Ready && q.Reason == "MODEL_CAPACITY_MISSING" &&
		actionSource(q) && q.CommerceConfiguration == nil &&
		(CommerceActionConnection(q.Reference) != "" || platformCommerceBase(q)) && ai.IsScopedCommandID("ability-", q.BoundEvidenceVersion) &&
		ai.ValidRegisteredPlatformTextModel(q.Model)
}

// RefreshCommerceDecisionDocuments is a separate, anonymous preparation step
// for the latest authorized native Chat view. Execution, claim and handoff
// continue to use only CommerceDecisionRoute and cannot start a network read.
func (s *SharedModelService) RefreshCommerceDecisionDocuments(ctx context.Context, org string, authorize func(context.Context) bool) string {
	if s == nil || ctx == nil || authorize == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if ctx.Err() != nil || !authorize(ctx) {
		return ""
	}
	docs, ok := s.Catalog.(interface {
		commerceExecutionDocuments
		RefreshCommerceDocuments(context.Context, string, string, func(context.Context) bool)
	})
	if !ok {
		return ""
	}
	current := func(c context.Context) (ModelQualification, string, error) {
		return s.ReadModelPurpose(c, org, ai.OperationCommerceGoalDecision, "")
	}
	q, rev, err := current(ctx)
	pending := missingCommerceCapacity(q, err)
	if !pending && (err != nil || rev == "" || !q.Ready || !actionSource(q) || q.CommerceConfiguration == nil || !q.CommerceConfiguration.Valid(time.Now())) {
		return ""
	}
	// Missing capacity may become available, but neither the member's
	// authorization nor the saved model and paid test may be substituted.
	stillSelected := func(check context.Context) (ModelQualification, string, bool) {
		if check.Err() != nil || !authorize(check) {
			return ModelQualification{}, "", false
		}
		selected, r, err := current(check)
		if selected.Reference != q.Reference || selected.Model != q.Model || selected.BoundEvidenceVersion != q.BoundEvidenceVersion {
			return ModelQualification{}, "", false
		}
		if pending && missingCommerceCapacity(selected, err) {
			return selected, "", true
		}
		return selected, r, err == nil && selected.Ready && r != "" && selected.CommerceConfiguration != nil &&
			(pending || r == rev && *selected.CommerceConfiguration == *q.CommerceConfiguration)
	}
	var fresh bool
	if !pending {
		_, _, fresh = currentCommerceDocuments(docs, *q.CommerceConfiguration)
	}
	if !fresh {
		docs.RefreshCommerceDocuments(ctx, q.Channel, q.Model, func(check context.Context) bool {
			_, _, ok := stillSelected(check)
			return ok
		})
	}
	if selected, r, ok := stillSelected(ctx); ok && selected.CommerceConfiguration != nil {
		if _, _, valid := currentCommerceDocuments(docs, *selected.CommerceConfiguration); valid {
			return r
		}
	}
	return ""
}

// An explicit selection always blocks fallback, including when stale. A
// default routes to unified Chat only with its own action evidence. Missing
// documents may be refreshed anonymously; missing action evidence cannot
// promote a plain reply to an operation. This read never resolves a key.
func (s *SharedModelService) CommerceDecisionSelection(ctx context.Context, org string) (bool, error) {
	if s == nil || s.Repository == nil || ctx == nil || ctx.Err() != nil || !ValidFact(org, 128) {
		return false, ErrUnavailable
	}
	scope := Scope{OrganizationID: org, Capability: SharedModelCapability}
	r, err := s.Repository.Current(ctx, scope)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if r.Scope != scope || !validSharedRevision(r) || r.Payload.SharedModels.Validate() != nil {
		return false, ErrInvalid
	}
	choice := *r.Payload.SharedModels
	if _, selected := choice.ModelPurposes[string(ai.OperationCommerceGoalDecision)]; selected {
		return true, nil
	}
	q, _, err := s.defaultConversation(ctx, org, choice)
	if err != nil {
		return false, err
	}
	return q.Ready && q.CommerceConfiguration != nil || missingCommerceCapacity(q, ErrNeedsConfiguration), nil
}

// CommerceDecisionRoute re-reads the sole enterprise selection and its
// qualification. Call again immediately before binding/sending; compare the
// digest to the frozen one. This never resolves credential material.
func (s *SharedModelService) CommerceDecisionRoute(ctx context.Context, org string) (ModelQualification, string, error) {
	q, rev, err := s.ReadModelPurpose(ctx, org, ai.OperationCommerceGoalDecision, "")
	if missingCommerceCapacity(q, err) {
		return q, "", errors.Join(err, ErrCommerceDocumentsRefresh)
	}
	if err != nil || q.CommerceConfiguration == nil {
		return q, rev, err
	}
	// ReadModelPurpose deliberately remains the configuration-only owner.
	// This execution-only projection uses exactly its current strict receipt,
	// documented fixed snapshot and known price tier, never an old Chat proof.
	e := *q.CommerceConfiguration
	documents, ok := s.Catalog.(commerceExecutionDocuments)
	if rev == "" || !e.Valid(time.Now()) || !actionSource(q) {
		return q, "", ErrNeedsConfiguration
	}
	if !ok {
		return q, "", errors.Join(ErrNeedsConfiguration, ErrCommerceDocumentsRefresh)
	}
	// rev identifies the durable proof. Only the executable profile receives
	// refreshed prices and limits, rechecked on every handoff.
	e, guide, current := currentCommerceDocuments(documents, e)
	if !current {
		return q, "", errors.Join(ErrNeedsConfiguration, ErrCommerceDocumentsRefresh)
	}
	protocol, ok := ai.CommerceProtocolForSchema(ai.CommerceEvidenceSchema(e.SchemaVersion))
	if !ok {
		return q, "", ErrNeedsConfiguration
	}
	// A route is a capacity envelope, not a grant to spend its full maxima
	// in every round. Use the existing generic text-profile wire/token ceiling
	// independently from the bounded strict action payload; actual per-round allocation is
	// derived from the original task's remaining allowance.
	output := min(int64(65536), e.Capacity.OutputTokens, e.Capacity.ContextTokens-1)
	// The maxima are independent for the adaptive marker: a smaller actual
	// input leaves more room for output and vice versa. The allocation and
	// exact Count, not their simultaneous route maxima, must fit the window.
	input := min(int64(1<<20), e.Capacity.InputTokens, e.Capacity.ContextTokens-16, e.PriceMaxInput)
	endpoint := sha256.Sum256([]byte(ai.OfficialOpenAITextEndpoint))
	p := ai.ModelProfile{
		CommerceExecutionVersion: ai.CommerceExecutionLongReplyV2,
		OwnedCommerceAction: ai.OwnedCommerceActionEvidence{
			SchemaVersion: e.SchemaVersion, Capacity: e.Capacity, ReceiptProof: e.ReceiptProof, RegisteredModel: e.Model, ModelVersion: e.ModelVersion,
			CredentialRevision: e.CredentialRevision, RegistrationRevision: e.RegistrationRevision,
			PriceMaxInput: e.PriceMaxInput, InputMicros: e.InputMicros, OutputMicros: e.OutputMicros, CachedMicros: e.CachedMicros,
		},
		ClientName: q.Reference.ID, ConnectionID: e.ConnectionID, ProviderID: "openai",
		AdapterKind: "openai-responses", ModelID: e.Capacity.Snapshot, EndpointIdentityDigest: hex.EncodeToString(endpoint[:]),
		CredentialVersion: e.CredentialReference, RoutingPolicyVersion: rev, AdapterPolicyVersion: ai.PlatformOpenAITextPolicy,
		PromptVersion: protocol.Prompt, OutputSchemaVersion: protocol.Schema, UsageMappingVersion: "openai-text-v1",
		BillingMode: ai.ModelUsageOnly, MaximumPromptTokens: input, MaximumCompletionTokens: output,
		MaximumInputBytes: int(input), MaximumOutputBytes: 64 << 10,
		// The original Run/caller context always wins if shorter; this is the
		// existing generic transport ceiling, not a new per-round time grant.
		DeadlineBound: 2 * time.Minute,
	}
	if c := e.Capacity; c.Bounded() {
		if guide != "" {
			return q, "", ErrNeedsConfiguration
		}
		p.CommerceExecutionVersion = ai.CommerceExecutionBoundedV1
		p.ProviderID, p.EndpointIdentityDigest, p.UsageMappingVersion = c.Provider, c.EndpointDigest, ai.ReferenceTextTotalsV1
		p.AdapterKind, p.AdapterPolicyVersion = c.TextAdapter()
	}
	if q.Source == "platform" {
		base := q.TextProfiles[string(ai.OperationAIWorkbenchChatPlan)]
		if e.Capacity.Snapshot != q.Price.Model || e.InputMicros != q.Price.Rates.InputText || e.OutputMicros != q.Price.Rates.OutputText || e.CachedMicros != q.Price.Rates.CachedInputText {
			return q, "", errors.Join(ErrNeedsConfiguration, ErrCommerceDocumentsRefresh)
		}
		p.ModelID, p.BillingMode, p.OfficialTariff = base.ModelID, base.BillingMode, q.Price
		p.Currency, p.CostPricingVersion = base.Currency, base.CostPricingVersion
		p.InputMicrosPerMillion, p.OutputMicrosPerMillion = base.InputMicrosPerMillion, base.OutputMicrosPerMillion
		p.PlatformTextLimits = base.PlatformTextLimits
		if e.Capacity.Bounded() {
			p.CommerceFXMicros, p.CommerceFXVersion = q.CommerceFXMicros, q.CommerceFXVersion
			if base.PlatformBailianShape() {
				p.PlatformTextLimits = q.TextPurposeSpendLimits[string(ai.OperationAIWorkbenchChatPlan)]
			}
		}
		p.MaximumPromptTokens = min(input, base.MaximumPromptTokens)
		p.MaximumCompletionTokens = min(output, base.MaximumCompletionTokens)
		p.MaximumInputBytes = min(p.MaximumInputBytes, base.MaximumInputBytes)
		p.MaximumOutputBytes = min(p.MaximumOutputBytes, base.MaximumOutputBytes)
		p.DeadlineBound = min(p.DeadlineBound, base.DeadlineBound)
		q.TextPurposeSpendLimits = map[string]ai.TextPurposeSpendLimits{string(ai.OperationCommerceGoalDecision): p.PlatformTextLimits}
		q.TextCapacities = nil
	}
	if guide != "" {
		p.CommerceExecutionVersion = ai.CommerceExecutionExplicitCacheV3
		p.OwnedCommerceAction.CacheGuideSHA = guide
	}
	if !p.CountedCommerceAction() || p.Validate() != nil {
		return q, "", ErrNeedsConfiguration
	}
	q.CommerceConfiguration = nil
	q.Text = &p
	q.TextProfiles = map[string]ai.ModelProfile{string(ai.OperationCommerceGoalDecision): p}
	return q, rev, nil
}
