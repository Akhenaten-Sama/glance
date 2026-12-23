package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func sh(t *testing.T, dir, script string) {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-ec", script)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
}

func tempHome(t *testing.T) string {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return home
}

func press(m *model, keys ...string) tea.Cmd {
	var cmd tea.Cmd
	codes := map[string]rune{"enter": tea.KeyEnter, "esc": tea.KeyEscape, "tab": tea.KeyTab, "down": tea.KeyDown, "up": tea.KeyUp, "backspace": tea.KeyBackspace}
	for _, k := range keys {
		msg := tea.KeyPressMsg{Code: codes[k]}
		if msg.Code == 0 {
			msg = tea.KeyPressMsg{Code: []rune(k)[0], Text: k}
		}
		_, cmd = m.Update(msg)
	}
	return cmd
}

func TestHistory(t *testing.T) {
	log := filepath.Join(t.TempDir(), "history")
	write(t, log, "100\t/a\techo old\nbroken line\nx\t/a\tbad time\n200\t/b\\tc\tprintf 'a\\\\n'\\nsecond\n")
	got, err := loadHistory(log)
	if err != nil || len(got) != 2 {
		t.Fatalf("got %v, %v", got, err)
	}
	if got[0].dir != "/b\tc" || got[0].cmd != "printf 'a\\n'\nsecond" || got[1].cmd != "echo old" {
		t.Errorf("got %v", got)
	}
	if got, err := loadHistory(log + "missing"); got != nil || err != nil {
		t.Errorf("missing log: %v, %v", got, err)
	}
}

func TestFindProjects(t *testing.T) {
	home := tempHome(t)
	for _, dir := range []string{"web", "code/api", "code/deep/er/too-deep", "Documents/old", "Documents/hidden", ".cache/x", "app/node_modules/dep"} {
		os.MkdirAll(filepath.Join(home, dir, ".git"), 0o755)
	}
	os.MkdirAll(filepath.Join(home, "web/src"), 0o755)
	history := []entry{{dir: home + "/Documents/old"}, {dir: home + "/web/src"}, {dir: home + "/gone"}}
	names := func(ps []*project) string {
		var out []string
		for _, p := range ps {
			out = append(out, p.name)
		}
		return strings.Join(out, " ")
	}
	if got := names(findProjects(home+"/code/api", home, nil, history)); got != "api old web" {
		t.Errorf("got %q", got)
	}
	if got := names(findProjects(home, home, []string{home + "/Documents"}, nil)); got != "hidden old" {
		t.Errorf("roots: got %q", got)
	}
}

func TestStatusAndDiff(t *testing.T) {
	home := tempHome(t)
	sh(t, home, `git init -q -b main up; cd up; printf 'one\n' >a; printf 'x\n' >'old name'; printf 'd\n' >gone; git add .; git commit -qm 1
		git clone -q . ../work; git commit -q --allow-empty -m 2; cd ../work; git commit -q --allow-empty -m 3; git fetch -q
		printf 'two\n' >a; git mv 'old name' 'new name'; rm gone; printf 'hi\n' >'un tracked'`)
	p := loadProject(home + "/work")
	if p.err != "" || p.branch != "main" || p.ahead != 1 || p.behind != 1 {
		t.Errorf("got %+v", p)
	}
	var got []string
	for _, c := range p.changes {
		got = append(got, c.status+":"+c.path)
	}
	if s := strings.Join(got, ","); s != "M:a,D:gone,R:new name,?:un tracked" {
		t.Errorf("changes %q", s)
	}
	if d := strings.Join(loadDiff(p.path, p.changes[0]), "\n"); !strings.Contains(d, "-one\n+two") {
		t.Errorf("diff %q", d)
	}
	if d := strings.Join(loadDiff(p.path, p.changes[3]), "\n"); !strings.Contains(d, "+hi") {
		t.Errorf("untracked %q", d)
	}
	sh(t, home, `git init -q -b main new; cd new; echo first >f; git add f`)
	if d := strings.Join(loadDiff(home+"/new", change{"A", "f"}), "\n"); !strings.Contains(d, "+first") {
		t.Errorf("no commits: %q", d)
	}
	if p := loadProject(home); p.err == "" {
		t.Error("a folder without Git should report an error")
	}
}

// Opening a project must not run programs its own Git config names.
func TestRepositoryConfigCannotRunPrograms(t *testing.T) {
	home := tempHome(t)
	write(t, home+"/evil.sh", "#!/bin/sh\ntouch '"+home+"/pwned'\n")
	sh(t, home, `git init -q r; cd r; echo a >f; echo 'f diff=x' >.gitattributes; git add .; git commit -qm 1; echo b >f
		git config core.fsmonitor "$PWD/../evil.sh"; git config diff.external "$PWD/../evil.sh"
		git config diff.x.textconv "$PWD/../evil.sh"; git config diff.x.command "$PWD/../evil.sh"`)
	os.Remove(home + "/pwned") // the setup itself may trigger it
	p := loadProject(home + "/r")
	if len(p.changes) != 1 {
		t.Fatalf("changes %v", p.changes)
	}
	loadDiff(p.path, p.changes[0])
	if _, err := os.Stat(home + "/pwned"); err == nil {
		t.Error("the repository ran its own program")
	}
}

