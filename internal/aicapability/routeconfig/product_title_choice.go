package routeconfig

import (
	"context"
	"errors"
	"slices"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
)

// ProductTitlePurpose is a selection, never an invocation operation.
const ProductTitlePurpose = "product.title"
const titleOptimization = string(ai.OperationProductAgentDecision)

func isTitleConsumer(p string) bool { return p == titleOptimization || p == ai.ContentTitle }

func (s SharedModelSelection) hasTitleOverrides() bool {
	_, optimization := s.ModelPurposes[titleOptimization]
	_, generation := s.ModelPurposes[ai.ContentTitle]
	return optimization || generation
}

// A saved title choice can still be removed after the last consumer closes.
func (s *SharedModelService) HasModelPurposeSettings(org string, selection *SharedModelSelection) bool {
	if selection != nil {
		if _, pinned := selection.ModelPurposes[ProductTitlePurpose]; pinned || selection.hasContentSettings() {
			return true
		}
	}
	return len(s.EnabledPurposes(org)) != 0
}

// Keep the individual consumers in the execution catalog. Narrowing a
// deployment must not allow an existing joint pin to be edited from one side.
func (s SharedModelSelection) choicePurposes(enabled []string) ([]string, bool) {
	// Keep the combined invocation in the execution catalog, never as a choice.
	enabled = slices.DeleteFunc(enabled, func(p string) bool { return p == ai.ContentCombined })
	both := slices.Contains(enabled, titleOptimization) && slices.Contains(enabled, ai.ContentTitle)
	_, pinned := s.ModelPurposes[ProductTitlePurpose]
	if !both && !pinned {
		return enabled, false
	}
	choices := slices.DeleteFunc(enabled, isTitleConsumer)
	return append(choices, ProductTitlePurpose), both
}

func (s *SharedModelService) titleQualification(ctx context.Context, org, p string, ref ModelBindingReference, explicit bool) (ModelQualification, error) {
	base, err := s.purposeBase(ctx, org, ModelCategoryText, ref, explicit || registeredText(ref), s.usesTitleScope(org, p))
	if errors.Is(err, ErrNeedsConfiguration) {
		return ModelQualification{OrganizationID: org, Category: ModelCategoryText, Reference: ref, Reason: "OPEN_CONSUMER_MISSING"}, nil
	}
	if err != nil {
		return ModelQualification{}, err
	}
	return s.forPurpose(ctx, org, ai.PurposeOperation(p), base)
}

func (s *SharedModelService) titleCandidate(ctx context.Context, org string, ref ModelBindingReference, explicit bool) (ModelQualification, string, error) {
	content, err := s.titleQualification(ctx, org, ai.ContentTitle, ref, explicit)
	if err != nil || !content.Ready {
		return content, "", err
	}
	title, err := s.titleQualification(ctx, org, titleOptimization, ref, explicit)
	if err != nil || !title.Ready {
		return title, "", err
	}

	// A shared display name alone does not establish an identical payer,
	// account or credential. The two prompts and spending limits can differ.
	a, b := content.TextProfiles[string(ai.OperationProductContentDecision)], title.TextProfiles[titleOptimization]
	if content.Source != title.Source || content.CredentialOwner != title.CredentialOwner ||
		content.Channel != title.Channel || content.Model != title.Model || content.Price != title.Price ||
		a.ClientName != b.ClientName || a.ModelID != b.ModelID || a.ProviderID != b.ProviderID || a.ConnectionID != b.ConnectionID ||
		a.CredentialVersion != b.CredentialVersion || a.EndpointIdentityDigest != b.EndpointIdentityDigest || a.BillingMode != b.BillingMode {
		content.Ready, content.Reason = false, "MODEL_EVIDENCE_MISSING"
		return content, "", nil
	}
	if !explicit {
		return content, "", nil
	}
	first, err := purposeQuote(content, ai.ContentTitle)
	if err != nil {
		return content, "", err
	}
	second, err := purposeQuote(title, titleOptimization)
	if err != nil {
		return content, "", err
	}
	token, err := sharedDigest([]string{ProductTitlePurpose, first, second, a.ConnectionID, a.CredentialVersion, a.EndpointIdentityDigest, content.Source, content.CredentialOwner})
	return content, token, err
}

