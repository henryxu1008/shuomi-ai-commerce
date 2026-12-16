package aiworkbench

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/contentagent"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
)

// ProductTaskContext carries the selected source messages into preflight and generation.
// Message text remains user input. It grants no additional authority.
type ProductTaskContext struct {
	ScopeModelInput
	UserRequirements         []string                               `json:"user_requirements"`
	DirectContentSelection   *reviewproposal.ContentSelection       `json:"-"`
	ConfirmedTrialAttributes []contentagent.ConfirmedTrialAttribute `json:"-"`

	ConfirmedSellingPointEvidence *contentagent.ConfirmedSellingPointEvidence `json:"-"`
}

// TitleHistoryDigest includes message identities and roles, not timestamps or
// presentation fields. Only user text is later projected to the model.
func TitleHistoryDigest(selection *TaskSelection, history []Message) string {
	type turn struct {
		ID       string
		Sequence uint64
		Author   MessageAuthor
		Content  string
	}
	turns := make([]turn, len(history))
	for i, m := range history {
		turns[i] = turn{m.ID, m.Sequence, m.Author, m.Content}
	}
	return scopeDigest(struct {
		Selection *TaskSelection
		Turns     []turn
	}{selection, turns})
}

// DirectCopyDigest seals the resolved quantity alongside the public selection.
func (w WorkScope) DirectCopyDigest(history []Message) string {
	return scopeDigest(struct {
		History  string
		Count    int
		Position int `json:",omitempty"`
	}{TitleHistoryDigest(w.TaskSelection, history), w.RequestedSellingPointsCount, w.RequestedSellingPointPosition})
}

// ProductTaskInput projects user text from the caller's authorized history window.
func (f FrozenScope) ProductTaskInput(history []Message) ProductTaskContext {
	input := ProductTaskContext{ScopeModelInput: f.EffectiveModelInput()}
	for _, message := range history {
		if message.Author == AuthorUser {
			input.UserRequirements = append(input.UserRequirements, message.Content)
		}
	}
	return input
}

func (c PlanningCommand) ProductTaskContext(history []Message) (ProductTaskContext, error) {
	if !c.WorkScope.ProductTaskContext || c.ScopeRef().Absent() || c.SourceSequence == 0 ||
		len(history) == 0 || len(history) > 50 {
		return ProductTaskContext{}, ErrUnavailable
	}
	start := uint64(1)
	if explicit := c.WorkScope.HistoryStartSequence; explicit != 0 {
		if history[0].Sequence != explicit || history[0].HistorySequence() == 0 {
			return ProductTaskContext{}, ErrUnavailable
		}
		start = history[0].HistorySequence()
	}
	last := history[len(history)-1]
	if last.ID != c.UserMessageID || last.Sequence != c.SourceSequence || last.Author != AuthorUser {
		return ProductTaskContext{}, ErrUnavailable
	}
	size := 0
	for i, message := range history {
		if message.HistorySequence() != start+uint64(i) || message.ConversationID != c.ConversationID {
			return ProductTaskContext{}, ErrUnavailable
		}
		size += len(message.Content)
		if size > 64<<10 || message.Content == "" {
			return ProductTaskContext{}, ErrUnavailable
		}
		if message.Author != AuthorUser && message.Author != AuthorAssistant {
			return ProductTaskContext{}, ErrUnavailable
		}
	}
	if c.WorkScope.DirectContentVersion == DirectTitleVersion &&
		(!c.DirectContentAccepted() || c.FrozenScope.TitleHistoryDigest != TitleHistoryDigest(c.WorkScope.TaskSelection, history)) {
		return ProductTaskContext{}, ErrUnavailable
	}
	if c.HasDirectCopyHistory() && (!c.DirectContentAccepted() || c.FrozenScope.DirectCopyHistoryV1 != c.WorkScope.DirectCopyDigest(history)) {
		return ProductTaskContext{}, ErrUnavailable
	}
	if f := c.FrozenScope; f.HasOwnFieldHistory() {
		if !c.PlannedOwnField() || f.OwnFieldDigest(c.WorkScope.TaskSelection) != TitleHistoryDigest(c.WorkScope.TaskSelection, history) {
			return ProductTaskContext{}, ErrUnavailable
		}
	}
	return c.FrozenScope.ProductTaskInput(history), nil
}
