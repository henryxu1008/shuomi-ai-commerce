package batchcapture

// Popup drives the extension's real action popup.
//
// D1.2 requires clicks on real controls. Reset uses the popup's two-step
// confirmation. Capture and handoff share one click that may close the
// popup. No method here sends a message to the extension background.
//
// The popup is driven over raw CDP because Playwright does not surface it as a
// Page; driver.go records why that is necessary on Chromium 144.

import (
	"encoding/json"
	"fmt"
	"time"
)

// Selectors from extensions/product-capture/src/popup.html. They are the popup's
// public surface: the extension's own tests and the design both refer to them.
const (
	selCapture    = "#capture"
	selFresh      = "#fresh"
	selConfirm    = "#new-confirm"
	selConfirmYes = "#new-confirm-button"
)

// PopupState is one consistent render of the popup document, so it reflects what
// a user would see rather than any internal executor belief.
type PopupState struct {
	Ready      bool `json:"ready"`
	FreshShown bool `json:"freshShown"`
}

// Popup is an attached action popup.
type Popup struct {
	raw      *rawSession
	driver   *Driver
	timeout  time.Duration
	attached bool
}

// stateScript reads every field in one evaluation so the returned state is a
// single render rather than a mix of several. It returns null until the popup's
// controls exist, which is how readiness is detected.
const stateScript = `(() => {
  const el = id => document.getElementById(id);
  const capture = el('capture'), fresh = el('fresh'), confirm = el('new-confirm'), recovery = el('recovery');
  // The static HTML starts with an enabled button. Only a completed status
  // render populates the shortcut field; do not depend on its translated text.
  if (!capture || !fresh || !confirm || !recovery || !el('shortcut')?.textContent) return null;
  return {
    ready: !capture.disabled && !capture.hidden && fresh.hidden && confirm.hidden && recovery.hidden,
    freshShown: !fresh.hidden,
  };
})()`

// State reads the current popup render.
func (p *Popup) State() (PopupState, error) {
	value, err := p.raw.evaluate(stateScript)
	if err != nil {
		return PopupState{}, err
	}
	if value == nil {
		return PopupState{}, fmt.Errorf("%w: popup document is not ready", ErrControlNotFound)
	}
	raw, err := json.Marshal(value)
	if err != nil {
		return PopupState{}, err
	}
	var state PopupState
	if err := json.Unmarshal(raw, &state); err != nil {
		return PopupState{}, fmt.Errorf("%w: unexpected popup state", ErrControlNotFound)
	}
	return state, nil
}

// WaitReady waits until the popup document has rendered its controls.
func (p *Popup) WaitReady() error {
	deadline := time.Now().Add(p.timeout)
	for time.Now().Before(deadline) {
		if _, err := p.State(); err == nil {
			return nil
		}
		time.Sleep(150 * time.Millisecond)
	}
	return fmt.Errorf("%w: popup never rendered %s", ErrControlNotFound, selCapture)
}

// evaluateBool reads the answer of a popup control script. Every script here returns
// a real boolean, or null when the control is absent, so the first result is the
// value to act on and the second only reports whether a boolean came back at all.
func evaluateBool(evaluate func(string) (any, error), script string) (answer bool, ok bool, err error) {
	value, err := evaluate(script)
	if err != nil {
		return false, false, err
	}
	answer, ok = value.(bool)
	return answer, ok, nil
}

// pollControl evaluates one control script until its answer is true, and reports
// pending if it never becomes true before the timeout.
func pollControl(evaluate func(string) (any, error), script string, timeout time.Duration, pending error) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		answer, ok, err := evaluateBool(evaluate, script)
		if err != nil {
			return err
		}
		// A missing control (null) answers no boolean and is still pending.
		if ok && answer {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return pending
}

