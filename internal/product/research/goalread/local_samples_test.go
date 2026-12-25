package goalread

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestLocalSamplesOnlyFromUniqueCompleteDiscovery(t *testing.T) {
	for _, kind := range []string{"one", "many", "empty", "incomplete", "empty-samples", "incomplete-samples"} {
		t.Run(kind, func(t *testing.T) {
			n := 2
			if kind == "empty-samples" {
				n = 0
			}
			r := setup(t, n)
			switch kind {
			case "many":
				v := r.projects.Projects[0]
				v.ID = uuid.NewString()
				r.projects.Projects = append(r.projects.Projects, v)
			case "empty":
				r.projects.Projects = nil
			case "incomplete":
				r.projects.Next = "another-private-page"
			case "incomplete-samples":
				r.samples.NextCursor = uuid.NewString()
			}
			r.ok(DiscoverRef(), 0)
			input, err := LocalSamplesInput(r.observations[0])
			require.NoError(t, err)
			if kind == "many" || kind == "empty" || kind == "incomplete" {
				require.Nil(t, input)
				require.Len(t, r.audits, 1)
				require.Zero(t, r.pageReads)
				return
			}
			require.Equal(t, r.observations[0].CallID, input.CallID)
			require.Equal(t, []string{"s1"}, input.Refs)
			r.ok(SamplesRef(), 1, "s1")
			page := r.observations[1]
			page.ObservationInput = input
			require.NoError(t, r.g.AuthorizeReadback(r.ctx, r.b, r.observations))
			text, err := DescribeLocalSamples(r.observations[0], page)
			require.NoError(t, err)
			require.Contains(t, text, "尚不能给出选品建议")
			require.Contains(t, text, "未核对报价、销量或成本")
			require.NotContains(t, text, "another-private-page")
			if n > 0 {
				require.Contains(t, text, "Amazon 采集资料")
			}
			if kind == "incomplete-samples" {
				require.Contains(t, text, "尚未查全")
			}
			require.Len(t, r.audits, 2)
			page.ObservationInput = nil
			_, err = DescribeLocalSamples(r.observations[0], page)
			require.Error(t, err)
			r.denied = true
			require.Error(t, r.g.AuthorizeReadback(r.ctx, r.b, r.observations))
			require.Len(t, r.audits, 2)
		})
	}
}
