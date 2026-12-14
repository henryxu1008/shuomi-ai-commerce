package shopify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/google/uuid"
	domain "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"strings"
	"sync/atomic"
	"time"
)

const deliveryAdditionQuery = `mutation AddDeliveryProduct($id:ID!,$source:ID!,$product:ID!){
 collectionUpdate(collection:{id:$id,sourcesToUpdate:[{condition:{id:$source,inclusion:{selectionsToAdd:[{productId:$product}]}}}]}){
 collection{id updatedAt} job{id} userErrors{field message}
 }
}`

type DeliveryAddition struct {
	reader                      *deliveryReader
	product, collection, source string
	until                       time.Time
	used                        *atomic.Bool
}

func (*DeliveryAddition) String() string             { return "Shopify delivery addition [redacted]" }
func (*DeliveryAddition) GoString() string           { return "Shopify delivery addition [redacted]" }
func (w *DeliveryAddition) StartDeadline() time.Time { return w.until }

type DeliveryResponse struct {
	Digest string `json:"digest"`
	JobID  string `json:"jobId,omitempty"`
}

func validDeliveryJob(id string) bool {
	suffix, ok := strings.CutPrefix(id, "gid://shopify/Job/")
	v, err := uuid.Parse(suffix)
	return validGID(id, "Job") || ok && err == nil && v != uuid.Nil && v.String() == suffix
}
func (c *AdminClient) PrepareDeliveryAddition(ctx context.Context, expected Installation, token, product string, target domain.DeliveryRepair) (*DeliveryAddition, error) {
	if !validGID(product, "Product") || !validGID(target.CollectionID, "Collection") || !validGID(target.SourceID, "CollectionConditionsSource") {
		return nil, ErrInvalidRequest
	}
	r, err := c.deliveryReader(ctx, expected, token)
	if err != nil {
		return nil, err
	}
	v, err := r.collection(ctx, product, target.CollectionID)
	if err != nil || !v.CanAdd || target.Revision == "" || v.Revision != target.Revision || v.SourceID != target.SourceID || v.Title != target.Title {
		return nil, ErrDeliveryIncomplete
	}
	return &DeliveryAddition{reader: r, product: product, collection: v.ID, source: v.SourceID, used: &atomic.Bool{}, until: time.Now().Add(adminTimeout)}, nil
}
func (w *DeliveryAddition) Add(ctx context.Context) (DeliveryResponse, error) {
	var blank DeliveryResponse
	if w == nil || w.reader == nil || w.used == nil || ctx == nil || ctx.Err() != nil || !time.Now().Before(w.until) || !w.used.CompareAndSwap(false, true) {
		return blank, ErrInvalidRequest
	}
	var data struct {
		Update struct {
			Collection *struct {
				ID      string    `json:"id"`
				Updated time.Time `json:"updatedAt"`
			} `json:"collection"`
			Job    json.RawMessage   `json:"job"`
			Errors []json.RawMessage `json:"userErrors"`
		} `json:"collectionUpdate"`
	}
	r := w.reader
	err := r.api.query(ctx, r.shop, r.token, deliveryAdditionQuery, map[string]string{"id": w.collection, "source": w.source, "product": w.product}, &data)
	v := data.Update
	if err != nil || v.Errors == nil || len(v.Errors) > 0 || len(v.Job) == 0 || v.Collection != nil && v.Collection.ID != w.collection {
		return blank, ErrChannelOutcomeUnknown
	}
	var job channelID
	if string(v.Job) != "null" {
		if !decodeAdminJSON(v.Job, &job) || !validDeliveryJob(job.ID) {
			return blank, ErrChannelOutcomeUnknown
		}
	} else if v.Collection == nil || v.Collection.Updated.IsZero() {
		return blank, ErrChannelOutcomeUnknown
	}
	raw, _ := json.Marshal([]any{DeliveryVersion, w.product, w.collection, w.source, v.Collection, job.ID})
	sum := sha256.Sum256(raw)
	return DeliveryResponse{Digest: hex.EncodeToString(sum[:]), JobID: job.ID}, nil
}
func (c *AdminClient) DeliveryJobDone(ctx context.Context, expected Installation, token, id string) bool {
	if !validDeliveryJob(id) {
		return false
	}
	r, err := c.deliveryReader(ctx, expected, token)
	if err != nil {
		return false
	}
	var data struct {
		Job struct {
			ID   string `json:"id"`
			Done bool   `json:"done"`
		} `json:"job"`
	}
	return r.read(ctx, `query DeliveryJob($id:ID!){job(id:$id){id done}}`, map[string]string{"id": id}, &data) == nil && data.Job.ID == id && data.Job.Done
}

func (c *AdminClient) VerifyDeliveryMember(ctx context.Context, expected Installation, token, product, id, source, job string) bool {
	if job != "" && !c.DeliveryJobDone(ctx, expected, token, job) {
		return false
	}
	r, e := c.deliveryReader(ctx, expected, token)
	if e != nil {
		return false
	}
	v, e := r.collection(ctx, product, id)
	return e == nil && v.Member && v.Variants == nil && v.ID == id && source != "" && v.SourceID == source
}