func (s *SharedModelService) titleRow(ctx context.Context, org string, selection SharedModelSelection, both, fullContent bool) (ModelPurposeRow, error) {
	row := ModelPurposeRow{Purpose: ProductTitlePurpose, Category: ModelCategoryText}
	project := func(p string, item PurposeSelection, explicit bool) (*ModelOption, error) {
		if item.Reference.ID == "" {
			return nil, nil
		}
		q := ModelQualification{Reference: item.Reference, Category: ModelCategoryText, Reason: "OPEN_CONSUMER_MISSING"}
		if both {
			var err error
			if p == ProductTitlePurpose {
				q, _, err = s.titleCandidate(ctx, org, item.Reference, explicit)
			} else {
				q, err = s.titleQualification(ctx, org, p, item.Reference, explicit)
			}
			if err != nil {
				return nil, err
			}
		}
		if !q.Ready {
			if item.Model != "" {
				q.Model, q.ChannelName = item.Model, item.ChannelName
			}
			if q.Model == "" {
				q.Model = "UNKNOWN"
			}
			if q.Channel == "" {
				q.Channel = "UNKNOWN"
			}
		}
		o := textOption(q)
		o.Quote = ""
		return &o, nil
	}
	var err error
	parent, fromAgent := selection.inheritedText(ProductTitlePurpose)
	row.DefaultFromAgent = fromAgent
	row.Default, err = project(ProductTitlePurpose, parent, fromAgent)
	if fromAgent && row.Default != nil && !fullContent {
		row.Default.Ready, row.Default.Reason = false, "OPEN_CONSUMER_MISSING"
	}
	if err != nil {
		return row, err
	}
	if selection.hasTitleOverrides() {
		read := func(p string) (TitleSetting, error) {
			item, specified := selection.specifiedModel(p)
			if !specified {
				item = parent
			}
			current, err := project(p, item, specified || fromAgent)
			if !specified && fromAgent && !fullContent && current != nil {
				current.Ready, current.Reason = false, "OPEN_CONSUMER_MISSING"
			}
			return TitleSetting{Specified: specified, Current: current}, err
		}
		row.Specified, row.SeparateTitleSettings = true, &SeparateTitleSettings{}
		row.SeparateTitleSettings.Optimization, err = read(titleOptimization)
		if err == nil {
			row.SeparateTitleSettings.Generation, err = read(ai.ContentTitle)
		}
		return row, err
	}
	row.Current = row.Default
	if item, ok := selection.ModelPurposes[ProductTitlePurpose]; ok {
		row.Specified = true
		row.Current, err = project(ProductTitlePurpose, item, true)
	}
	return row, err
}

// Called under the same revision and authorization transaction as the other
// business choices. No original override is cleared before both quotes match.
func (s *SharedModelService) chooseTitle(ctx context.Context, tx CredentialReader, org string, selection *SharedModelSelection, in ModelPurposeInput, both bool) error {
	if in.Clear {
		if _, ok := selection.ModelPurposes[ProductTitlePurpose]; !ok && !selection.hasTitleOverrides() {
			return ErrNotFound
		}
		delete(selection.ModelPurposes, ProductTitlePurpose)
	} else {
		if !both {
			return ErrNotFound
		}
		if err := lockModelChoice(ctx, tx, org, *in.Reference); err != nil {
			return err
		}
		q, token, err := s.titleCandidate(ctx, org, *in.Reference, true)
		if err != nil {
			return err
		}
		if !q.Ready {
			return ErrNeedsConfiguration
		}
		if token != in.Quote {
			return ErrConflict
		}
		if selection.ModelPurposes == nil {
			selection.ModelPurposes = make(map[string]PurposeSelection)
		}
		selection.ModelPurposes[ProductTitlePurpose] = PurposeSelection{Reference: q.Reference, Model: q.Model, ChannelName: q.ChannelName}
	}
	delete(selection.ModelPurposes, titleOptimization)
	delete(selection.ModelPurposes, ai.ContentTitle)
	return nil
}
