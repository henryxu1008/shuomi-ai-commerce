package routeconfig

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

// ContentAgentDefault is a configuration key. Inference keeps its actual purpose.
const ContentAgentDefault = "product.content.default"
const ManualProductImagePurpose = "product.image.manual"

// Keep the old selection readable and clearable. The repository checks a
// previously committed idempotency receipt before evaluating new commands.
func retiredPlanningChoice(enabled []string, p string) bool {
	return p == string(ai.OperationAIWorkbenchChatPlan) && slices.Contains(enabled, string(ai.OperationCommerceGoalDecision))
}

func choiceOperation(p string) ai.Operation {
	if p == ContentAgentDefault {
		return ai.OperationProductContentDecision
	}
	return ai.PurposeOperation(p)
}

func (s SharedModelSelection) hasContentSettings() bool {
	_, group := s.ModelPurposes[ContentAgentDefault]
	_, separate := s.ModelPurposes[ai.ContentCombined]
	return group || separate
}

// A title pin covers both operations. An old separate selection stays local
// to its original operation until the administrator unifies them.
func (s SharedModelSelection) specifiedModel(p string) (PurposeSelection, bool) {
	if isTitleConsumer(p) {
		if item, ok := s.ModelPurposes[ProductTitlePurpose]; ok {
			return item, true
		}
	}
	item, ok := s.ModelPurposes[p]
	return item, ok && p != ai.ContentCombined
}

func (s SharedModelSelection) contentDefault(p string) (PurposeSelection, bool) {
	if item, ok := s.ModelPurposes[ContentAgentDefault]; ok &&
		(p == ProductTitlePurpose || p == titleOptimization || ai.PurposeOperation(p) == ai.OperationProductContentDecision) {
		return item, true
	}
	return PurposeSelection{}, false
}

// Only an actual override can use a purpose-specific qualification. Never
// infer the source by comparing references: a pin can equal its parent.
func (s SharedModelSelection) modelChoice(p string) (PurposeSelection, bool) {
	if choice, ok := s.specifiedModel(p); ok {
		return choice, true
	}
	return s.contentDefault(p)
}

func (s SharedModelSelection) inheritedText(p string) (PurposeSelection, bool) {
	if item, ok := s.contentDefault(p); ok {
		return item, true
	}
	return PurposeSelection{Reference: s.Text, Model: s.TextModel, ChannelName: s.TextChannelName}, false
}

func (s *SharedModelService) contentChoiceBlocked(org, p string, saved SharedModelSelection) bool {
	// An independent combined choice still needs explicit release.
	if _, separate := saved.ModelPurposes[ai.ContentCombined]; separate && p == ai.ContentCombined {
		return true
	}
	_, joint := saved.ModelPurposes[ProductTitlePurpose]
	_, parent := saved.contentDefault(p)
	if !parent && !(joint && isTitleConsumer(p)) {
		return false
	}
	enabled := s.EnabledPurposes(org)
	_, pinned := saved.specifiedModel(p)
	return !slices.Contains(enabled, p) || parent && !pinned && !contentFieldsOpen(enabled)
}

type ModelPurposeInput struct {
	ConfirmArtwork   bool                   `json:"confirmArtwork,omitempty"`
	ConfirmCombined  bool                   `json:"confirmCombined,omitempty"`
	ExpectedRevision string                 `json:"expectedRevision"`
	Purpose          string                 `json:"purpose"`
	Reference        *ModelBindingReference `json:"reference"`
	Quote            string                 `json:"quote,omitempty"`
	Clear            bool                   `json:"clear,omitempty"`
}
type TitleSetting struct {
	Specified bool         `json:"specified"`
	Current   *ModelOption `json:"current,omitempty"`
}

type SeparateTitleSettings struct {
	Optimization TitleSetting `json:"optimization"`
	Generation   TitleSetting `json:"generation"`
}

type ModelPurposeRow struct {
	DefaultFromAgent          bool                   `json:"defaultFromAgent,omitempty"`
	ArtworkNeedsConfirmation  bool                   `json:"artworkNeedsConfirmation,omitempty"`
	CombinedNeedsConfirmation bool                   `json:"combinedNeedsConfirmation,omitempty"`
	SeparateTitleSettings     *SeparateTitleSettings `json:"separateTitleSettings,omitempty"`
	Purpose                   string                 `json:"purpose"`
	Category                  ModelCategory          `json:"category"`
	Specified                 bool                   `json:"specified"`
	Current                   *ModelOption           `json:"current,omitempty"`
	Default                   *ModelOption           `json:"default,omitempty"`
}
type ModelPurposeView struct {
	Revision string            `json:"revision"`
	Rows     []ModelPurposeRow `json:"rows"`
	Options  []ModelOption     `json:"options"`
}

