package main

import (
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"text/template"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/reflow/wordwrap"
)

// Styles
var (
	borderColor      = lipgloss.Color("62")
	focusBorderColor = lipgloss.Color("82")

	titleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("205")).
			Padding(0, 1)

	sectionStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("205"))

	tabStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	activeTabStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("82")).Bold(true)

	itemStyle     = lipgloss.NewStyle()
	activeStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("117")) // cyan for active rows
	selectedStyle = lipgloss.NewStyle().
			Background(lipgloss.Color("62")).
			Foreground(lipgloss.Color("230"))

	actionStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("82")).Bold(true)
	attachStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("214")).Bold(true) // orange for attach
	filterStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("226")).Bold(true)
	scrollStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Italic(true)
	helpStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))

	previewLabelStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	previewValueStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("255"))
	previewTitleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("82"))

	inputStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("63"))
)

// cockpitItem is just an alias for Item - everything is dynamic
type cockpitItem = Item

// Spinner frames for loading animation
var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

type resumableTask struct {
	TaskDesc string        // task description
	TaskUUID string        // task UUID for grouping
	Sessions []cockpitItem // claude:// sessions for this task
	Status   string        // pending, completed, deleted
}

type model struct {
	textarea     textarea.Model
	width        int
	height       int
	ready        bool
	loading      bool // data fetch in progress
	spinnerFrame int  // animation frame for spinner

	// Cockpit data
	items         []cockpitItem
	resumable     []resumableTask
	selected      int            // selected item index
	view          int            // 0=tasks, 1=autonomous, 2=review
	filter        string         // fuzzy filter text
	offset        int            // scroll offset
	previewOffset int            // preview panel scroll offset
	filterIdx     map[string]int // source name -> current filter index
	focus         int            // 0=list, 1=preview
	lastUpdate    time.Time

	// UI overlays
	showHelp  bool   // help overlay toggle
	showMenu  bool   // action menu toggle
	menuIdx   int    // selected menu item
	statusMsg string // temporary status message

	// Cached data
	descriptions   map[string]string // PR URL -> description cache
	activeSessions map[string]bool   // tmux sessions currently running

	// Extensible sources (Phase 1)
	config   *Config
	registry *SourceRegistry
}

type tickMsg time.Time
type dataMsg struct {
	items     []cockpitItem
	resumable []resumableTask
}
type descriptionMsg struct {
	index       int    // index in filtered items
	description string // fetched description
}
type clearStatusMsg struct{}

func initialModel() model {
	ta := textarea.New()
	ta.Placeholder = "/ filter | q quit"
	ta.Focus()
	ta.CharLimit = 256
	ta.SetWidth(80)
	ta.SetHeight(1)
	ta.ShowLineNumbers = false

	// Load config (uses defaults if file doesn't exist)
	cfg, err := LoadConfig(ConfigPath())
	if err != nil || cfg == nil {
		cfg = DefaultConfig()
	}

	// Build sources from config
	sources := cfg.BuildSources()
	registry := NewSourceRegistry(sources...)

	// Set global registry for use in fetchData
	globalRegistry = registry

	// Initialize filters on all sources from config defaults
	filterIdx := make(map[string]int)
	for name, sc := range cfg.Sources {
		if len(sc.Filters) > 0 {
			filterIdx[name] = 0 // start at first filter
			// Set initial filter on the source
			for _, s := range registry.Sources() {
				if s.Name() == name {
					if ss, ok := s.(*ScriptSource); ok {
						ss.SetFilter(sc.GetFilterName(0))
						ss.SetScriptOverride(sc.GetEffectiveScript(0))
					}
				}
			}
		}
	}

	return model{
		textarea:       ta,
		descriptions:   make(map[string]string),
		activeSessions: make(map[string]bool),
		filterIdx:      filterIdx,
		config:         cfg,
		registry:       registry,
		loading:        true,
	}
}

func (m model) Init() tea.Cmd {
	return tea.Batch(
		textarea.Blink,
		tickCmd(),
		fetchData(),
	)
}

func tickCmd() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

func fetchData() tea.Cmd {
	return func() tea.Msg {
		start := time.Now()
		var items []cockpitItem
		var resumable []resumableTask

		// Fetch from config-based sources only
		if globalRegistry != nil {
			sourceItems := globalRegistry.FetchAll()
			for _, si := range sourceItems {
				items = append(items, itemToCockpitItem(si))
			}
		}

		// Ensure spinner shows for at least 300ms
		elapsed := time.Since(start)
		if elapsed < 300*time.Millisecond {
			time.Sleep(300*time.Millisecond - elapsed)
		}

		return dataMsg{items: items, resumable: resumable}
	}
}

