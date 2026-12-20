package testrates

import (
	"crypto/sha256"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// Only the synchronous generation/edit protocol's Beijing table has one
// unconditional price for both calls. In particular, do not turn the adjacent
// input + output and per-resolution tables into a flat one-image charge.
func bailianImages(doc []byte) map[string]int64 {
	const rule = "qwen-image-2.0 系列按张计费，支持文生图与图生图/图像编辑，各地域单价如下。"
	body := "\n" + string(doc)
	for depth, title := range []string{"图像生成", "千问图像生成与编辑", "千问图像生成与编辑2.0系列"} {
		heading := "\n" + strings.Repeat("#", depth+2) + " "
		var section string
		for _, part := range strings.Split(body, heading)[1:] {
			if headingTitle(part) != title {
				continue
			}
			if section != "" {
				return nil
			}
			section = part
		}
		if section == "" {
			return nil
		}
		body = section
	}
	_, content, _ := strings.Cut(body, "\n")
	lead, tabs, ok := strings.Cut(content, "<Tabs>")
	if !ok || strings.TrimSpace(lead) != rule || strings.Contains(tabs, "<Tabs>") {
		return nil
	}
	tabs, _, ok = strings.Cut(tabs, "</Tabs>")
	if !ok {
		return nil
	}
	const beijing = `<Tab title="华北2（北京）">`
	if strings.Count(tabs, beijing) != 1 {
		return nil
	}
	_, rest, _ := strings.Cut(tabs, beijing)
	raw, _, ok := strings.Cut(rest, "</Tab>")
	if !ok || strings.Contains(raw, "<Tab") || !strings.HasPrefix(strings.TrimSpace(raw), "<table") {
		return nil
	}
	tables, ok := bailianTables(raw)
	if !ok || len(tables) != 1 {
		return nil
	}
	rows := bailianRows(tables[0])
	if len(rows) < 2 || len(rows[0]) != 3 {
		return nil
	}
	for i, label := range []string{"模型ID（ModelID）", "输出单价", "免费额度"} {
		if rows[0][i].Data != "th" || strings.Join(strings.Fields(bailianCell(rows[0][i])), "") != label {
			return nil
		}
	}
	result := make(map[string]int64)
	for _, row := range rows[1:] {
		model := bailianCell(row[0])
		unit, ok := strings.CutSuffix(bailianCell(row[1]), "元/张")
		price, valid := micros(unit)
		if row[0].Data != "td" || row[1].Data != "td" || row[2].Data != "td" || !validPublicID(model) || !ok || !valid || price > 1e12 || result[model] != 0 {
			return nil
		}
		result[model] = price
	}
	return result
}

func (b *book) observeBailianVision(digest [sha256.Size]byte, models map[string]bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	// Replace the full public specification, including removals. It does not
	// carry or renew the per-model price kept in rows.
	b.bailianVision = models
	for k, old := range b.rows {
		if old.Detail != ([sha256.Size]byte{}) && old.Detail != digest {
			delete(b.rows, k)
		}
	}
}

// For models outside the dedicated VL pricing section require the public
// image-input specification, not just a text price or an ID pattern.
func bailianVisionModels(doc []byte) map[string]bool {
	body := string(doc)
	if !strings.HasPrefix(body, "# 文本生成与视觉理解\n") {
		return nil
	}
	root, err := html.Parse(strings.NewReader(body))
	if err != nil {
		return nil
	}
	found := map[string]bool{}
	for n := range root.Descendants() {
		if n.Type != html.ElementNode || n.Data != "table" {
			continue
		}
		rows := bailianGrid(n, 12)
		if len(rows) < 2 || strings.Join(strings.Fields(bailianCell(rows[0][0])), "") != "模型ID（ModelID）" {
			continue
		}
		count, pixels, input, output := -1, -1, -1, -1
		for i, h := range rows[0] {
			if h.Data != "th" {
				return nil
			}
			switch bailianCell(h) {
			case "最大图片数":
				count = i
			case "最大像素/图":
				pixels = i
			case "输入":
				input = i
			case "输出":
				output = i
			}
		}
		if count < 1 {
			continue
		}
		for _, row := range rows[1:] {
			id := bailianCell(row[0])
			if !validPublicID(id) {
				continue
			}
			// A contradictory row invalidates that ID even across tables.
			if valid, seen := found[id]; seen && !valid {
				continue
			}
			found[id] = false
			size, err := strconv.ParseUint(bailianCell(row[count]), 10, 32)
			if err != nil || size < 1 || row[count].Data != "td" {
				continue
			}
			if input >= 0 || output >= 0 {
				if input < 1 || output < 1 || bailianCell(row[output]) != "文本" {
					continue
				}
				m := bailianCell(row[input])
				if m != "文本、图像、视频" && m != "文本、图像" {
					continue
				}
			} else if pixels < 1 || bailianTokenCount(bailianCell(row[pixels])) < 1 {
				continue
			}
			found[id] = true
		}
	}
	return found
}
