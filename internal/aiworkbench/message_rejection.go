package aiworkbench

import "errors"

var (
	ErrProjectRecentHistoryAvailable   = errors.New("project planning can use recent conversation history")
	ErrProjectRecentHistoryUnavailable = errors.New("project planning cannot use recent conversation history")
)

type ProductHistoryRange struct {
	Start uint64 `json:"startSequence"`
	End   uint64 `json:"sourceSequence"`
}

func (r ProductHistoryRange) Valid() bool {
	return r.Start > 1 && r.End >= r.Start && r.End-r.Start >= 2 && r.End-r.Start < 50
}

type RecentProductHistoryAvailable struct{ Range ProductHistoryRange }

func (e *RecentProductHistoryAvailable) Error() string {
	return "product planning can use the confirmed recent history"
}

// MessageNotAcceptedError proves that the submitted message did not enter execution.
// AppendUser excludes an earlier receipt before rejection. An oversized title
// skill snapshot cannot have been admitted with the supplied payload.
// Other errors with the same cause do not prove that a message was unaccepted.
type MessageNotAcceptedError struct{ Cause error }

func (e *MessageNotAcceptedError) Error() string { return e.Cause.Error() }
func (e *MessageNotAcceptedError) Unwrap() error { return e.Cause }

// ConversationNotAcceptedError proves that the serialized create path found
// no prior receipt and rejected the request before creating a conversation.
type ConversationNotAcceptedError struct{ Cause error }

func (e *ConversationNotAcceptedError) Error() string { return e.Cause.Error() }
func (e *ConversationNotAcceptedError) Unwrap() error { return e.Cause }
