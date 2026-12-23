package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// The terminal's own 16 colours, so the dashboard follows its theme.
var (
	dim     = lipgloss.NewStyle().Faint(true)
	bold    = lipgloss.NewStyle().Bold(true)
	red     = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	green   = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	yellow  = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	blue    = lipgloss.NewStyle().Foreground(lipgloss.Color("4"))
	magenta = lipgloss.NewStyle().Foreground(lipgloss.Color("5"))
	cyan    = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
)

type pane int

const (
	projectsPane pane = iota
	changesPane
	historyPane
)

type list struct {
	pick, top int
	filter    string
}

// clamp keeps the selection on the list and in view.
func (l *list) clamp(size, height int) {
	l.pick = max(0, min(l.pick, size-1))
	height = max(1, height)
	if l.pick < l.top {
		l.top = l.pick
	}
	if l.pick >= l.top+height {
		l.top = l.pick - height + 1
	}
	l.top = max(0, min(l.top, size-height))
}

// result is what the shell should do after the dashboard closes.
type result struct{ dir, cmd string }

type model struct {
	home     string
	all      []entry
	projects []*project
	loadErr  string

	w, h   int
	focus  pane
	lists  [3]list
	typing bool // editing the focused pane's filter

	diff     []string // non-nil while a diff is open
	diffPath string
	diffTop  int

	// What each list shows once filtered.
	shownProjects []*project // nil means "Everywhere"
	shownChanges  []change
	shownHistory  []entry

	result *result
}

type projectMsg struct{ p *project }
type diffMsg struct {
	root, path string
	lines      []string
}
type tickMsg struct{}

var slots = make(chan struct{}, 8) // limits how many repositories are read at once

func refresh(path string) tea.Cmd {
	return func() tea.Msg {
		slots <- struct{}{}
		defer func() { <-slots }()
		return projectMsg{loadProject(path)}
	}
}

func tick() tea.Cmd {
	return tea.Tick(5*time.Second, func(time.Time) tea.Msg { return tickMsg{} })
}

func newModel(home string, history []entry, projects []*project, inProject bool) *model {
	m := &model{home: home, all: history, projects: projects}
	m.filterProjects()
	if inProject {
		m.lists[projectsPane].pick = 1
	}
	m.projectChanged()
	return m
}

func (m *model) Init() tea.Cmd { return tea.Batch(m.refreshAll(), tick()) }

func (m *model) refreshAll() tea.Cmd {
	var cmds []tea.Cmd
	for _, p := range m.projects {
		cmds = append(cmds, refresh(p.path))
	}
	return tea.Batch(cmds...)
}

// ---- state

func (m *model) project() *project {
	if i := m.lists[projectsPane].pick; i >= 0 && i < len(m.shownProjects) {
		return m.shownProjects[i]
	}
	return nil
}

func matches(text, filter string) bool {
	text = strings.ToLower(text)
	for _, word := range strings.Fields(strings.ToLower(filter)) {
		if !strings.Contains(text, word) {
			return false
		}
	}
	return true
}

func (m *model) filterProjects() {
	filter := m.lists[projectsPane].filter
	m.shownProjects = nil
	if filter == "" {
		m.shownProjects = append(m.shownProjects, nil)
	}
	for _, p := range m.projects {
		if matches(p.path, filter) {
			m.shownProjects = append(m.shownProjects, p)
		}
	}
}

func (m *model) filterChanges() {
	m.shownChanges = nil
	if p := m.project(); p != nil {
		for _, c := range p.changes {
			if matches(c.path, m.lists[changesPane].filter) {
				m.shownChanges = append(m.shownChanges, c)
			}
		}
	}
}

func (m *model) filterHistory() {
	m.shownHistory = nil
	if len(m.shownProjects) == 0 { // the project search matched nothing
		return
	}
	p, seen := m.project(), map[string]bool{}
	for _, e := range m.all {
		if p != nil && !within(e.dir, p.path) || seen[e.cmd] || !matches(e.cmd, m.lists[historyPane].filter) {
			continue
		}
		seen[e.cmd] = true
		m.shownHistory = append(m.shownHistory, e)
	}
}

func (m *model) projectChanged() {
	m.diff = nil
	for _, p := range []pane{changesPane, historyPane} {
		m.lists[p] = list{}
	}
	m.filterChanges()
	m.filterHistory()
}

func (m *model) size(p pane) int {
	switch p {
	case projectsPane:
		return len(m.shownProjects)
	case changesPane:
		return len(m.shownChanges)
	}
	return len(m.shownHistory)
}