// globalRegistry holds the source registry for use in fetchData
// This is initialized once in initialModel and doesn't change
var globalRegistry *SourceRegistry

// itemToCockpitItem just returns the Item (cockpitItem is an alias)
func itemToCockpitItem(item Item) cockpitItem {
	return item
}

func truncateText(text string, maxLen int) string {
	if maxLen <= 2 {
		return ""
	}
	if len(text) <= maxLen {
		return text
	}
	if maxLen == 3 {
		return "..."
	}
	return text[:maxLen-3] + "..."
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd
	var cmd tea.Cmd

	switch msg := msg.(type) {
	case tea.KeyMsg:
		// Handle overlays first
		if m.showHelp {
			switch msg.String() {
			case "?", "esc", "q", "enter":
				m.showHelp = false
				return m, nil
			}
			return m, nil
		}

		if m.showMenu {
			switch msg.String() {
			case "esc", "x", " ":
				m.showMenu = false
				return m, nil
			case "j", "down":
				m.menuIdx = (m.menuIdx + 1) % m.menuItemCount()
				return m, nil
			case "k", "up":
				m.menuIdx = (m.menuIdx - 1 + m.menuItemCount()) % m.menuItemCount()
				return m, nil
			case "enter":
				return m.executeMenuAction()
			}
			return m, nil
		}

		// Check if we're in filter mode - let textarea handle most keys
		inFilterMode := strings.HasPrefix(m.textarea.Value(), "/")
		if inFilterMode {
			switch msg.Type {
			case tea.KeyEsc:
				m.filter = ""
				m.textarea.Reset()
				m.selected = 0
				m.offset = 0
				return m, nil
			case tea.KeyEnter:
				// Exit filter mode and execute action on selected item
				return m.executeAction()
			case tea.KeyCtrlC:
				return m, tea.Quit
			case tea.KeyUp:
				// Navigate up while keeping filter
				if m.selected > 0 {
					m.selected--
					if m.selected < m.offset {
						m.offset = m.selected
					}
				}
				return m, nil
			case tea.KeyDown:
				// Navigate down while keeping filter
				filtered := m.filteredItems()
				if m.selected < len(filtered)-1 {
					m.selected++
					visibleHeight := m.visibleHeight()
					if m.selected >= m.offset+visibleHeight {
						m.offset = m.selected - visibleHeight + 1
					}
				}
				return m, nil
			default:
				// Pass to textarea for filter input
				m.textarea, cmd = m.textarea.Update(msg)
				// Update filter from textarea
				text := m.textarea.Value()
				if strings.HasPrefix(text, "/") {
					m.filter = strings.ToLower(text[1:])
					m.selected = 0
					m.offset = 0
				}
				return m, cmd
			}
		}

		switch msg.Type {
		case tea.KeyPgDown, tea.KeyCtrlD:
			halfPage := m.visibleHeight() / 2
			if m.focus == 0 {
				filtered := m.filteredItems()
				m.selected = min(m.selected+halfPage, len(filtered)-1)
				if m.selected >= m.offset+m.visibleHeight() {
					m.offset = m.selected - m.visibleHeight() + 1
				}
			} else {
				m.previewOffset += halfPage
			}
			return m, nil
		case tea.KeyPgUp, tea.KeyCtrlU:
			halfPage := m.visibleHeight() / 2
			if m.focus == 0 {
				m.selected = max(m.selected-halfPage, 0)
				if m.selected < m.offset {
					m.offset = m.selected
				}
			} else {
				m.previewOffset = max(m.previewOffset-halfPage, 0)
			}
			return m, nil
		}

		switch msg.String() {
		case "ctrl+c", "q":
			return m, tea.Quit

		case "?":
			m.showHelp = !m.showHelp
			return m, nil

		case "x", " ":
			items := m.filteredItems()
			if m.selected >= 0 && m.selected < len(items) {
				m.showMenu = true
				m.menuIdx = 0
			}
			return m, nil

		case "/":
			m.textarea.SetValue("/")
			m.textarea.Focus()
			return m, nil

		case "[":
			n := len(m.config.Views)
			if n > 0 {
				m.view = (m.view + n - 1) % n
			}
			m.selected = 0
			m.offset = 0
			return m, nil

		case "]":
			n := len(m.config.Views)
			if n > 0 {
				m.view = (m.view + 1) % n
			}
			m.selected = 0
			m.offset = 0
			return m, nil

		case "esc":
			if m.filter != "" {
				m.filter = ""
				m.textarea.Reset()
				m.selected = 0
				m.offset = 0
				return m, nil
			}
			return m, tea.Quit

		case "enter":
			text := m.textarea.Value()
			if strings.HasPrefix(text, "/") {
				m.textarea.Reset()
			}
			return m.executeAction()

		case "tab":
			m.focus = (m.focus + 1) % 2
			return m, nil

		case "up", "k":
			if m.focus == 0 {
				// Navigate list panel
				if m.selected > 0 {
					m.selected--
					if m.selected < m.offset {
						m.offset = m.selected
					}
				}
			} else {
				// Scroll preview panel up
				if m.previewOffset > 0 {
					m.previewOffset--
				}
			}
			return m, nil

		case "down", "j":
			if m.focus == 0 {
				// Navigate list panel
				filtered := m.filteredItems()
				if m.selected < len(filtered)-1 {
					m.selected++
					visibleHeight := m.visibleHeight()
					if m.selected >= m.offset+visibleHeight {
						m.offset = m.selected - visibleHeight + 1
					}
				}
			} else {
				// Scroll preview panel down
				m.previewOffset++
			}
			return m, nil

		case "ctrl+t":
			// Cycle through filters for current view's source
			if m.view >= 0 && m.view < len(m.config.Views) {
				sourceName := m.config.Views[m.view].Source
				if sc := m.config.GetSourceByName(sourceName); sc != nil && len(sc.Filters) > 0 {
					if m.filterIdx == nil {
						m.filterIdx = make(map[string]int)
					}
					m.filterIdx[sourceName] = (m.filterIdx[sourceName] + 1) % len(sc.Filters)
					filterIdx := m.filterIdx[sourceName]
					// Set filter on the source before fetching
					for _, s := range m.registry.Sources() {
						if s.Name() == sourceName {
							if ss, ok := s.(*ScriptSource); ok {
								ss.SetFilter(sc.GetFilterName(filterIdx))
								ss.SetScriptOverride(sc.GetEffectiveScript(filterIdx))
							}
						}
					}
					m.selected = 0
					m.offset = 0
					m.loading = true
					return m, fetchData()
				}
			}
			return m, nil

		case "left", "h":
			// Switch to previous view
			n := len(m.config.Views)
			if n > 0 {
				m.view = (m.view + n - 1) % n
			}
			m.selected = 0
			m.offset = 0
			return m, nil

		case "right", "l":
			// Switch to next view
			n := len(m.config.Views)
			if n > 0 {
				m.view = (m.view + 1) % n
			}
			m.selected = 0
			m.offset = 0
			return m, nil

		case "1", "2", "3", "4", "5", "6", "7", "8", "9":
			if m.focus == 1 {
				// Preview focused: resume session by number
				idx, _ := strconv.Atoi(msg.String())
				return m.resumeSession(idx - 1)
			}
			// List focused: switch view
			for i, v := range m.config.Views {
				if v.Key == msg.String() {
					m.view = i
					m.selected = 0
					m.offset = 0
					break
				}
			}
			return m, nil

		case "a":
			// Execute action for key "a" from config
			return m.executeActionForKey("a")

		case "o":
			// Execute action for key "o" from config
			return m.executeActionForKey("o")

		case "R":
			m.loading = true
			return m, fetchData()

		case "r":
			// Resume latest session for selected item
			return m.resumeSession(0)

		case "e":
			// Edit config in $EDITOR
			editor := os.Getenv("EDITOR")
			if editor == "" {
				editor = "vim"
			}
			configPath := ConfigPath()
			cmd := exec.Command(editor, configPath)
			cmd.Stdin = os.Stdin
			cmd.Stdout = os.Stdout
			cmd.Stderr = os.Stderr
			cmd.Run()
			// Reload config after edit
			if cfg, err := LoadConfig(configPath); err == nil {
				m.config = cfg
				m.registry = NewSourceRegistry(cfg.BuildSources()...)
				globalRegistry = m.registry
			}
			m.loading = true
			return m, fetchData()

		case "g":
			// Only navigate when list panel is focused
			if m.focus == 0 {
				m.selected = 0
				m.offset = 0
			}
			return m, nil

		case "G":
			// Only navigate when list panel is focused
			if m.focus == 0 {
				items := m.filteredItems()
				if len(items) > 0 {
					m.selected = len(items) - 1
					visibleHeight := m.visibleHeight()
					if m.selected >= visibleHeight {
						m.offset = m.selected - visibleHeight + 1
					}
				}
			}
			return m, nil
		}

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.textarea.SetWidth(m.width - 4)
		m.textarea.SetHeight(1)
		m.ready = true

	case tickMsg:
		if m.loading {
			m.spinnerFrame = (m.spinnerFrame + 1) % len(spinnerFrames)
		}
		// Refresh active tmux sessions
		m.activeSessions = GetActiveSessions()
		cmds = append(cmds, tickCmd())

	case dataMsg:
		m.items = msg.items
		m.resumable = msg.resumable
		m.lastUpdate = time.Now()
		m.loading = false

	case descriptionMsg:
		// Store description in cache by item ID
		items := m.filteredItems()
		if msg.index >= 0 && msg.index < len(items) {
			item := items[msg.index]
			m.descriptions[item.ID] = msg.description
		}

	case clearStatusMsg:
		m.statusMsg = ""
	}

	m.textarea, cmd = m.textarea.Update(msg)
	cmds = append(cmds, cmd)

	// Update filter from textarea
	text := m.textarea.Value()
	if strings.HasPrefix(text, "/") {
		newFilter := strings.ToLower(text[1:])
		if newFilter != m.filter {
			m.filter = newFilter
			m.selected = 0
			m.offset = 0
		}
	} else if m.filter != "" && text == "" {
		m.filter = ""
		m.selected = 0
		m.offset = 0
	}

	return m, tea.Batch(cmds...)
}

