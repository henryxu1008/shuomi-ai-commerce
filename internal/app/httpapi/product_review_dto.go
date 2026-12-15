package httpapi

import (
	"encoding/base64"
	"encoding/json"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"net/url"
	"regexp"
	"strconv"
	"time"

	"github.com/google/uuid"
	sigjson "sigs.k8s.io/json"
)

const productReviewSchemaVersion = 1
const productReviewCoverage = "product-title-proposals-only"
const productContentReviewSchemaVersion = 2
const productContentReviewCoverage = "product-content-proposals-only"
const maxProductReviewQueryBytes = 1024
const maxProductReviewResponseBytes = 128 << 10

var productReviewLimitPattern = regexp.MustCompile(`^[1-9][0-9]{0,2}$`)

type productReviewInputDTO struct {
	ProductKey  string `json:"product_key"`
	BaseVersion string `json:"base_version"`
}

type productReviewQualityDTO struct {
	Overall               float64 `json:"overall"`
	EvidenceCoverage      float64 `json:"evidence_coverage"`
	RequiredFieldCoverage float64 `json:"required_field_coverage"`
}

type productReviewDecisionDTO struct {
	Action   string `json:"action"`
	Actor    string `json:"actor"`
	Revision string `json:"revision"`
	Before   string `json:"before"`
	After    string `json:"after"`
	At       string `json:"at"`
}

type productReviewReceiptDTO struct {
	ProposalID     string `json:"proposal_id"`
	Revision       string `json:"revision"`
	ProductVersion string `json:"product_version"`
	PublicationID  string `json:"publication_id"`
	Actor          string `json:"actor"`
	At             string `json:"at"`
}

type productReviewViewDTO struct {
	RestoredFrom         *review.PointSource         `json:"restored_from,omitempty"`
	ExecutionMode        *productReviewModeDTO       `json:"execution_mode,omitempty"`
	SellingPointPosition int                         `json:"selling_point_position,omitempty"`
	Content              *review.ContentPayload      `json:"content,omitempty"`
	Execution            *review.ExecutionProvenance `json:"execution,omitempty"`
	PolicyAdoption       *review.PolicyProvenance    `json:"policy_adoption,omitempty"`
	SchemaVersion        int                         `json:"schema_version"`
	Coverage             string                      `json:"coverage"`
	ProposalID           string                      `json:"proposal_id"`
	Owner                string                      `json:"owner"`
	Input                productReviewInputDTO       `json:"input"`
	Before               string                      `json:"before"`
	After                string                      `json:"after"`
	OriginalTitle        string                      `json:"original_title"`
	Policy               string                      `json:"policy"`
	State                string                      `json:"state"`
	Revision             string                      `json:"revision"`
	Evidence             []review.Evidence           `json:"evidence"`
	Quality              productReviewQualityDTO     `json:"quality"`
	Unresolved           []string                    `json:"unresolved"`
	Decisions            []productReviewDecisionDTO  `json:"decisions"`
	ApplyReceipt         *productReviewReceiptDTO    `json:"apply_receipt,omitempty"`
	Knowledge            *productKnowledgeDTO        `json:"knowledge,omitempty"`
}

func marshalProductReviewView(view review.View, projections ...*productKnowledgeDTO) ([]byte, error) {
	var projection *productKnowledgeDTO
	if len(projections) == 1 {
		projection = projections[0]
	}
	return marshalProductReviewProjection(view, projection, nil)
}

