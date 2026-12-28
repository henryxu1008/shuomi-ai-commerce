package workbenchmetrics

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestParseCompleteDatesAndStores(t *testing.T) {
	now := time.Date(2026, 11, 7, 16, 10, 0, 0, time.UTC)
	first := "8ceec001-3e70-4811-9e05-000000000001"
	second := "8ceec001-3e70-4811-9e05-000000000002"
	query := "startDate=2026-11-01&endDate=2026-11-07&storeId=" + first
	filter, err := Parse(query+"&storeId="+second, now)
	if err != nil || !filter.Start.Equal(time.Date(2026, 10, 31, 16, 0, 0, 0, time.UTC)) ||
		!filter.End.Equal(time.Date(2026, 11, 7, 16, 0, 0, 0, time.UTC)) || len(filter.Stores) != 2 {
		t.Fatalf("expected the two stores and the UTC+8 half-open date range: %+v, %v", filter, err)
	}
	for _, raw := range []string{query + "&storeId=" + first, query + "&extra=1", query + "&endDate=2026-11-07",
		"startDate=2026-10-08&endDate=2026-11-07&storeId=" + first,
		"startDate=2026-11-08&endDate=2026-11-08&storeId=" + first,
		"startDate=2026-11-01&endDate=2026-11-07",
		"startDate=2026-11-01&endDate=2026-11-07&storeId=" + url.QueryEscape("not a store")} {
		if _, err := Parse(raw, now); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestReadFilterForBoundedMultiStoreMetrics(t *testing.T) {
	now := time.Date(2026, 11, 7, 16, 10, 0, 0, time.UTC)
	const prefix = `{"startDate":"2026-11-01","endDate":"2026-11-07","storeIds":`
	request := func(body string) *http.Request {
		r := httptest.NewRequest("POST", "/cockpit-metrics", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json; charset=utf-8")
		return r
	}
	for _, count := range []int{0, 1, 354, 355, 500, 501} {
		ids := make([]string, count)
		q := url.Values{"startDate": {"2026-11-01"}, "endDate": {"2026-11-07"}}
		for i := range ids {
			ids[i] = fmt.Sprintf("8ceec001-3e70-4811-9e05-%012d", i+1)
			q.Add("storeId", ids[i])
		}
		raw, err := json.Marshal(ids)
		require.NoError(t, err)
		body := prefix + string(raw) + "}"
		filter, err := ParseRead(request(body), now)
		if count == 0 || count > 500 {
			require.ErrorIs(t, err, ErrInvalid)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, ids, filter.Stores)
		require.Equal(t, time.Date(2026, 10, 31, 16, 0, 0, 0, time.UTC), filter.Start)
		require.Equal(t, now.Add(-10*time.Minute), filter.End)
		if count >= 355 {
			require.Greater(t, len(q.Encode()), 15999)
			require.Less(t, len(body), 20<<10)
		}
	}
	const id = `"8ceec001-3e70-4811-9e05-000000000001"`
	body := prefix + "[" + id + "]}"
	for _, bad := range []string{
		prefix + "[" + id + "," + id + "]}", prefix + "[" + strings.ToUpper(id) + "]}", prefix + "[null]}", prefix + "null}",
		prefix + `["00000000-0000-0000-0000-000000000000"]}`, prefix + "[1]}", prefix + `["invalid"]}`,
		body + body, body + "x", body[:len(body)-1] + `,"organizationId":"org"}`,
		body[:len(body)-1] + `,"storeIds":[` + id + "]}",
		strings.Replace(body, "startDate", "StartDate", 1),
		strings.Replace(body, "2026-11-01", "2026-10-08", 1),
		strings.Replace(body, "2026-11-07", "2026-11-08", 1),
		strings.Replace(body, "2026-11-01", "2026-11-09", 1),
		strings.Replace(body, "2026-11-01", "2026-11-31", 1),
		"", "null", "[]", "{}", body + strings.Repeat(" ", (24<<10)-len(body)+1),
	} {
		r := request(bad)
		r.ContentLength = -1
		_, err := ParseRead(r, now)
		require.ErrorIs(t, err, ErrInvalid, "invalid metrics body length %d", len(bad))
	}
	_, err := ParseRead(request(body+strings.Repeat(" ", (24<<10)-len(body))), now)
	require.NoError(t, err)
	for _, change := range []func(*http.Request){
		func(r *http.Request) { r.Method = "GET" },
		func(r *http.Request) { r.URL.RawQuery = "storeId=x" },
		func(r *http.Request) { r.URL.ForceQuery = true },
		func(r *http.Request) { r.Header.Set("Content-Encoding", "gzip") },
		func(r *http.Request) { r.Header.Add("Content-Type", "application/json") },
		func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") },
		func(r *http.Request) { r.Header.Set("Content-Type", "application/json;charset=latin1") },
		func(r *http.Request) { r.Header.Set("Idempotency-Key", "") },
		func(r *http.Request) { r.Body = nil },
	} {
		r := request(body)
		change(r)
		_, err := ParseRead(r, now)
		require.ErrorIs(t, err, ErrInvalid)
	}
}
