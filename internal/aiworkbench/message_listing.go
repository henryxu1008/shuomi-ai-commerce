package aiworkbench

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
)

// MessageListingSelection is constructed from current, authorized owner facts.
// It keeps only the selected business identities and the version of the item.
type MessageListingSelection struct {
	StoppedPlanID       string `json:"stoppedPlanId,omitempty"`
	StoppedPlanRevision int64  `json:"stoppedPlanRevision,omitempty"`
	StoppedPlanHash     string `json:"stoppedPlanHash,omitempty"`
	RecheckedApplyID    string `json:"recheckedApplyId,omitempty"`
	ItemID              string `json:"itemId"`
	ItemVersion         uint64 `json:"itemVersion,string"`
	StoreID             string `json:"storeId"`
	StoreVersion        uint64 `json:"storeVersion,string"`
	SourceID            string `json:"sourceId,omitempty"`
	DraftReceiptID      string `json:"draftReceiptId,omitempty"`
	TaskID              string `json:"taskId,omitempty"`
	ProposalID          string `json:"proposalId,omitempty"`
	ProposalDigest      string `json:"proposalDigest,omitempty"`
}

func (s MessageListingSelection) Valid() bool {
	if !listingUUID(s.ItemID) || !listingUUID(s.StoreID) || s.ItemVersion == 0 || s.StoreVersion == 0 {
		return false
	}
	if s.SourceID != "" && !listingUUID(s.SourceID) || s.DraftReceiptID != "" && (s.SourceID == "" || !listingUUID(s.DraftReceiptID)) {
		return false
	}
	if s.StoppedPlanID != "" {
		return listingUUID(s.StoppedPlanID) && s.StoppedPlanRevision > 0 && validListingFingerprint(s.StoppedPlanHash) &&
			listingUUID(s.RecheckedApplyID) && s.SourceID != "" && s.DraftReceiptID == "" && s.TaskID == "" && s.ProposalID == "" && s.ProposalDigest == ""
	}
	if s.StoppedPlanRevision != 0 || s.StoppedPlanHash != "" || s.RecheckedApplyID != "" {
		return false
	}
	if s.ProposalID == "" {
		return s.TaskID == "" && s.ProposalDigest == ""
	}
	return listingUUID(s.TaskID) && listingUUID(s.ProposalID) && validListingFingerprint(s.ProposalDigest) && s.DraftReceiptID == ""
}

type MessageListingStageKind string

const (
	MessageListingTransfer MessageListingStageKind = "transfer"
	MessageListingTarget   MessageListingStageKind = "target"
	MessageListingPlan     MessageListingStageKind = "plan"
	MessageListingDraft    MessageListingStageKind = "draft"
	MessageListingDelivery MessageListingStageKind = "delivery_repair"
	MessageListingPublish  MessageListingStageKind = "publish"
)

// MessageListingStage freezes an original owner request before its first write.
// A recorded stage authorizes neither execution nor replay of that write.
type MessageListingStage struct {
	Kind        MessageListingStageKind `json:"kind"`
	Key         string                  `json:"key"`
	Fingerprint string                  `json:"fingerprint"`
	Input       string                  `json:"-"`
}

// NewMessageListingStage records the exact normalized handoff to the owner.
func NewMessageListingStage(kind MessageListingStageKind, key string, input any) (MessageListingStage, error) {
	raw, err := json.Marshal(input)
	if err != nil {
		return MessageListingStage{}, ErrInvalid
	}
	stage := MessageListingStage{Kind: kind, Key: key, Fingerprint: listingInputDigest(raw), Input: string(raw)}
	if !stage.Valid() {
		return MessageListingStage{}, ErrInvalid
	}
	return stage, nil
}

func (s MessageListingStage) Valid() bool {
	switch s.Kind {
	case MessageListingTransfer, MessageListingTarget, MessageListingPlan, MessageListingDraft, MessageListingDelivery, MessageListingPublish:
		return listingUUID(s.Key) && len(s.Input) > 1 && len(s.Input) <= 4096 &&
			s.Input[0] == '{' && json.Valid([]byte(s.Input)) && s.Fingerprint == listingInputDigest([]byte(s.Input))
	default:
		return false
	}
}

func listingInputDigest(raw []byte) string {
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}

func validListingFingerprint(value string) bool {
	raw, err := hex.DecodeString(value)
	return err == nil && len(raw) == 32 && strings.ToLower(value) == value
}

type MessageListingBinding struct {
	MessageID  string                  `json:"messageId"`
	RequestKey string                  `json:"requestKey"`
	Selection  MessageListingSelection `json:"selection"`
	Stages     []MessageListingStage   `json:"stages,omitempty"`
}
