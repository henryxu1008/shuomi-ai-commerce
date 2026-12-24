package aicapability

import "time"

// CommerceModelCapacity is a supplier's documented capability, not an
// execution budget, price tier, estimated tokenizer or task authorization.
// The Responses API includes reasoning/formatting in its output token limit.
type CommerceModelCapacity struct {
	Version          string `json:"version"`
	PublicModel      string `json:"publicModel"`
	Snapshot         string `json:"snapshot"`
	ContextTokens    int64  `json:"contextTokens"`
	InputTokens      int64  `json:"inputTokens"`
	OutputTokens     int64  `json:"outputTokens"`
	PriceDocumentSHA string `json:"priceDocumentSha"`
	ModelCardSHA     string `json:"modelCardSha"`
	SourceSHA        string `json:"sourceSha"`
	ObservedAt       int64  `json:"observedAt"`
	ValidUntil       int64  `json:"validUntil"`
}

const CommerceModelCapacityVersion = "openai-responses-capacity-v1"
const CommerceModelCapacityLifetime = 24 * time.Hour

func (c CommerceModelCapacity) Valid() bool {
	return c.Version == CommerceModelCapacityVersion && ValidRegisteredPlatformTextModel(c.PublicModel) && ValidRegisteredPlatformTextModel(c.Snapshot) &&
		c.ContextTokens > 0 && c.ContextTokens <= 1<<30 && c.InputTokens > 0 && c.InputTokens <= c.ContextTokens && c.OutputTokens > 0 && c.OutputTokens <= c.ContextTokens &&
		validTextDigest(c.PriceDocumentSHA) && validTextDigest(c.ModelCardSHA) && validTextDigest(c.SourceSHA) && c.ObservedAt > 0 && c.ValidUntil > c.ObservedAt && c.ValidUntil-c.ObservedAt <= int64(CommerceModelCapacityLifetime/time.Second)
}

func (c CommerceModelCapacity) CurrentAt(at time.Time) bool {
	return c.Valid() && at.Unix() >= c.ObservedAt && at.Unix() < c.ValidUntil
}
