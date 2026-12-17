package shopify

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/httpimage"
)

const (
	draftOriginalHost      = "shopify-shop-assets.storage.googleapis.com"
	draftMediaLimit        = 60
	draftMediaVariantLimit = 30
	draftMediaProofLimit   = 30
)

const draftMediaQueryStart = `query InspectDraftMedia($id: ID!, $mediaLimit: Int!, $variantLimit: Int!) {
  product(id: $id) {
    id status title
    media(first: $mediaLimit`
const draftMediaQueryEnd = `) {
      pageInfo { hasNextPage }
      nodes { id status mediaContentType ... on MediaImage { originalSource { url fileSize } } }
    }
    variants(first: $variantLimit) {
      pageInfo { hasNextPage }
      nodes {
        id sku selectedOptions { name value }
        media(first: 10) { pageInfo { hasNextPage } nodes { id } }
      }
    }
  }
}`

const inspectDraftMediaQuery = draftMediaQueryStart + draftMediaQueryEnd
const newDraftMediaQuery = draftMediaQueryStart + `, sortKey: POSITION` + draftMediaQueryEnd

type DraftMediaFingerprint struct {
	Size int64
	Hash [32]byte
}

type DraftMediaState string

const (
	DraftMediaPresent    DraftMediaState = "present"
	DraftMediaMissing    DraftMediaState = "missing"
	DraftMediaUnverified DraftMediaState = "unverified"
)

type DraftMediaMatch struct {
	State   DraftMediaState
	MediaID string
}

type DraftMediaOption struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type DraftMediaVariant struct {
	ID       string
	SKU      string
	Options  []DraftMediaOption
	MediaIDs []string
}

type DraftGalleryEvidence struct {
	ID, Type, Status string
	DraftMediaFingerprint
}

type DraftMediaEvidence struct {
	ID, Title string
	Gallery   []DraftGalleryEvidence
	Variants  []DraftMediaVariant
}

// MatchOriginals uses the same read evidence without fetching any media again.
func (e DraftMediaEvidence) MatchOriginals(proofs []DraftMediaFingerprint) []DraftMediaMatch {
	originals := make([]draftOriginal, 0, len(e.Gallery))
	for _, media := range e.Gallery {
		if media.Type == "IMAGE" {
			originals = append(originals, draftOriginal{mediaID: media.ID, size: media.Size, hash: media.Hash})
		}
	}
	matches := make([]DraftMediaMatch, len(proofs))
	for i, proof := range proofs {
		matches[i] = matchDraftOriginal(proof, originals)
	}
	return matches
}

type DraftMediaObservation struct {
	ID           string
	Title        string
	GalleryCount int
	Variants     []DraftMediaVariant
	// Images are ordered as the supplied fingerprints.
	Images []DraftMediaMatch
}

// ParseDraftMediaProduct turns a selected shop's own admin link or a numeric
// product ID into the only identifier that can reach the GraphQL client.
func ParseDraftMediaProduct(input, verifiedDomain string) (string, error) {
	if len(input) > 512 || !shopDomainPattern.MatchString(verifiedDomain) {
		return "", ErrInvalidRequest
	}
	number := strings.TrimSpace(input)
	if strings.HasPrefix(number, "https://") {
		parsed, err := url.Parse(number)
		if err != nil || parsed.User != nil || parsed.RawPath != "" {
			return "", ErrInvalidRequest
		}
		var prefix string
		switch parsed.Host {
		case verifiedDomain:
			prefix = "/admin/products/"
		case "admin.shopify.com":
			prefix = "/store/" + strings.TrimSuffix(verifiedDomain, ".myshopify.com") + "/products/"
		default:
			return "", ErrInvalidRequest
		}
		var ok bool
		if number, ok = strings.CutPrefix(parsed.Path, prefix); !ok {
			return "", ErrInvalidRequest
		}
	}
	id := "gid://shopify/Product/" + number
	if !validGID(id, "Product") {
		return "", ErrInvalidRequest
	}
	return id, nil
}

type draftMediaPage[T any] struct {
	PageInfo struct {
		HasNextPage *bool `json:"hasNextPage"`
	} `json:"pageInfo"`
	Nodes []T `json:"nodes"`
}

func (p draftMediaPage[T]) complete(limit int) bool {
	return p.PageInfo.HasNextPage != nil && !*p.PageInfo.HasNextPage && p.Nodes != nil && len(p.Nodes) <= limit
}

