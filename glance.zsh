# Glance: Git and Node status in the prompt, plus history suggestions and search.
# Source this from ~/.zshrc. Needs zsh 5.9 (the macOS default). No other dependencies.

[[ -o interactive ]] || return 0
autoload -Uz is-at-least add-zsh-hook add-zle-hook-widget
is-at-least 5.9 || { print -u2 "glance: needs zsh 5.9 or newer"; return 1 }
(( ${+_glance_loaded} )) && return 0
typeset -g _glance_loaded=1
typeset -g _glance_home=${${(%):-%x}:A:h}

: ${GLANCE_LOG:=${XDG_DATA_HOME:-$HOME/.local/share}/glance/history}
: ${GLANCE_MAX:=10000}   # commands kept

typeset -ga _glance_lines            # raw log, oldest first: time <tab> folder <tab> command
typeset -gaU _glance_cmds _glance_here # newest first: every command / those run in this folder
typeset -gA _glance_where            # command -> folder it last ran in
typeset -g _glance_pending= _glance_pending_dir= _glance_root= _glance_fd= _glance_picking= _glance_size=

# ---------------------------------------------------------------- history log

HISTFILE=${HISTFILE:-$HOME/.zsh_history}
(( HISTSIZE < 50000 )) && HISTSIZE=50000
(( SAVEHIST < 50000 )) && SAVEHIST=50000
setopt share_history hist_ignore_dups hist_ignore_space