func (m model) filteredItems() []cockpitItem {
	var items []cockpitItem

	// Text filter (user search on ID and Item)
	matchesFilter := func(item cockpitItem) bool {
		if m.filter == "" {
			return true
		}
		f := strings.ToLower(m.filter)
		return strings.Contains(strings.ToLower(item.ID), f) ||
			strings.Contains(strings.ToLower(item.Item), f)
	}

	// Get source filter from view config
	sourceFilter := ""
	if m.view >= 0 && m.view < len(m.config.Views) {
		sourceFilter = m.config.Views[m.view].Source
	}

	// Filter items by source and text filter
	for _, item := range m.items {
		if sourceFilter != "" && item.SourceName != sourceFilter {
			continue
		}
		if matchesFilter(item) {
			items = append(items, item)
		}
	}

	return items
}

func (m model) visibleHeight() int {
	return max(m.height-12, 5)
}

func (m model) executeAction() (tea.Model, tea.Cmd) {
	return m.executeActionForKey("enter")
}

// executeActionForKey executes the action for the given key on the selected item
func (m model) executeActionForKey(key string) (tea.Model, tea.Cmd) {
	items := m.filteredItems()
	if m.selected < 0 || m.selected >= len(items) {
		return m, nil
	}

	item := items[m.selected]

	// Look up source config
	sourceConfig := m.config.GetSourceByName(item.SourceName)

	// Check if session is active - attach instead of launch
	sessionName := ""
	if sourceConfig != nil && sourceConfig.SessionPattern != "" {
		if rendered, err := RenderPrompt(sourceConfig.SessionPattern, item); err == nil {
			sessionName = rendered
		}
	} else if m.config.SessionPrefix != "" {
		sessionName = m.config.SessionPrefix + "-" + item.ID
	}
	if key == "enter" && sessionName != "" && m.activeSessions[sessionName] {
		exec.Command("tmux", "switch-client", "-t", sessionName).Start()
		m.statusMsg = "Attached: " + sessionName
		return m, func() tea.Msg {
			time.Sleep(2 * time.Second)
			return clearStatusMsg{}
		}
	}
	if sourceConfig == nil {
		return m, nil
	}

	// Get effective actions for current filter
	filterIdx := m.filterIdx[item.SourceName]
	actions := sourceConfig.GetEffectiveActions(filterIdx)

	// Find action for this key
	var actionCmd string
	for _, action := range actions {
		if action.Key == key {
			actionCmd = action.Command
			break
		}
	}
	if actionCmd == "" {
		return m, nil
	}

	// Render command template with Item (cockpitItem = Item)
	rendered, err := RenderPrompt(actionCmd, item)
	if err != nil {
		return m, nil
	}

	// Execute command via bash
	cmd := exec.Command("bash", "-c", rendered)
	cmd.Dir = item.WorkDir
	if cmd.Dir == "" {
		cmd.Dir = os.Getenv("HOME")
	}
	cmd.Start()

	m.statusMsg = "Launched: " + item.ID
	return m, func() tea.Msg {
		time.Sleep(2 * time.Second)
		return clearStatusMsg{}
	}
}

