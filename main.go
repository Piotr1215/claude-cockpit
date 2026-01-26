package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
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
	selectedStyle = lipgloss.NewStyle().
			Background(lipgloss.Color("62")).
			Foreground(lipgloss.Color("230"))

	actionStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("82")).Bold(true)
	filterStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("226")).Bold(true)
	taskStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("229")).Bold(true)
	sessionStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	scrollStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Italic(true)
	helpStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))

	previewLabelStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	previewValueStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("255"))
	previewTitleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("82"))

	inputStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("63"))
)

type cockpitItem struct {
	ID          string // linear ID, session ID, or PR number
	Title       string // issue title or session description
	Repo        string // repository name (or team key for Linear)
	Type        string // "incoming", "task", "session", "running", "review"
	Action      string // "LAUNCH", "RESUME", "ATTACH", "AUTO"
	Meta        string // additional context (cwd for sessions)
	TaskUUID    string // task UUID for launcher
	LinearID    string // Linear issue ID (e.g., DEVOPS-473)
	Description string // fetched PR/issue description (lazy loaded)
}

type resumableTask struct {
	TaskDesc string        // task description
	TaskUUID string        // task UUID for grouping
	Sessions []cockpitItem // claude:// sessions for this task
	Status   string        // pending, completed, deleted
}

