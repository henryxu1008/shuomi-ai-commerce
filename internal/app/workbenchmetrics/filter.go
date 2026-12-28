// Package workbenchmetrics parses the shared read filters used by the workbench homepage.
package workbenchmetrics

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	sigjson "sigs.k8s.io/json"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

var ErrInvalid = errors.New("invalid workbench metrics filter")

const MaxCandidates = 250

type Filter struct {
	Start, End time.Time
	Stores     []string
}

func Parse(raw string, now time.Time) (Filter, error) {
	var result Filter
	if len(raw) >= 16000 {
		return result, ErrInvalid
	}
	query, err := url.ParseQuery(raw)
	if err != nil || len(query) != 3 || len(query["startDate"]) != 1 || len(query["endDate"]) != 1 ||
		len(query["storeId"]) == 0 {
		return result, ErrInvalid
	}
	return validate(query.Get("startDate"), query.Get("endDate"), query["storeId"], now)
}

// ParseRead is the body contract for the three cross-store reads. They never
// accept a query string or a command identity.
func ParseRead(r *http.Request, now time.Time) (Filter, error) {
	const limit = 24 << 10
	if r.Method != http.MethodPost || r.URL.RawQuery != "" || r.URL.ForceQuery || r.Body == nil ||
		r.ContentLength > limit || len(r.Header.Values("Idempotency-Key")) != 0 ||
		len(r.Header.Values("Content-Type")) != 1 || len(r.Header.Values("Content-Encoding")) != 0 {
		return Filter{}, ErrInvalid
	}
	media, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || len(params) > 0 && (len(params) != 1 || !strings.EqualFold(params["charset"], "utf-8")) {
		return Filter{}, ErrInvalid
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil || len(body) > limit || !utf8.Valid(body) {
		return Filter{}, ErrInvalid
	}
	var input struct {
		StartDate string   `json:"startDate"`
		EndDate   string   `json:"endDate"`
		StoreIDs  []string `json:"storeIds"`
	}
	strict, err := sigjson.UnmarshalStrict(body, &input, sigjson.DisallowDuplicateFields, sigjson.DisallowUnknownFields)
	if err != nil || len(strict) != 0 {
		return Filter{}, ErrInvalid
	}
	return validate(input.StartDate, input.EndDate, input.StoreIDs, now)
}

func validate(from, through string, ids []string, now time.Time) (Filter, error) {
	var result Filter
	if len(ids) == 0 || len(ids) > 500 {
		return result, ErrInvalid
	}
	zone := time.FixedZone("UTC+8", 8*60*60)
	start, startErr := time.ParseInLocation(time.DateOnly, from, zone)
	end, endErr := time.ParseInLocation(time.DateOnly, through, zone)
	if startErr != nil || endErr != nil || start.Year() < 1 || start.Format(time.DateOnly) != from ||
		end.Format(time.DateOnly) != through || end.Before(start) ||
		end.Sub(start) >= 30*24*time.Hour || through >= now.In(zone).Format(time.DateOnly) {
		return result, ErrInvalid
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if !collection.ValidID(id) || seen[id] {
			return result, ErrInvalid
		}
		seen[id] = true
	}
	return Filter{Start: start.UTC(), End: end.AddDate(0, 0, 1).UTC(), Stores: ids}, nil
}