func (m *model) setFilter(filter string) tea.Cmd {
	m.lists[m.focus] = list{filter: filter}
	switch m.focus {
	case projectsPane:
		m.filterProjects()
		m.projectChanged()
	case changesPane:
		m.filterChanges()
	case historyPane:
		m.filterHistory()
	}
	return nil
}

func (m *model) move(delta int) {
	if m.diff != nil {
		m.diffTop = max(0, min(m.diffTop+delta, len(m.diff)-m.layout().rightRows()))
		return
	}
	l := &m.lists[m.focus]
	before := m.project()
	l.pick = max(0, min(l.pick+delta, m.size(m.focus)-1))
	if m.focus == projectsPane && m.project() != before {
		m.projectChanged()
	}
}

func (m *model) quitWith(r result) (tea.Model, tea.Cmd) {
	m.result = &r
	return m, tea.Quit
}

func (m *model) open() (tea.Model, tea.Cmd) {
	if p := m.project(); p != nil {
		return m.quitWith(result{dir: p.path})
	}
	return m, nil
}

func (m *model) choose() (tea.Model, tea.Cmd) {
	if m.diff != nil || m.size(m.focus) == 0 {
		return m, nil
	}
	i := m.lists[m.focus].pick
	switch m.focus {
	case changesPane:
		root, c := m.project().path, m.shownChanges[i]
		return m, func() tea.Msg { return diffMsg{root, c.path, loadDiff(root, c)} }
	case historyPane:
		r := result{cmd: m.shownHistory[i].cmd}
		if p := m.project(); p != nil {
			r.dir = m.shownHistory[i].dir // where it ran inside this project
			if _, err := os.Stat(r.dir); err != nil {
				r.dir = p.path
			}
		}
		return m.quitWith(r)
	}
	return m.open()
}

// ---- input

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
	case tickMsg:
		if p := m.project(); p != nil {
			return m, tea.Batch(refresh(p.path), tick())
		}
		return m, tick()
	case projectMsg:
		for _, p := range m.projects {
			if p.path == msg.p.path {
				*p = *msg.p
				if p == m.project() {
					m.filterChanges()
				}
			}
		}
	case diffMsg:
		if p := m.project(); p != nil && p.path == msg.root && m.focus == changesPane {
			m.diff, m.diffPath, m.diffTop = msg.lines, msg.path, 0
		}
	case tea.PasteMsg:
		if m.typing {
			return m, m.setFilter(m.lists[m.focus].filter + clean(msg.Content))
		}
	case tea.KeyPressMsg:
		if m.typing {
			return m.typeKey(msg)
		}
		return m.key(msg)
	case tea.MouseWheelMsg:
		m.pointAt(msg.X, msg.Y, false)
		switch msg.Button {
		case tea.MouseWheelUp:
			m.move(-3)
		case tea.MouseWheelDown:
			m.move(3)
		}
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft {
			m.typing = false
			m.pointAt(msg.X, msg.Y, true)
		}
	}
	return m, nil
}

func (m *model) typeKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	filter := m.lists[m.focus].filter
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		m.typing = false
		return m, m.setFilter("")
	case "enter", "tab":
		m.typing = false
	case "up", "ctrl+p":
		m.move(-1)
	case "down", "ctrl+n":
		m.move(1)
	case "backspace":
		if r := []rune(filter); len(r) > 0 {
			return m, m.setFilter(string(r[:len(r)-1]))
		}
		m.typing = false
	case "ctrl+u":
		return m, m.setFilter("")
	default:
		if msg.Text != "" {
			return m, m.setFilter(filter + msg.Text)
		}
	}
	return m, nil
}

func (m *model) key(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	page := max(1, m.h/2)
	switch msg.String() {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "esc":
		if m.diff != nil {
			m.diff = nil
		} else if m.lists[m.focus].filter != "" {
			return m, m.setFilter("")
		}
	case "tab", "shift+tab":
		step := pane(1)
		if msg.String() == "shift+tab" {
			step = 2
		}
		m.diff = nil
		m.focus = (m.focus + step) % 3
	case "left", "h":
		m.diff = nil
		m.focus = projectsPane
	case "right", "l":
		if m.focus == projectsPane {
			m.focus = historyPane
			if len(m.shownChanges) > 0 {
				m.focus = changesPane
			}
		}
	case "up", "k":
		m.move(-1)
	case "down", "j":
		m.move(1)
	case "pgup", "ctrl+b":
		m.move(-page)
	case "pgdown", "ctrl+f", "space":
		m.move(page)
	case "g", "home":
		m.move(-1 << 30)
	case "G", "end":
		m.move(1 << 30)
	case "/":
		m.diff = nil
		m.typing = true
	case "r":
		return m, m.refreshAll()
	case "o":
		return m.open()
	case "enter":
		return m.choose()
	}
	return m, nil
}

