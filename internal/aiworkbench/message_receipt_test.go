package aiworkbench

import (
	"context"
	"errors"
	"testing"
)

type receiptReader struct {
	messageRepository
	found             bool
	err               error
	calls             int
	key, conversation string
	input             MessageInput
}

func (r *receiptReader) ReplayCommand(_ context.Context, _ Scope, id, key string, input MessageInput) (PlanningCommand, bool, error) {
	r.calls++
	r.key, r.conversation, r.input = key, id, input
	return r.command, r.found, r.err
}

func TestMessageReceiptNeverAcceptsOrDispatches(t *testing.T) {
	for name, input := range map[string]MessageInput{
		"text skill":      {Content: "rewrite", TextSkill: &TextSkillSelection{ID: "personal", Version: 3}},
		"product history": {Content: "rewrite", RecentProductHistory: &ProductHistoryRange{Start: 3, End: 5}},
		"project history": {Content: "rewrite", UseRecentProjectHistory: true},
	} {
		for _, stage := range []PlanningState{"", PlanningReadyToDispatch, PlanningUnknown, PlanningComplete} {
			t.Run(name+"/"+string(stage), func(t *testing.T) {
				r := &receiptReader{found: stage != ""}
				r.command = PlanningCommand{State: stage, ConversationID: "conversation", RequestFingerprint: "original", WorkScope: input.WorkScope()}
				plan := &messagePlanner{readyTerminal: true}
				svc := Service{Store: r, Plan: plan}
				cmd, found, err := svc.ReadMessageReceipt(context.Background(), Scope{OrganizationID: "org", ActorID: "actor"}, "conversation", "key", input)
				if err != nil || found != r.found || cmd.State != stage || r.calls != 1 || r.key != "key" || r.conversation != "conversation" || r.input.Content != input.Content || r.input.TextSkill != input.TextSkill || r.input.RecentProductHistory != input.RecentProductHistory || r.input.UseRecentProjectHistory != input.UseRecentProjectHistory {
					t.Fatalf("incorrect receipt read: %+v found=%v err=%v", r, found, err)
				}
				if r.appendCalls != 0 || plan.admissionCalls != 0 || plan.decideCalls != 0 {
					t.Fatalf("verification wrote or dispatched: %+v %+v", r, plan)
				}
			})
		}
	}
}

type deniedMessageReader struct{ messagePlanner }

func (*deniedMessageReader) AuthorizeReceipt(context.Context, Scope) error { return ErrNotFound }

func TestMessageReceiptRechecksPermissionBeforeLookup(t *testing.T) {
	r := &receiptReader{found: true}
	svc := Service{Store: r, Plan: &deniedMessageReader{}}
	_, found, err := svc.ReadMessageReceipt(context.Background(), Scope{OrganizationID: "org", ActorID: "actor"}, "conversation", "key", MessageInput{Content: "test", UseRecentProjectHistory: true})
	if !errors.Is(err, ErrNotFound) || found || r.calls != 0 {
		t.Fatalf("unauthorized read: %v found=%v calls=%d", err, found, r.calls)
	}
}

func TestMessageReceiptDoesNotConvertConflictsOrErrorsIntoMissing(t *testing.T) {
	for _, cause := range []error{ErrIdempotencyConflict, ErrUnavailable, ErrNotFound} {
		r := &receiptReader{err: cause}
		svc := Service{Store: r, Plan: &messagePlanner{}}
		if _, _, err := svc.ReadMessageReceipt(context.Background(), Scope{OrganizationID: "org", ActorID: "actor"}, "conversation", "key", MessageInput{Content: "test", UseRecentProjectHistory: true}); !errors.Is(err, cause) {
			t.Fatalf("got %v, want %v", err, cause)
		}
	}
}
