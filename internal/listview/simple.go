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
	"github.com/mattn/go-runewidth"
)

const (
	listHeight = 14
	listWidth  = 20
)

var (
	selectedItemStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("170"))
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
	Label  string
	Suffix string // Optional identifier to keep visible when the label is shortened.
	Value  string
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

	// main delivers SIGINT and SIGTERM through ctx.
	programOptions = append(programOptions, tea.WithContext(ctx), tea.WithoutSignalHandler())

	mi, err := tea.NewProgram(newPicker(title, options), programOptions...).Run()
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

func newPicker(title string, options []Option) model {
	items := make([]list.Item, 0, len(options))
	for _, option := range options {
		items = append(items, item{Option: option})
	}

	listModel := list.New(items, itemDelegate{}, listWidth, listHeight)
	listModel.Title = title
	listModel.DisableQuitKeybindings()
	listModel.AdditionalShortHelpKeys = func() []key.Binding { return []key.Binding{selectKey} }
	listModel.AdditionalFullHelpKeys = listModel.AdditionalShortHelpKeys
	listModel.KeyMap.AcceptWhileFiltering.SetHelp("enter/tab", "apply filter")
	listModel.KeyMap.CancelWhileFiltering.SetHelp("esc", "cancel filter")
	return model{list: listModel}
}

type item struct {
	Option
}

func (i item) FilterValue() string {
	if i.Suffix == "" {
		return i.Label
	}
	return i.Label + " " + i.Suffix
}

func (i item) displayLabel(width int) string {
	ellipsis := "…"
	ellipsisWidth := runewidth.StringWidth(ellipsis)
	if width <= ellipsisWidth {
		ellipsis = ""
	}
	if i.Suffix == "" {
		return runewidth.Truncate(i.Label, width, ellipsis)
	}
	nameWidth := width - runewidth.StringWidth(i.Suffix) - 1
	if nameWidth < ellipsisWidth {
		return runewidth.TruncatePrefix(i.Suffix, width, ellipsis)
	}
	return runewidth.Truncate(i.Label, nameWidth, ellipsis) + " " + i.Suffix
}

type itemDelegate struct{}

func (d itemDelegate) Height() int                               { return 1 }
func (d itemDelegate) Spacing() int                              { return 0 }
func (d itemDelegate) Update(msg tea.Msg, m *list.Model) tea.Cmd { return nil }
func (d itemDelegate) Render(w io.Writer, m list.Model, index int, listItem list.Item) {
	i, ok := listItem.(item)
	if !ok {
		return
	}

	marker := " "
	style := lipgloss.NewStyle()
	if index == m.Index() {
		marker = ">"
		style = selectedItemStyle
	}
	prefix := fmt.Sprintf("  %s %d. ", marker, index+1)
	if m.Width()-len(prefix) < max(2, runewidth.StringWidth(i.Suffix)) {
		prefix = marker
	}
	fmt.Fprint(w, style.Render(prefix+i.displayLabel(m.Width()-len(prefix))))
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

func (m *model) resize(width, height int) {
	// Reserve one row for an item. Each default list section uses
	// two rows including its vertical spacing.
	m.list.SetShowTitle(height >= 3)
	m.list.SetShowFilter(height >= 3)
	m.list.SetShowPagination(height >= 5)
	m.list.SetShowStatusBar(height >= 9)
	m.list.SetShowHelp(height >= 9)

	wasSinglePage := m.list.Paginator.TotalPages == 1
	m.list.SetSize(width, height)
	// Bubbles measures the footer using the previous page count. Once
	// a second page exists its indicator takes an extra row.
	if wasSinglePage && m.list.ShowPagination() && m.list.Paginator.TotalPages > 1 {
		m.list.SetSize(width, height)
	}
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.outcome != choosing {
		return m, nil
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.resize(msg.Width, msg.Height)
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
	m.list.KeyMap.Quit = quitKeys[m.list.FilterState()]
	v := tea.NewView(m.list.View())
	v.AltScreen = true
	return v
}
