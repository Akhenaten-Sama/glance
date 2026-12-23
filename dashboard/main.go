// Glance's dashboard. The glance function in glance.zsh runs it, then acts on what you chose.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	tea "charm.land/bubbletea/v2"
)

func main() {
	log := flag.String("log", "", "history log written by glance.zsh")
	out := flag.String("result", "", "file for the chosen folder and command, separated by a NUL")
	flag.Parse()
	if err := start(*log, *out); err != nil {
		fmt.Fprintln(os.Stderr, "glance:", err)
		os.Exit(1)
	}
}

func start(log, out string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if log == "" {
		log = filepath.Join(home, ".local/share/glance/history")
	}
	cwd, _ := os.Getwd()
	history, logErr := loadHistory(log)
	projects := findProjects(cwd, home, filepath.SplitList(os.Getenv("GLANCE_ROOTS")), history)

	m := newModel(home, history, projects, gitRoot(cwd) != "")
	if logErr != nil {
		m.loadErr = "Couldn't read history: " + logErr.Error()
	}
	if _, err := tea.NewProgram(m).Run(); err != nil {
		return err
	}
	if m.result != nil && out != "" {
		return os.WriteFile(out, []byte(m.result.dir+"\x00"+m.result.cmd), 0o600)
	}
	return nil
}
