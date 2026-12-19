package testrates

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func consoleSample(content string) string {
	raw, _ := json.Marshal(content)
	return "<script>self.__next_f.push([1," + string(raw) + "])</script>"
}
func TestGRSaiPublicCandidatesCarryNoMoney(t *testing.T) {
	sample := consoleSample(`{"models":[{"closeModel":false,"type":"text","name":"new-text","maintenance":"","costType":1,"inputTokens":500,"outputTokens":5000},{"closeModel":true,"type":"text","name":"closed","maintenance":""},{"closeModel":false,"type":"image","name":"image-model","maintenance":""},{"closeModel":false,"type":"text","name":"offline","maintenance":"repair"}]}`)
	count := 0
	c := New(publicTransport(func(r *http.Request) (*http.Response, error) {
		count++
		require.True(t, documentRequestAllowed(r))
		reply := publicReply(sample)
		reply.Header.Set("Content-Type", "text/html")
		return reply, nil
	}))
	allow := func(context.Context) bool { return true }
	models := c.PublicModels(t.Context(), "grsai", allow)
	require.Equal(t, []string{"new-text"}, models)
	require.Empty(t, c.Preview(t.Context(), "grsai", models, allow))
	_, why := c.Resolve(t.Context(), "grsai", "new-text", allow)
	require.Equal(t, "price-missing", why)
	require.Equal(t, 1, count)
}

func TestSiliconFlowExactTextPricing(t *testing.T) {
	const sample = `{"data":{"models":[{"type":"text","status":"normal","subType":"chat","modelName":"Vendor/Model","targetModelName":"Vendor/Model","contextLen":18000,"currency":"¥","pricing":[{"price":"1.5","unitOfGood":"/ M Tokens","specification":"prompt"},{"price":"4","unitOfGood":"/ M Tokens","specification":"completion"}]}]}}`
	decode := func(doc string) map[string]Observation {
		return parseSchedule("siliconflow", []byte(consoleSample(doc)), time.Now()).rows
	}
	row := decode(sample)["Vendor/Model"]
	require.Equal(t, int64(1_500_000), row.Input)
	require.Equal(t, int64(4_000_000), row.Output)
	require.Equal(t, int64(18000), row.EnterpriseMaxInput)
	for _, bad := range []string{
		strings.Replace(sample, "normal", "offline", 1),
		strings.Replace(sample, "text", "audio", 1),
		strings.Replace(sample, "¥", "$", 1),
		strings.Replace(sample, "Vendor/Model", "Vendor/Other", 1),
		strings.Replace(sample, "/ M Tokens", "/ K Tokens", 1),
		strings.Replace(sample, `"price":"4"`, `"price":"3","price":"4"`, 1),
		strings.Replace(sample, "prompt", "cache", 1),
		sample + sample,
	} {
		require.Empty(t, decode(bad), bad)
	}
}