func (s *SharedModelService) EnabledPurposes(org string) []string {
	c, ok := s.Catalog.(interface{ ModelOperations(string) []ai.Operation })
	if !ok {
		return nil
	}
	var result []string
	gate, limited := s.Catalog.(interface{ PurposeAllowed(string, string) bool })
	for _, op := range c.ModelOperations(org) {
		for _, p := range ai.OperationPurposes(op) {
			if !limited || gate.PurposeAllowed(org, p) {
				result = append(result, p)
			}
		}
	}
	if c, ok := s.Catalog.(manualImageCatalog); ok && c.ManualProductImagesEnabled(org) {
		result = append(result, ManualProductImagePurpose)
	}
	if s.generation(org) != nil {
		result = append(result, GenerationDefault)
	}
	if contentFieldsOpen(result) {
		result = append(result, ContentAgentDefault)
	}
	return result
}
func contentFieldsOpen(purposes []string) bool {
	for _, p := range ai.OperationPurposes(ai.OperationProductContentDecision) {
		if !slices.Contains(purposes, p) {
			return false
		}
	}
	return true
}
func purposeCategory(op ai.Operation) ModelCategory {
	if ai.VisionTextOperation(op) {
		return ModelCategoryMultimodal
	}
	return ModelCategoryText
}

// Substitute only the effective reference in a private copy. Unrelated
// overrides never participate in a route's frozen category digest.
func (s SharedModelSelection) effective(p string, category ModelCategory) SharedModelSelection {
	if choice, ok := s.modelChoice(p); ok {
		if category == ModelCategoryText {
			s.Text = choice.Reference
			s.TextModel = choice.Model
			s.TextChannelName = choice.ChannelName
		} else if category == ModelCategoryMultimodal {
			s.Multimodal = choice.Reference
		}
	}
	return s
}

func (s *SharedModelService) ReadModelPurpose(ctx context.Context, org string, op ai.Operation, p string) (ModelQualification, string, error) {
	if p == "" && op != ai.OperationProductContentDecision {
		p = string(op)
	}
	if p != "" && (ai.PurposeOperation(p) != op || op == "") {
		return ModelQualification{}, "", ErrInvalid
	}
	if p == "" {
		return s.ReadCategory(ctx, org, purposeCategory(op))
	}
	return s.readCategory(ctx, org, purposeCategory(op), p)
}

func chatVisionConnection(ref ModelBindingReference) string {
	raw, ok := strings.CutPrefix(ref.Version, "vision-v1-")
	conn, version, found := strings.Cut(raw, ".")
	if !ok || !found || !ValidFact(version, 79) || !credential.IsRegisteredConnection(conn) ||
		!ai.IsScopedCommandID("vision-", ref.ID) && !ai.IsScopedCommandID("um-vision-", ref.ID) {
		return ""
	}
	return conn
}

// Business and overview reads can recover the selected anonymous price
// after a restart. Save paths use purposeBase under the original lock.
func (s *SharedModelService) readPurposeBase(ctx context.Context, org string, category ModelCategory, ref ModelBindingReference, explicit, dedicatedTitle bool) (ModelQualification, error) {
	if category == ModelCategoryMultimodal && chatVisionConnection(ref) != "" {
		return s.visionQualification(ctx, org, ref, true)
	}
	return s.purposeBase(ctx, org, category, ref, explicit, dedicatedTitle)
}

// A purpose-only publication may be considered only for an explicit choice.
func (s *SharedModelService) purposeBase(ctx context.Context, org string, category ModelCategory, ref ModelBindingReference, explicit, dedicatedTitle bool) (ModelQualification, error) {
	if dedicatedTitle {
		q, err := s.Catalog.(titleCatalog).QualifyTitle(ctx, org, ref, explicit)
		if errors.Is(err, ErrNeedsConfiguration) {
			return ModelQualification{Category: ModelCategoryText, OrganizationID: org, Reference: ref, Reason: "OPEN_CONSUMER_MISSING"}, nil
		}
		return validateModelQualification(org, ModelCategoryText, ref, q, err)
	}
	if c, ok := s.Catalog.(interface {
		QualifyExplicitText(context.Context, string, ModelBindingReference) (ModelQualification, error)
	}); ok && explicit && category == ModelCategoryText && (PlatformConnection(ref.ID) != "" || OwnedTextConnection(ref) != "") {
		q, err := c.QualifyExplicitText(ctx, org, ref)
		return validateModelQualification(org, category, ref, q, err)
	}
	return s.qualify(ctx, org, category, ref)
}

