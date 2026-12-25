package goalread

import (
	"context"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

const MaxSavedQueries = 5

// SavedQueryReader is an optional local-only projection of the existing data
// acquisition and Collection owners. A witness verifies at least one live
// original; the historical saved count does not measure present availability.
type SavedQueryReader interface {
	ReadSavedQueries(context.Context, collection.Scope) (SavedQueryInventory, error)
}

type SavedQueryInventory struct {
	Queries    []SavedQuery `json:"queries"`
	Incomplete bool         `json:"incomplete"`
}

// Only the human projection below uses display fields. Proof and job locators
// remain in the existing private observation; they are never tool refs or
// model-visible output.
type SavedQuery struct {
	JobID, BatchID, QueryDigest, WitnessDigest string
	BatchRevision                              int64
	Site, Mode, Label, CreatedAt, State        string
	CategoryNode                               string
	Limit, Saved, Failed                       int
}

// CanDisplaySavedQueryLabel preserves the original text within NormalizeQuery
// limits (200 Unicode characters), but never renders URLs or controls.
func CanDisplaySavedQueryLabel(label string) bool {
	return label != "" && utf8.RuneCountInString(label) <= 200 && safe(label, 800) == label
}

func (q SavedQuery) validCategory() bool {
	if q.Mode == "category" && q.Label != q.CategoryNode {
		return false
	}
	if q.CategoryNode == "" {
		return q.Mode == "keyword"
	}
	return len(q.CategoryNode) <= 20 && strings.Trim(q.CategoryNode, "0123456789") == ""
}

func (inventory SavedQueryInventory) valid() bool {
	if inventory.Queries == nil || len(inventory.Queries) > MaxSavedQueries {
		return false
	}
	seen := map[string]bool{}
	for _, q := range inventory.Queries {
		_, err := time.Parse(time.RFC3339Nano, q.CreatedAt)
		if !collection.ValidID(q.JobID) || !collection.ValidID(q.BatchID) || q.BatchRevision < 1 ||
			len(q.QueryDigest) != 64 || len(q.WitnessDigest) != 64 || seen[q.JobID] || q.Site != "us" || err != nil ||
			(q.Mode != "keyword" && q.Mode != "category") || !CanDisplaySavedQueryLabel(q.Label) || !q.validCategory() ||
			(q.State != "SUCCEEDED" && q.State != "PARTIAL" && q.State != "CANCELED") ||
			q.Limit < 1 || q.Limit > 200 || q.Saved < 1 || q.Failed < 0 || q.Saved > q.Limit || q.Failed > q.Limit-q.Saved {
			return false
		}
		seen[q.JobID] = true
	}
	return true
}

func describeSavedQueries(o output) (string, error) {
	inventory := o.Proof.SavedQueries
	if inventory == nil || o.Status != "NO_VISIBLE_PROJECTS" || len(o.Rows) != 0 || o.Incomplete || !inventory.valid() {
		return "", agent.ErrInvalid
	}
	var jobs []string
	for _, q := range inventory.Queries {
		mode := "关键词"
		if q.Mode == "category" {
			mode = "类目"
		}
		state := map[string]string{"SUCCEEDED": "已完成", "PARTIAL": "部分完成", "CANCELED": "已取消（仍有已保存原件）"}[q.State]
		label := q.Label
		if q.Mode == "keyword" && q.CategoryNode != "" {
			label += "（类目过滤 " + q.CategoryNode + "）"
		}
		jobs = append(jobs, "Amazon 美国站 · "+mode+" "+label+" · "+q.CreatedAt+" · "+state+" · 原请求上限 "+strconv.Itoa(q.Limit)+" 条，当时保存 "+strconv.Itoa(q.Saved)+" 条，失败 "+strconv.Itoa(q.Failed)+" 条；已核验当前至少一份可读原件")
	}
	summary := "最近已保存的查询："
	if len(jobs) == 0 {
		summary += "本次未找到符合条件的可读原件。"
	} else {
		summary += strings.Join(jobs, "；") + "。"
	}
	if inventory.Incomplete {
		summary += "本次只核对了有限记录，尚未查全。"
	}
	return summary + " 以上是近期已保存的查询，不代表与本次关键词匹配，也不代表整批原件当前均可读、市场需求或销量。可在市场调研建立或打开研究项目，从已保存的查询选择样本；或在数据市场核对原任务。若没有所需资料，需使用原数据市场明确站点、关键词/类目、范围和用量后再提交。本轮未提交或继续采集，未自动创建项目或关联资料。", nil
}
