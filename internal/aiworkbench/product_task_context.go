package aiworkbench

// ProductTaskContext carries the selected source messages into preflight and generation.
// Message text remains user input. It grants no additional authority.
type ProductTaskContext struct {
	ScopeModelInput
	UserRequirements []string `json:"user_requirements"`
}

func (c PlanningCommand) ProductTaskContext(history []Message) (ProductTaskContext, error) {
	if !c.WorkScope.ProductTaskContext || c.ScopeRef().Absent() || c.SourceSequence == 0 ||
		len(history) == 0 || len(history) > 50 {
		return ProductTaskContext{}, ErrUnavailable
	}
	start := c.WorkScope.HistoryStartSequence
	if start == 0 {
		start = 1
	}
	last := history[len(history)-1]
	if last.ID != c.UserMessageID || last.Sequence != c.SourceSequence || last.Author != AuthorUser {
		return ProductTaskContext{}, ErrUnavailable
	}
	input := ProductTaskContext{ScopeModelInput: c.FrozenScope.EffectiveModelInput()}
	size := 0
	for i, message := range history {
		if message.Sequence != start+uint64(i) || message.ConversationID != c.ConversationID {
			return ProductTaskContext{}, ErrUnavailable
		}
		size += len(message.Content)
		if size > 64<<10 || message.Content == "" {
			return ProductTaskContext{}, ErrUnavailable
		}
		switch message.Author {
		case AuthorUser:
			input.UserRequirements = append(input.UserRequirements, message.Content)
		case AuthorAssistant:
			// Assistant replies do not replace explicit user requirements.
		default:
			return ProductTaskContext{}, ErrUnavailable
		}
	}
	return input, nil
}