func (s *SharedModelService) qualifyPurpose(ctx context.Context, org, p string, ref ModelBindingReference) (ModelQualification, error) {
	if CommerceActionConnection(ref) != "" {
		if p != string(ai.OperationCommerceGoalDecision) {
			return ModelQualification{}, ErrNeedsConfiguration
		}
		catalog, ok := s.Catalog.(commerceActionConfigurationCatalog)
		if !ok || !slices.Contains(s.EnabledPurposes(org), p) {
			return ModelQualification{}, ErrNeedsConfiguration
		}
		q, err := catalog.QualifyOwnedCommerceAction(ctx, org, ref)
		if err != nil {
			return q, err
		}
		return validateCommerceActionConfiguration(org, ref, q)
	}
	op := choiceOperation(p)
	q, err := s.purposeBase(ctx, org, purposeCategory(op), ref, true, s.usesTitleScope(org, p))
	if err != nil {
		return q, err
	}
	return s.forPurpose(ctx, org, op, q)
}

type titleCatalog interface {
	UsesTitleScope(string) bool
	ExplicitTitleOptions(string) []ModelOption
	QualifyTitle(context.Context, string, ModelBindingReference, bool) (ModelQualification, error)
}

func (s *SharedModelService) usesTitleScope(org, p string) bool {
	c, ok := s.Catalog.(titleCatalog)
	return ok && p == string(ai.OperationProductAgentDecision) && c.UsesTitleScope(org)
}

func (s *SharedModelService) forPurpose(ctx context.Context, org string, op ai.Operation, q ModelQualification) (ModelQualification, error) {
	ref := q.Reference
	if !q.Ready {
		return q, nil
	}
	if c, ok := s.Catalog.(interface {
		UsesOptionalProjectPlan(string) bool
		QualifyOptionalProjectPlan(context.Context, string, ModelBindingReference) (ModelQualification, error)
	}); op == ai.OperationAIWorkbenchProjectPlan && ok && c.UsesOptionalProjectPlan(org) {
		special, e := c.QualifyOptionalProjectPlan(ctx, org, ref)
		if errors.Is(e, ErrNeedsConfiguration) {
			q.Ready = false
			q.Reason = "OPEN_CONSUMER_MISSING"
			return q, nil
		}
		var err error
		q, err = validateModelQualification(org, ModelCategoryText, ref, special, e)
		if err != nil || !q.Ready {
			return q, err
		}
	}
	if op == ai.OperationCommerceGoalDecision {
		return s.qualifyCommerceDecision(ctx, org, q)
	}
	if op == ai.OperationProductResearchDecision || op == ai.OperationProductSelectionDecision {
		if _, exists := q.TextProfiles[string(op)]; !exists {
			if c, ok := s.Catalog.(interface {
				DecisionFromText(string, ai.Operation, ModelQualification) ModelQualification
			}); ok {
				q = c.DecisionFromText(org, op, q)
				return validateModelQualification(org, ModelCategoryText, ref, q, nil)
			}
		}
	}
	if q.Category == ModelCategoryMultimodal && chatVisionConnection(ref) != "" {
		profile, ok := q.TextProfiles[string(op)]
		if !ok || ai.VisionPurpose(profile.PromptVersion, profile.OutputSchemaVersion) != op {
			q.Ready = false
			q.Reason = "OPEN_CONSUMER_MISSING"
			return q, nil
		}
		q.Text = &profile
		q.ProfileVersion, _ = profile.Digest()
	}
	capacity := q.TextCapacities[string(op)]
	profile := q.TextProfiles[string(op)]
	// General skill drafts use fixed limits. The optional title skill retains
	// its own estimate gate after the adapter policy is selected.
	if op == ai.OperationAIWorkbenchChatIntent && profile.RequiresWorkbenchSkillBudget() {
		if q.CredentialOwner != credential.PlatformOwner || !capacity.AllowsWorkbenchSkillEstimate(profile, op, q.TextPurposeSpendLimits[string(op)], time.Now()) {
			q.Ready = false
			q.Reason = "MODEL_EVIDENCE_MISSING"
		}
	} else if op != ai.OperationAIWorkbenchSkillAuthoring && capacity != (ai.TextCapacityEvidence{}) && !capacity.CurrentAt(time.Now()) {
		q.Ready = false
		q.Reason = "MODEL_EVIDENCE_MISSING"
	}
	if _, ok := q.TextProfiles[string(op)]; !ok {
		q.Ready = false
		q.Reason = "OPEN_CONSUMER_MISSING"
	}
	return q, nil
}

