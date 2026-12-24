package goalread

import (
	"strconv"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
)

// HasComparableSampleCitation is a conservative entry to a new *manual own
// product* choice, not a ranking, profit forecast or permission to list the
// research sample. Call only after AuthorizeReadback on all observations.
func HasComparableSampleCitation(history []agent.Observation, citations []agent.ObservationInput) bool {
	byCall := map[string]agent.ObservationInput{}
	for _, c := range citations {
		byCall[c.CallID] = c
	}
	usable := false
	for _, obs := range history {
		if obs.Tool.ID == "" {
			continue
		}
		o, err := parse(obs)
		if err != nil {
			return false
		}
		if obs.Tool != InspectRef() {
			continue
		}
		// Do not present a continuation when any compared basis was incomplete
		// or conflicting, even if the answer simply omitted that counterevidence.
		if o.Status != "READY" || o.Incomplete || o.NextAvailable || len(o.Rows) < 2 {
			return false
		}
		src, cited := byCall[obs.CallID]
		if !cited || len(src.Refs) == 0 {
			continue
		}
		for _, ref := range src.Refs {
			if !agent.ValidLocalRef(ref) {
				return false
			}
			n, e := strconv.Atoi(ref[1:])
			if e != nil || n < 1 || n > len(o.Rows) {
				return false
			}
			r, p := o.Rows[n-1], o.Proof.Pins[n-1]
			if r.Price == nil || r.Currency == "" || r.Site == "" || p.Product == nil || p.Choice == nil {
				return false
			}
			usable = true
		}
	}
	return usable
}
