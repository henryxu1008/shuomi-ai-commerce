package contentagent

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
)

// SellingPointFactSource records an eligible value in the buyer-copy projection.
type SellingPointFactSource struct {
	Value         string
	AllowFragment bool
}

// SellingPointFactSources indexes the buyer-copy evidence already selected for
// the request. It never reads a separate or newer product snapshot.
func SellingPointFactSources(raw json.RawMessage) (map[string]SellingPointFactSource, error) {
	var output canonicalinspect.Output
	if json.Unmarshal(raw, &output) != nil {
		return nil, agent.ErrUnavailable
	}
	snapshot := output.Snapshot
	sources := make(map[string]SellingPointFactSource)
	add := func(path, value string, fragment bool) {
		if value != "" {
			sources[path] = SellingPointFactSource{value, fragment}
		}
	}
	addAttributes := func(path string, attributes []catalog.Attribute) {
		for index, attribute := range attributes {
			add(path+strconv.Itoa(index)+"/value", attribute.Value, false)
		}
	}
	add("/title", snapshot.Title, true)
	add("/description", snapshot.Description, true)
	addAttributes("/attributes/", snapshot.Attributes)
	for index, point := range snapshot.SellingPoints {
		add("/selling_points/"+strconv.Itoa(index), point, false)
	}
	for index, variant := range snapshot.Variants {
		path := "/variants/" + strconv.Itoa(index)
		add(path+"/title", variant.Title, false)
		addAttributes(path+"/attributes/", variant.Attributes)
	}
	if spec := snapshot.Specifications; spec != nil {
		pointer := strings.NewReplacer("~", "~0", "/", "~1")
		for name, value := range spec.Technical {
			add("/specifications/technical/"+pointer.Replace(name), value, false)
		}
		if size := spec.Dimensions; size != nil && strings.TrimSpace(size.Unit) != "" &&
			size.Length >= 0 && size.Width >= 0 && size.Height >= 0 && (size.Length > 0 || size.Width > 0 || size.Height > 0) {
			raw, err := json.Marshal(size)
			if err != nil {
				return nil, agent.ErrUnavailable
			}
			add("/specifications/dimensions", string(raw), false)
		}
		if weight := spec.Weight; weight != nil && weight.Value > 0 && strings.TrimSpace(weight.Unit) != "" {
			raw, err := json.Marshal(weight)
			if err != nil {
				return nil, agent.ErrUnavailable
			}
			add("/specifications/weight", string(raw), false)
		}
	}
	return sources, nil
}