// CommerceProtocolReceiptRevision identifies a route whose original test
// recorded the protocol alone. A reply lookup may reproduce this identity
// without a warm model card. It grants neither selection nor execution.
func CommerceProtocolReceiptRevision(org string, ref ModelBindingReference, proof string) (string, error) {
	if !credential.ValidID(org) || org == credential.PlatformOwner || CommerceActionConnection(ref) == "" || !ai.IsScopedCommandID("ability-", proof) {
		return "", ErrNeedsConfiguration
	}
	return sharedDigest(struct {
		Org, Purpose string
		Ref          ModelBindingReference
		ReceiptProof string
	}{org, string(ai.OperationCommerceGoalDecision), ref, proof})
}

func purposeQuote(q ModelQualification, p string) (string, error) {
	if !q.Ready {
		return "", ErrNeedsConfiguration
	}
	if q.CommerceConfiguration != nil {
		if p != string(ai.OperationCommerceGoalDecision) || !q.CommerceConfiguration.Valid(time.Now()) {
			return "", ErrNeedsConfiguration
		}
		evidence := *q.CommerceConfiguration
		if platformCommerceBase(q) {
			return sharedDigest(struct {
				Org, Purpose, Profile, Bound, Proof string
				Ref                                 ModelBindingReference
				Plan                                ai.ModelProfile
			}{q.OrganizationID, p, q.ProfileVersion, q.BoundEvidenceVersion, evidence.ReceiptProof, q.Reference, q.TextProfiles[string(ai.OperationAIWorkbenchChatPlan)]})
		}
		if evidence.OriginWithoutCapacity {
			return CommerceProtocolReceiptRevision(q.OrganizationID, q.Reference, evidence.ReceiptProof)
		}
		return sharedDigest(struct {
			Org, Purpose string
			Ref          ModelBindingReference
			Evidence     CommerceActionConfiguration
		}{q.OrganizationID, p, q.Reference, evidence})
	}
	op := string(choiceOperation(p))
	return sharedDigest(struct {
		Org, Purpose   string
		Ref            ModelBindingReference
		Price          ai.OfficialModelTariff
		Profile, Bound string
		Capacity       ai.TextCapacityEvidence
		Limits         ai.TextPurposeSpendLimits
		Planning       ai.PlanningTokenBounds
		SellingProof   string
	}{q.OrganizationID, p, q.Reference, q.Price, q.ProfileVersion, q.BoundEvidenceVersion, q.TextCapacities[op], q.TextPurposeSpendLimits[op], q.StrictProductPlanningBounds, q.ProjectSellingPointsProofVersion})
}

