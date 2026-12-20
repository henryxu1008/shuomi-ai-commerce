package presetimage

import ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"

type Result struct {
	Digest  string
	Sent    bool
	Status  string
	Usage   ai.BillableModelUsage
	ID, URL string
	Image   []byte
	Valid   bool
}