func marshalProductReviewProjection(view review.View, projection *productKnowledgeDTO, mode *productReviewModeDTO) ([]byte, error) {
	if err := review.ValidateView(view); err != nil {
		return nil, err
	}
	decisions := make([]productReviewDecisionDTO, len(view.History))
	for index, decision := range view.History {
		if decision.At.IsZero() {
			return nil, review.ErrUnavailable
		}
		decisions[index] = productReviewDecisionDTO{Action: decision.Action, Actor: decision.Actor, Revision: strconv.FormatUint(decision.Revision, 10), Before: decision.Before, After: decision.After, At: decision.At.UTC().Format(time.RFC3339Nano)}
	}
	evidence := append([]review.Evidence{}, view.Evidence...)
	unresolved := append([]string{}, view.Unresolved...)
	dto := productReviewViewDTO{
		Execution:      view.Execution,
		PolicyAdoption: publicReviewPolicy(view.PolicyAdoption),
		Knowledge:      unavailableKnowledge(view.ContextProvenance),
		SchemaVersion:  productReviewSchemaVersion,
		Coverage:       productReviewCoverage,
		ProposalID:     view.ID,
		Owner:          view.Owner,
		Input:          productReviewInputDTO{ProductKey: view.Input.ProductKey, BaseVersion: strconv.FormatUint(view.Input.BaseVersion, 10)},
		Before:         view.Before,
		After:          view.Title,
		OriginalTitle:  view.OriginalTitle,
		Policy:         view.Policy,
		State:          view.State,
		Revision:       strconv.FormatUint(view.Revision, 10),
		Evidence:       evidence,
		Quality:        productReviewQualityDTO{Overall: view.Quality.Overall, EvidenceCoverage: view.Quality.EvidenceCoverage, RequiredFieldCoverage: view.Quality.RequiredFieldCoverage},
		Unresolved:     unresolved,
		Decisions:      decisions,
	}
	if view.Restoration != nil {
		dto.RestoredFrom = &view.Restoration.Source
	}
	if mode != nil && view.Execution != nil && mode.Snapshot == view.Execution.Mode {
		dto.ExecutionMode = mode
	}
	if view.Content != nil {
		dto.SchemaVersion, dto.Coverage = productContentReviewSchemaVersion, productContentReviewCoverage
		content := *view.Content
		dto.SellingPointPosition = content.Selection.SellingPointPosition
		content.Selection = content.Selection.WithoutExecutionConstraints()
		dto.Content = &content
		if view.Execution != nil {
			execution := *view.Execution
			execution.WorkbenchContextRef = agent.WorkbenchContextRef{}
			execution.ContentSelection = execution.ContentSelection.WithoutExecutionConstraints()
			dto.Execution = &execution
		}
	}
	if view.ContextProvenance != nil && projection != nil {
		dto.Knowledge = projection
	}
	if view.Receipt != nil {
		if view.Receipt.At.IsZero() {
			return nil, review.ErrUnavailable
		}
		dto.ApplyReceipt = &productReviewReceiptDTO{ProposalID: view.Receipt.ProposalID, Revision: strconv.FormatUint(view.Receipt.Revision, 10), ProductVersion: strconv.FormatUint(view.Receipt.ProductVersion, 10), PublicationID: view.Receipt.PublicationID, Actor: view.Receipt.Actor, At: view.Receipt.At.UTC().Format(time.RFC3339Nano)}
	}
	return json.Marshal(dto)
}

type productReviewCursorDTO struct {
	Version    int    `json:"v"`
	ProposalID string `json:"proposal_id"`
}

func encodeProductReviewCursor(cursor review.PageCursor) (string, error) {
	if err := (review.PageRequest{Limit: 1, Cursor: &cursor}).Validate(); err != nil {
		return "", err
	}
	wire, err := json.Marshal(productReviewCursorDTO{Version: 1, ProposalID: cursor.ID})
	if err != nil {
		return "", review.ErrInvalid
	}
	return base64.RawURLEncoding.EncodeToString(wire), nil
}

func decodeProductReviewCursor(value string) (review.PageCursor, error) {
	if value == "" || len(value) > 256 {
		return review.PageCursor{}, review.ErrInvalid
	}
	wire, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return review.PageCursor{}, review.ErrInvalid
	}
	var dto productReviewCursorDTO
	violations, err := sigjson.UnmarshalStrict(wire, &dto)
	parsed, idErr := uuid.Parse(dto.ProposalID)
	if err != nil || len(violations) != 0 || dto.Version != 1 || idErr != nil || parsed == uuid.Nil || parsed.String() != dto.ProposalID {
		return review.PageCursor{}, review.ErrInvalid
	}
	cursor := review.PageCursor{ID: dto.ProposalID}
	canonical, err := encodeProductReviewCursor(cursor)
	if err != nil || canonical != value {
		return review.PageCursor{}, review.ErrInvalid
	}
	return cursor, nil
}

