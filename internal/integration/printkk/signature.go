package printkk

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/pod"
)

// signedQuery implements the scalar GET subset of the official signature
// guide (2026-07-30). Complex arrays/maps and CSV filters are not supported.
// The caller supplies fixed adapter paths, not URLs.
func signedQuery(path string, values url.Values, now time.Time, secret string) (url.Values, error) {
	if !strings.HasPrefix(path, "/api/v1/") || strings.ContainsAny(path, "?#\\\r\n\x00") || now.UnixMilli() <= 0 || secret == "" {
		return nil, pod.ErrInvalid
	}
	q := make(url.Values, len(values)+3)
	for k, list := range values {
		if k == "signature" || k == "timestamp" || k == "recvWindow" || k == "file" || k == "" || len(list) != 1 {
			return nil, pod.ErrInvalid
		}
		v := list[0]
		if v != "" && v != "null" {
			q.Set(k, v)
		}
	}
	q.Set("timestamp", strconv.FormatInt(now.UnixMilli(), 10))
	q.Set("recvWindow", "5000")
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+q.Get(k))
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("GET\n" + path + "\n" + strings.Join(parts, "&")))
	q.Set("signature", hex.EncodeToString(mac.Sum(nil)))
	return q, nil
}
