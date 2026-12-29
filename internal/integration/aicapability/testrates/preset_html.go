package testrates

import (
	"bytes"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// Read rendered table cells without running scripts or accepting superseded prices.
func textCell(n *html.Node) string {
	var b strings.Builder
	for ch := range n.Descendants() {
		if ch.Type == html.ElementNode {
			switch ch.Data {
			case "del", "s", "script", "style", "strike":
				return ""
			case "br":
				b.WriteString(" ")
			}
		}
		if ch.Type == html.TextNode && ch.Parent.Data != "sup" {
			b.WriteString(ch.Data)
		}
	}
	return strings.Join(strings.Fields(strings.ReplaceAll(b.String(), "\u200b", "")), " ")
}
func rawTable(table *html.Node) [][]string {
	var rows [][]string
	for n := range table.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		if n.Data == "table" {
			return nil
		}
		if n.Data != "tr" {
			continue
		}
		var r []string
		for cell := range n.ChildNodes() {
			if cell.Type == html.ElementNode && (cell.Data == "td" || cell.Data == "th") {
				r = append(r, textCell(cell))
			}
		}
		rows = append(rows, r)
	}
	return rows
}

var geminiModel = regexp.MustCompile("(?m)^\\*\\[\x60([a-z0-9.-]+)\x60\\]\\(/docs/models/([a-z0-9.-]+)\\)\\*$")
var geminiAmount = regexp.MustCompile(`^\$([0-9.]+)(?: \(text(?: / image / video(?: / audio)?)?\)(?: \$[0-9.]+ \(audio\))?)?$`)

func (s *schedule) gemini(doc string, now time.Time) {
	if !strings.Contains(doc, "\n# Gemini Developer API pricing\n") {
		return
	}
	for _, section := range strings.Split(doc, "\n## ")[1:] {
		before, tail, ok := strings.Cut(section, "\nStandard\n\n<table>")
		if !ok || strings.Contains(tail, "\nStandard\n") {
			continue
		}
		id := geminiModel.FindAllStringSubmatch(before, -1)
		if len(id) != 1 || id[0][1] != id[0][2] {
			continue
		}
		raw, _, closed := strings.Cut(tail, "</table>")
		if !closed {
			continue
		}
		root, err := html.Parse(strings.NewReader("<table>" + raw + "</table>"))
		if err != nil {
			continue
		}
		for node := range root.Descendants() {
			if node.Data != "table" || node.Type != html.ElementNode {
				continue
			}
			r := rawTable(node)
			if len(r) < 3 || strings.Join(r[0], "|") != "Feature|Free Tier|Paid Tier, per 1M tokens in USD" ||
				len(r[1]) != 3 || len(r[2]) != 3 || r[1][0] != "Input price" || r[2][0] != "Output price (including thinking tokens)" {
				break
			}
			s.geminiRates(id[0][1], r, now)
			break
		}
	}
}

const deepSchedule = "空闲时段价格为高峰时段价格的一半。北京时间周一至周五（不含中国法定节假日）9:00 - 12:00、14:00 - 18:00 为高峰时段；其余时段，包括周末及中国法定节假日全天均为空闲时段。"

// Only guaranteed off-peak periods can be determined without a holiday feed.
func offPeakEnd(now time.Time) time.Time {
	now = now.In(time.FixedZone("CST", 8*3600))
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	for i := 0; i < 4; i++ {
		if day.Weekday() != time.Saturday && day.Weekday() != time.Sunday {
			for _, h := range []int{9, 14} {
				start := day.Add(time.Duration(h) * time.Hour)
				if now.Before(start) {
					return start.UTC()
				}
				end := 12
				if h == 14 {
					end = 18
				}
				if now.Before(day.Add(time.Duration(end) * time.Hour)) {
					return time.Time{}
				}
			}
		}
		day = day.AddDate(0, 0, 1)
	}
	return time.Time{}
}