type model struct {
	textarea textarea.Model
	width    int
	height   int
	ready    bool

	// Cockpit data
	items         []cockpitItem
	resumable     []resumableTask
	selected      int    // selected item index
	view          int    // 0=tasks, 1=autonomous, 2=review
	filter        string // fuzzy filter text
	offset        int    // scroll offset
	previewOffset int    // preview panel scroll offset
	status        string // status filter: "", "pending", "completed"
	focus         int    // 0=list, 1=preview
	lastUpdate    time.Time

	// UI overlays
	showHelp bool // help overlay toggle
	showMenu bool // action menu toggle
	menuIdx  int  // selected menu item

	// Cached data
	descriptions map[string]string // PR URL -> description cache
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

func initialModel() model {
	ta := textarea.New()
	ta.Placeholder = "/ filter | q quit"
	ta.Focus()
	ta.CharLimit = 256
	ta.SetWidth(80)
	ta.SetHeight(1)
	ta.ShowLineNumbers = false

	return model{
		textarea:     ta,
		descriptions: make(map[string]string),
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
	return tea.Tick(2*time.Second, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

func fetchPRDescription(prURL string, index int) tea.Cmd {
	return func() tea.Msg {
		// Extract repo and PR number from URL like https://github.com/org/repo/pull/123
		out, err := exec.Command("gh", "pr", "view", prURL, "--json", "body", "--jq", ".body").Output()
		if err != nil {
			return descriptionMsg{index: index, description: "(failed to fetch)"}
		}
		desc := strings.TrimSpace(string(out))
		if desc == "" {
			desc = "(no description)"
		}
		return descriptionMsg{index: index, description: desc}
	}
}

func fetchData() tea.Cmd {
	return func() tea.Msg {
		var items []cockpitItem
		var resumable []resumableTask

		// 1. Fetch Linear issues (incoming)
		items = append(items, fetchLinearIssues()...)

		// 2. Fetch resumable sessions from TaskWarrior
		out, err := exec.Command("task", "rc.context:none", "export").Output()
		if err == nil {
			var tasks []struct {
				UUID        string `json:"uuid"`
				Description string `json:"description"`
				Status      string `json:"status"`
				Annotations []struct {
					Description string `json:"description"`
				} `json:"annotations"`
			}
			if json.Unmarshal(out, &tasks) == nil {
				for _, task := range tasks {
					var sessions []cockpitItem
					for _, ann := range task.Annotations {
						if strings.HasPrefix(ann.Description, "claude://") {
							parts := strings.Split(ann.Description, "::")
							if len(parts) >= 3 {
								desc := ""
								if len(parts) >= 4 {
									desc = parts[3]
								}
								if desc == "" {
									cwd := parts[2]
									if lastSlash := strings.LastIndex(cwd, "/"); lastSlash >= 0 {
										desc = cwd[lastSlash+1:]
									} else {
										desc = cwd
									}
								}
								cwd := parts[2]
								linearID := parts[1]
								repo := extractRepoName(cwd)
								if worktreePattern.MatchString(repo) {
									teamKey := linearID
									if idx := strings.Index(linearID, "-"); idx > 0 {
										teamKey = linearID[:idx]
									}
									if resolved := resolveRepoCwd(teamKey); resolved != "" {
										repo = extractCwdBasename(resolved)
									}
								}
								sessions = append(sessions, cockpitItem{
									ID:       ann.Description,
									Title:    desc,
									Repo:     repo,
									Type:     "resumable",
									Action:   "RESUME",
									Meta:     cwd,
									LinearID: linearID,
								})
							}
						}
					}
					if len(sessions) > 0 {
						resumable = append(resumable, resumableTask{
							TaskDesc: task.Description,
							TaskUUID: task.UUID,
							Sessions: sessions,
							Status:   task.Status,
						})
					}
				}
			}
		}

		// 3. Fetch PRs for review
		items = append(items, fetchPRs()...)

		return dataMsg{items: items, resumable: resumable}
	}
}

func fetchLinearIssues() []cockpitItem {
	apiKey := os.Getenv("LINEAR_API_KEY")
	if apiKey == "" {
		return nil
	}

	query := `{
		viewer {
			assignedIssues(filter: { state: { type: { nin: ["completed", "canceled"] } } }, first: 20) {
				nodes {
					identifier
					title
					team { key }
				}
			}
		}
	}`

	payload, _ := json.Marshal(map[string]string{"query": query})
	req, err := http.NewRequest("POST", "https://api.linear.app/graphql", bytes.NewBuffer(payload))
	if err != nil {
		return nil
	}
	req.Header.Set("Authorization", apiKey)
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)

	var result struct {
		Data struct {
			Viewer struct {
				AssignedIssues struct {
					Nodes []struct {
						Identifier string `json:"identifier"`
						Title      string `json:"title"`
						Team       struct {
							Key string `json:"key"`
						} `json:"team"`
					} `json:"nodes"`
				} `json:"assignedIssues"`
			} `json:"viewer"`
		} `json:"data"`
	}

	if json.Unmarshal(body, &result) != nil {
		return nil
	}

	var items []cockpitItem
	for _, issue := range result.Data.Viewer.AssignedIssues.Nodes {
		items = append(items, cockpitItem{
			ID:     issue.Identifier,
			Title:  issue.Title,
			Repo:   issue.Team.Key,
			Type:   "incoming",
			Action: "LAUNCH",
			Meta:   "linear",
		})
	}
	return items
}

func fetchPRs() []cockpitItem {
	out, err := exec.Command("task", "project:pr-reviews", "status:pending", "export").Output()
	if err != nil {
		return nil
	}
	var tasks []map[string]any
	if err := json.Unmarshal(out, &tasks); err != nil {
		return nil
	}
	var items []cockpitItem
	for _, t := range tasks {
		if item, ok := parsePRTask(t); ok {
			session := "pr-" + item.ID
			if err := exec.Command("tmux", "has-session", "-t", session).Run(); err == nil {
				item.Action = "REVIEWING"
			}
			items = append(items, item)
		}
	}
	return items
}

var prURLRegex = regexp.MustCompile(`/pull/(\d+)$`)

func parsePRTask(task map[string]any) (cockpitItem, bool) {
	desc, ok := task["description"].(string)
	if !ok || desc == "" {
		return cockpitItem{}, false
	}
	repo, ok := task["repo"].(string)
	if !ok || repo == "" {
		return cockpitItem{}, false
	}

	var id string
	var uuid string
	if idNum, ok := task["id"].(float64); ok {
		id = fmt.Sprintf("%.0f", idNum)
	}
	if u, ok := task["uuid"].(string); ok {
		uuid = u
	}

	var prURL string
	if annotations, ok := task["annotations"].([]any); ok {
		for _, a := range annotations {
			if ann, ok := a.(map[string]any); ok {
				if annDesc, ok := ann["description"].(string); ok {
					matches := prURLRegex.FindStringSubmatch(annDesc)
					if len(matches) >= 2 {
						prURL = annDesc
						id = matches[1]
						break
					}
				}
			}
		}
	}

	return cockpitItem{
		ID:       id,
		Title:    desc,
		Repo:     repo,
		Type:     "review",
		Action:   "REVIEW",
		Meta:     prURL,
		TaskUUID: uuid,
	}, true
}

var worktreePattern = regexp.MustCompile(`^[a-z]+-\d+-\d{8}-\d{6}$`)

func extractRepoName(cwd string) string {
	out, err := exec.Command("git", "-C", cwd, "rev-parse", "--show-toplevel").Output()
	if err == nil {
		root := strings.TrimSpace(string(out))
		if lastSlash := strings.LastIndex(root, "/"); lastSlash >= 0 {
			return root[lastSlash+1:]
		}
		return root
	}
	basename := extractCwdBasename(cwd)
	if worktreePattern.MatchString(basename) {
		parent := cwd[:strings.LastIndex(cwd, "/")]
		if out, err := exec.Command("git", "-C", parent, "rev-parse", "--show-toplevel").Output(); err == nil {
			root := strings.TrimSpace(string(out))
			if lastSlash := strings.LastIndex(root, "/"); lastSlash >= 0 {
				return root[lastSlash+1:]
			}
		}
	}
	return basename
}

func extractCwdBasename(cwd string) string {
	if lastSlash := strings.LastIndex(cwd, "/"); lastSlash >= 0 {
		return cwd[lastSlash+1:]
	}
	return cwd
}

func resolveRepoCwd(teamKey string) string {
	home := os.Getenv("HOME")
	repoMap := map[string]string{
		"DOC":    "vcluster-docs",
		"DEVOPS": "vcluster-docs",
	}
	repo := repoMap[strings.ToUpper(teamKey)]
	if repo == "" {
		repo = strings.ToLower(teamKey)
	}
	basePaths := []string{home + "/loft/", home + "/dev/"}
	for _, base := range basePaths {
		if path := base + repo; dirExists(path) {
			return path
		}
	}
	return ""
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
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

		case "o":
			return m.openInBrowser()

		case "d":
			return m.markTaskDone()

		case "[":
			m.view = (m.view + 2) % 3
			m.selected = 0
			m.offset = 0
			return m, nil

		case "]":
			m.view = (m.view + 1) % 3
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
			switch m.status {
			case "":
				m.status = "pending"
			case "pending":
				m.status = "completed"
			default:
				m.status = ""
			}
			m.selected = 0
			m.offset = 0
			return m, nil

		case "left", "h":
			if m.focus == 1 {
				m.focus = 0
			} else {
				m.view = (m.view + 2) % 3
				m.selected = 0
				m.offset = 0
			}
			return m, nil

		case "right", "l":
			if m.focus == 0 {
				m.focus = 1
			} else {
				m.view = (m.view + 1) % 3
				m.selected = 0
				m.offset = 0
			}
			return m, nil

		case "1":
			m.view = 0
			m.selected = 0
			m.offset = 0
			return m, nil

		case "2":
			m.view = 1
			m.selected = 0
			m.offset = 0
			return m, nil

		case "3":
			m.view = 2
			m.selected = 0
			m.offset = 0
			return m, nil

		case "a":
			if m.focus == 0 {
				items := m.filteredItems()
				if m.selected >= 0 && m.selected < len(items) {
					item := items[m.selected]
					if item.Action == "LAUNCH" || item.Action == "AUTO" {
						return m.executeWithMode("AUTO")
					}
				}
			}

		case "r":
			if m.focus == 0 {
				items := m.filteredItems()
				if m.selected >= 0 && m.selected < len(items) {
					item := items[m.selected]
					if item.Action == "LAUNCH" {
						return m.executeWithMode("REVIEW")
					}
				}
			}

		case "R", "ctrl+r":
			return m, fetchData()

		case "p":
			// Fetch PR description for review items
			items := m.filteredItems()
			if m.selected >= 0 && m.selected < len(items) {
				item := items[m.selected]
				if item.Type == "review" && item.Meta != "" {
					idx := m.selected
					return m, fetchPRDescription(item.Meta, idx)
				}
			}
			return m, nil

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
		cmds = append(cmds, tickCmd(), fetchData())

	case dataMsg:
		m.items = msg.items
		m.resumable = msg.resumable
		m.lastUpdate = time.Now()

	case descriptionMsg:
		// Store description in cache - we need to find the PR URL
		items := m.filteredItems()
		if msg.index >= 0 && msg.index < len(items) {
			item := items[msg.index]
			if item.Meta != "" {
				m.descriptions[item.Meta] = msg.description
			}
		}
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

	matchesFilter := func(item cockpitItem, taskDesc string) bool {
		if m.filter == "" {
			return true
		}
		f := m.filter
		return strings.Contains(strings.ToLower(item.ID), f) ||
			strings.Contains(strings.ToLower(item.Title), f) ||
			strings.Contains(strings.ToLower(item.Repo), f) ||
			strings.Contains(strings.ToLower(taskDesc), f)
	}

	matchesStatus := func(status string) bool {
		if m.status == "" {
			return true
		}
		return status == m.status
	}

	switch m.view {
	case 0: // RESUME view - resumable sessions only
		for _, task := range m.resumable {
			if !matchesStatus(task.Status) {
				continue
			}
			taskItem := cockpitItem{
				ID:       task.TaskUUID,
				Title:    task.TaskDesc,
				Repo:     task.Sessions[0].Repo,
				Type:     "task",
				Action:   "LAUNCH",
				Meta:     task.Sessions[0].Meta,
				TaskUUID: task.TaskUUID,
				LinearID: task.Sessions[0].LinearID,
			}
			if matchesFilter(taskItem, task.TaskDesc) {
				items = append(items, taskItem)
				for _, sess := range task.Sessions {
					sessItem := sess
					sessItem.Type = "session"
					sessItem.Action = "RESUME"
					sessItem.TaskUUID = task.TaskUUID
					items = append(items, sessItem)
				}
			}
		}

	case 1: // INCOMING view - Linear issues only
		for _, item := range m.items {
			if item.Type == "incoming" && matchesFilter(item, "") {
				items = append(items, item)
			}
		}

	case 2: // REVIEW view
		for _, item := range m.items {
			if item.Type == "review" && matchesFilter(item, "") {
				items = append(items, item)
				for _, task := range m.resumable {
					if task.TaskUUID == item.TaskUUID {
						for _, sess := range task.Sessions {
							sess.TaskUUID = task.TaskUUID
							if matchesFilter(sess, task.TaskDesc) {
								items = append(items, sess)
							}
						}
					}
				}
			}
		}
	}

	return items
}

func (m model) visibleHeight() int {
	return max(m.height-12, 5)
}

func (m model) executeAction() (tea.Model, tea.Cmd) {
	items := m.filteredItems()
	if m.selected < 0 || m.selected >= len(items) {
		return m, nil
	}

	item := items[m.selected]
	launcher := os.Getenv("HOME") + "/.claude/scripts/__task_launcher.sh"

	switch item.Action {
	case "LAUNCH":
		cwd := item.Meta
		if cwd == "" {
			cwd = resolveRepoCwd(item.Repo)
		}
		if cwd == "" {
			cwd = os.Getenv("HOME")
		}
		session := strings.ToLower(item.ID)
		if len(session) > 12 {
			session = session[:12]
		}
		args := []string{"--session", session, "--cwd", cwd}
		if item.TaskUUID != "" {
			args = append(args, "--task", item.TaskUUID)
		}
		exec.Command(launcher, args...).Start()

	case "RESUME":
		data := strings.TrimPrefix(item.ID, "claude://")
		parts := strings.Split(data, "::")
		if len(parts) >= 3 {
			sessionID := parts[0]
			stableRef := parts[1]
			cwd := parts[2]
			session := "task-" + stableRef
			args := []string{"--session", session, "--cwd", cwd, "--resume", sessionID}
			if item.TaskUUID != "" {
				args = append(args, "--task", item.TaskUUID)
			}
			exec.Command(launcher, args...).Run()
		}

	case "AUTO":
		cwd := item.Meta
		if cwd == "" {
			cwd = resolveRepoCwd(item.Repo)
		}
		if cwd == "" || item.TaskUUID == "" {
			return m, nil
		}
		session := "auto-" + item.TaskUUID[:8]
		exec.Command(launcher, "--session", session, "--cwd", cwd, "--task", item.TaskUUID, "--auto").Run()

	case "ATTACH":
		if item.Meta != "" {
			exec.Command("tmux", "switch-client", "-t", item.Meta).Run()
		}

	case "REVIEW":
		if item.ID == "" {
			return m, nil
		}
		repoPath := resolveRepoCwd(item.Repo)
		if repoPath == "" {
			repoPath = os.Getenv("HOME")
		}
		session := "pr-" + item.ID
		exec.Command(launcher, "--session", session, "--cwd", repoPath, "--review", item.ID).Start()

	case "REVIEWING":
		session := "pr-" + item.ID
		exec.Command("tmux", "switch-client", "-t", session).Run()
	}

	return m, nil
}

func (m model) executeWithMode(mode string) (tea.Model, tea.Cmd) {
	items := m.filteredItems()
	if m.selected < 0 || m.selected >= len(items) {
		return m, nil
	}

	item := items[m.selected]
	launcher := os.Getenv("HOME") + "/.claude/scripts/__task_launcher.sh"

	cwd := item.Meta
	if cwd == "" {
		cwd = resolveRepoCwd(item.Repo)
	}
	if cwd == "" {
		cwd = os.Getenv("HOME")
	}

	session := strings.ToLower(item.ID)
	if len(session) > 12 {
		session = session[:12]
	}

	switch mode {
	case "AUTO":
		session = "auto-" + session
		args := []string{"--session", session, "--cwd", cwd, "--auto"}
		if item.TaskUUID != "" {
			args = append(args, "--task", item.TaskUUID)
		}
		exec.Command(launcher, args...).Start()

	case "REVIEW":
		session = "review-" + session
		args := []string{"--session", session, "--cwd", cwd, "--review", item.ID}
		if item.TaskUUID != "" {
			args = append(args, "--task", item.TaskUUID)
		}
		exec.Command(launcher, args...).Start()
	}

	return m, nil
}

func (m model) menuItemCount() int {
	items := m.filteredItems()
	if m.selected < 0 || m.selected >= len(items) {
		return 0
	}
	item := items[m.selected]
	switch item.Action {
	case "LAUNCH":
		return 3 // Launch, Autonomous, Review
	case "RESUME":
		return 2 // Resume, Delete session
	case "AUTO":
		return 2 // Launch auto, Mark done
	case "REVIEW", "REVIEWING":
		return 2 // Open, Mark done
	default:
		return 1
	}
}

func (m model) getMenuItems() []string {
	items := m.filteredItems()
	if m.selected < 0 || m.selected >= len(items) {
		return nil
	}
	item := items[m.selected]
	switch item.Action {
	case "LAUNCH":
		return []string{"Launch session", "Launch autonomous", "Launch PR review"}
	case "RESUME":
		return []string{"Resume session", "Delete session"}
	case "AUTO":
		return []string{"Launch autonomous", "Mark task done"}
	case "REVIEW":
		return []string{"Start PR review", "Mark review done"}
	case "REVIEWING":
		return []string{"Attach to review", "Mark review done"}
	default:
		return []string{"Execute"}
	}
}

func (m model) executeMenuAction() (tea.Model, tea.Cmd) {
	m.showMenu = false
	items := m.filteredItems()
	if m.selected < 0 || m.selected >= len(items) {
		return m, nil
	}
	item := items[m.selected]

	switch item.Action {
	case "LAUNCH":
		switch m.menuIdx {
		case 0:
			return m.executeAction()
		case 1:
			return m.executeWithMode("AUTO")
		case 2:
			return m.executeWithMode("REVIEW")
		}
	case "RESUME":
		switch m.menuIdx {
		case 0:
			return m.executeAction()
		case 1:
			// Delete session annotation from task
			if item.TaskUUID != "" {
				exec.Command("task", item.TaskUUID, "denotate", item.ID).Run()
				return m, fetchData()
			}
		}
	case "AUTO":
		switch m.menuIdx {
		case 0:
			return m.executeAction()
		case 1:
			return m.markTaskDone()
		}
	case "REVIEW", "REVIEWING":
		switch m.menuIdx {
		case 0:
			return m.executeAction()
		case 1:
			if item.TaskUUID != "" {
				exec.Command("task", item.TaskUUID, "done").Run()
				return m, fetchData()
			}
		}
	default:
		return m.executeAction()
	}
	return m, nil
}

func (m model) openInBrowser() (tea.Model, tea.Cmd) {
	items := m.filteredItems()
	if m.selected < 0 || m.selected >= len(items) {
		return m, nil
	}
	item := items[m.selected]

	var url string
	switch item.Type {
	case "incoming":
		// Linear issue
		url = "https://linear.app/issue/" + item.ID
	case "review":
		// PR URL is in Meta
		url = item.Meta
	}

	if url != "" {
		exec.Command("xdg-open", url).Start()
	}
	return m, nil
}

func (m model) markTaskDone() (tea.Model, tea.Cmd) {
	items := m.filteredItems()
	if m.selected < 0 || m.selected >= len(items) {
		return m, nil
	}
	item := items[m.selected]

	if item.TaskUUID != "" {
		exec.Command("task", item.TaskUUID, "done").Run()
		return m, fetchData()
	}
	return m, nil
}

func (m model) View() string {
	if !m.ready {
		return "Loading..."
	}

	// Render help overlay
	if m.showHelp {
		return m.renderHelpOverlay()
	}

	// Header
	header := titleStyle.Render("CLAUDE COCKPIT")
	if !m.lastUpdate.IsZero() {
		header += helpStyle.Render(fmt.Sprintf("  (updated %s)", m.lastUpdate.Format("15:04:05")))
	}

	// Calculate panel dimensions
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
	footer := helpStyle.Render("j/k nav | Tab panel | Enter act | / filter | ? help | q quit")

	return lipgloss.JoinVertical(lipgloss.Left, header, panels, input, footer)
}

func (m model) renderList(width int) string {
	var b strings.Builder

	// Tab bar
	tabs := []string{"1:RESUME", "2:INCOMING", "3:PRS"}
	for i, tab := range tabs {
		if i == m.view {
			b.WriteString(activeTabStyle.Render("[" + tab + "]"))
		} else {
			b.WriteString(tabStyle.Render(" " + tab + " "))
		}
		b.WriteString(" ")
	}
	// Show status filter in RESUME view
	if m.view == 0 {
		statusLabel := "all"
		if m.status != "" {
			statusLabel = m.status
		}
		b.WriteString(" [" + statusLabel + "]")
	}
	b.WriteString("\n")

	if m.filter != "" {
		b.WriteString(filterStyle.Render("/ "+m.filter) + "\n")
	}
	b.WriteString("\n")

	items := m.filteredItems()

	// Column widths
	itemWidth := width - 6
	repoWidth := itemWidth * 20 / 100
	titleWidth := itemWidth - repoWidth - 10
	if repoWidth < 8 {
		repoWidth = 8
	}
	if titleWidth < 20 {
		titleWidth = 20
	}
	sessionTitleWidth := titleWidth - 4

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

	// Render items
	rendered := 0
	for idx, item := range items {
		if idx < offset {
			continue
		}
		if rendered >= visibleHeight {
			break
		}

		// Render item
		displayTitle := item.Title
		if item.LinearID != "" {
			displayTitle = item.LinearID + " " + item.Title
		}
		title := truncateText(displayTitle, titleWidth)
		isSelected := idx == m.selected

		var itemLine string
		style := itemStyle
		if item.Type == "session" {
			sessionTitle := truncateText(item.Title, sessionTitleWidth)
			itemLine = fmt.Sprintf("  ↳ %-*s %s", sessionTitleWidth, sessionTitle, item.Action)
			style = sessionStyle
		} else {
			repo := truncateText(item.Repo, repoWidth)
			itemLine = fmt.Sprintf("%-*s %-*s %s", repoWidth, repo, titleWidth, title, item.Action)
			if item.Type == "task" {
				style = taskStyle
			}
		}

		if isSelected {
			b.WriteString(selectedStyle.Render("▶ "+itemLine) + "\n")
		} else {
			b.WriteString(style.Render("  "+itemLine) + "\n")
		}
		rendered++
	}

	if len(items) == 0 {
		b.WriteString(itemStyle.Render("(no items)") + "\n")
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

		// Title
		title := item.Title
		if item.LinearID != "" {
			title = item.LinearID + "\n" + item.Title
		}
		b.WriteString(previewTitleStyle.Render(wordwrap.String(title, width-4)) + "\n\n")

		// Metadata
		b.WriteString(previewLabelStyle.Render("Type:   ") + previewValueStyle.Render(item.Type) + "\n")
		b.WriteString(previewLabelStyle.Render("Repo:   ") + previewValueStyle.Render(item.Repo) + "\n")
		b.WriteString(previewLabelStyle.Render("Action: ") + actionStyle.Render(item.Action) + "\n")

		if item.Meta != "" && item.Meta != "linear" {
			b.WriteString(previewLabelStyle.Render("Path:   ") + previewValueStyle.Render(truncateText(item.Meta, width-10)) + "\n")
		}
		if item.TaskUUID != "" {
			taskID := item.TaskUUID
			if len(taskID) > 8 {
				taskID = taskID[:8] + "..."
			}
			b.WriteString(previewLabelStyle.Render("Task:   ") + previewValueStyle.Render(taskID) + "\n")
		}

		b.WriteString("\n")
		b.WriteString(previewLabelStyle.Render("─────────────────────") + "\n\n")

		// Action hints
		switch item.Action {
		case "LAUNCH":
			b.WriteString("Enter  " + actionStyle.Render("Launch standard session") + "\n")
			b.WriteString("a      " + actionStyle.Render("Launch autonomous mode") + "\n")
			b.WriteString("r      " + actionStyle.Render("Launch PR review mode") + "\n")
		case "RESUME":
			b.WriteString("Enter  " + actionStyle.Render("Resume this session") + "\n")
		case "ATTACH":
			b.WriteString("Enter  " + actionStyle.Render("Attach to tmux session") + "\n")
		case "AUTO":
			b.WriteString("Enter  " + actionStyle.Render("Launch autonomous worker") + "\n")
		case "REVIEW", "REVIEWING":
			b.WriteString("Enter  " + actionStyle.Render("Open PR review") + "\n")
			b.WriteString("p      " + actionStyle.Render("Fetch PR description") + "\n")
		}

		// Show cached description if available
		if desc, ok := m.descriptions[item.Meta]; ok {
			b.WriteString("\n")
			b.WriteString(previewLabelStyle.Render("─────────────────────") + "\n")
			b.WriteString(sectionStyle.Render("DESCRIPTION") + "\n\n")
			b.WriteString(wordwrap.String(desc, width-4) + "\n")
		}
	} else {
		b.WriteString(previewLabelStyle.Render("No item selected") + "\n\n")
		b.WriteString(previewLabelStyle.Render("─────────────────────") + "\n\n")
		b.WriteString(sectionStyle.Render("KEYBINDINGS") + "\n\n")
		b.WriteString("j/k    " + previewValueStyle.Render("Navigate up/down") + "\n")
		b.WriteString("g/G    " + previewValueStyle.Render("Go to top/bottom") + "\n")
		b.WriteString("1/2/3  " + previewValueStyle.Render("Switch views") + "\n")
		b.WriteString("Tab    " + previewValueStyle.Render("Switch panel focus") + "\n")
		b.WriteString("Enter  " + previewValueStyle.Render("Execute action") + "\n")
		b.WriteString("a      " + previewValueStyle.Render("Launch autonomous") + "\n")
		b.WriteString("r      " + previewValueStyle.Render("Launch PR review") + "\n")
		b.WriteString("R      " + previewValueStyle.Render("Refresh data") + "\n")
		b.WriteString("/...   " + previewValueStyle.Render("Filter items") + "\n")
		b.WriteString("^T     " + previewValueStyle.Render("Toggle status filter") + "\n")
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
