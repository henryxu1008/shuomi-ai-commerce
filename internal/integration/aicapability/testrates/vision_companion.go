package testrates

import (
	"bytes"
	"context"
	"crypto/sha256"
	"maps"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

const (
	geminiModels  = "https://aistudio.google.com/docs/models.md"
	kimiModelList = "https://platform.kimi.com/docs/models"
	miniMatrix    = "https://platform.minimax.cn/docs/guides/text-models-matrix.md"
)

func needsVisionCompanion(provider string, r Observation) bool {
	return visionCompanion(provider) != "" && (provider != "google" || r.unifiedInput)
}

func visionCompanion(provider string) string {
	switch provider {
	case "google":
		return geminiModels
	case "moonshot":
		return kimiModelList
	case "minimax":
		return miniMatrix
	}
	return ""
}

// Called with the same public-document lease as the tariff. A new or
// unreadable model list retires prior vision quotes, never unrelated text.
func (c *Catalog) supplementVision(ctx context.Context, b *book, provider string, allow func(context.Context) bool) string {
	if b.visionDetail != ([sha256.Size]byte{}) {
		return ""
	}
	source := visionCompanion(provider)
	doc, why := c.fetch(ctx, source, 1<<20, allow)
	digest := sha256.Sum256(doc)
	ids := visionIDs(provider, doc)
	b.mu.Lock()
	defer b.mu.Unlock()
	for k, r := range b.rows {
		if r.VisionInput && needsVisionCompanion(provider, r) && r.Detail != digest {
			delete(b.rows, k)
		}
	}
	if why != "" {
		return why
	}
	if len(ids) == 0 {
		return "price-missing"
	}
	// Readers may hold the last projection. Replace, never mutate those maps.
	rows := maps.Clone(b.public)
	hints := maps.Clone(b.hints)
	if hints == nil {
		hints = map[string]DirectoryHint{}
	}
	for id := range ids {
		if needsVisionCompanion(provider, rows[id]) {
			hints[id] = DirectoryHint{Text: true, Vision: true}
		}
	}
	for id, row := range rows {
		if needsVisionCompanion(provider, row) {
			row.VisionInput = ids[id]
		}
		rows[id] = row
	}
	b.public, b.hints, b.visionDetail = rows, hints, digest
	return ""
}

func visionIDs(provider string, doc []byte) map[string]bool {
	switch provider {
	case "google":
		return geminiVisionIDs(string(doc))
	case "minimax":
		_, section, ok := bytes.Cut(doc, []byte("\n## 基础能力\n"))
		if !ok {
			return nil
		}
		doc, _, _ = bytes.Cut(section, []byte("\n## "))
		doc = bytes.ReplaceAll(doc, []byte("\\\n"), []byte("\n"))
	case "moonshot":
	default:
		return nil
	}
	root, err := html.Parse(bytes.NewReader(doc))
	if err != nil {
		return nil
	}
	ids := map[string]bool{}
	seen := map[string]bool{}
	section := false
	matches := 0
	for n := range root.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		if n.Data == "h2" {
			section = textCell(n) == "多模态模型"
		}
		if n.Data != "table" {
			continue
		}
		rows := rawTable(n)
		if len(rows) < 2 {
			continue
		}
		header := rows[0]
		if provider == "moonshot" {
			if !section || !slices.Equal(header, []string{"模型名称", "描述"}) {
				continue
			}
		} else if len(header) != 5 || !slices.Equal(header[:3], []string{"模型", "支持接口", "输入模态"}) {
			continue
		}
		matches++
		official := false
		for _, row := range rows[1:] {
			if provider == "minimax" && len(row) == 2 && row[1] == "" {
				official = row[0] == "官方模型"
				continue
			}
			if len(row) != len(header) {
				return nil
			}
			id := strings.Trim(row[0], "`")
			if !validPublicID(id) || seen[id] {
				return nil
			}
			seen[id] = true
			if provider == "moonshot" {
				// Require the explicitly published input statement in the current
				// multimodal table. Membership, name or a deprecated ID alone cannot admit.
				if strings.Contains(row[1], "原生支持视觉理解") || strings.Contains(row[1], "原生图片、视频输入") {
					ids[id] = true
				}
				continue
			}
			inputs := strings.Split(row[2], "、")
			if official && slices.Contains(inputs, "图片") && slices.Contains(inputs, "文本") && strings.Contains(" "+row[1]+" ", " Chat Completions ") {
				ids[id] = true
			}
		}
	}
	if matches != 1 {
		return nil
	}
	return ids
}

// Match the provider's literal model code and modalities in the same card.
// The tariff must separately have a single unqualified input unit and text output.
func geminiVisionIDs(doc string) map[string]bool {
	ids, seen := map[string]bool{}, map[string]bool{}
	for _, section := range strings.Split(doc, "\n*   *Model code* ")[1:] {
		lines := strings.SplitN(section, "\n", 5)
		if len(lines) < 4 || !strings.HasPrefix(lines[1], "*   *Context* **") || !strings.HasPrefix(lines[2], "*   *Max output* **") {
			continue
		}
		id, ok := strings.CutPrefix(lines[0], "\x60")
		if !ok {
			continue
		}
		id, ok = strings.CutSuffix(id, "\x60")
		if !ok || !validPublicID(id) {
			continue
		}
		if seen[id] {
			delete(ids, id)
			continue
		}
		seen[id] = true
		content, ok := strings.CutPrefix(lines[3], "*   *Modalities* **")
		if !ok {
			continue
		}
		content, ok = strings.CutSuffix(content, "**")
		modalities := strings.Split(content, ", ")
		if ok && slices.Contains(modalities, "Text") && slices.Contains(modalities, "Image") {
			ids[id] = true
		}
	}
	return ids
}