// pointAt focuses the pane under the mouse and, on a click, selects the row.
func (m *model) pointAt(x, y int, click bool) {
	g := m.layout()
	if !g.ok {
		return
	}
	target, row := projectsPane, y-1
	if x >= g.left {
		if m.diff != nil {
			return
		}
		target = changesPane
		if y >= g.changes+2 {
			target, row = historyPane, y-g.changes-3
		}
	}
	if target != m.focus {
		m.diff = nil
		m.focus = target
	}
	rows := [3]int{g.body, g.changes, g.history}[target]
	if i := m.lists[target].top + row; click && row >= 0 && row < rows && i < m.size(target) {
		m.move(i - m.lists[target].pick)
	}
}

// ---- drawing

type geometry struct {
	ok                     bool
	left, right            int // pane widths, borders included
	body, changes, history int // rows inside the borders
}

func (g geometry) rightRows() int { return max(1, g.body) }

func (m *model) layout() geometry {
	g := geometry{ok: m.w >= 60 && m.h >= 14}
	g.left = max(26, min(m.w/3, 40))
	g.right = m.w - g.left
	g.body = m.h - 4 // borders, detail line, key hints
	rows := g.body - 2
	g.changes = max(3, min(len(m.shownChanges), rows/2))
	g.history = rows - g.changes
	return g
}

// fit cuts or pads styled text to exactly n columns.
func fit(s string, n int) string {
	if n <= 0 {
		return ""
	}
	s = ansi.Truncate(s, n, "…")
	return s + strings.Repeat(" ", max(0, n-ansi.StringWidth(s)))
}

func (m *model) box(p pane, title string, rows []string, w, h int, active bool) []string {
	edge := dim
	if active {
		edge = cyan
		title = bold.Render(title)
	}
	if l := m.lists[p]; m.diff == nil || p == projectsPane {
		if m.typing && m.focus == p {
			title += yellow.Render(" /" + clean(l.filter) + "▏")
		} else if l.filter != "" {
			title += yellow.Render(" /" + clean(l.filter))
		}
	}
	title = ansi.Truncate(title, w-5, "…")
	out := []string{edge.Render("╭ ") + title + edge.Render(" "+strings.Repeat("─", max(0, w-4-ansi.StringWidth(title)))+"╮")}
	for i := range h {
		row := ""
		if i < len(rows) {
			row = rows[i]
		}
		out = append(out, edge.Render("│")+fit(row, w-2)+edge.Render("│"))
	}
	return append(out, edge.Render("╰"+strings.Repeat("─", w-2)+"╯"))
}

// rows draws the visible part of a list.
func (m *model) rows(p pane, height int, empty string, draw func(i int, picked bool) string) []string {
	size := m.size(p)
	if size == 0 {
		if m.lists[p].filter != "" {
			empty = "No matches"
		}
		return []string{dim.Render("  " + empty)}
	}
	l := &m.lists[p]
	l.clamp(size, height)
	var out []string
	for i := l.top; i < min(size, l.top+height); i++ {
		mark := "  "
		if i == l.pick {
			mark = dim.Render("❯ ")
			if p == m.focus {
				mark = cyan.Render("❯ ")
			}
		}
		out = append(out, mark+draw(i, i == l.pick))
	}
	return out
}

func badges(p *project) string {
	if !p.loaded {
		return dim.Render("…")
	}
	if p.err != "" {
		return red.Render("!")
	}
	var parts []string
	if n := len(p.changes); n > 0 {
		parts = append(parts, yellow.Render(fmt.Sprintf("●%d", n)))
	}
	sync := ""
	if p.ahead > 0 {
		sync += fmt.Sprintf("↑%d", p.ahead)
	}
	if p.behind > 0 {
		sync += fmt.Sprintf("↓%d", p.behind)
	}
	if sync != "" {
		parts = append(parts, cyan.Render(sync))
	}
	if p.nodeBad != "" {
		parts = append(parts, red.Render("⬢"))
	}
	if len(parts) == 0 {
		return green.Render("✓")
	}
	return strings.Join(parts, " ")
}

func (m *model) short(path string) string {
	if within(path, m.home) {
		path = "~" + strings.TrimPrefix(path, m.home)
	}
	return clean(path)
}

