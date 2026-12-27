// Package collection owns actor-private product batches and immutable source references.
package collection

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
)

const (
	PermissionRead         = "workbench.collection.read"
	PermissionManage       = "workbench.collection.manage"
	Timeout                = 10 * time.Second
	MaxPayloadBytes        = 2 << 20
	MaxDetailResponseBytes = 3 << 20
)

var (
	ErrInvalid         = errors.New("invalid collection request")
	ErrForbidden       = errors.New("collection permission denied")
	ErrNotFound        = errors.New("collection resource not found")
	ErrConflict        = errors.New("collection revision or operation conflict")
	ErrUnknown         = errors.New("collection commit outcome unknown")
	ErrUnavailable     = errors.New("collection dependency unavailable")
	ErrStorageExceeded = errors.New("enterprise storage capacity exceeded")
)

type Scope struct{ OrganizationID, ActorID, MemberID string }

func (s Scope) Validate() error {
	if !authidentity.IsBoundedIdentifier(s.OrganizationID) || !authidentity.IsBoundedIdentifier(s.ActorID) || !authidentity.IsBoundedIdentifier(s.MemberID) {
		return ErrForbidden
	}
	return nil
}

type Batch struct {
	ID                       string `json:"id"`
	Name                     string `json:"name"`
	Kind                     string `json:"kind"`
	Revision                 int64  `json:"revision"`
	Count                    int64  `json:"count"`
	ListingTransferSupported bool   `json:"supplyTransferSupported" gorm:"-"`
	// Only mixed batches need a choice of eligible source kinds.
	SelectableSourceKinds []string   `json:"selectableSourceKinds,omitempty" gorm:"-"`
	CreatedAt             time.Time  `json:"createdAt"`
	ArchivedAt            *time.Time `json:"archivedAt,omitempty"`
}
type Source struct {
	ProductKey    string `json:"productKey"`
	PublicationID string `json:"publicationId"`
	Version       uint64 `json:"version,string"`
	OperationID   string `json:"operationId,omitempty"`
	Kind          string `json:"kind"`
}
type Item struct {
	ID           string     `json:"id"`
	BatchID      string     `json:"batchId"`
	Source       Source     `json:"source"`
	Revision     int64      `json:"revision"`
	CreatedAt    time.Time  `json:"createdAt"`
	ArchivedAt   *time.Time `json:"archivedAt,omitempty"`
	Title        string     `json:"title,omitempty"`
	ThumbnailURL string     `json:"thumbnailUrl,omitempty"`
}
type ItemDetail struct {
	Item         Item                    `json:"item"`
	Product      catalog.ProductSnapshot `json:"product"`
	SourceQuotes *SourceQuotes           `json:"sourceQuotes,omitempty"`
}

type SourcePrice = sourcing.SourcePrice
type SourceQuotes struct {
	State         string        `json:"state"`
	PublicationID string        `json:"publicationId,omitempty"`
	Version       uint64        `json:"version,omitempty,string"`
	Prices        []SourcePrice `json:"prices,omitempty"`
}

type SourceQuoteReader interface {
	ReadSourceQuotes(context.Context, Scope, Source) (SourceQuotes, error)
}
type Query struct {
	After, Keyword string
	Limit          int
}

func (q Query) Validate() error {
	if q.Limit < 1 || q.Limit > 100 || len(q.Keyword) > 80 || !utf8.ValidString(q.Keyword) || strings.ContainsAny(q.Keyword, "\x00\r\n") || q.After != "" && !ValidID(q.After) {
		return ErrInvalid
	}
	return nil
}