func parseProductReviewCollectionQuery(query url.Values) (review.PageRequest, error) {
	for key, values := range query {
		if (key != "view" && key != "limit" && key != "cursor") || len(values) != 1 {
			return review.PageRequest{}, review.ErrInvalid
		}
	}
	view, present := query["view"]
	if !present || len(view) != 1 || view[0] != "actionable" {
		return review.PageRequest{}, review.ErrInvalid
	}
	request := review.PageRequest{Limit: 20}
	if raw, ok := query["limit"]; ok {
		if !productReviewLimitPattern.MatchString(raw[0]) {
			return review.PageRequest{}, review.ErrInvalid
		}
		limit, err := strconv.Atoi(raw[0])
		if err != nil || limit > review.MaxPageSize {
			return review.PageRequest{}, review.ErrInvalid
		}
		request.Limit = limit
	}
	if raw, ok := query["cursor"]; ok {
		cursor, err := decodeProductReviewCursor(raw[0])
		if err != nil {
			return review.PageRequest{}, err
		}
		request.Cursor = &cursor
	}
	return request, request.Validate()
}

func publicReviewPolicy(policy *review.PolicyProvenance) *review.PolicyProvenance {
	if policy == nil {
		return nil
	}
	view := *policy
	view.Execution.WorkbenchContextRef = agent.WorkbenchContextRef{}
	view.Execution.ContentSelection = view.Execution.ContentSelection.WithoutExecutionConstraints()
	return &view
}

type productReviewCollectionItemDTO struct {
	Restoration      bool                             `json:"restoration,omitempty"`
	WorkbenchScoped  bool                             `json:"workbench_scoped,omitempty"`
	Policy           string                           `json:"policy,omitempty"`
	ContentSelection *reviewproposal.ContentSelection `json:"content_selection,omitempty"`
	ProposalID       string                           `json:"proposal_id"`
	ProductKey       string                           `json:"product_key"`
	BaseVersion      string                           `json:"base_version"`
	ProposalRevision string                           `json:"proposal_revision"`
	State            string                           `json:"state"`
}

type productReviewPageDTO struct {
	SchemaVersion int                              `json:"schema_version"`
	Coverage      string                           `json:"coverage"`
	Items         []productReviewCollectionItemDTO `json:"items"`
	NextCursor    *string                          `json:"next_cursor"`
}

func marshalProductReviewPage(page review.Page) ([]byte, error) {
	items := make([]productReviewCollectionItemDTO, len(page.Items))
	content := false
	for index, item := range page.Items {
		if err := review.ValidateCollectionItem(item); err != nil {
			return nil, err
		}
		items[index] = productReviewCollectionItemDTO{ProposalID: item.ID, ProductKey: item.ProductKey, BaseVersion: strconv.FormatUint(item.BaseVersion, 10), ProposalRevision: strconv.FormatUint(item.Revision, 10), State: item.State}
		items[index].Restoration = item.Restoration
		items[index].WorkbenchScoped = item.Execution != nil && !item.Execution.WorkbenchContextRef.Absent()
		if !item.ContentSelection.Absent() {
			selection := item.ContentSelection.WithoutExecutionConstraints()
			items[index].ContentSelection = &selection
			content = true
		}
	}
	if page.NextCursor != nil && len(page.Items) == 0 {
		return nil, review.ErrUnavailable
	}
	var next *string
	if page.NextCursor != nil {
		encoded, err := encodeProductReviewCursor(*page.NextCursor)
		if err != nil {
			return nil, err
		}
		next = &encoded
	}
	version, coverage := productReviewSchemaVersion, productReviewCoverage
	if content {
		version, coverage = productContentReviewSchemaVersion, "product-text-proposals"
		for i := range items {
			if items[i].ContentSelection != nil {
				items[i].Policy = reviewproposal.ContentPolicyVersion
			} else {
				items[i].Policy = "title-review-v1"
			}
		}
	}
	return json.Marshal(productReviewPageDTO{SchemaVersion: version, Coverage: coverage, Items: items, NextCursor: next})
}