// PrepareHandoff validates that a handoff is available and records which page
// targets already exist.
//
// It deliberately does not click anything: a failure here provably happens before
// the payload leaves the executor, so the caller may still treat the item as
// re-doable.
func (p *Popup) PrepareHandoff() (map[string]bool, error) {
	state, err := p.State()
	if err != nil {
		return nil, err
	}
	if !state.Ready {
		return nil, fmt.Errorf("%w: popup is not ready for a new capture", ErrNotRecapturable)
	}
	// Snapshot the tabs that already exist. The previous item's application tab is
	// normally still open and still carries the previous key, so only a tab this
	// handoff created may be adopted. A snapshot that cannot be taken is an error:
	// treating it as "no tabs" would let the previous item's tab pass as new.
	existing, err := p.driver.pageTargetIDs()
	if err != nil {
		return nil, err
	}
	return existing, nil
}

// DispatchHandoff clicks the extension's single capture-and-handoff control.
//
// This click is the item's point of no return: it hands the captured payload to the
// application. An error here means the click could not be *confirmed*, not that it
// did not happen, so the caller must treat the item as possibly submitted from this
// call onwards (design section 4 D2.1).
func (p *Popup) DispatchHandoff() error {
	return p.click(selCapture)
}

// AwaitHandoffURL returns the application URL that an already dispatched handoff
// opened. Failing to observe that URL never undoes the dispatch.
func (p *Popup) AwaitHandoffURL(existing map[string]bool) (string, error) {
	return p.driver.waitForAppTab(existing)
}

// Reset starts a new capture through the popup's real two-step confirmation.
// Design section 4 D1.1 requires a per-item reset so one item's capture can never
// be handed off as another item's.
func (p *Popup) Reset() error {
	state, err := p.State()
	if err != nil {
		return err
	}
	if !state.FreshShown {
		// No capture is held in this popup session, so there is no carried-over
		// state that could be attributed to the next item.
		return nil
	}
	if err := p.click(selFresh); err != nil {
		return err
	}
	if err := p.waitVisible(selConfirm); err != nil {
		return err
	}
	if err := p.click(selConfirmYes); err != nil {
		return err
	}
	deadline := time.Now().Add(p.timeout)
	for time.Now().Before(deadline) {
		next, err := p.State()
		if err != nil {
			return err
		}
		if next.Ready {
			return nil
		}
		time.Sleep(150 * time.Millisecond)
	}
	return fmt.Errorf("%w: popup reset did not take effect", ErrControlNotFound)
}

// Close detaches from the popup target.
func (p *Popup) Close() error {
	if p == nil || p.raw == nil || !p.attached {
		return nil
	}
	p.attached = false
	return p.raw.close()
}

// controlClick clicks one control and reports ErrControlNotFound unless the script
// confirmed that the click happened. The script answers false when the control is
// missing or already disabled, so the boolean's VALUE has to be checked: a boolean
// reply means the script ran, not that a click occurred.
func controlClick(evaluate func(string) (any, error), selector string) error {
	// Re-check the same rendered state in the click evaluation. A state
	// change during the durable write must not activate another operation.
	guard := ""
	if selector == selCapture {
		guard = "if (!" + stateScript + "?.ready) return false;"
	}
	script := fmt.Sprintf(`(() => {
  %s
  const el = document.querySelector(%q);
  if (!el || el.disabled || el.closest("[hidden]")) return false;
  el.click();
  return true;
})()`, guard, selector)
	clicked, ok, err := evaluateBool(evaluate, script)
	if err != nil {
		return err
	}
	if !ok || !clicked {
		return fmt.Errorf("%w: %s", ErrControlNotFound, selector)
	}
	return nil
}

func (p *Popup) click(selector string) error { return controlClick(p.raw.evaluate, selector) }

func (p *Popup) waitVisible(selector string) error {
	return pollControl(p.raw.evaluate, fmt.Sprintf(
		`(() => { const el = document.querySelector(%q); return el ? !el.hidden : false; })()`, selector),
		p.timeout,
		fmt.Errorf("%w: %s never became visible", ErrControlNotFound, selector))
}