// menuItemCount returns the number of actions for the selected item from config
func (m model) menuItemCount() int {
	items := m.filteredItems()
	if m.selected < 0 || m.selected >= len(items) {
		return 0
	}
	item := items[m.selected]
	sourceConfig := m.config.GetSourceByName(item.SourceName)
	if sourceConfig == nil {
		return 1
	}
	filterIdx := m.filterIdx[item.SourceName]
	actions := sourceConfig.GetEffectiveActions(filterIdx)
	return max(len(actions), 1)
}

// getMenuItems returns action names for the selected item from config
func (m model) getMenuItems() []string {
	items := m.filteredItems()
	if m.selected < 0 || m.selected >= len(items) {
		return nil
	}
	item := items[m.selected]
	sourceConfig := m.config.GetSourceByName(item.SourceName)
	if sourceConfig == nil {
		return []string{"Execute"}
	}
	filterIdx := m.filterIdx[item.SourceName]
	actions := sourceConfig.GetEffectiveActions(filterIdx)
	if len(actions) == 0 {
		return []string{"Execute"}
	}
	var names []string
	for _, action := range actions {
		name := action.Name
		if name == "" {
			name = action.Key
		}
		names = append(names, name)
	}
	return names
}

// executeMenuAction executes the action at menuIdx from config
func (m model) executeMenuAction() (tea.Model, tea.Cmd) {
	m.showMenu = false
	items := m.filteredItems()
	if m.selected < 0 || m.selected >= len(items) {
		return m, nil
	}
	item := items[m.selected]
	sourceConfig := m.config.GetSourceByName(item.SourceName)
	if sourceConfig == nil {
		return m.executeAction()
	}
	filterIdx := m.filterIdx[item.SourceName]
	actions := sourceConfig.GetEffectiveActions(filterIdx)
	if len(actions) == 0 {
		return m.executeAction()
	}
	if m.menuIdx >= 0 && m.menuIdx < len(actions) {
		return m.executeActionForKey(actions[m.menuIdx].Key)
	}
	return m, nil
}

