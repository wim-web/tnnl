package listview

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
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
		help  []string
	}{
		{name: "browse Esc", keys: "\x1b", quit: true, help: []string{"q/esc/ctrl+c quit"}},
		{name: "browse q", keys: "q", quit: true},
		{name: "browse Ctrl+C", keys: "\x03", quit: true},
		{name: "edit Ctrl+C", keys: "/q\x03", quit: true, help: []string{" ctrl+c quit", "tab apply filter", "esc cancel filter"}},
		{name: "edit Esc dismisses filter", keys: "/q" + esc + "\r", value: "first"},
		{name: "applied filter Esc clears filter", keys: "/q\t" + esc + "\r", value: "first"},
		{name: "applied filter q", keys: "/q\tq", quit: true, help: []string{"q/ctrl+c quit", "esc clear filter"}},
		{name: "applied filter Ctrl+C", keys: "/q\t\x03", quit: true},
		{name: "browse Enter", keys: "j\r", value: "second", help: []string{"enter select"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			var screen bytes.Buffer
			value, quit, err := renderOptions(ctx, "Select a cluster", options,
				tea.WithInput(strings.NewReader(tt.keys)),
				tea.WithOutput(&screen),
				tea.WithWindowSize(120, 24),
				tea.WithEnvironment([]string{"TERM=dumb", "NO_COLOR=1"}),
			)
			if err != nil || value != tt.value || quit != tt.quit {
				t.Fatalf("picker returned (%q, %t, %v), want (%q, %t, nil)", value, quit, err, tt.value, tt.quit)
			}
			for _, hint := range tt.help {
				if !strings.Contains(screen.String(), hint) {
					t.Errorf("picker help is missing %q", hint)
				}
			}
		})
	}
}
