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
		{"normal", "before,original,claim,before,original,start,settled,fence,stop,after,fence", true},
		{"lost claim", "before,original,claim", false},
		{"initial guard", "before", false},
		{"changed run", "before,original,claim,before,original", false},
		{"second observer guard", "before,original,claim,before", false},
		{"unknown start", "before,original,claim,before,original,start,stop", false},
		{"late history after stop", "before,original,claim,before,original,start,settled,fence,stop,after,fence", false},
		{"late history at query", "before,original,claim,before,original,start,settled,fence,stop", false},
		{"unknown settlement", "before,original,claim,before,original,start,settled,stop", false},
		{"external backlog", "before,original,claim,before,original,start,settled,fence,stop,after", false},
		{"settled visibility lag", "before,original,claim,before,original,start,settled,fence,stop,after,after,fence", true},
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
				deliveryLength: func(context.Context, *RetainedTickObservation) (int64, error) {
					calls = append(calls, "fence")
					if tc.name == "late history at query" || post > 0 && tc.name == "late history after stop" {
						return 42, nil
					}
					return 41, nil
				},
				checkSettled: func(context.Context, *RetainedTickObservation) (int64, error) {
					calls = append(calls, "settled")
					if tc.name == "unknown settlement" {
						return 0, uncertain
					}
					return 41, nil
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