func ago(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

var statusStyle = map[string]lipgloss.Style{"A": green, "D": red, "U": red, "?": cyan}

func diffLine(line string) string {
	style := lipgloss.NewStyle()
	switch {
	case strings.HasPrefix(line, "@@"):
		style = cyan
	case strings.HasPrefix(line, "+++"), strings.HasPrefix(line, "---"), strings.HasPrefix(line, "diff "), strings.HasPrefix(line, "index "):
		style = dim
	case strings.HasPrefix(line, "+"):
		style = green
	case strings.HasPrefix(line, "-"):
		style = red
	}
	return " " + style.Render(clean(line))
}

func (m *model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = "Glance"
	return v
}

func (m *model) render() string {
	if m.w == 0 {
		return ""
	}
	g := m.layout()
	if !g.ok {
		return fit("Glance needs a window of at least 60 × 14. q quits.", m.w)
	}
	p := m.project()

	left := m.box(projectsPane, "Projects", m.rows(projectsPane, g.body, "No Git projects found", func(i int, picked bool) string {
		p := m.shownProjects[i]
		if p == nil {
			return dim.Render("Everywhere")
		}
		b := badges(p)
		room := g.left - 5 - ansi.StringWidth(b)
		name := fit(clean(p.name), room)
		if picked {
			name = bold.Render(name)
		}
		return name + " " + b
	}), g.left, g.body, m.focus == projectsPane)

	var right []string
	if m.diff != nil {
		m.diffTop = max(0, min(m.diffTop, len(m.diff)-g.rightRows()))
		var rows []string
		for _, line := range m.diff[m.diffTop:min(len(m.diff), m.diffTop+g.body)] {
			rows = append(rows, diffLine(line))
		}
		right = m.box(changesPane, clean(m.diffPath), rows, g.right, g.body, true)
	} else {
		title, empty := "Changes", "Pick a project to see its changes"
		if p != nil {
			title, empty = clean(p.name), "Nothing changed"
			if p.branch != "" {
				title += "  " + magenta.Render(clean(p.branch))
			}
			if p.node != "" {
				title += "  " + green.Render(clean(p.node))
			}
			if p.nodeBad != "" {
				title += "  " + red.Render(clean(p.nodeBad))
			}
			if !p.loaded {
				empty = "Loading…"
			} else if p.err != "" {
				empty = clean(p.err)
			}
		}
		right = m.box(changesPane, title, m.rows(changesPane, g.changes, empty, func(i int, picked bool) string {
			c := m.shownChanges[i]
			style, ok := statusStyle[c.status]
			if !ok {
				style = yellow
			}
			path := clean(c.path)
			if picked && m.focus == changesPane {
				path = bold.Render(path)
			}
			return style.Render(c.status) + " " + path
		}), g.right, g.changes, m.focus == changesPane)

		title = "History"
		if p != nil {
			title += " in " + clean(p.name)
		}
		right = append(right, m.box(historyPane, title, m.rows(historyPane, g.history, "No commands recorded here yet", func(i int, picked bool) string {
			e := m.shownHistory[i]
			cmd := fit(clean(e.cmd), g.right-10)
			if picked && m.focus == historyPane {
				cmd = bold.Render(cmd)
			}
			return cmd + dim.Render(fmt.Sprintf(" %4s", ago(e.when)))
		}), g.right, g.history, m.focus == historyPane)...)
	}

	var b strings.Builder
	for i := range left {
		b.WriteString(left[i] + right[i] + "\n")
	}
	b.WriteString(fit(" "+m.detail(), m.w) + "\n")
	b.WriteString(fit(" "+m.hints(), m.w))
	return b.String()
}

// detail describes the selected item in full.
func (m *model) detail() string {
	if m.loadErr != "" {
		return red.Render(clean(m.loadErr))
	}
	if m.focus == historyPane && m.size(historyPane) > 0 {
		e := m.shownHistory[m.lists[historyPane].pick]
		return blue.Render(m.short(e.dir)) + "  " + clean(e.cmd)
	}
	if p := m.project(); p != nil {
		return blue.Render(m.short(p.path))
	}
	return ""
}

func (m *model) hints() string {
	keys := []string{"⏎", "go to project", "tab", "next pane", "/", "search", "r", "refresh", "q", "quit"}
	switch {
	case m.typing:
		keys = []string{"type", "to search", "↑↓", "move", "⏎", "keep", "esc", "clear"}
	case m.diff != nil:
		keys = []string{"↑↓", "scroll", "esc", "back", "q", "quit"}
	case m.focus == changesPane:
		keys = append([]string{"⏎", "show diff", "o", "go to project"}, keys[2:]...)
	case m.focus == historyPane:
		keys = append([]string{"⏎", "put on prompt", "o", "go to project"}, keys[2:]...)
	}
	var out []string
	for i := 0; i < len(keys); i += 2 {
		out = append(out, bold.Render(keys[i])+" "+dim.Render(keys[i+1]))
	}
	return strings.Join(out, "   ")
}
