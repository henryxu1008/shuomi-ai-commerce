package testrates

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/yuin/goldmark/ast"
)

const openAICacheGuideURL = "https://developers.openai.com/api/docs/guides/prompt-caching.md"

// Published contract under "How caching works", reviewed 2026-12-26:
// GPT-5.6 and later support explicit-only; unmarked input is neither read
// from nor written to cache. Earlier models support implicit caching only.
// Bind the observed whole document in each new task but require review only
// for changes to this normative section, not incidental examples elsewhere.
const reviewedCacheSemantics = "81b77e6909ac7af05f84c79c6156628dfc377cd9b41ebbb181becb1e09111509"

func cacheGuideProof(doc []byte, reviewed string) string {
	normalized := bytes.ReplaceAll(doc, []byte("\r\n"), []byte("\n"))
	md := parseOpenAI(normalized)
	if md.heading(1, "Prompt caching") == nil || md.heading(2, "How caching works") == nil {
		return ""
	}
	marker := []byte("\n## How caching works\n")
	if bytes.Count(normalized, marker) != 1 {
		return ""
	}
	_, tail, _ := bytes.Cut(normalized, marker)
	body, _, ok := bytes.Cut(tail, []byte("\n## "))
	if !ok {
		return ""
	}
	section := bytes.TrimSpace(append(bytes.Clone(marker), body...))
	digest := sha256.Sum256(section)
	if hex.EncodeToString(digest[:]) != reviewed {
		return ""
	}
	full := sha256.Sum256(doc)
	return hex.EncodeToString(full[:])
}

var canonicalGPTGeneration = regexp.MustCompile(`^gpt-([1-9][0-9]?)(?:\.([1-9][0-9]?|0))?(?:-[a-z][a-z0-9]*)*$`)

// The supplier card, not a customer-provided model label, establishes the
// generation against the supplier's documented range. Unknown aliases, title
// mismatches or ambiguous capability assertions cannot opt into a new wire.
func (md openAIDoc) explicitCacheGeneration(publicSlug string) bool {
	head, ok := md.root.FirstChild().(*ast.Heading)
	if !ok || head.Level != 1 {
		return false
	}
	for n := head.NextSibling(); n != nil; n = n.NextSibling() {
		if h, ok := n.(*ast.Heading); ok && h.Level == 1 {
			return false
		}
	}
	title := md.raw(head)
	if !strings.HasPrefix(title, "GPT-") || strings.ReplaceAll(strings.ToLower(title), " ", "-") != publicSlug {
		return false
	}
	m := canonicalGPTGeneration.FindStringSubmatch(publicSlug)
	if m == nil {
		return false
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	if major < 5 || major == 5 && minor < 6 {
		return false
	}
	markers := []string{"cache", "caching", "breakpoint"}
	supported, ok := md.commerceFeatureCount("Supported features", markers, "prompt_caching")
	if !ok || supported != 1 {
		return false
	}
	unsupported, ok := md.commerceFeatureCount("Unsupported features", markers, "prompt_caching")
	return ok && unsupported == 0
}

// Check again one background interval before expiry. A failed network
// read never changes the timestamp or extends the original deadline.
// No new origin, redirects, credentials, model API or mutable generation here.
func (c *Catalog) refreshCacheGuide(ctx context.Context, b *book, allow func(context.Context) bool) {
	if !b.guideFetching.TryLock() {
		return
	}
	defer b.guideFetching.Unlock()
	b.mu.RLock()
	now := c.now()
	fresh := b.cacheGuideSHA != "" && !now.Before(b.cacheGuideAt) && now.Before(b.cacheGuideAt.Add(ai.CommerceModelCapacityLifetime-6*time.Hour))
	b.mu.RUnlock()
	if fresh {
		return
	}
	doc, why := c.fetch(ctx, openAICacheGuideURL, 128<<10, allow)
	if why != "" || ctx.Err() != nil || !allow(ctx) {
		return
	}
	proof := cacheGuideProof(doc, reviewedCacheSemantics)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.cacheGuideSHA, b.cacheGuideAt = proof, now
}