// resumeData wraps item with session info for template rendering
type resumeData struct {
	Item
	SessionID string
}

// resumeSession resumes a Claude session by index (0 = most recent)
func (m model) resumeSession(idx int) (tea.Model, tea.Cmd) {
	if m.config.Resume == "" {
		return m, nil
	}

	items := m.filteredItems()
	if m.selected < 0 || m.selected >= len(items) {
		return m, nil
	}

	item := items[m.selected]
	sessions := GetSessionsForPath(item.WorkDir)
	if idx < 0 || idx >= len(sessions) {
		return m, nil
	}

	data := resumeData{Item: item, SessionID: sessions[idx].SessionID}

	tmpl, err := template.New("resume").Parse(m.config.Resume)
	if err != nil {
		return m, nil
	}
	var buf strings.Builder
	if err := tmpl.Execute(&buf, data); err != nil {
		return m, nil
	}

	cmd := exec.Command("bash", "-c", buf.String())
	cmd.Dir = item.WorkDir
	cmd.Start()

	m.statusMsg = fmt.Sprintf("Resumed: %s", item.ID)
	return m, func() tea.Msg {
		time.Sleep(2 * time.Second)
		return clearStatusMsg{}
	}
}

func (m model) View() string {
	if !m.ready {
		if m.loading {
			return spinnerFrames[m.spinnerFrame] + " Loading..."
		}
		return "Initializing..."
	}

	// Render help overlay
	if m.showHelp {
		return m.renderHelpOverlay()
	}

	// Header
	header := titleStyle.Render("CLAUDE COCKPIT")
	if m.loading {
		header += lipgloss.NewStyle().Foreground(lipgloss.Color("226")).Bold(true).Render("  " + spinnerFrames[m.spinnerFrame] + " Loading...")
	} else if !m.lastUpdate.IsZero() {
		header += helpStyle.Render(fmt.Sprintf("  (updated %s)", m.lastUpdate.Format("15:04:05")))
	}

	totalWidth := m.width - 4
	listWidth := totalWidth * 60 / 100
	previewWidth := totalWidth - listWidth - 3
	panelHeight := m.height - 6

	// Build list panel
	listContent := m.renderList(listWidth)

	// Build preview panel
	previewContent := m.renderPreview(previewWidth)

	// Create bordered panels
	listBorder := borderColor
	previewBorder := borderColor
	if m.focus == 0 {
		listBorder = focusBorderColor
	} else {
		previewBorder = focusBorderColor
	}

	listPanel := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(listBorder).
		Width(listWidth).
		Height(panelHeight).
		Padding(0, 1).
		Render(listContent)

	previewPanel := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(previewBorder).
		Width(previewWidth).
		Height(panelHeight).
		Padding(0, 1).
		Render(previewContent)

	panels := lipgloss.JoinHorizontal(lipgloss.Top, listPanel, previewPanel)

	// Menu overlay
	if m.showMenu {
		panels = m.renderMenuOverlay(panels)
	}

	// Input
	input := inputStyle.Render(m.textarea.View())

	// Footer
	var footer string
	if m.statusMsg != "" {
		footer = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("10")).Render("● " + m.statusMsg)
	} else {
		footer = helpStyle.Render("j/k nav | Tab panel | Enter act | / filter | R refresh | ? help | q quit")
	}

	return lipgloss.JoinVertical(lipgloss.Left, header, panels, input, footer)
}

