package listview

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func TestRenderOptionsCancelsWhileWaitingForInput(t *testing.T) {
	const label = "idle-option"
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	cause := errors.New("caller stopped choosing")
	output := cancelOnDisplay{label, func() { cancel(cause) }}

	input, keys := io.Pipe()
	defer input.Close()
	defer keys.Close()
	watchdog := time.AfterFunc(5*time.Second, func() {
		keys.CloseWithError(errors.New("timed out waiting for chooser to exit"))
	})

	selected, quit, err := renderOptions(ctx, "Choose", []Option{{Label: label, Value: "value"}},
		tea.WithInput(input), tea.WithOutput(output), tea.WithWindowSize(80, 24))
	if !watchdog.Stop() {
		t.Fatal("chooser kept waiting for input after cancellation")
	}
	if selected != "" || quit || !errors.Is(err, context.Canceled) || !errors.Is(err, cause) {
		t.Fatalf("renderOptions() = (%q, %t, %v), want cancellation with caller's cause", selected, quit, err)
	}
}

type cancelOnDisplay struct {
	label  string
	cancel func()
}

func (w cancelOnDisplay) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte(w.label)) {
		w.cancel()
	}
	return len(p), nil
}
