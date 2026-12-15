package review

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/description"
	"reflect"
	"strconv"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
)

func candidatePolicy(in CandidateInput) (reviewproposal.PolicySnapshot, error) {
	fields := []string{"title"}
	switch in.PolicyVersion {
	case "title-review-v1":
		if !in.ContentSelection.Absent() || in.Execution != nil && !in.Execution.ContentSelection.Absent() {
			return reviewproposal.PolicySnapshot{}, ErrInvalid
		}
	case reviewproposal.ContentPolicyVersion:
		if !in.ContentSelection.Valid() || in.Execution == nil || !in.Execution.Valid() || in.Execution.ContentSelection != in.ContentSelection || in.Execution.Binding.ProductKey != in.Base.ProductKey || in.Execution.Binding.CatalogVersion != strconv.FormatUint(in.Base.BaseVersion, 10) || in.Execution.Binding.PublicationID != in.PublicationID {
			return reviewproposal.PolicySnapshot{}, ErrInvalid
		}
		fields = in.ContentSelection.Fields()
	default:
		return reviewproposal.PolicySnapshot{}, ErrInvalid
	}
	return reviewproposal.PolicySnapshot{Version: in.PolicyVersion, AllowedFields: fields, RequiredFields: fields}, nil
}

func validateIntakeProposal(ctx context.Context, base catalog.ProductSnapshot, source sourcing.SourceEnvelope, in CandidateInput) (reviewproposal.Proposal, error) {
	policy, err := candidatePolicy(in)
	if err != nil {
		return reviewproposal.Proposal{}, err
	}
	if in.PolicyVersion == reviewproposal.ContentPolicyVersion {
		return validateContentProposal(ctx, base, source, in.ContentSelection, in.Candidate)
	}
	proposal, err := reviewproposal.ValidateCandidate(ctx, reviewproposal.Request{Snapshot: base, Source: source, Policy: policy}, in.Candidate)
	if err != nil {
		return proposal, err
	}
	if len(proposal.Changes) != 1 || proposal.Changes[0].Field != "title" || !proposal.Validation.Valid {
		return proposal, ErrInvalid
	}
	return proposal, ValidateTitle(proposal.Changes[0].Value)
}

func encodeContentList(items []string) (string, error) {
	var raw bytes.Buffer
	encoder := json.NewEncoder(&raw)
	encoder.SetEscapeHTML(false)
	if encoder.Encode(items) != nil {
		return "", ErrInvalid
	}
	return strings.TrimSuffix(raw.String(), "\n"), nil
}

func snapshotContentValues(base catalog.ProductSnapshot, selection reviewproposal.ContentSelection) ([]ContentValue, error) {
	values := make([]ContentValue, 0, 4)
	for _, field := range selection.Fields() {
		value := base.Title
		switch field {
		case "description":
			value = description.PlainText(base.Description, base.DescriptionFormat)
		case "selling_points", "seo_keywords":
			items := base.SellingPoints
			if field == "seo_keywords" {
				items = base.SEOKeywords
			}
			var err error
			value, err = encodeContentList(items)
			if err != nil {
				return nil, err
			}
		}
		values = append(values, ContentValue{Field: field, Value: value})
	}
	return orderedContentValues(selection, values, false)
}

func contentPayload(base catalog.ProductSnapshot, selection reviewproposal.ContentSelection, proposal reviewproposal.Proposal) (*ContentPayload, error) {
	before, err := snapshotContentValues(base, selection)
	if err != nil {
		return nil, err
	}
	var values []ContentValue
	for _, change := range proposal.Changes {
		values = append(values, ContentValue{Field: change.Field, Value: change.Value})
	}
	after, err := orderedContentValues(selection, values, true)
	if err != nil {
		return nil, err
	}
	return &ContentPayload{Selection: selection, Before: before, After: after}, nil
}

func contentScopeMatches(in CandidateInput, scope Scope) bool {
	return in.PolicyVersion != reviewproposal.ContentPolicyVersion || in.Execution != nil && in.Execution.Scope.OrganizationID == scope.Org && in.Execution.Scope.ActorID == scope.Actor
}

func validateContentPatch(ctx context.Context, base catalog.PublishedSnapshot, source sourcing.SourceEnvelope, r Record) error {
	if !r.validContentRecord() || base.PublicationID != r.BasePublicationID {
		return ErrConflict
	}
	before, err := snapshotContentValues(base.Snapshot, r.Content.Selection)
	if err != nil || !reflect.DeepEqual(before, r.Content.Before) {
		return ErrConflict
	}
	in := CandidateInput{ContentSelection: r.Content.Selection, Execution: r.Execution, Base: r.Input, PublicationID: r.BasePublicationID, PolicyVersion: r.Policy, Candidate: reviewproposal.Candidate{Changes: r.Original.Changes}}
	if r.Restoration != nil {
		if _, err := validateContentProposal(ctx, base.Snapshot, source, r.Content.Selection, in.Candidate); err != nil {
			return err
		}
	} else if _, err := validateIntakeProposal(ctx, base.Snapshot, source, in); err != nil {
		return err
	}
	_, err = applyContentPatch(base.Snapshot, r.Content.Selection, contentChanges(r.Content.After))
	return err
}

func contentChanges(values []ContentValue) []reviewproposal.FieldChange {
	changes := make([]reviewproposal.FieldChange, 0, len(values))
	for _, value := range values {
		changes = append(changes, reviewproposal.FieldChange{Field: value.Field, Value: value.Value})
	}
	return changes
}