func (m model) renderList(width int) string {
	var b strings.Builder

	// Tab bar from config
	for i, view := range m.config.Views {
		tab := view.Key + ":" + view.Name
		if i == m.view {
			b.WriteString(activeTabStyle.Render("[" + tab + "]"))
		} else {
			b.WriteString(tabStyle.Render(" " + tab + " "))
		}
		b.WriteString(" ")
	}
	b.WriteString("\n")

	if m.loading {
		spinner := spinnerFrames[m.spinnerFrame]
		b.WriteString("\n")
		b.WriteString(lipgloss.NewStyle().
			Foreground(lipgloss.Color("226")).
			Bold(true).
			Render(spinner+" LOADING...") + "\n\n")
	}

	if m.filter != "" {
		b.WriteString(filterStyle.Render("/ "+m.filter) + "\n")
	}
	b.WriteString("\n")

	items := m.filteredItems()
	titleWidth := width - 6

	// Scrolling
	visibleHeight := m.visibleHeight()
	offset := m.offset
	if offset < 0 {
		offset = 0
	}
	if offset > len(items)-visibleHeight && len(items) > visibleHeight {
		offset = len(items) - visibleHeight
	}

	if offset > 0 {
		b.WriteString(scrollStyle.Render(fmt.Sprintf("↑ %d more\n", offset)))
	}

	// Render items - columns: ID | description | action
	rendered := 0
	idColWidth := 18
	actionColWidth := 10
	descColWidth := titleWidth - idColWidth - actionColWidth - 4

	for idx, item := range items {
		if idx < offset {
			continue
		}
		if rendered >= visibleHeight {
			break
		}

		// Check if session is active using per-source pattern
		sc := m.config.GetSourceByName(item.SourceName)
		isActive := false
		sessionName := ""
		if sc != nil && sc.SessionPattern != "" {
			if rendered, err := RenderPrompt(sc.SessionPattern, item); err == nil {
				sessionName = rendered
				isActive = m.activeSessions[sessionName]
			}
		} else if m.config.SessionPrefix != "" {
			sessionName = m.config.SessionPrefix + "-" + item.ID
			isActive = m.activeSessions[sessionName]
		}

		// Get default action name (changes to "attach" if session running)
		defaultAction := ""
		if isActive {
			defaultAction = "attach"
		} else if sc != nil {
			filterIdx := m.filterIdx[item.SourceName]
			actions := sc.GetEffectiveActions(filterIdx)
			if len(actions) > 0 {
				defaultAction = actions[0].Name
				if defaultAction == "" {
					defaultAction = actions[0].Key
				}
			}
		}

		// Format columns
		idStr := truncateText(item.ID, idColWidth)
		descStr := truncateText(item.Item, descColWidth)
		actionStr := truncateText(defaultAction, actionColWidth)

		// Pad columns
		idCol := fmt.Sprintf("%-*s", idColWidth, idStr)
		descCol := fmt.Sprintf("%-*s", descColWidth, descStr)

		// Different action style for attach vs launch
		var actionCol string
		if isActive {
			actionCol = attachStyle.Render(actionStr)
		} else {
			actionCol = actionStyle.Render(actionStr)
		}

		isSelected := idx == m.selected

		if isSelected {
			prefix := "▶"
			if isActive {
				prefix = "●"
			}
			line := fmt.Sprintf("%s %s %s", idCol, descCol, actionStr)
			b.WriteString(selectedStyle.Render(prefix+" "+line) + "\n")
		} else if isActive {
			line := fmt.Sprintf("%s %s %s", activeStyle.Render(idCol), activeStyle.Render(descCol), actionCol)
			b.WriteString("● " + line + "\n")
		} else {
			line := fmt.Sprintf("%s %s %s", idCol, descCol, actionCol)
			b.WriteString("  " + line + "\n")
		}
		rendered++
	}

	remaining := len(items) - offset - visibleHeight
	if remaining > 0 {
		b.WriteString(scrollStyle.Render(fmt.Sprintf("↓ %d more\n", remaining)))
	}

	return b.String()
}

