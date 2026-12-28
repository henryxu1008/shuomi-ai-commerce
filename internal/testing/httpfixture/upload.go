// Package httpfixture provides handlers for local HTTP test doubles.
package httpfixture

import (
	"bytes"
	"io"
	"net/http"
)

// AfterUpload runs a fixture's script only after the complete request arrives.
// A single-send client may still be writing when an early reply closes the
// connection. Leave intentional upload interruptions and real handlers alone.
func AfterUpload(reply http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Body != http.NoBody || r.ContentLength > 0 {
			body, err := io.ReadAll(r.Body)
			if err != nil || (r.ContentLength >= 0 && int64(len(body)) != r.ContentLength) {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		reply(w, r)
	}
}
