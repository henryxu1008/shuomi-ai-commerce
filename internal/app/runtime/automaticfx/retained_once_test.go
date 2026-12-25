package automaticfxruntime

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestIsolatedOwnerOneShotLifecycle(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		ok         bool
	}{
		{"normal", "before,original,claim,before,original,start,settled,stop,after", true},
		{"lost claim", "before,original,claim", false},
		{"initial guard", "before", false},
		{"changed run", "before,original,claim,before,original", false},
		{"second observer guard", "before,original,claim,before", false},
		{"unknown start", "before,original,claim,before,original,start,stop", false},
		{"unknown settlement", "before,original,claim,before,original,start,settled,stop", false},
		{"external backlog", "before,original,claim,before,original,start,settled,stop,after", false},
		{"settled visibility lag", "before,original,claim,before,original,start,settled,stop,after,after", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			uncertain := errors.New("unknown")
			var calls []string
			observe, pre, post := 0, 0, 0
			r := retainedExecution{
				isolated: func(_ context.Context, b bool) error {
					if b {
						pre++
						calls = append(calls, "before")
						if tc.name == "initial guard" || tc.name == "second observer guard" && pre == 2 {
							return uncertain
						}
						return nil
					}
					post++
					calls = append(calls, "after")
					if tc.name == "external backlog" {
						return uncertain
					}
					if tc.name == "settled visibility lag" && post == 1 {
						return errRetainedVisibilityLag
					}
					return nil
				},
				original: func(context.Context) (*RetainedTickObservation, error) {
					calls = append(calls, "original")
					observe++
					o := &RetainedTickObservation{tickRun: "original"}
					if tc.name == "changed run" && observe == 2 {
						o.tickRun = "other"
					}
					return o, nil
				},
				revalidateAndClaim: func(context.Context) error {
					calls = append(calls, "claim")
					if tc.name == "lost claim" {
						return uncertain
					}
					return nil
				},
				start: func() error {
					calls = append(calls, "start")
					if tc.name == "unknown start" {
						return uncertain
					}
					return nil
				},
				stop: func() { calls = append(calls, "stop") },
				checkSettled: func(context.Context, *RetainedTickObservation) (bool, error) {
					calls = append(calls, "settled")
					if tc.name == "unknown settlement" {
						return false, uncertain
					}
					return true, nil
				},
			}
			if err := r.run(context.Background()); (err == nil) != tc.ok {
				t.Fatalf("result %v", err)
			}
			if got := strings.Join(calls, ","); got != tc.want {
				t.Fatalf("%s", got)
			}
		})
	}
}
