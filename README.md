# Glance

Git branch, Node version and command history at a glance, in the terminal you already use.
Works in Terminal.app, the VS Code terminal and anywhere else zsh 5.9+ runs. The prompt and history
parts are pure zsh; the optional dashboard is a single program built with Go and Bubble Tea.

```
~/web  main ●2 ↑1  node 22.11.0
❯ git push origin main
```

![The Glance dashboard: projects on the left, changed files and command history on the right](docs/dashboard.png)

## Prompt
- Branch, `●` changed files, `↑↓` commits ahead/behind upstream (as of the last fetch)
- Node version, only inside Node projects; red when it doesn't match `.nvmrc` or `.node-version`
- `❯` turns red when the last command failed
- Git and Node are checked in the background, so the prompt never waits for them

## History
- Suggestions appear in grey as you type, preferring commands you ran in this folder
- `→` or `⌃E` accepts, `⌥→` accepts one word
- `⌃R` searches: type words in any order, `↑↓` to move, `⌃F` for this folder only,
  `⏎` puts the command on your line without running it, `esc` cancels

Commands and their folders are kept in `~/.local/share/glance/history`: plain text, readable only by you.
Start a command with a space to leave it out. Mistyped commands ("command not found") are skipped.

## Dashboard
Type `glance` for a full-screen view of every project: Git and Node status, changed files with diffs,
and the commands you ran there.

- `↑↓` move, `tab` next pane, `/` search, `r` refresh, `esc` back, `q` quit; the mouse works too
- `⏎` on a project goes to its folder, on a change shows the diff, and on a command puts it on your
  prompt (in the folder it ran in, unless you're viewing "Everywhere"). Nothing runs until you press `⏎` again
- `●` changed files, `↑↓` ahead/behind, `✓` clean, red `⬢` wrong or missing Node version

It lists repositories you've run commands in, plus those up to three folders deep in your home folder.
It doesn't search Desktop, Documents or Downloads, because macOS would ask for permission. To choose where
it looks, set `export GLANCE_ROOTS=~/code:~/Documents/work`.

## Install
```sh
./build.sh                # builds the dashboard (needs Go)
./install.sh              # adds one line to ~/.zshrc
./install.sh --uninstall  # removes it
./tests/run.zsh           # tests the shell part and the dashboard end to end
(cd dashboard && go test ./...)  # tests the dashboard's code
./docs/screenshot.sh      # redraws the screenshot from demo projects
```
The folder has to stay where it is, since `~/.zshrc` loads it from here.

Settings, placed before the `source` line: `GLANCE_MAX` (commands kept, default 10000), `GLANCE_LOG` (file).

## License
[MIT](LICENSE)
