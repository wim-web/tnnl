package listview

import (
	"strings"
	"testing"
	"testing/synctest"

	"charm.land/bubbles/v2/cursor"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
)

func newFilterPicker() model {
	items := []list.Item{
		item{Option{Label: "service-alpha", Value: "alpha"}},
		item{Option{Label: "service-bravo", Value: "bravo"}},
	}
	return model{list: list.New(items, itemDelegate{}, 80, listHeight)}
}

func filterKey(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

func sendPickerMsg(m *model, msg tea.Msg) tea.Cmd {
	updated, cmd := m.Update(msg)
	*m = updated.(model)
	return cmd
}

// Run the commands from one input event when the test chooses to deliver them.
func deliverPickerCmd(m *model, cmd tea.Cmd) (quit bool) {
	if cmd == nil {
		return false
	}
	switch msg := cmd().(type) {
	case tea.QuitMsg:
		return true
	case cursor.BlinkMsg:
		return false // A cursor tick would schedule the next tick indefinitely.
	case tea.BatchMsg:
		for _, child := range msg {
			if deliverPickerCmd(m, child) {
				return true
			}
		}
		return false
	default:
		return deliverPickerCmd(m, sendPickerMsg(m, msg))
	}
}

func requirePickerOpen(t *testing.T, m *model, msg tea.Msg) {
	t.Helper()
	quit := deliverPickerCmd(m, sendPickerMsg(m, msg))
	if quit || m.choice != "" {
		t.Fatalf("%v selected %q, quit = %t", msg, m.choice, quit)
	}
}

func requireBravoVisible(t *testing.T, m model) {
	t.Helper()
	view := m.View().Content
	if strings.Contains(view, "service-alpha") || !strings.Contains(view, "service-bravo") {
		t.Fatalf("want only service-bravo in the list, got:\n%s", view)
	}
}

func TestFilterEnterAppliesBeforeSelection(t *testing.T) {
	for _, schedule := range []string{"burst", "after preview"} {
		t.Run(schedule, func(t *testing.T) {
			m := newFilterPicker()
			m.list.FilterInput.SetVirtualCursor(false)
			enter := tea.KeyPressMsg{Code: tea.KeyEnter}
			requirePickerOpen(t, &m, filterKey('/'))
			preview := sendPickerMsg(&m, filterKey('b'))
			if schedule == "after preview" {
				deliverPickerCmd(&m, preview)
				requireBravoVisible(t, m)
			}

			requirePickerOpen(t, &m, enter)
			if schedule == "burst" {
				deliverPickerCmd(&m, preview)
			}
			requireBravoVisible(t, m)
			requirePickerOpen(t, &m, tea.KeyPressMsg{Code: tea.KeyEnter, IsRepeat: true})
			requirePickerOpen(t, &m, tea.KeyReleaseMsg{Code: tea.KeyEnter})
			quit := deliverPickerCmd(&m, sendPickerMsg(&m, enter))
			if !quit || m.choice != "bravo" {
				t.Fatalf("second Enter selected %q, quit = %t, want bravo and quit", m.choice, quit)
			}
		})
	}
}

func TestFilterIgnoresLatePreview(t *testing.T) {
	// The default cursor batches blink timers with search commands.
	synctest.Test(t, func(t *testing.T) {
		m := newFilterPicker()
		enter := tea.KeyPressMsg{Code: tea.KeyEnter}
		requirePickerOpen(t, &m, filterKey('/'))
		old := sendPickerMsg(&m, filterKey('a'))
		cleared := sendPickerMsg(&m, tea.KeyPressMsg{Code: tea.KeyBackspace})
		current := sendPickerMsg(&m, filterKey('b'))
		deliverPickerCmd(&m, current)
		requireBravoVisible(t, m)

		deliverPickerCmd(&m, old)
		requireBravoVisible(t, m)
		requirePickerOpen(t, &m, enter)
		deliverPickerCmd(&m, cleared)
		requireBravoVisible(t, m)
		quit := deliverPickerCmd(&m, sendPickerMsg(&m, enter))
		if !quit || m.choice != "bravo" {
			t.Fatalf("Enter selected %q, quit = %t, want bravo and quit", m.choice, quit)
		}
	})
}

func TestFilterWithNoMatchesCannotSelect(t *testing.T) {
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	for _, apply := range []tea.KeyPressMsg{enter, {Code: tea.KeyTab}} {
		t.Run(apply.String(), func(t *testing.T) {
			m := newFilterPicker()
			m.list.FilterInput.SetVirtualCursor(false)
			requirePickerOpen(t, &m, filterKey('/'))
			old := sendPickerMsg(&m, filterKey('a'))
			current := sendPickerMsg(&m, filterKey('z'))
			requirePickerOpen(t, &m, apply)
			requirePickerOpen(t, &m, enter)
			deliverPickerCmd(&m, current)
			deliverPickerCmd(&m, old)
			requirePickerOpen(t, &m, enter)
		})
	}
}