func (m model) renderPreview(width int) string {
	var b strings.Builder
	b.WriteString(sectionStyle.Render("PREVIEW"))
	if m.previewOffset > 0 {
		b.WriteString(scrollStyle.Render(fmt.Sprintf(" (↑%d)", m.previewOffset)))
	}
	b.WriteString("\n\n")

	items := m.filteredItems()
	if m.selected >= 0 && m.selected < len(items) {
		item := items[m.selected]

		// Item display
		b.WriteString(previewTitleStyle.Render(wordwrap.String(item.Item, width-4)) + "\n\n")

		// Generic metadata
		b.WriteString(previewLabelStyle.Render("ID:     ") + previewValueStyle.Render(item.ID) + "\n")
		b.WriteString(previewLabelStyle.Render("Source: ") + previewValueStyle.Render(item.SourceName) + "\n")
		if item.WorkDir != "" {
			b.WriteString(previewLabelStyle.Render("Dir:    ") + previewValueStyle.Render(truncateText(item.WorkDir, width-10)) + "\n")
		}

		// Show meta fields
		if item.Meta != nil {
			keys := make([]string, 0, len(item.Meta))
			for k := range item.Meta {
				if item.Meta[k] != "" {
					keys = append(keys, k)
				}
			}
			sort.Strings(keys)
			for _, k := range keys {
				b.WriteString(previewLabelStyle.Render(k+": ") + previewValueStyle.Render(truncateText(item.Meta[k], width-len(k)-4)) + "\n")
			}
		}

		// Show source filters as tabs
		sourceConfig := m.config.GetSourceByName(item.SourceName)
		if sourceConfig != nil && len(sourceConfig.Filters) > 0 {
			currentIdx := m.filterIdx[item.SourceName]
			var filterTabs strings.Builder
			for i, f := range sourceConfig.Filters {
				if i == currentIdx {
					filterTabs.WriteString(activeTabStyle.Render("[" + f.Name + "]"))
				} else {
					filterTabs.WriteString(tabStyle.Render(" " + f.Name + " "))
				}
				filterTabs.WriteString(" ")
			}
			b.WriteString(previewLabelStyle.Render("Filter: ") + filterTabs.String() + previewLabelStyle.Render("(ctrl+t)") + "\n")
		}

		// Resumable sessions for this workdir
		sessions := GetSessionsForPath(item.WorkDir)
		if len(sessions) > 0 {
			b.WriteString("\n")
			b.WriteString(previewLabelStyle.Render("─────────────────────") + "\n\n")
			b.WriteString(sectionStyle.Render("RESUMABLE SESSIONS") + "\n\n")

			// Show up to 5 most recent sessions
			maxSessions := 5
			if len(sessions) < maxSessions {
				maxSessions = len(sessions)
			}
			for i := 0; i < maxSessions; i++ {
				s := sessions[i]
				summary := s.Summary
				if summary == "" {
					summary = "(no summary)"
				}
				age := FormatSessionAge(s.Modified)
				branch := s.GitBranch
				if branch == "" {
					branch = "HEAD"
				}
				line := fmt.Sprintf("%d msgs · %s · %s", s.MessageCount, age, branch)
				b.WriteString(actionStyle.Render(fmt.Sprintf("%d.", i+1)) + " " + previewValueStyle.Render(truncateText(summary, width-6)) + "\n")
				b.WriteString(previewLabelStyle.Render("   "+line) + "\n")
			}
			if len(sessions) > 5 {
				b.WriteString(previewLabelStyle.Render(fmt.Sprintf("   +%d more\n", len(sessions)-5)))
			}
		}

		b.WriteString("\n")
		b.WriteString(previewLabelStyle.Render("─────────────────────") + "\n\n")

		// Actions from config - show rendered commands (filter-specific)
		b.WriteString(sectionStyle.Render("ACTIONS") + "\n\n")
		filterIdx := m.filterIdx[item.SourceName]
		actions := []ActionConfig{}
		if sourceConfig != nil {
			actions = sourceConfig.GetEffectiveActions(filterIdx)
		}
		if len(actions) > 0 {
			for _, action := range actions {
				name := action.Name
				if name == "" {
					name = action.Key
				}
				b.WriteString(fmt.Sprintf("%-6s %s\n", action.Key, actionStyle.Render(name)))
				// Show rendered command
				rendered, err := RenderPrompt(action.Command, item)
				if err == nil {
					cmdDisplay := truncateText(rendered, width-8)
					b.WriteString(previewLabelStyle.Render("       → "+cmdDisplay) + "\n")
				}
			}
		} else {
			b.WriteString(previewLabelStyle.Render("(no actions configured)") + "\n")
		}

		// Resume action (if sessions exist)
		if len(sessions) > 0 {
			b.WriteString(previewLabelStyle.Render("r      ") + previewValueStyle.Render("Resume latest session") + "\n")
		}

		b.WriteString("\n")
		b.WriteString(previewLabelStyle.Render("e      ") + previewValueStyle.Render("Edit config") + "\n")
	} else {
		b.WriteString(previewLabelStyle.Render("No item selected") + "\n\n")
		b.WriteString(previewLabelStyle.Render("─────────────────────") + "\n\n")
		b.WriteString(sectionStyle.Render("KEYBINDINGS") + "\n\n")
		b.WriteString("j/k    " + previewValueStyle.Render("Navigate up/down") + "\n")
		b.WriteString("g/G    " + previewValueStyle.Render("Go to top/bottom") + "\n")
		b.WriteString("[/]    " + previewValueStyle.Render("Switch views") + "\n")
		b.WriteString("Tab    " + previewValueStyle.Render("Switch panel focus") + "\n")
		b.WriteString("Enter  " + previewValueStyle.Render("Execute action") + "\n")
		b.WriteString("x      " + previewValueStyle.Render("Action menu") + "\n")
		b.WriteString("R      " + previewValueStyle.Render("Refresh data") + "\n")
		b.WriteString("/...   " + previewValueStyle.Render("Filter items") + "\n")
		b.WriteString("?      " + previewValueStyle.Render("Help") + "\n")
		b.WriteString("q      " + previewValueStyle.Render("Quit") + "\n")
	}

	return b.String()
}