_glance_escape() { # tabs and newlines would break the log format
  REPLY=${1//\\/\\\\}; REPLY=${REPLY//$'\n'/\\n}; REPLY=${REPLY//$'\t'/\\t}
}

_glance_load() {
  emulate -L zsh
  zmodload -F zsh/stat b:zstat
  local -a size
  zstat -A size +size -- $GLANCE_LOG 2>/dev/null
  [[ -n $_glance_size && $size[1] == $_glance_size ]] && return
  _glance_size=${size[1]:-0}

  _glance_lines=()
  [[ -s $GLANCE_LOG ]] && _glance_lines=("${(@f)$(<$GLANCE_LOG)}")
  if (( $#_glance_lines > GLANCE_MAX * 2 )); then
    _glance_lines=("${(@)_glance_lines[-GLANCE_MAX,-1]}")
    (umask 077; print -rl -- "${(@)_glance_lines}" >$GLANCE_LOG.$$ && mv -f $GLANCE_LOG.$$ $GLANCE_LOG)
    _glance_size=
  fi

  local t=$'\t'
  local -a rest cmds dirs
  _glance_where=()
  if (( $#_glance_lines )); then
    rest=("${(@)_glance_lines#*$t}")
    dirs=("${(@g::)${(@)rest%%$t*}}")
    cmds=("${(@g::)${(@)rest#*$t}}")
    _glance_where=("${(@)cmds:^dirs}")
  fi
  # Older zsh history still counts, just without a folder.
  _glance_cmds=("${(@Oa)cmds}" "${(@)history}")
  _glance_index_here
}

_glance_index_here() {
  emulate -L zsh
  setopt extended_glob
  local t=$'\t' REPLY
  _glance_escape "$PWD"
  # Expanded values match literally here, so they must not be escaped as patterns.
  local -a mine=("${(@M)_glance_lines:#[0-9]##$t${REPLY}$t*}")
  _glance_here=()
  (( $#mine )) && _glance_here=("${(@Oa)${(@g::)${(@)${(@)mine#*$t}#*$t}}}")
}

_glance_preexec() {
  _glance_pending=$1 _glance_pending_dir=$PWD
}

_glance_record() { # $1: exit status
  emulate -L zsh
  setopt extended_glob
  local cmd=${_glance_pending%%[[:space:]]##} dir=$_glance_pending_dir REPLY
  _glance_pending=
  # A leading space keeps a command out of history; 127 is usually a typo.
  [[ -z $cmd || $cmd == [[:space:]]* || $1 == 127 ]] && return
  zmodload zsh/datetime
  local line=$EPOCHSECONDS
  _glance_escape "$dir"; line+=$'\t'$REPLY
  _glance_escape "$cmd"; line+=$'\t'$REPLY
  if [[ ! -e $GLANCE_LOG ]]; then
    (umask 077; mkdir -p -- ${GLANCE_LOG:h} && : >>$GLANCE_LOG) 2>/dev/null
  fi
  print -r -- "$line" 2>/dev/null >>$GLANCE_LOG
  _glance_lines+=("$line")
  _glance_cmds=("$cmd" "${(@)_glance_cmds}")
  _glance_where[$cmd]=$dir
  [[ $dir == $PWD ]] && _glance_here=("$cmd" "${(@)_glance_here}")
}

# --------------------------------------------------------------------- prompt
# Values go through psvar, never into PROMPT itself, so a hostile branch name can't run code.
# 1 branch, 2 changed files, 3 ahead/behind, 4 Node version, 5 Node problem

PROMPT=$'\n''%F{blue}%~%f%(1V.  %F{magenta}%1v%f.)%(2V. %F{yellow}●%2v%f.)%(3V. %F{cyan}%3v%f.)%(4V.  %F{green}%4v%f.)%(5V.  %F{red}%5v%f.)'$'\n''%(?.%F{green}.%F{red})❯%f '

_glance_up() { # nearest parent holding any of the named files -> REPLY
  local dir=$PWD name
  while true; do
    for name; do [[ -e $dir/$name ]] && { REPLY=$dir/$name; return 0 } done
    [[ $dir == / || -z $dir ]] && return 1
    dir=${dir:h}
  done
}

_glance_job() { # runs in the background; prints one NUL-terminated record per value
  emulate -L zsh
  setopt extended_glob
  local root=$1 is_node=$2 want=$3 want_file=$4
  local branch= dirty= sync= node= problem= line oid
  if [[ -n $root ]]; then
    local -a out=("${(@f)$(GIT_OPTIONAL_LOCKS=0 command git -c core.fsmonitor=false status --porcelain=v2 --branch 2>/dev/null)}")
    dirty=${#${(@)out:#(\#*|)}}
    [[ $dirty == 0 ]] && dirty=
    for line in "${(@M)out:#\#*}"; do
      case $line in
        '# branch.oid '*) oid=${line##* } ;;
        '# branch.head '*) branch=${line#\# branch.head } ;;
        '# branch.ab '*)
          local ahead=${${line#*+}%% *} behind=${line##*-}
          (( ahead )) && sync+="↑$ahead"
          (( behind )) && sync+="↓$behind" ;;
      esac
    done
    [[ $branch == '(detached)' ]] && branch="@${oid[1,7]}"
  fi
  if [[ -n $is_node ]]; then
    local have=${"$(command node --version 2>/dev/null)"#v}
    local need=${want#v}
    if [[ -z $have ]]; then
      problem="node not found${want:+, $want_file wants $want}"
    elif [[ $need == [0-9]##(.[0-9]##)# && $have != $need(|.*) ]]; then
      problem="node $have, $want_file wants $want"
    else
      node="node $have"
    fi
  fi
  print -rN -- "$branch" "$dirty" "$sync" "$node" "$problem"
}

_glance_done() { # $1: file descriptor with the job's result
  local fd=$1 value
  local -a values
  while IFS= read -r -d '' -u $fd value; do values+=("$value"); done
  zle -F $fd
  exec {fd}<&-
  _glance_fd=
  (( $#values == 5 )) || return
  [[ "${(pj:\0:)values}" == "${(pj:\0:)psvar[1,5]}" ]] && return
  psvar[1,5]=("${(@)values}")
  [[ -z $_glance_picking ]] && zle && zle .reset-prompt
}

_glance_prompt() {
  emulate -L zsh
  setopt extended_glob
  local REPLY root= is_node= want= want_file= head=
  if [[ -n $_glance_fd ]]; then
    zle -F $_glance_fd 2>/dev/null
    exec {_glance_fd}<&-
    _glance_fd=
  fi

  _glance_up .git && root=$REPLY
  if [[ $root != $_glance_root ]]; then # keep old values only within one repository
    _glance_root=$root
    psvar[1,5]=('' '' '' '' '')
  fi
  if [[ -n $root ]]; then # the branch is cheap to read, so show it at once
    local gitdir=$root
    [[ -f $root ]] && gitdir=${"$(<$root)"#gitdir: }
    [[ $gitdir == /* ]] || gitdir=${root:h}/$gitdir
    [[ -r $gitdir/HEAD ]] && head=$(<$gitdir/HEAD)
    case $head in
      'ref: refs/heads/.invalid') ;;
      'ref: refs/heads/'*) psvar[1]=${head#ref: refs/heads/} ;;
      ?*) psvar[1]="@${head[1,7]}" ;;
    esac
  fi

  if _glance_up .nvmrc .node-version; then
    is_node=1 want_file=${REPLY:t}
    IFS= read -r want <$REPLY 2>/dev/null
    want=${want//[^A-Za-z0-9.\/*_-]/}
  elif _glance_up package.json; then
    is_node=1
  else
    psvar[4]= psvar[5]=
  fi

  [[ -n $root || -n $is_node ]] || return 0
  exec {_glance_fd}< <(_glance_job "$root" "$is_node" "$want" "$want_file" 2>/dev/null)
  zle -F $_glance_fd _glance_done
}

_glance_precmd() {
  local code=$?
  _glance_record $code
  [[ -z $_glance_size ]] && _glance_load
  _glance_prompt
}

# ---------------------------------------------------------------- suggestions

_glance_clear() {
  POSTDISPLAY=
  region_highlight=("${(@)region_highlight:#*memo=glance*}")
}

_glance_suggest() {
  [[ -n $_glance_picking ]] && return
  _glance_clear
  (( PENDING || KEYS_QUEUED_COUNT )) && return
  [[ -n $BUFFER && $CURSOR == $#BUFFER && $CONTEXT == start ]] || return 0
  local pattern="${(b)BUFFER}?*"
  local hit=$_glance_here[(r)$pattern]
  [[ -n $hit ]] || hit=$_glance_cmds[(r)$pattern]
  [[ -n $hit ]] || return 0
  POSTDISPLAY=${hit[$#BUFFER+1,-1]}
  region_highlight+=("$#BUFFER $(( $#BUFFER + $#POSTDISPLAY )) fg=244 memo=glance")
}

_glance_accept() { # whole suggestion, or the key's usual action
  if [[ -n $POSTDISPLAY && $CURSOR == $#BUFFER ]]; then
    BUFFER+=$POSTDISPLAY
    CURSOR=$#BUFFER
    _glance_clear
  elif [[ $WIDGET == glance-accept-end ]]; then
    zle .end-of-line
  else
    zle .forward-char
  fi
}

_glance_accept_word() {
  if [[ -n $POSTDISPLAY && $CURSOR == $#BUFFER ]]; then
    emulate -L zsh
    setopt extended_glob
    local rest=${POSTDISPLAY##[[:space:]]#[^[:space:]]##}
    BUFFER+=${POSTDISPLAY[1,$#POSTDISPLAY-$#rest]}
    CURSOR=$#BUFFER
    _glance_clear
  else
    zle .forward-word
  fi
}

# --------------------------------------------------------------------- search

_glance_search() {
  emulate -L zsh
  setopt extended_glob
  _glance_load
  local original=$BUFFER query=$BUFFER chosen= key more here= shown= word text dir
  local -i pick=1 first=1 rows i cmdw dirw start redo=1
  local -a found
  _glance_picking=1
  _glance_clear
  {
    while true; do
      if (( redo )); then # every word must appear, in any order
        if [[ -n $here ]]; then found=("${(@)_glance_here}"); else found=("${(@)_glance_cmds}"); fi
        for word in ${=query}; do found=("${(@M)found:#(#i)*${word}*}"); done
        pick=1 first=1 redo=0
      fi
      rows=$(( LINES - 6 < 10 ? LINES - 6 : 10 ))
      (( rows < 1 )) && rows=1
      (( pick > $#found )) && pick=$#found
      (( pick < 1 )) && pick=1
      (( pick < first )) && first=$pick
      (( pick >= first + rows )) && first=$(( pick - rows + 1 ))

      BUFFER=$query CURSOR=$#query
      region_highlight=()
      shown=$'\n'"  $#found found${here:+ in this folder}  ↑↓ move  ⏎ use  ⌃F ${${here:+all folders}:-this folder}  esc cancel"
      shown=${shown[1,COLUMNS-1]}
      region_highlight+=("$#query $(( $#query + $#shown )) fg=244 memo=glance")
      dirw=$(( COLUMNS / 4 )) cmdw=$(( COLUMNS - COLUMNS / 4 - 5 ))
      for (( i = first; i < first + rows && i <= $#found; i++ )); do
        text=${(V)${found[i]//$'\n'/ ⏎ }}
        dir=${(V)${_glance_where[${found[i]}]/#$HOME/\~}}
        (( ${(m)#dir} > dirw )) && dir="…${dir[-dirw+1,-1]}"
        shown+=$'\n'
        start=$(( $#query + $#shown ))
        shown+="${${(M)i:#$pick}:+❯ }${${i:#$pick}:+  }${(mr:$cmdw:)text} "
        (( i == pick )) && region_highlight+=("$start $(( $#query + $#shown )) bold memo=glance")
        start=$(( $#query + $#shown ))
        shown+=$dir
        region_highlight+=("$start $(( $#query + $#shown )) fg=blue memo=glance")
      done
      POSTDISPLAY=$shown
      zle -R

      read -rk key || break
      if [[ $key == $'\e' ]]; then
        while read -rk -t 0.05 more; do
          key+=$more
          [[ $key == $'\e'[\[O]*[A-Za-z~] ]] && break
        done
      fi
      case $key in
        $'\e[A'|$'\eOA'|$'\x10') (( pick-- )) ;;
        $'\e[B'|$'\eOB'|$'\x0e'|$'\x12') (( pick++ )) ;;
        $'\r'|$'\n'|$'\t') chosen=${found[pick]}; break ;;
        $'\e'|$'\x07') break ;;
        $'\x06') if [[ -n $here ]]; then here=; else here=1; fi; redo=1 ;;
        $'\x7f'|$'\b') query=${query[1,-2]}; redo=1 ;;
        $'\x15') query=; redo=1 ;;
        $'\x17') query=${query%%[^[:space:]]##[[:space:]]#}; redo=1 ;;
        [[:print:]]) query+=$key; redo=1 ;;
      esac
    done
  } always {
    _glance_picking=
    region_highlight=()
    POSTDISPLAY=
    BUFFER=${chosen:-$original}
    CURSOR=$#BUFFER
    zle .reset-prompt
  }
}

# ------------------------------------------------------------------ dashboard

glance() { # opens the dashboard, then goes to the folder and offers the command you picked
  emulate -L zsh
  local bin=$_glance_home/bin/glance out dir cmd
  [[ -x $bin ]] || { print -u2 "glance: the dashboard isn't built yet. Run $_glance_home/build.sh"; return 1 }
  out=$(mktemp -t glance) || return
  {
    $bin -log "$GLANCE_LOG" -result "$out" || return
    [[ -s $out ]] || return 0
    { IFS= read -r -d '' dir; IFS= read -r -d '' cmd } <$out
    [[ -z $dir || $dir == $PWD ]] || cd -- "$dir" || return
    [[ -z $cmd ]] || print -rz -- "$cmd"
  } always {
    rm -f -- "$out"
  }
}

# ---------------------------------------------------------------------- setup

zle -N glance-accept _glance_accept
zle -N glance-accept-end _glance_accept
zle -N glance-accept-word _glance_accept_word
zle -N glance-search _glance_search
() {
  local map
  for map in emacs viins; do
    bindkey -M $map '^[[C' glance-accept '^[OC' glance-accept       # →
    bindkey -M $map '^E' glance-accept-end '^[[F' glance-accept-end # ⌃E, End
    bindkey -M $map '^[f' glance-accept-word '^[[1;3C' glance-accept-word # ⌥→
    bindkey -M $map '^R' glance-search
  done
}
add-zle-hook-widget line-pre-redraw _glance_suggest
add-zle-hook-widget line-finish _glance_clear
add-zsh-hook preexec _glance_preexec
add-zsh-hook chpwd _glance_index_here
# First, so it sees the command's exit status before other hooks run.
precmd_functions=(_glance_precmd "${(@)precmd_functions:#_glance_precmd}")
