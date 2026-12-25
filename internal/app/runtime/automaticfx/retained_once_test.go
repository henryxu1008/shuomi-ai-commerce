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
		{"settled describe", "before,original,claim,before,original,start,settled,stop", false},
		{"settled history", "before,original,claim,before,original,start,settled,stop", false},
		{"settled query", "before,original,claim,before,original,start,settled,stop", false},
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
					switch tc.name {
					case "unknown settlement":
						return 0, uncertain
					case "settled describe":
						return 0, markRetainedFXStage(retainedFXSettledDescribe, uncertain)
					case "settled history":
						return 0, markRetainedFXStage(retainedFXSettledHistory, uncertain)
					case "settled query":
						return 0, markRetainedFXStage(retainedFXSettledQuery, uncertain)
					}
					return 41, nil
				},
			}
			err := r.run(context.Background())
			if (err == nil) != tc.ok {
				t.Fatalf("result %v", err)
			}
			wantStages := map[string]string{
				"settled describe":        "settled-describe",
				"settled history":         "settled-history",
				"settled query":           "settled-query",
				"late history at query":   "history-recheck",
				"late history after stop": "history-recheck",
				"unknown settlement":      "settled-check",
				"external backlog":        "post-stop-queue",
			}
			if want, ok := wantStages[tc.name]; ok && RetainedFXFailureStage(err) != want {
				t.Fatalf("safe failure stage = %q, want %q", RetainedFXFailureStage(err), want)
			}
			if got := strings.Join(calls, ","); got != tc.want {
				t.Fatalf("%s", got)
			}
		})
	}
}

// The isolated CLI may report a fixed phase, never an underlying private error.
func TestRetainedFXSafeFailureStage(t *testing.T) {
	private := errors.New("private-credential-value")
	e := markRetainedFXStage(retainedFXFinalPrice, private)
	if RetainedFXFailureStage(e) != "final-price" || !errors.Is(e, private) || strings.Contains(e.Error(), "private-credential-value") {
		t.Fatal("stage did not preserve the underlying error safely")
	}
	if RetainedFXFailureStage(errors.Join(errors.New("close error"), e)) != "final-price" {
		t.Fatal("owner cleanup lost the fixed phase")
	}
	if RetainedFXFailureStage(private) != "owner-prerequisite-or-unclassified" || RetainedFXFailureStage(nil) != "owner-prerequisite-or-unclassified" {
		t.Fatal("unclassified error may not be reclassified")
	}
	if outer := markRetainedFXStage(retainedFXSettledCheck, e); RetainedFXFailureStage(outer) != "final-price" {
		t.Fatal("wrapping hid the more specific fixed phase")
	}
	if e := markRetainedFXStage(retainedFXPostStopQueue, errRetainedVisibilityLag); !errors.Is(e, errRetainedVisibilityLag) {
		t.Fatal("visibility lag identity changed")
	}
	if markRetainedFXStage(retainedFXFinalPrice, nil) != nil || RetainedFXFailureStage(markRetainedFXStage(retainedFXStage(255), private)) != "owner-prerequisite-or-unclassified" {
		t.Fatal("nil or unknown phase changed meaning")
	}
}