type draftGalleryMedia struct {
	ID               string `json:"id"`
	Status           string `json:"status"`
	MediaContentType string `json:"mediaContentType"`
	OriginalSource   struct {
		URL      string      `json:"url"`
		FileSize json.Number `json:"fileSize"`
	} `json:"originalSource"`
}

type remoteMediaVariant struct {
	ID              string             `json:"id"`
	SKU             string             `json:"sku"`
	SelectedOptions []DraftMediaOption `json:"selectedOptions"`
	Media           draftMediaPage[struct {
		ID string `json:"id"`
	}] `json:"media"`
}

type remoteDraftMedia struct {
	ID       string                             `json:"id"`
	Status   string                             `json:"status"`
	Title    string                             `json:"title"`
	Media    draftMediaPage[draftGalleryMedia]  `json:"media"`
	Variants draftMediaPage[remoteMediaVariant] `json:"variants"`
}

// InspectDraftMedia reads gallery membership and original byte evidence without
// exposing Shopify's temporary URLs or the application token to callers.
func (c *AdminClient) InspectDraftMedia(ctx context.Context, expected Installation, token, productID string, proofs []DraftMediaFingerprint) (DraftMediaObservation, error) {
	if c == nil || !c.developmentStoresOnly {
		return DraftMediaObservation{}, ErrInvalidRequest
	}
	images := newDraftOriginalClient()
	defer images.CloseIdleConnections()
	return c.inspectDraftMedia(ctx, expected, token, productID, proofs, images)
}

func newDraftOriginalClient() *http.Client {
	images := httpimage.NewPublicImageHTTPClient()
	images.Timeout = 11 * time.Second
	images.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return images
}

// ReadDraftMediaEvidence returns bounded facts for the exact development draft.
// A zero digest leaves that gallery item unverified. Temporary original URLs
// and access tokens never leave this transport.
func (c *AdminClient) ReadDraftMediaEvidence(ctx context.Context, expected Installation, token, productID string) (DraftMediaEvidence, error) {
	if c == nil || !c.developmentStoresOnly {
		return DraftMediaEvidence{}, ErrInvalidRequest
	}
	images := newDraftOriginalClient()
	defer images.CloseIdleConnections()
	return c.readDraftMediaEvidence(ctx, expected, token, productID, images)
}

// ReadNewDraftMediaEvidence observes complete, position-ordered media for an existing creation receipt.
func (c *AdminClient) ReadNewDraftMediaEvidence(ctx context.Context, expected Installation, token, productID string) (DraftMediaEvidence, error) {
	if c == nil || !c.developmentStoresOnly {
		return DraftMediaEvidence{}, ErrInvalidRequest
	}
	images := newDraftOriginalClient()
	defer images.CloseIdleConnections()
	return c.readDraftMediaEvidenceBounded(ctx, expected, token, productID, images, newDraftMediaQuery, maxDraftImages)
}

func (c *AdminClient) readDraftMediaEvidence(ctx context.Context, expected Installation, token, productID string, images *http.Client) (DraftMediaEvidence, error) {
	return c.readDraftMediaEvidenceBounded(ctx, expected, token, productID, images, inspectDraftMediaQuery, draftMediaLimit)
}

func (c *AdminClient) readDraftMediaEvidenceBounded(ctx context.Context, expected Installation, token, productID string, images *http.Client, query string, limit int) (DraftMediaEvidence, error) {
	return c.readDraftMediaEvidenceAtStatus(ctx, expected, token, productID, images, query, limit, "DRAFT")
}

func (c *AdminClient) readDraftMediaEvidenceAtStatus(ctx context.Context, expected Installation, token, productID string, images *http.Client, query string, limit int, status string) (DraftMediaEvidence, error) {
	return c.readDraftMediaEvidenceInScope(ctx, expected, token, productID, images, query, limit, status, false)
}

