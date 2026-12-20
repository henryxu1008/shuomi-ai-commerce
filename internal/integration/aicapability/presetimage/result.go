package presetimage

import ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"

type Result struct {
	ResponseStatus int // Terminal response evidence for a manual probe, never a billing decision.
	Digest         string
	Sent           bool
	Status         string
	Usage          ai.BillableModelUsage
	ID, URL        string
	Image          []byte
	Valid          bool
}