func yuan(v string) int64 {
	n, ok := strings.CutSuffix(v, "元")
	if !ok {
		return -1
	}
	return amount(n)
}
func (s *schedule) deepseek(raw []byte, start time.Time) {
	root, err := html.Parse(bytes.NewReader(raw))
	if err != nil {
		return
	}
	s.before = offPeakEnd(start)
	if s.before.IsZero() || bytes.Count(raw, []byte(deepSchedule)) != 1 {
		return
	}
	for n := range root.Descendants() {
		if n.Type != html.ElementNode || n.Data != "table" {
			continue
		}
		rows := rawTable(n)
		if len(rows) < 7 || len(rows[0]) < 2 || rows[0][0] != "模型" {
			continue
		}
		ids := rows[0][1:]
		for i, r := range rows {
			if len(r) == 0 || r[0] != "价格" || i+5 >= len(rows) {
				continue
			}
			tiers := rows[i : i+6]
			for j, label := range []string{"百万tokens输入 （缓存命中）", "百万tokens输入 （缓存未命中）", "百万tokens输出"} {
				low, peak := tiers[2*j], tiers[2*j+1]
				if j == 0 {
					low = low[1:]
					tiers[0] = low
				}
				if len(low) != len(ids)+2 || low[0] != label || low[1] != "空闲时段" || len(peak) != len(ids)+1 || peak[0] != "高峰时段" {
					return
				}
			}
			for k, id := range ids {
				rates := [3]int64{}
				for j := range rates {
					lo := yuan(tiers[2*j][k+2])
					if lo <= 0 || lo > 1e12 || lo*2 != yuan(tiers[2*j+1][k+1]) {
						lo = -1
					}
					rates[j] = lo
				}
				s.put(id, rates[1], rates[2], rates[0], untieredInputLimit)
				for _, row := range rows[:i] {
					if col := slices.Index(row, "图像理解"); col >= 0 && len(row) == col+1+len(ids) && row[col+1+k] == "支持" {
						s.admitVision(id)
					}
				}
			}
		}
	}
}

var geminiChange = regexp.MustCompile(`^\$([0-9.]+) through ([A-Za-z]+ [0-9]+, [0-9]+)\. \$([0-9.]+) starting ([A-Za-z]+ [0-9]+, [0-9]+)\.$`)
var geminiStorage = regexp.MustCompile(` \$[0-9.]+ / 1,000,000 tokens per hour \(storage price\)(?: through [A-Za-z]+ [0-9]+, [0-9]+\. \$[0-9.]+ / 1,000,000 tokens per hour \(storage price\) starting [A-Za-z]+ [0-9]+, [0-9]+\.)?$`)

// An unspecified transition zone cannot justify either rate while different
// zones can be on different sides of the boundary.
func geminiPrice(text string, now time.Time) (int64, time.Time) {
	if m := geminiAmount.FindStringSubmatch(text); m != nil {
		return amount(m[1]), time.Time{}
	}
	if m := geminiChange.FindStringSubmatch(text); m != nil {
		last, a := time.Parse("January 2, 2006", m[2])
		next, b := time.Parse("January 2, 2006", m[4])
		if a == nil && b == nil && last.AddDate(0, 0, 1).Equal(next) {
			cutoff := next.Add(-14 * time.Hour)
			if now.Before(cutoff) {
				return amount(m[1]), cutoff
			}
			if !now.Before(next.Add(12 * time.Hour)) {
				return amount(m[3]), time.Time{}
			}
		}
	}
	return -1, time.Time{}
}

func (s *schedule) geminiRates(id string, r [][]string, now time.Time) {
	if len(r) < 4 || len(r[3]) != 3 || r[3][0] != "Context caching price" {
		return
	}
	in, before := geminiPrice(r[1][2], now)
	out, end := geminiPrice(r[2][2], now)
	cache, implicit := strings.CutSuffix(r[3][2], " Implicit caching only (explicit caching is not supported).")
	if !implicit {
		cache = geminiStorage.ReplaceAllString(cache, "")
	}
	cached, stop := geminiPrice(cache, now)
	if before != end || before != stop {
		return
	}
	if implicit {
		// https://aistudio.google.com/docs/caching announces a cache-write
		// surcharge starting January 12, 2027. No explicit cache is requested.
		cutoff := time.Date(2027, 1, 11, 10, 0, 0, 0, time.UTC)
		if !now.Before(cutoff) {
			return
		}
		if before.IsZero() || cutoff.Before(before) {
			before = cutoff
		}
	}
	s.put(id, in, out, cached, untieredInputLimit)
	if strings.Contains(r[1][2], "(text / image / video") {
		s.admitVision(id)
	}
	if row, ok := s.rows[id]; ok {
		row.unifiedInput = geminiAmount.MatchString(r[1][2]) && !strings.Contains(r[1][2], "(")
		row.ValidBefore = before
		s.rows[id] = row
	}
}