func (s *SharedModelService) ModelPurposes(ctx context.Context, org, p string) (ModelPurposeView, error) {
	result := ModelPurposeView{Rows: []ModelPurposeRow{}, Options: []ModelOption{}}
	if s == nil || s.Repository == nil || !ValidFact(org, 128) {
		return result, ErrUnavailable
	}
	choice, version, err := readSharedSnapshot(ctx, s.Repository, Scope{OrganizationID: org, Capability: SharedModelCapability})
	if err != nil {
		return result, err
	}
	result.Revision = version
	enabled := s.EnabledPurposes(org)
	fullContent := contentFieldsOpen(enabled)
	purposes, bothTitles := choice.choicePurposes(enabled)
	if !fullContent && choice.hasContentSettings() {
		// A narrowed deployment can only release an existing choice.
		purposes = append(purposes, ContentAgentDefault)
	}
	if p != "" {
		if !slices.Contains(purposes, p) {
			return result, ErrNotFound
		}
		purposes = []string{p}
	}
	type cacheKey struct {
		category       ModelCategory
		ref            ModelBindingReference
		explicit       bool
		dedicatedTitle bool
	}
	qualified := make(map[cacheKey]ModelQualification)
	for _, key := range purposes {
		if key == ProductTitlePurpose {
			row, e := s.titleRow(ctx, org, choice, bothTitles, fullContent)
			if e != nil {
				return result, e
			}
			result.Rows = append(result.Rows, row)
			continue
		}
		if generationPurpose(key) {
			images, e := s.generation(org).GenerationImages(ctx, org, p != "")
			if e != nil {
				return result, e
			}
			generation := make([]ModelOption, 0, len(images))
			for _, image := range images {
				option, e := generationOption(org, image)
				if e != nil {
					return result, e
				}
				generation = append(generation, option)
			}
			result.Rows = append(result.Rows, generationChoice(choice, generation))
			if p == key {
				result.Options = generation
			}
			continue
		}
		if key == ManualProductImagePurpose {
			row, opts, e := s.manualImageChoices(ctx, org, choice, p == key)
			if e != nil {
				return result, e
			}
			result.Rows = append(result.Rows, row)
			if p == key {
				result.Options = opts
			}
			continue
		}
		cat := purposeCategory(choiceOperation(key))
		item, specified := choice.ModelPurposes[key]
		row := ModelPurposeRow{Purpose: key, Category: cat, Specified: specified}
		if key == ContentAgentDefault {
			_, row.CombinedNeedsConfirmation = choice.ModelPurposes[ai.ContentCombined]
		}
		project := func(ref ModelBindingReference, name, model string, explicit bool) (*ModelOption, error) {
			if ref.ID == "" {
				return nil, nil
			}
			if key == string(ai.OperationCommerceGoalDecision) && explicit && CommerceActionConnection(ref) != "" {
				q, e := s.qualifyPurpose(ctx, org, key, ref)
				if e != nil {
					return nil, e
				}
				if !q.Ready && model != "" {
					q.ChannelName, q.Model = name, model
				}
				opt := textOption(q)
				return &opt, nil
			}
			if key == string(ai.OperationCommerceGoalDecision) && !explicit {
				action, handled, e := s.defaultConversation(ctx, org, choice)
				if e != nil {
					return nil, e
				}
				if handled {
					if action.Reference.ID == "" {
						return nil, nil
					}
					if !action.Ready {
						action.ChannelName, action.Model = name, model
					}
					opt := textOption(action)
					opt.Quote = ""
					return &opt, nil
				}
			}
			k := cacheKey{cat, ref, explicit || key == string(ai.OperationCommerceGoalDecision) || cat == ModelCategoryText && registeredText(ref), s.usesTitleScope(org, key)}
			base, ok := qualified[k]
			if !ok {
				var err error
				base, err = s.readPurposeBase(ctx, org, cat, ref, k.explicit, k.dedicatedTitle)
				if err != nil {
					return nil, err
				}
				qualified[k] = base
			}
			q, e := s.forPurpose(ctx, org, choiceOperation(key), base)
			if e != nil {
				return nil, e
			}
			// Older generic categories without a matching action registration
			// do not opt in to the counted Chat route.
			if !explicit && q.CommerceConfiguration != nil {
				return nil, nil
			}
			if !q.Ready && model != "" {
				q.ChannelName = name
				q.Model = model
			}
			opt := textOption(q)
			opt.PlainChatReady = q.Ready && key == string(ai.OperationAIWorkbenchChatPlan) && q.PlainChatReady
			opt.Quote = ""
			return &opt, nil
		}
		var parent PurposeSelection
		if cat == ModelCategoryText {
			parent, row.DefaultFromAgent = choice.inheritedText(key)
		} else {
			parent.Reference, _ = choice.reference(cat)
		}
		row.Default, err = project(parent.Reference, parent.ChannelName, parent.Model, row.DefaultFromAgent)
		if err != nil {
			return result, err
		}
		if row.DefaultFromAgent && !fullContent && row.Default != nil {
			row.Default.Ready, row.Default.Reason = false, "OPEN_CONSUMER_MISSING"
		}
		row.Current = row.Default
		if specified {
			row.Current, err = project(item.Reference, item.ChannelName, item.Model, true)
			if err != nil {
				return result, err
			}
		}
		if key == ContentAgentDefault && !fullContent {
			for _, option := range []*ModelOption{row.Current, row.Default} {
				if option != nil {
					option.Ready, option.Reason = false, "OPEN_CONSUMER_MISSING"
				}
			}
		}
		result.Rows = append(result.Rows, row)
	}
	if retiredPlanningChoice(enabled, p) || p == "" || p == ProductTitlePurpose && !bothTitles || generationPurpose(p) || p == ManualProductImagePurpose || p == ContentAgentDefault && !fullContent {
		return result, nil
	}
	cat := result.Rows[0].Category
	// A single owned draft can have both an action receipt and an ordinary
	// text receipt. They are separate proofs, not separate models in Chat.
	type draftKey struct{ connection, version, model string }
	var actionDrafts map[draftKey]bool
	if p == string(ai.OperationCommerceGoalDecision) {
		if catalog, ok := s.Catalog.(commerceActionConfigurationCatalog); ok {
			candidates, err := catalog.CommerceActionChoices(ctx, org)
			if err != nil {
				return result, err
			}
			actionDrafts = make(map[draftKey]bool, len(candidates))
			for _, candidate := range candidates {
				q, e := validateCommerceActionConfiguration(org, candidate.Reference, candidate)
				if e != nil {
					return result, e
				}
				conn, version := CommerceActionRegistration(q.Reference)
				actionDrafts[draftKey{conn, version, q.Model}] = true
				option := textOption(q)
				if q.Ready {
					option.Quote, e = purposeQuote(q, p)
					if e != nil {
						return result, e
					}
				}
				result.Options = append(result.Options, option)
			}
		}
	}
	if cat == ModelCategoryMultimodal {
		rows, err := s.visionChoices(ctx, org, "", true)
		if err != nil {
			return result, err
		}
		for _, candidate := range rows {
			q, err := s.forPurpose(ctx, org, choiceOperation(p), candidate)
			if err != nil {
				return result, err
			}
			if !q.Ready {
				continue
			}
			option := textOption(q)
			option.Quote, err = purposeQuote(q, p)
			if err != nil {
				return result, err
			}
			result.Options = append(result.Options, option)
		}
	}
	options, err := s.optionsForCategory(ctx, org, cat)
	if err != nil {
		return result, err
	}
	if s.usesTitleScope(org, p) {
		for _, extra := range s.Catalog.(titleCatalog).ExplicitTitleOptions(org) {
			if !slices.ContainsFunc(options, func(o ModelOption) bool { return o.Category == cat && o.Reference == extra.Reference }) {
				options = append(options, extra)
			}
		}
	}
	for _, candidate := range options {
		if candidate.Category != cat {
			continue
		}
		if p == ProductTitlePurpose {
			q, token, e := s.titleCandidate(ctx, org, candidate.Reference, true)
			if e != nil {
				return result, e
			}
			if q.Ready {
				option := textOption(q)
				option.Quote = token
				result.Options = append(result.Options, option)
			}
			continue
		}
		q, e := s.qualifyPurpose(ctx, org, p, candidate.Reference)
		if e != nil {
			return result, e
		}
		if !q.Ready {
			// Only suppress a redundant unavailable text row. Independently
			// qualified routes and saved selections keep their own references.
			if actionDrafts != nil && q.Source == "enterprise" {
				conn, version := OwnedTextRegistration(q.Reference)
				if conn != "" && actionDrafts[draftKey{conn, version, q.Model}] {
					continue
				}
			}
			// Listed accounts are already tenant-visible. Show why this model cannot be selected,
			// without an executable quote or identity of a withdrawn publication.
			if p == string(ai.OperationCommerceGoalDecision) && !q.UnregisteredPlaceholder && q.Model != "" && q.Model != "UNKNOWN" && q.Reason != "PLATFORM_ACCESS_WITHDRAWN" && q.Reason != "PLATFORM_BINDING_REPLACED" {
				option := textOption(q)
				result.Options = append(result.Options, option)
			}
			continue
		}
		option := textOption(q)
		option.PlainChatReady = p == string(ai.OperationAIWorkbenchChatPlan) && q.PlainChatReady
		option.Quote, err = purposeQuote(q, p)
		if err != nil {
			return result, err
		}
		result.Options = append(result.Options, option)
	}
	return result, nil
}

