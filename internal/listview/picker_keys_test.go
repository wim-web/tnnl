package listview

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestPickerKeys(t *testing.T) {
	options := []Option{{Label: "alpha", Value: "first"}, {Label: "queue", Value: "second"}}
	// CSI-u encodes a standalone Esc even when the next key is in the same read.
	const esc = "\x1b[27u"
	for _, tt := range []struct {
		name  string
		keys  string
		quit  bool
		value string
	}{
		{name: "browse Esc", keys: "\x1b", quit: true},
		{name: "browse q", keys: "q", quit: true},
		{name: "browse Ctrl+C", keys: "\x03", quit: true},
		{name: "edit Ctrl+C", keys: "/q\x03", quit: true},
		{name: "edit Esc dismisses filter", keys: "/q" + esc + "\r", value: "first"},
		{name: "applied filter Esc clears filter", keys: "/q\t" + esc + "\r", value: "first"},
		{name: "applied filter q", keys: "/q\tq", quit: true},
		{name: "applied filter Ctrl+C", keys: "/q\t\x03", quit: true},
		{name: "browse Enter", keys: "j\r", value: "second"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			value, quit, err := renderOptions(ctx, "Select a cluster", options,
				tea.WithInput(strings.NewReader(tt.keys)),
				tea.WithOutput(io.Discard),
				tea.WithWindowSize(120, 24),
				tea.WithEnvironment([]string{"TERM=dumb", "NO_COLOR=1"}),
			)
			if err != nil || value != tt.value || quit != tt.quit {
				t.Fatalf("picker returned (%q, %t, %v), want (%q, %t, nil)", value, quit, err, tt.value, tt.quit)
			}
		})
	}
}

func TestPickerShowsKeysForCurrentFilter(t *testing.T) {
	for _, tc := range []struct {
		state list.FilterState
		hints []string
	}{
		{list.Unfiltered, []string{"enter select", "q/esc/ctrl+c quit"}},
		{list.Filtering, []string{"ctrl+c quit", "enter/tab apply filter", "esc cancel filter"}},
		{list.FilterApplied, []string{"enter select", "q/ctrl+c quit", "esc clear filter"}},
	} {
		m := newPicker("Select a cluster", []Option{{Label: "queue", Value: "first"}})
		m.resize(140, 24)
		if tc.state != list.Unfiltered {
			m.list.SetFilterText("q")
		}
		m.list.SetFilterState(tc.state)
		screen := ansi.Strip(m.View().Content)
		for _, hint := range tc.hints {
			if !strings.Contains(screen, hint) {
				t.Errorf("filter state %v missing help %q in %q", tc.state, hint, screen)
			}
		}
	}
}
