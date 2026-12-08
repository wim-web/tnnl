package listview

import (
	"fmt"
	"strings"
	"testing"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func TestPickerKeepsHighlightedTaskVisible(t *testing.T) {
	const arnPrefix = "arn:aws:ecs:us-east-1:123456789012:task/demo/"
	for _, tt := range []struct {
		name   string
		width  int
		height int
		group  string
	}{
		{"short", 80, 8, "service:web"},
		{"narrow", 56, 16, "service:" + strings.Repeat("payments-", 9)},
		{"short and narrow", 56, 8, "service:" + strings.Repeat("決済", 20)},
		{"room for just the marker and ID", 33, 1, "service:web"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var items []list.Item
			var ids [12]string
			for n := range ids {
				ids[n] = fmt.Sprintf("%032x", n+1)
				items = append(items, item{Option{Label: tt.group, Suffix: ids[n], Value: arnPrefix + ids[n]}})
			}
			var picker tea.Model = model{list: list.New(items, itemDelegate{}, listWidth, listHeight)}
			size := tea.WindowSizeMsg{Width: tt.width, Height: tt.height}
			picker, _ = picker.Update(size)
			for n, id := range ids {
				if n > 0 {
					picker, _ = picker.Update(tea.KeyPressMsg{Code: tea.KeyDown})
				}
				checkHighlightedRow(t, picker, size, id)
			}

			size = tea.WindowSizeMsg{Width: 56, Height: 5}
			picker, _ = picker.Update(size)
			checkHighlightedRow(t, picker, size, ids[11])
			picker, _ = picker.Update(tea.KeyPressMsg{Code: tea.KeyUp})
			checkHighlightedRow(t, picker, size, ids[10])

			size = tea.WindowSizeMsg{Width: 160, Height: 24}
			picker, _ = picker.Update(size)
			checkHighlightedRow(t, picker, size, tt.group+" "+ids[10])

			size = tea.WindowSizeMsg{Width: 56, Height: 8}
			picker, _ = picker.Update(size)
			if h := lipgloss.Height(picker.View().Content); h > size.Height {
				t.Fatalf("resizing to %d rows rendered %d", size.Height, h)
			}
			checkHighlightedRow(t, picker, size, ids[10])

			picker, _ = picker.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			if got := picker.(model).choice; got != arnPrefix+ids[10] {
				t.Fatalf("Enter returned %q, want %q", got, arnPrefix+ids[10])
			}
		})
	}
}

func TestPickerFiltersOnFullServiceNameAndTaskID(t *testing.T) {
	group := "service:" + strings.Repeat("a", 64)
	items := []list.Item{
		item{Option{Label: group + "-workers", Suffix: "task-first"}},
		item{Option{Label: group + "-payments", Suffix: "task-second"}},
	}
	size := tea.WindowSizeMsg{Width: 24, Height: 8}
	picker, _ := (model{list: list.New(items, itemDelegate{}, listWidth, listHeight)}).Update(size)
	m := picker.(model)
	m.list.SetFilterText("payments task-second")
	checkHighlightedRow(t, m, size, "task-second")
}

func checkHighlightedRow(t *testing.T, picker tea.Model, size tea.WindowSizeMsg, want string) {
	t.Helper()
	screen := lipgloss.NewStyle().MaxWidth(size.Width).MaxHeight(size.Height).Render(picker.View().Content)
	for line := range strings.SplitSeq(screen, "\n") {
		if strings.Contains(line, ">") && strings.Contains(line, want) {
			return
		}
	}
	t.Fatalf("highlighted row missing %q at %dx%d:\n%s", want, size.Width, size.Height, screen)
}