func (s *SharedModelService) ChooseModelPurpose(ctx context.Context, org, actor, key string, input ModelPurposeInput, authorize func(context.Context) error) (Revision, error) {
	if s == nil || s.Repository == nil || authorize == nil || !ValidFact(org, 128) || !ValidFact(actor, 128) || !ValidFact(key, 128) ||
		!ValidFact(input.ExpectedRevision, 128) || !ValidModelChoicePurpose(input.Purpose) || input.Clear != (input.Reference == nil) ||
		input.Clear && input.Quote != "" || input.Reference != nil && (!validReference(*input.Reference) || !ValidFact(input.Quote, 128)) {
		return Revision{}, ErrInvalid
	}
	scope := Scope{OrganizationID: org, Capability: SharedModelCapability}
	fp, err := sharedDigest(struct {
		Operation string
		Scope     Scope
		Actor     string
		Input     ModelPurposeInput
	}{"choose-model-purpose", scope, actor, input})
	if err != nil {
		return Revision{}, err
	}
	cmd := Command{Scope: scope, ActorID: actor, Key: key, Fingerprint: fp, Input: Input{ExpectedRevision: input.ExpectedRevision}, AuthorizeWrite: authorize}
	return s.Repository.Publish(ctx, cmd, func(tx CredentialReader, _ string) (Payload, error) {
		reader, ok := tx.(CurrentReader)
		if !ok {
			if tx != nil {
				return Payload{}, ErrUnavailable
			}
			reader = s.Repository
		}
		old, version, err := readSharedSnapshot(ctx, reader, scope)
		if err != nil {
			return Payload{}, err
		}
		if input.ExpectedRevision != version {
			return Payload{}, ErrConflict
		}
		enabled := s.EnabledPurposes(org)
		if !input.Clear && retiredPlanningChoice(enabled, input.Purpose) {
			return Payload{}, ErrNotFound
		}
		purposes, bothTitles := old.choicePurposes(enabled)
		if !slices.Contains(purposes, input.Purpose) && !(input.Clear && input.Purpose == ContentAgentDefault && old.hasContentSettings()) {
			return Payload{}, ErrNotFound
		}
		// Older forms must not release an override they never displayed.
		_, artwork := old.ModelPurposes[ArtworkPurpose]
		if input.ConfirmArtwork != (input.Purpose == GenerationDefault && artwork) {
			return Payload{}, ErrConflict
		}
		_, separate := old.ModelPurposes[ai.ContentCombined]
		if input.ConfirmCombined != (input.Purpose == ContentAgentDefault && separate) {
			return Payload{}, ErrConflict
		}
		old.ModelPurposes = maps.Clone(old.ModelPurposes)
		if input.Purpose == ProductTitlePurpose {
			if err := s.chooseTitle(ctx, tx, org, &old, input, bothTitles); err != nil {
				return Payload{}, err
			}
		} else if input.Clear {
			if _, ok := old.ModelPurposes[input.Purpose]; !ok && !input.ConfirmCombined && !input.ConfirmArtwork {
				return Payload{}, ErrNotFound
			}
			delete(old.ModelPurposes, input.Purpose)
		} else if generationPurpose(input.Purpose) || input.Purpose == ManualProductImagePurpose {
			var selected PurposeSelection
			if generationPurpose(input.Purpose) {
				selected, err = s.lockGenerationChoice(ctx, tx, org, input)
			} else {
				selected, err = s.lockManualImageChoice(ctx, tx, org, input)
			}
			if err != nil {
				return Payload{}, err
			}
			if old.ModelPurposes == nil {
				old.ModelPurposes = make(map[string]PurposeSelection)
			}
			old.ModelPurposes[input.Purpose] = selected
		} else {
			if err := lockModelChoice(ctx, tx, org, *input.Reference); err != nil {
				return Payload{}, err
			}
			q, err := s.qualifyPurpose(ctx, org, input.Purpose, *input.Reference)
			if err != nil {
				return Payload{}, err
			}
			token, err := purposeQuote(q, input.Purpose)
			if err != nil {
				return Payload{}, err
			}
			if token != input.Quote {
				return Payload{}, ErrConflict
			}
			if old.ModelPurposes == nil {
				old.ModelPurposes = make(map[string]PurposeSelection)
			}
			old.ModelPurposes[input.Purpose] = PurposeSelection{Reference: q.Reference, Model: q.Model, ChannelName: q.ChannelName}
		}
		if input.ConfirmArtwork {
			delete(old.ModelPurposes, ArtworkPurpose)
		}
		if input.ConfirmCombined {
			delete(old.ModelPurposes, ai.ContentCombined)
		}
		if err := old.Validate(); err != nil {
			return Payload{}, err
		}
		return Payload{SharedModels: &old, ModelPurposeCommand: input.Purpose}, nil
	})
}
