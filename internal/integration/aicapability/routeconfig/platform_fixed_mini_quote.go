package routeconfiguration

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const openAIFixedMiniMaximumQuoteTTL = time.Minute

// FixedMiniQuoteSigner signs server-issued, short-lived offers only. This is
// not a supplier credential, and is never read from a provider or the client.
type FixedMiniQuoteSigner struct {
	key [32]byte
	ttl time.Duration
}

func NewFixedMiniQuoteSigner(ttl time.Duration) (*FixedMiniQuoteSigner, error) {
	if ttl <= 0 || ttl > openAIFixedMiniMaximumQuoteTTL {
		return nil, fmt.Errorf("invalid fixed Mini quote window")
	}
	s := &FixedMiniQuoteSigner{ttl: ttl}
	if _, err := rand.Read(s.key[:]); err != nil {
		return nil, err
	}
	return s, nil
}
func (s *FixedMiniQuoteSigner) sign(offer, stringTimes string) []byte {
	mac := hmac.New(sha256.New, s.key[:])
	fmt.Fprintf(mac, "openai-fixed-mini-quote-v1\n%s\n%s", offer, stringTimes)
	return mac.Sum(nil)
}
func (s *FixedMiniQuoteSigner) issue(offer string, issued, upper time.Time) (string, time.Time, bool) {
	if s == nil || s.ttl <= 0 {
		return "", time.Time{}, false
	}
	expiry := issued.Add(s.ttl)
	if upper.Before(expiry) {
		expiry = upper
	}
	if !issued.Before(expiry) {
		return "", time.Time{}, false
	}
	times := strconv.FormatInt(issued.UnixNano(), 10) + "." + strconv.FormatInt(expiry.UnixNano(), 10)
	return times + "." + hex.EncodeToString(s.sign(offer, times)), expiry.UTC(), true
}
func (s *FixedMiniQuoteSigner) validate(offer, token string, now time.Time) (time.Time, bool) {
	if s == nil || s.ttl <= 0 || len(token) > 128 {
		return time.Time{}, false
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return time.Time{}, false
	}
	issued, e1 := strconv.ParseInt(parts[0], 10, 64)
	expires, e2 := strconv.ParseInt(parts[1], 10, 64)
	signature, e3 := hex.DecodeString(parts[2])
	if e1 != nil || e2 != nil || e3 != nil || issued <= 0 || expires <= issued ||
		!hmac.Equal(signature, s.sign(offer, parts[0]+"."+parts[1])) {
		return time.Time{}, false
	}
	i, e := time.Unix(0, issued), time.Unix(0, expires)
	if now.Before(i) || !now.Before(e) || e.Sub(i) > s.ttl {
		return time.Time{}, false
	}
	return e.UTC(), true
}
