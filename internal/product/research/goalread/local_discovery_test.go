package goalread

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestLocalDiscoveryShowsOnlyActuallyReadProjectEvidence(t *testing.T) {
	for _, kind := range []string{"one", "many", "empty", "incomplete", "empty-incomplete"} {
		t.Run(kind, func(t *testing.T) {
			r := setup(t, 0)
			r.projects.Projects[0].Title = "local project A"
			switch kind {
			case "many":
				v := r.projects.Projects[0]
				v.ID = uuid.NewString()
				v.Title = "local project B"
				r.projects.Projects = append(r.projects.Projects, v)
			case "empty":
				r.projects.Projects = nil
			case "incomplete":
				r.projects.Next = "private-next-token"
			case "empty-incomplete":
				r.projects.Projects = nil
				r.projects.Next = "private-next-token"
			}
			r.ok(DiscoverRef(), 0)
			require.NoError(t, r.g.AuthorizeReadback(r.ctx, r.b, r.observations))
			text, err := DescribeLocalDiscovery(r.observations[0])
			require.NoError(t, err)
			require.Contains(t, text, "未将本地查询结果发送给模型")
			require.Contains(t, text, "未检查商品、报价、销量或成本")
			require.Contains(t, text, "尚不能给出选品建议")
			require.NotContains(t, text, r.project)
			require.NotContains(t, text, "private-next-token")
			if kind == "empty" || kind == "empty-incomplete" {
				require.NotContains(t, text, "local project A")
			} else {
				require.Contains(t, text, "local project A")
			}
			if kind == "many" {
				require.Contains(t, text, "local project B")
			}
			if kind == "incomplete" || kind == "empty-incomplete" {
				require.Contains(t, text, "还未查完")
			}
			require.Len(t, r.audits, 1)
			require.Zero(t, r.pageReads, "no samples or additional tools")
			// Revoking the original owner read prevents the caller from
			// publishing any label; formatter alone is not authority.
			r.denied = true
			require.Error(t, r.g.AuthorizeReadback(r.ctx, r.b, r.observations))
			require.Len(t, r.audits, 1)
		})
	}
}