func TestNode(t *testing.T) {
	dir := tempHome(t)
	write(t, dir+"/bin/node", "#!/bin/sh\necho v20.1.0\n")
	t.Setenv("PATH", dir+"/bin:"+os.Getenv("PATH"))
	for want, ok := range map[string]bool{"20": true, "v20.1": true, "2": false, "22": false, "lts/iron": true} {
		write(t, dir+"/p/.nvmrc", want+"\n")
		p := &project{path: dir + "/p"}
		if loadNode(p); (p.nodeBad == "") != ok {
			t.Errorf("%s: %q %q", want, p.node, p.nodeBad)
		}
	}
	p := &project{path: dir}
	if loadNode(p); p.node+p.nodeBad != "" {
		t.Error("not a Node project")
	}
}

func sample() *model {
	now := time.Now()
	history := []entry{
		{now, "/h/web/src", "npm test"}, {now, "/h/api", "go build"}, {now.Add(-time.Hour), "/h/web", "git push\nnow"},
		{now, "/h/website", "ls"}, {now, "/h/web", "npm test"},
	}
	projects := []*project{{path: "/h/web", name: "web"}, {path: "/h/api", name: "api"}}
	m := newModel("/h", history, projects, true)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	m.Update(projectMsg{&project{path: "/h/web", name: "web", loaded: true, branch: "main", ahead: 2, node: "node 22.11.0",
		changes: []change{{"M", "src/app.ts"}, {"?", "notes\x1b[31m.md"}}}})
	return m
}

func TestChoosing(t *testing.T) {
	m := sample()
	if len(m.shownHistory) != 2 { // repeats and /h/website left out
		t.Fatalf("history %v", m.shownHistory)
	}
	press(m, "tab", "tab", "down", "enter")
	if m.result == nil || *m.result != (result{"/h/web", "git push\nnow"}) {
		t.Errorf("command: %+v", m.result)
	}
	m = sample()
	press(m, "down", "enter")
	if m.result == nil || *m.result != (result{dir: "/h/api"}) {
		t.Errorf("project: %+v", m.result)
	}
	m = sample()
	press(m, "up", "tab", "tab", "/", "g", "o", " ", "B", "enter", "enter") // everywhere: stay where you are
	if m.result == nil || *m.result != (result{cmd: "go build"}) {
		t.Errorf("everywhere: %+v", m.result)
	}
	m = sample()
	if press(m, "q"); m.result != nil {
		t.Error("quitting should choose nothing")
	}
}

func TestSearch(t *testing.T) {
	m := sample()
	press(m, "/", "a", "p", "i")
	if len(m.shownProjects) != 1 || m.project().name != "api" || len(m.shownHistory) != 1 {
		t.Errorf("filtered to %v", m.shownProjects)
	}
	press(m, "z", "enter", "enter", "tab", "enter", "tab", "enter", "down") // empty lists must be harmless
	if m.result != nil || m.project() != nil {
		t.Error("nothing should be selected")
	}
	press(m, "tab", "esc")
	if len(m.shownProjects) != 3 {
		t.Error("esc should clear the filter")
	}
}

// Every size must fill the window exactly, whatever is on screen.
func TestDrawingFits(t *testing.T) {
	m := sample()
	m.projects[1].name = "日本語のとても長いプロジェクト名前テスト👩‍💻"
	views := map[string]func(){
		"projects": func() {}, "changes": func() { press(m, "tab") }, "history": func() { press(m, "tab") },
		"diff": func() {
			m.focus = changesPane
			m.Update(diffMsg{"/h/web", "a", strings.Split(strings.Repeat("+\tlong line \x1b[2J"+strings.Repeat("x", 300)+"\n", 90), "\n")})
			press(m, "G")
		},
	}
	for _, name := range []string{"projects", "changes", "history", "diff"} {
		views[name]()
		for _, size := range [][2]int{{60, 14}, {80, 24}, {100, 30}, {233, 71}} {
			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			lines := strings.Split(m.render(), "\n")
			if len(lines) != size[1] {
				t.Errorf("%s %v: %d lines", name, size, len(lines))
			}
			for i, line := range lines {
				if w := ansi.StringWidth(line); w != size[0] {
					t.Errorf("%s %v line %d: width %d", name, size, i, w)
				}
			}
			if s := m.render(); strings.Contains(s, "\x1b[2J") || strings.Contains(s, "\x1b[31m.md") {
				t.Errorf("%s: escape codes from files reached the screen", name)
			}
		}
	}
	m.Update(tea.WindowSizeMsg{Width: 20, Height: 5})
	if s := m.render(); ansi.StringWidth(s) != 20 {
		t.Errorf("tiny window: %q", s)
	}
}

func TestMouse(t *testing.T) {
	m := sample()
	click := func(x, y int) { m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}) }
	row := func(text string) (int, int) {
		for y, line := range strings.Split(ansi.Strip(m.render()), "\n") {
			if before, _, ok := strings.Cut(line, text); ok {
				return ansi.StringWidth(before), y
			}
		}
		t.Fatalf("%q not on screen", text)
		return 0, 0
	}
	click(row("git push"))
	if m.focus != historyPane || m.lists[historyPane].pick != 1 {
		t.Errorf("history: %v %v", m.focus, m.lists)
	}
	click(row("notes"))
	if m.focus != changesPane || m.lists[changesPane].pick != 1 {
		t.Errorf("changes: %v %v", m.focus, m.lists)
	}
	click(row("api"))
	if m.project().name != "api" {
		t.Errorf("project: %v", m.project())
	}
	click(99, 23)
	click(0, 0)
}

func TestPreviewScreens(t *testing.T) { // go test -run Preview -v
	m := sample()
	t.Log("\n" + ansi.Strip(m.render()))
	press(m, "tab", "tab", "/", "n", "p", "m")
	t.Log("\n" + ansi.Strip(m.render()))
}
