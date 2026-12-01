package listview

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

var (
	listHeight        = 14
	listWidth         = 20
	itemStyle         = lipgloss.NewStyle().PaddingLeft(4)
	selectedItemStyle = lipgloss.NewStyle().PaddingLeft(2).Foreground(lipgloss.Color("170"))
	selectKey         = pickerKey("select", "enter")
	quitKeys          = map[list.FilterState]key.Binding{
		list.Unfiltered:    pickerKey("quit", "q", "esc", "ctrl+c"),
		list.Filtering:     pickerKey("quit", "ctrl+c"),
		list.FilterApplied: pickerKey("quit", "q", "ctrl+c"),
	}
)

func pickerKey(action string, keys ...string) key.Binding {
	return key.NewBinding(key.WithKeys(keys...), key.WithHelp(strings.Join(keys, "/"), action))
}

type Option struct {
	Label string
	Value string
}

type NoItemsError struct {
	Title string
}

func (e *NoItemsError) Error() string {
	return fmt.Sprintf("%s: no selectable items", e.Title)
}

func RenderOptions(ctx context.Context, title string, options []Option) (string, bool, error) {
	return renderOptions(ctx, title, options)
}

func renderOptions(ctx context.Context, title string, options []Option, programOptions ...tea.ProgramOption) (string, bool, error) {
	if len(options) == 0 {
		return "", false, &NoItemsError{Title: title}
	}

	items := make([]list.Item, 0, len(options))
	for _, option := range options {
		items = append(items, item{Option: option})
	}

	listModel := list.New(items, itemDelegate{}, listWidth, listHeight)
	listModel.Title = title
	listModel.DisableQuitKeybindings()
	listModel.KeyMap.AcceptWhileFiltering.SetHelp("enter/tab", "apply filter")
	listModel.KeyMap.CancelWhileFiltering.SetHelp("esc", "cancel filter")
	// main delivers SIGINT and SIGTERM through ctx.
	programOptions = append(programOptions, tea.WithContext(ctx), tea.WithoutSignalHandler())

	mi, err := tea.NewProgram(model{list: listModel}, programOptions...).Run()
	if err != nil {
		if cause := context.Cause(ctx); cause != nil && !errors.Is(err, cause) {
			err = fmt.Errorf("%w: %w", err, cause)
		}
		return "", false, err
	}

	m, ok := mi.(model)
	if !ok {
		return "", false, fmt.Errorf("unexpected model type %T", mi)
	}

	return m.choice, m.outcome != selected, nil
}

type item struct {
	Option
}

func (i item) FilterValue() string { return i.Label }

type itemDelegate struct{}

func (d itemDelegate) Height() int                               { return 1 }
func (d itemDelegate) Spacing() int                              { return 0 }
func (d itemDelegate) Update(msg tea.Msg, m *list.Model) tea.Cmd { return nil }
func (d itemDelegate) Render(w io.Writer, m list.Model, index int, listItem list.Item) {
	i, ok := listItem.(item)
	if !ok {
		return
	}

	str := fmt.Sprintf("%d. %s", index+1, i.Label)

	fn := itemStyle.Render
	if index == m.Index() {
		fn = func(s ...string) string {
			return selectedItemStyle.Render("> " + s[0])
		}
	}

	fmt.Fprint(w, fn(str))
}

type pickerOutcome uint8

const (
	choosing pickerOutcome = iota
	selected
	canceled
)

type model struct {
	list           list.Model
	filterRevision uint64
	choice         string
	outcome        pickerOutcome
}

func (m model) Init() tea.Cmd {
	return nil
}

type filterMatches struct {
	revision uint64
	matches  list.FilterMatchesMsg
}

// Bubbles may batch a filter command with a cursor blink. Only matches need a revision.
func tagFilterMatches(revision uint64, cmd tea.Cmd) tea.Cmd {
	if cmd == nil {
		return nil
	}
	return func() tea.Msg {
		switch msg := cmd().(type) {
		case list.FilterMatchesMsg:
			return filterMatches{revision, msg}
		case tea.BatchMsg:
			batch := make(tea.BatchMsg, len(msg))
			for i, child := range msg {
				batch[i] = tagFilterMatches(revision, child)
			}
			return batch
		default:
			return msg
		}
	}
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.outcome != choosing {
		return m, nil
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.list.SetWidth(msg.Width)
		return m, nil

	case filterMatches:
		if m.list.SettingFilter() && msg.revision == m.filterRevision {
			m.list, _ = m.list.Update(msg.matches)
		}
		return m, nil

	case list.FilterMatchesMsg:
		return m, nil

	case tea.KeyPressMsg:
		switch {
		case key.Matches(msg, quitKeys[m.list.FilterState()]):
			m.outcome = canceled
			return m, tea.Quit
		case m.list.SettingFilter() && (key.Matches(msg, selectKey) || key.Matches(msg, m.list.KeyMap.AcceptWhileFiltering)):
			if query := m.list.FilterValue(); query == "" {
				m.list.ResetFilter()
			} else {
				// Apply the submitted query even if its preview is still in flight.
				m.list.SetFilterText(query)
				m.list.FilterInput.Blur()
			}
			return m, nil
		case key.Matches(msg, selectKey) && !msg.IsRepeat:
			i, ok := m.list.SelectedItem().(item)
			if !ok {
				return m, nil
			}
			m.choice = i.Value
			m.outcome = selected
			return m, tea.Quit
		}
	}

	wasEditing := m.list.SettingFilter()
	previousQuery := m.list.FilterValue()
	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	if query := m.list.FilterValue(); m.list.SettingFilter() && (!wasEditing || query != previousQuery) {
		m.filterRevision++
		// The command holds a shallow copy of FilterInput. Give later edits their own buffer.
		m.list.FilterInput.SetValue(query)
		cmd = tagFilterMatches(m.filterRevision, cmd)
	}
	return m, cmd
}

func (m model) View() tea.View {
	actions := []key.Binding{quitKeys[m.list.FilterState()]}
	if !m.list.SettingFilter() {
		actions = append([]key.Binding{selectKey}, actions...)
	}
	v := tea.NewView("\n" + m.list.View() + "\n" + m.list.Styles.HelpStyle.PaddingTop(0).Render(m.list.Help.ShortHelpView(actions)))
	v.AltScreen = true
	return v
}