type Page[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"nextCursor,omitempty"`
	Total      int64  `json:"total"`
}
type OwnProduct struct {
	Title             string            `json:"title"`
	Description       string            `json:"description"`
	DescriptionFormat string            `json:"descriptionFormat,omitempty"`
	Brand             string            `json:"brand,omitempty"`
	Attributes        map[string]string `json:"attributes,omitempty"`
	Variants          []OwnVariant      `json:"variants,omitempty"`
	Images            []string          `json:"images"`
}
type OwnVariant struct {
	SourceID   string                `json:"sourceId"`
	Title      string                `json:"title"`
	SKU        string                `json:"sku"`
	Attributes map[string]string     `json:"attributes"`
	Currency   string                `json:"currency"`
	Price      float64               `json:"price"`
	Stock      *int                  `json:"stock,omitempty"`
	Images     []string              `json:"images,omitempty"`
	Packaging  *catalog.SKUPackaging `json:"packaging,omitempty"`
}
type Mutation struct {
	Action                string       `json:"action"`
	BatchID               string       `json:"batchId,omitempty"`
	ItemID                string       `json:"itemId,omitempty"`
	TargetBatchID         string       `json:"targetBatchId,omitempty"`
	ExpectedRevision      int64        `json:"expectedRevision,omitempty"`
	ExpectedSourceVersion uint64       `json:"expectedSourceVersion,omitempty,string"`
	ExpectedPublicationID string       `json:"expectedPublicationId,omitempty"`
	Name                  string       `json:"name,omitempty"`
	SourceOperationID     string       `json:"sourceOperationId,omitempty"`
	Product               *OwnProduct  `json:"product,omitempty"`
	Products              []OwnProduct `json:"products,omitempty"`
	stockFieldsVerified   bool
}

// WithVerifiedStockFields is set by the strict Collection ingress after
// checking that any supplied stock is explicitly numeric.
func (m Mutation) WithVerifiedStockFields() Mutation {
	m.stockFieldsVerified = true
	return m
}

const PODShopifyDraftSourcePlatform = "pod_shopify_draft"

func IsPODShopifyDraftProductKey(key string) bool {
	p := "user_input:" + PODShopifyDraftSourcePlatform + ":"
	return strings.HasPrefix(key, p) && ValidID(strings.TrimPrefix(key, p))
}

type Command struct {
	// PODShopifyDraftWriteGuard is server-local authority; the generic mutation handler never accepts it.
	PODShopifyDraftWriteGuard func(context.Context) error
	// Only internal artwork adoption consumes this gate, after receipt lookup
	// and before a new Product UoW write. It is never a transport parameter.
	ArtworkWriteGuard           func(context.Context) error `json:"-"`
	Scope                       Scope
	Key, OperationID, InputHash string
	Mutation                    Mutation
	Source                      *Source
	Envelope                    *sourcing.SourceEnvelope
	Envelopes                   []sourcing.SourceEnvelope
}
type Receipt struct {
	OperationID string `json:"operationId"`
	BatchID     string `json:"batchId,omitempty"`
	ItemID      string `json:"itemId,omitempty"`
	Revision    int64  `json:"revision"`
	Replayed    bool   `json:"replayed"`
}
type Authorizer interface {
	Authorize(context.Context, string) (Scope, error)
}
type Repository interface {
	Execute(context.Context, Command) (Receipt, error)
	ReadOperation(context.Context, Scope, string) (Receipt, error)
	ListBatches(context.Context, Scope, Query) (Page[Batch], error)
	ReadBatch(context.Context, Scope, string) (Batch, error)
	ListItems(context.Context, Scope, string, Query) (Page[Item], error)
	ReadItem(context.Context, Scope, string) (Item, error)
}

func ValidID(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id != uuid.Nil && id.String() == value
}

const SourceSHEINUSData = "shein_us_data"

func ValidSourceKind(value string) bool {
	return value == "own" || value == "acquisition" || value == "market" || value == "sds_template" || value == "sds_finished" || value == "amazon_data" || value == "custom_dataset" || value == SourceSHEINUSData
}
func StableID(parts ...string) string {
	data, _ := json.Marshal(parts)
	return uuid.NewSHA1(uuid.NameSpaceURL, data).String()
}
func Digest(value any) string {
	data, _ := json.Marshal(value)
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

// OwnEnvelope records user-declared evidence. Images are candidates, never approvals.
func OwnEnvelope(id string, input OwnProduct) (sourcing.SourceEnvelope, error) {
	if !ValidID(id) || validateOwnProduct(input) != nil {
		return sourcing.SourceEnvelope{}, ErrInvalid
	}
	raw, err := json.Marshal(input)
	if err != nil || len(raw) > MaxPayloadBytes || !utf8.Valid(raw) {
		return sourcing.SourceEnvelope{}, ErrInvalid
	}
	envelope := sourcing.SourceEnvelope{Identity: sourcing.SourceIdentity{SourceType: "user_input", SourcePlatform: "own_product", SourceID: id}, RawReference: sourcing.RawSourceReference{ReferenceType: "user_input", ReferenceID: id, Checksum: sourcing.RawSnapshotChecksum(string(raw))}, ProductCandidate: sourcing.ProductCandidate{Title: input.Title, Description: input.Description, DescriptionFormat: input.DescriptionFormat, Brand: input.Brand, Attributes: input.Attributes}}
	for _, variant := range input.Variants {
		candidate := sourcing.ProductVariantCandidate{SourceID: variant.SourceID, Title: variant.Title, SKU: variant.SKU, Attributes: variant.Attributes, Currency: variant.Currency, Price: variant.Price, Packaging: catalog.CloneSKUPackaging(variant.Packaging)}
		if variant.Stock != nil {
			candidate.Stock = *variant.Stock
		}
		for index, value := range variant.Images {
			candidate.Images = append(candidate.Images, sourcing.AssetCandidate{SourceID: StableID(id, variant.SourceID, value), URL: value, MediaType: "image", Role: map[bool]string{true: "main", false: "detail"}[index == 0]})
		}
		envelope.ProductCandidate.Variants = append(envelope.ProductCandidate.Variants, candidate)
	}
	for index, value := range input.Images {
		parsed, err := url.Parse(value)
		if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" || parsed.User != nil || parsed.Fragment != "" || len(value) > 2048 {
			return sourcing.SourceEnvelope{}, ErrInvalid
		}
		envelope.AssetCandidates = append(envelope.AssetCandidates, sourcing.AssetCandidate{SourceID: StableID(id, value), URL: value, MediaType: "image", Role: map[bool]string{true: "main", false: "detail"}[index == 0]})
	}
	normalized, err := sourcing.NormalizePublicationEnvelope(envelope)
	if err != nil {
		return sourcing.SourceEnvelope{}, err
	}
	encoded, err := json.Marshal(normalized)
	if err != nil || len(encoded) > sourcing.MaxEncodedEnvelopeBytes {
		return sourcing.SourceEnvelope{}, ErrInvalid
	}
	return normalized, nil
}