func (c *AdminClient) readDraftMediaEvidenceInScope(ctx context.Context, expected Installation, token, productID string, images *http.Client, query string, limit int, status string, readOnlyPOD bool) (DraftMediaEvidence, error) {
	view, gallery, err := c.readDraftMediaAtStatusInScope(ctx, expected, token, productID, query, limit, status, readOnlyPOD)
	if err != nil {
		return DraftMediaEvidence{}, err
	}
	originals := downloadDraftOriginals(ctx, images, gallery)
	evidence := DraftMediaEvidence{ID: view.ID, Title: view.Title, Variants: view.Variants,
		Gallery: make([]DraftGalleryEvidence, len(gallery))}
	for i, media := range gallery {
		evidence.Gallery[i] = DraftGalleryEvidence{ID: media.ID, Type: media.MediaContentType, Status: media.Status,
			DraftMediaFingerprint: DraftMediaFingerprint{Size: originals[i].size, Hash: originals[i].hash}}
	}
	return evidence, nil
}

func (c *AdminClient) inspectDraftMedia(ctx context.Context, expected Installation, token, productID string, proofs []DraftMediaFingerprint, images *http.Client) (DraftMediaObservation, error) {
	if ctx == nil || !validGID(productID, "Product") || len(proofs) > draftMediaProofLimit {
		return DraftMediaObservation{}, ErrInvalidRequest
	}
	for _, proof := range proofs {
		if proof.Size < 1 || proof.Size > MaxStagedDraftImageBytes || proof.Hash == ([32]byte{}) {
			return DraftMediaObservation{}, ErrInvalidRequest
		}
	}
	observation, gallery, err := c.readDraftMedia(ctx, expected, token, productID, inspectDraftMediaQuery, draftMediaLimit)
	if err != nil {
		return DraftMediaObservation{}, err
	}
	observation.Images = matchDraftOriginals(ctx, images, gallery, proofs)
	return observation, nil
}

func (c *AdminClient) readDraftMedia(ctx context.Context, expected Installation, token, productID, query string, limit int) (DraftMediaObservation, []draftGalleryMedia, error) {
	return c.readDraftMediaAtStatus(ctx, expected, token, productID, query, limit, "DRAFT")
}

func (c *AdminClient) readDraftMediaAtStatus(ctx context.Context, expected Installation, token, productID, query string, limit int, status string) (DraftMediaObservation, []draftGalleryMedia, error) {
	return c.readDraftMediaAtStatusInScope(ctx, expected, token, productID, query, limit, status, false)
}

func (c *AdminClient) readDraftMediaAtStatusInScope(ctx context.Context, expected Installation, token, productID, query string, limit int, status string, readOnlyPOD bool) (DraftMediaObservation, []draftGalleryMedia, error) {
	if ctx == nil || !validGID(productID, "Product") {
		return DraftMediaObservation{}, nil, ErrInvalidRequest
	}
	if readOnlyPOD {
		if status != "DRAFT" {
			return DraftMediaObservation{}, nil, ErrDraftUnverified
		}
		if err := c.verifyReadOnlyPODInstallation(ctx, expected, token); err != nil {
			return DraftMediaObservation{}, nil, err
		}
	} else if _, err := c.matchInstallation(ctx, expected, token); err != nil {
		return DraftMediaObservation{}, nil, err
	}
	var data struct {
		Product *remoteDraftMedia `json:"product"`
	}
	variables := map[string]any{"id": productID, "mediaLimit": limit, "variantLimit": draftMediaVariantLimit}
	if c.query(ctx, expected.Domain, token, query, variables, &data) != nil {
		return DraftMediaObservation{}, nil, ErrDraftUnverified
	}
	product := data.Product
	if product == nil || product.ID != productID || product.Status != status || product.Title == "" ||
		!product.Media.complete(limit) || !product.Variants.complete(draftMediaVariantLimit) || len(product.Variants.Nodes) == 0 {
		return DraftMediaObservation{}, nil, ErrDraftUnverified
	}
	observation, ok := product.observation()
	if !ok {
		return DraftMediaObservation{}, nil, ErrDraftUnverified
	}
	return observation, product.Media.Nodes, nil
}

