package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// ---- history

type entry struct {
	when time.Time
	dir  string
	cmd  string
}

var unescaper = strings.NewReplacer(`\\`, `\`, `\n`, "\n", `\t`, "\t")

// loadHistory reads the log glance.zsh writes, newest first.
func loadHistory(path string) ([]entry, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []entry
	for line := range strings.Lines(string(data)) {
		parts := strings.SplitN(strings.TrimSuffix(line, "\n"), "\t", 3)
		if len(parts) != 3 {
			continue
		}
		sec, err := strconv.ParseInt(parts[0], 10, 64)
		if err != nil {
			continue
		}
		out = append(out, entry{time.Unix(sec, 0), unescaper.Replace(parts[1]), unescaper.Replace(parts[2])})
	}
	slices.Reverse(out)
	return out, nil
}

func within(dir, root string) bool {
	return dir == root || strings.HasPrefix(dir, strings.TrimSuffix(root, "/")+"/")
}

// ---- projects

type project struct {
	path string
	name string

	loaded  bool
	err     string
	branch  string
	ahead   int
	behind  int
	changes []change
	node    string // version in use, only for Node projects
	nodeBad string // why the Node version is wrong
}

type change struct {
	status string // one letter, or "?" for untracked
	path   string
}

// Folders macOS guards with a permission prompt, or that never hold projects.
// Repositories in them still show up once you've run a command there.
var skipInHome = map[string]bool{
	"Library": true, "Applications": true, "Desktop": true, "Documents": true, "Downloads": true,
	"Movies": true, "Music": true, "Pictures": true, "Public": true,
}

func gitRoot(dir string) string {
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		up := filepath.Dir(dir)
		if up == dir {
			return ""
		}
		dir = up
	}
}

// findProjects returns repositories: the current one, those in history (most recent first), then
// those found under roots, or a few levels into home when no roots are given.
func findProjects(cwd, home string, roots []string, history []entry) []*project {
	var out []*project
	seen := map[string]bool{}
	add := func(root string) {
		if root != "" && !seen[root] {
			seen[root] = true
			out = append(out, &project{path: root, name: filepath.Base(root)})
		}
	}
	add(gitRoot(cwd))
	checked := map[string]bool{}
	for _, e := range history {
		if !checked[e.dir] && filepath.IsAbs(e.dir) {
			checked[e.dir] = true
			if _, err := os.Stat(e.dir); err == nil {
				add(gitRoot(e.dir))
			}
		}
	}
	inHome := len(roots) == 0
	if inHome {
		roots = []string{home}
	}
	for _, root := range roots {
		root = filepath.Clean(root)
		filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if !d.IsDir() {
				return nil
			}
			if path != root {
				name := d.Name()
				if strings.HasPrefix(name, ".") || name == "node_modules" ||
					inHome && filepath.Dir(path) == root && skipInHome[name] {
					return fs.SkipDir
				}
			}
			if _, err := os.Stat(filepath.Join(path, ".git")); err == nil && path != home {
				add(path)
				return fs.SkipDir
			}
			rel, _ := filepath.Rel(root, path)
			if rel != "." && strings.Count(rel, "/") >= 2 {
				return fs.SkipDir
			}
			return nil
		})
	}
	return out
}

func run(dir, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.WaitDelay = time.Second
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	if ctx.Err() != nil {
		return "", fmt.Errorf("%s took too long", name)
	}
	if err != nil {
		if msg, _, _ := strings.Cut(strings.TrimSpace(errOut.String()), "\n"); msg != "" {
			err = fmt.Errorf("%s", msg)
		}
	}
	return out.String(), err
}

// git never takes locks, and never runs programs a repository's own config names for these commands.
func git(dir string, args ...string) (string, error) {
	base := []string{"--no-optional-locks", "--literal-pathspecs", "-c", "core.fsmonitor=false"}
	return run(dir, "git", append(base, args...)...)
}

func loadProject(path string) *project {
	p := &project{path: path, name: filepath.Base(path), loaded: true}
	out, err := git(path, "status", "--porcelain=v2", "--branch", "-z")
	if err != nil {
		p.err = err.Error()
	} else {
		parseStatus(p, out)
	}
	loadNode(p)
	return p
}

func parseStatus(p *project, out string) {
	records := strings.Split(out, "\x00")
	oid := ""
	for i := 0; i < len(records); i++ {
		r := records[i]
		field := func(n int) string { // the nth space-separated field and everything after it
			parts := strings.SplitN(r, " ", n+1)
			if len(parts) <= n {
				return ""
			}
			return parts[n]
		}
		switch {
		case strings.HasPrefix(r, "# branch.oid "):
			oid = field(2)
		case strings.HasPrefix(r, "# branch.head "):
			p.branch = field(2)
			if p.branch == "(detached)" {
				p.branch = "@" + oid[:min(7, len(oid))]
			}
		case strings.HasPrefix(r, "# branch.ab "):
			fmt.Sscanf(field(2), "+%d -%d", &p.ahead, &p.behind)
		case strings.HasPrefix(r, "1 "):
			p.changes = append(p.changes, change{letter(field(1)), field(8)})
		case strings.HasPrefix(r, "2 "):
			p.changes = append(p.changes, change{letter(field(1)), field(9)})
			i++ // the old name follows
		case strings.HasPrefix(r, "u "):
			p.changes = append(p.changes, change{"U", field(10)})
		case strings.HasPrefix(r, "? "):
			p.changes = append(p.changes, change{"?", field(1)})
		}
	}
}

func letter(rest string) string { // "XY ...": staged state, then unstaged
	for _, c := range rest[:min(2, len(rest))] {
		if c != '.' {
			return string(c)
		}
	}
	return " "
}

var plainVersion = regexp.MustCompile(`^v?\d+(\.\d+)*$`)

func loadNode(p *project) {
	want, file := "", ""
	for _, name := range []string{".nvmrc", ".node-version"} {
		if data, err := os.ReadFile(filepath.Join(p.path, name)); err == nil {
			line, _, _ := strings.Cut(string(data), "\n")
			want, file = strings.TrimSpace(line), name
			break
		}
	}
	if file == "" {
		if _, err := os.Stat(filepath.Join(p.path, "package.json")); err != nil {
			return
		}
	}
	out, err := run(p.path, "node", "--version")
	have := strings.TrimPrefix(strings.TrimSpace(out), "v")
	need := strings.TrimPrefix(want, "v")
	switch {
	case err != nil || have == "":
		p.nodeBad = "node not found"
	case plainVersion.MatchString(want) && have != need && !strings.HasPrefix(have, need+"."):
		p.nodeBad = "node " + have
	default:
		p.node = "node " + have
	}
	if p.nodeBad != "" && want != "" {
		p.nodeBad += ", wants " + want
	}
}

// loadDiff returns the lines to show for one change.
func loadDiff(root string, c change) []string {
	if c.status == "?" {
		return preview(filepath.Join(root, c.path))
	}
	args := []string{"diff", "--no-color", "--no-ext-diff", "--no-textconv"}
	out, err := git(root, append(args, "HEAD", "--", c.path)...)
	if err != nil { // no commits yet
		out, err = git(root, append(args, "--cached", "--", c.path)...)
	}
	if err != nil {
		return []string{err.Error()}
	}
	if out == "" {
		return []string{"No differences to show."}
	}
	return strings.Split(strings.TrimSuffix(out, "\n"), "\n")
}

const previewLimit = 200 << 10

func preview(path string) []string {
	info, err := os.Lstat(path)
	if err != nil {
		return []string{err.Error()}
	}
	if info.IsDir() {
		entries, err := os.ReadDir(path)
		if err != nil {
			return []string{err.Error()}
		}
		out := []string{"New folder", ""}
		for _, e := range entries {
			out = append(out, "+"+e.Name())
		}
		return out
	}
	if !info.Mode().IsRegular() {
		return []string{"Not a regular file."}
	}
	f, err := os.Open(path)
	if err != nil {
		return []string{err.Error()}
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, previewLimit))
	if err != nil {
		return []string{err.Error()}
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return []string{fmt.Sprintf("Binary file, %d bytes.", info.Size())}
	}
	out := []string{"New file", ""}
	for line := range strings.Lines(string(data)) {
		out = append(out, "+"+strings.TrimSuffix(line, "\n"))
	}
	if info.Size() > previewLimit {
		out = append(out, "", "… (truncated)")
	}
	return out
}

// clean makes text safe and predictable to draw: one line, no control or direction-changing characters.
func clean(s string) string {
	s = strings.ReplaceAll(s, "\t", "    ")
	s = strings.ReplaceAll(s, "\n", " ⏎ ")
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) || r == unicode.ReplacementChar {
			return '·'
		}
		return r
	}, s)
}
