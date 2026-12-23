#!/usr/bin/env bash
# Adds Glance to ~/.zshrc. Pass --uninstall to take it out again.
set -euo pipefail
DIR="$(cd "$(dirname "$0")" && pwd)"
RC="${ZDOTDIR:-$HOME}/.zshrc"
LINE="source \"$DIR/glance.zsh\" # glance"

if [[ "${1:-}" == "--uninstall" ]]; then
  if [[ -f "$RC" ]] && grep -qF "$LINE" "$RC"; then
    cp "$RC" "$RC.before-glance-uninstall"
    grep -vF "$LINE" "$RC.before-glance-uninstall" > "$RC" || true
    echo "Removed from $RC. Command log kept in ~/.local/share/glance."
  else
    echo "Glance isn't in $RC."
  fi
  exit 0
fi

if [[ -f "$RC" ]] && grep -qF "$LINE" "$RC"; then
  echo "Already in $RC."
else
  printf '%s\n' "$LINE" >> "$RC"
  echo "Added to $RC. Open a new terminal to use it."
fi