func (m model) renderHelpOverlay() string {
	var b strings.Builder

	titleBox := lipgloss.NewStyle().
		Bold(true).
		Foreground(lipgloss.Color("82")).
		Padding(1, 2).
		Render("KEYBINDINGS")

	b.WriteString(titleBox + "\n\n")

	sections := []struct {
		name  string
		binds [][]string
	}{
		{"Navigation", [][]string{
			{"j/k", "Move down/up"},
			{"g/G", "Go to top/bottom"},
			{"Ctrl+d/u", "Page down/up"},
			{"Tab", "Switch panel focus"},
			{"[/]", "Previous/next view"},
			{"1/2/3", "Jump to view"},
		}},
		{"Actions", [][]string{
			{"Enter", "Execute default action"},
			{"x/Space", "Open action menu"},
			{"a", "Launch autonomous mode"},
			{"r", "Launch PR review mode"},
			{"o", "Open in browser"},
			{"d", "Mark task done"},
		}},
		{"Other", [][]string{
			{"/", "Start filter"},
			{"Esc", "Clear filter / quit"},
			{"R", "Refresh data"},
			{"Ctrl+t", "Toggle status filter"},
			{"?", "Toggle this help"},
			{"q", "Quit"},
		}},
	}

	for _, section := range sections {
		b.WriteString(sectionStyle.Render(section.name) + "\n")
		for _, bind := range section.binds {
			b.WriteString(fmt.Sprintf("  %-12s %s\n", bind[0], previewValueStyle.Render(bind[1])))
		}
		b.WriteString("\n")
	}

	b.WriteString(helpStyle.Render("Press ?, Esc, or Enter to close"))

	return lipgloss.Place(
		m.width, m.height,
		lipgloss.Center, lipgloss.Center,
		lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(focusBorderColor).
			Padding(1, 3).
			Render(b.String()),
	)
}

func (m model) renderMenuOverlay(base string) string {
	menuItems := m.getMenuItems()
	if len(menuItems) == 0 {
		return base
	}

	var b strings.Builder
	b.WriteString(sectionStyle.Render("ACTIONS") + "\n\n")

	for i, item := range menuItems {
		if i == m.menuIdx {
			b.WriteString(selectedStyle.Render("▶ "+item) + "\n")
		} else {
			b.WriteString("  " + item + "\n")
		}
	}

	b.WriteString("\n" + helpStyle.Render("Enter select | Esc close"))

	menu := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(focusBorderColor).
		Padding(1, 2).
		Render(b.String())

	return lipgloss.Place(
		m.width, m.height-4,
		lipgloss.Center, lipgloss.Center,
		menu,
		lipgloss.WithWhitespaceChars(" "),
		lipgloss.WithWhitespaceForeground(lipgloss.Color("0")),
	)
}

func main() {
	p := tea.NewProgram(initialModel(), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Printf("Error: %v\n", err)
		os.Exit(1)
	}
}