func (p *remoteDraftMedia) observation() (DraftMediaObservation, bool) {
	result := DraftMediaObservation{ID: p.ID, Title: p.Title, GalleryCount: len(p.Media.Nodes)}
	gallery := make(map[string]bool, len(p.Media.Nodes))
	for _, media := range p.Media.Nodes {
		var kind string
		switch media.MediaContentType {
		case "IMAGE":
			kind = "MediaImage"
		case "VIDEO":
			kind = "Video"
		case "EXTERNAL_VIDEO":
			kind = "ExternalVideo"
		case "MODEL_3D":
			kind = "Model3d"
		}
		if kind == "" || !validGID(media.ID, kind) || gallery[media.ID] {
			return DraftMediaObservation{}, false
		}
		gallery[media.ID] = true
	}
	seen := make(map[string]bool, len(p.Variants.Nodes))
	for _, v := range p.Variants.Nodes {
		if !validGID(v.ID, "ProductVariant") || seen[v.ID] || !v.Media.complete(10) || v.SelectedOptions == nil {
			return DraftMediaObservation{}, false
		}
		seen[v.ID] = true
		resultVariant := DraftMediaVariant{ID: v.ID, SKU: v.SKU, Options: v.SelectedOptions, MediaIDs: make([]string, 0, len(v.Media.Nodes))}
		for _, media := range v.Media.Nodes {
			if !gallery[media.ID] {
				return DraftMediaObservation{}, false
			}
			resultVariant.MediaIDs = append(resultVariant.MediaIDs, media.ID)
		}
		result.Variants = append(result.Variants, resultVariant)
	}
	return result, true
}

type draftOriginal struct {
	mediaID string
	size    int64
	hash    [32]byte
}

func matchDraftOriginals(ctx context.Context, client *http.Client, gallery []draftGalleryMedia, requested []DraftMediaFingerprint) []DraftMediaMatch {
	matches := make([]DraftMediaMatch, len(requested))
	if len(requested) == 0 {
		return matches
	}
	sizes := make(map[int64]bool, len(requested))
	for _, proof := range requested {
		sizes[proof.Size] = true
	}
	candidates := make([]draftGalleryMedia, 0, len(gallery))
	for _, media := range gallery {
		size, _ := media.OriginalSource.FileSize.Int64()
		if media.MediaContentType == "IMAGE" && (size <= 0 || sizes[size]) {
			candidates = append(candidates, media)
		}
	}
	if len(candidates) > draftMediaProofLimit {
		client = nil
	}
	originals := downloadDraftOriginals(ctx, client, candidates)
	for i, proof := range requested {
		matches[i] = matchDraftOriginal(proof, originals)
	}
	return matches
}

func downloadDraftOriginals(ctx context.Context, client *http.Client, candidates []draftGalleryMedia) []draftOriginal {
	originals := make([]draftOriginal, len(candidates))
	for i, candidate := range candidates {
		size, _ := candidate.OriginalSource.FileSize.Int64()
		originals[i] = draftOriginal{mediaID: candidate.ID, size: size}
	}
	if client != nil {
		ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
		defer cancel()
		var downloads sync.WaitGroup
		slots := make(chan struct{}, 4)
		for i, media := range candidates {
			if media.MediaContentType != "IMAGE" || media.Status != "READY" || originals[i].size > MaxStagedDraftImageBytes ||
				!validDraftOriginalURL(media.OriginalSource.URL) {
				continue
			}
			downloads.Add(1)
			go func() {
				defer downloads.Done()
				select {
				case slots <- struct{}{}:
					defer func() { <-slots }()
				case <-ctx.Done():
					return
				}
				raw, err := httpimage.Download(ctx, client, media.OriginalSource.URL, MaxStagedDraftImageBytes)
				if err == nil && len(raw) > 0 && (originals[i].size <= 0 || originals[i].size == int64(len(raw))) {
					originals[i].size = int64(len(raw))
					originals[i].hash = sha256.Sum256(raw)
				}
			}()
		}
		downloads.Wait()
	}
	return originals
}

func matchDraftOriginal(proof DraftMediaFingerprint, originals []draftOriginal) DraftMediaMatch {
	var match string
	for _, original := range originals {
		if original.size > 0 && original.size != proof.Size {
			continue
		}
		if original.hash == ([32]byte{}) {
			return DraftMediaMatch{State: DraftMediaUnverified}
		}
		if original.hash == proof.Hash {
			if match != "" {
				return DraftMediaMatch{State: DraftMediaUnverified}
			}
			match = original.mediaID
		}
	}
	if match == "" {
		return DraftMediaMatch{State: DraftMediaMissing}
	}
	return DraftMediaMatch{State: DraftMediaPresent, MediaID: match}
}

func validDraftOriginalURL(raw string) bool {
	if len(raw) > 4096 {
		return false
	}
	parsed, err := url.ParseRequestURI(raw)
	return err == nil && parsed.Scheme == "https" && parsed.Host == draftOriginalHost &&
		parsed.User == nil && parsed.Fragment == "" && parsed.Path != ""
}
