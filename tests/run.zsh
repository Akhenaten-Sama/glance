#!/bin/zsh -f
# Drives real interactive shells in throwaway home folders.
# Usage: tests/run.zsh [prompt|git|history|search|dashboard|speed]   (no argument: all of them)
if (( ! $# )); then
  out=$(mktemp -d); pids=(); groups_=(prompt git history search dashboard); integer bad=0
  for g in $groups_; do
    $0 $g >$out/$g 2>&1 &
    pids+=($!)
  done
  for i in {1..$#groups_}; do wait $pids[i] || (( bad++ )); cat $out/$groups_[i]; done
  $0 speed || (( bad++ )) # alone, so the timings mean something
  rm -rf -- $out
  (( bad )) && { print "\nFAILED"; exit 1 }
  print "\nall passed"; exit 0
fi
group=$1
zmodload zsh/zpty zsh/datetime zsh/zselect
setopt extended_glob
repo=${0:A:h:h}
tmp=$(mktemp -d) && tmp=${tmp:A}
trap 'rm -rf -- $tmp' EXIT
integer fails=0
export HOME=$tmp/home ZDOTDIR= TERM=xterm-256color LANG=en_US.UTF-8
export GIT_CONFIG_NOSYSTEM=1 GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t@t GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t@t
unset ZDOTDIR XDG_DATA_HOME HISTFILE
mkdir -p $HOME $tmp/bin $tmp/out
print -r -- "source ${(q)repo}/glance.zsh" >$HOME/.zshrc
path=($tmp/bin $path)
log=$HOME/.local/share/glance/history
fake_node() { print -r -- $'#!/bin/sh\necho v'$1 >$tmp/bin/node; chmod +x $tmp/bin/node }

pause() { zselect -t ${1:-30} }
screen=
drain() { local c; while zpty -rt sh c; do screen+=$c; done }
open_shell() { screen=; zpty -b sh "stty rows 24 cols 100; cd ${(q)1}; exec /bin/zsh -i"; settle 60 }
settle() { local i; for i in {1..${1:-30}}; do pause 1; drain; done }
send() { screen=; zpty -wn sh "$1"; settle ${2:-30} }
close_shell() { zpty -d sh }
plain() { print -r -- ${${screen//$'\e'\[[0-9;?]#[A-Za-z]/}//$'\r'/} }
check() { # name, then a test expression result in $?
  if (( $? == 0 )); then print "ok    $1"; else print "FAIL  $1"; (( fails++ )); print -r -- "      ${(V)$(plain)}"; fi
}

proj=$tmp/proj; mkdir -p $proj/sub
git -C $proj init -q -b main; print a >$proj/a; git -C $proj add a; git -C $proj commit -qm a
print b >$proj/b; print c >$proj/a
print v22 >$proj/.nvmrc; fake_node 22.11.0
mkdir -p $tmp/one $tmp/two

case $group in
prompt)
open_shell $proj/sub
[[ $(plain) == *main*●3* ]]; check "branch and changed file count"
[[ $(plain) == *'node 22.11.0'* ]]; check "node version matching .nvmrc"
fake_node 20.1.0; send $'\r' 50
[[ $(plain) == *'node 20.1.0, .nvmrc wants v22'* ]]; check "node version mismatch"
print 2 >$proj/.nvmrc; send $'\r' 50
[[ $(plain) == *'wants 2'* ]]; check "2 does not match 20"
send $'cd /\r' 50
[[ $(plain) != *(main|node)* ]]; check "nothing extra outside projects"
close_shell
;;

git)
git clone -q $proj $tmp/clone; git -C $tmp/clone commit -q --allow-empty -m x
open_shell $tmp/clone; [[ $(plain) == *main*↑1* ]]; check "ahead of upstream"; close_shell
git -C $tmp/clone checkout -q --detach; open_shell $tmp/clone
[[ $(plain) == *@[0-9a-f](#c7)* ]]; check "detached HEAD"; close_shell
git -C $proj worktree add -q $tmp/tree -b feature; open_shell $tmp/tree
[[ $(plain) == *feature* ]]; check "worktree branch"; close_shell

evil='$(touch${IFS}'$tmp'/out/pwned)%F{red}'
git init -q -b main $tmp/evil; git -C $tmp/evil symbolic-ref HEAD "refs/heads/$evil"
print 'setopt prompt_subst' >>$HOME/.zshrc
open_shell $tmp/evil; [[ $screen == *'touch${IFS}'* && ! -e $tmp/out/pwned ]]; check "branch name is never executed"; close_shell

;;

history)
open_shell $tmp/one
send $'echo apple >'$tmp$'/out/r\r'
send $' echo secret\r'
send $'nosuchcmd123\r'
send $'printf "%s\\\\n" \'x\x16\ty\' >'$tmp$'/out/tab\r'
[[ $(<$log) == *apple* && $(<$log) != *(secret|nosuchcmd)* ]]; check "records commands, not secrets or typos"
[[ $(stat -f %Lp $log) == 600 ]]; check "log is private"

# --- suggestions
rm -f $tmp/out/r; send 'echo ap'; [[ $(plain) == *ple* ]]; check "suggestion shown"
send $'\e[C\r'; [[ $(<$tmp/out/r) == apple ]]; check "right arrow accepts"
rm -f $tmp/out/r; send $'echo ap\r'; [[ ! -e $tmp/out/r ]]; check "enter runs only what was typed"
send $'print zed1 >'$tmp$'/out/z\r'; send $'cd ../two\r'
send $'print zed2 >'$tmp$'/out/z\r'; send $'echo apricot >'$tmp$'/out/r\r'; send $'cd ../one\r'
rm -f $tmp/out/z; send 'print zed'; send $'\e[C\r'
[[ $(<$tmp/out/z) == zed1 ]]; check "prefers commands from this folder"
send 'echo ap'; send $'\ef >'$tmp$'/out/w\r'; [[ -s $tmp/out/w ]]; check "option-right accepts one word"

close_shell
open_shell $tmp/one; rm -f $tmp/out/tab; send 'printf'; send $'\e[C\r'
[[ $(<$tmp/out/tab) == $'x\ty' ]]; check "special characters survive a restart"
odd="$tmp/odd [dir] (1) *"; mkdir -p $odd $odd/sub
send "cd ${(q)odd}"$'\r'; send $'print "[a]* (b) $HOME" >'$tmp$'/out/odd\r'
send $'cd sub\r'; send $'print "[a]* other"\r'; send $'cd ..\r'
rm -f $tmp/out/odd; send 'print "[a]* '; send $'\e[C\r'
[[ $(<$tmp/out/odd) == "[a]* (b) $HOME" ]]; check "special characters in commands and folder names"
close_shell ;;

search)
open_shell $tmp/one
send $'print zed1 >'$tmp$'/out/z\r'; send $'cd ../two\r'
send $'print zed2 >'$tmp$'/out/z\r'; send $'echo apricot >'$tmp$'/out/r\r'; send $'cd ../one\r'
rm -f $tmp/out/r; send $'\x12'; [[ $(plain) == *found* ]]; check "search opens"; send 'APRI echo'
send $'\r'; [[ ! -e $tmp/out/r ]]; check "choosing does not run it"
send $'\r'; [[ $(<$tmp/out/r) == apricot ]]; check "any word order and case"
rm -f $tmp/out/z; send $'\x12'; send 'zed >'; send $'\x06'; send $'\r'; send $'\r'
[[ $(<$tmp/out/z) == zed1 ]]; check "limit to this folder"
rm -f $tmp/out/z; send $'\x12'; send zed2; send $'\x06'; send $'\r'; send $'\r'
[[ ! -e $tmp/out/z ]]; check "other folders are left out"
rm -f $tmp/out/star; send $'print "a*[b]?" >'$tmp$'/out/star\r'; rm -f $tmp/out/star
send $'\x12'; send '*[b]? >'; send $'\r'; send $'\r'
[[ $(<$tmp/out/star) == 'a*[b]?' ]]; check "searching for special characters"
send $'echo kept >'$tmp'/out/k'; send $'\x12'; send $'\e'; send $'\r'
[[ $(<$tmp/out/k) == kept ]]; check "esc restores the line"
send $'for i in 1 2\rdo echo $i >>'$tmp$'/out/loop\rdone\r'; rm -f $tmp/out/loop
send $'\x12'; send 'loop for'; send $'\r'; send $'\r'
[[ $(<$tmp/out/loop) == $'1\n2' ]]; check "multi-line commands survive"
close_shell ;;

dashboard)
if [[ ! -x $repo/bin/glance ]]; then print "FAIL  dashboard isn't built: run build.sh"; exit 1; fi
export GLANCE_ROOTS=$tmp
mkdir -p "$tmp/other proj"; git -C "$tmp/other proj" init -q -b main
open_shell $proj
send $'echo $PWD "a  b" >'$tmp$'/out/d\r'; send $'cd /\r'; rm -f $tmp/out/d
send $'glance\r' 80; [[ $screen == *Projects*History* ]]; check "dashboard opens"
send '/proj' 20; send $'\r' 20; send $'\t\t' 20; send '/a b' 20; send $'\r' 20; send $'\r' 50
[[ ! -e $tmp/out/d ]]; check "a chosen command waits on the prompt"
send $'\r'; [[ $(<$tmp/out/d) == "$proj a  b" ]]; check "and runs in its project's folder"
send $'glance\r' 80; send '/other' 20; send $'\r' 20; send $'\r' 50; send $'pwd >'$tmp$'/out/p\r'
[[ $(<$tmp/out/p) == "$tmp/other proj" ]]; check "go to a project"
send $'glance\r' 80; send q 50; send $'pwd >'$tmp$'/out/p\r'
[[ $(<$tmp/out/p) == "$tmp/other proj" ]]; check "quitting changes nothing"
close_shell ;;

speed)
mkdir -p ${log:h}
for i in {1..10000}; do print -r -- "170000$i"$'\t'"/p$((i % 50))"$'\t'"command number $i --flag"; done >$log
print -r -- '
_glance_load; t=$EPOCHREALTIME; _glance_size=; _glance_load; a=$(( (EPOCHREALTIME-t)*1000 ))
t=$EPOCHREALTIME; for i in {1..20}; do x=$_glance_cmds[(r)zzz?*]; done; b=$(( (EPOCHREALTIME-t)*50 ))
t=$EPOCHREALTIME; for i in {1..20}; do _glance_prompt; done; c=$(( (EPOCHREALTIME-t)*50 ))
print -r -- "$a $b $c" >$SPEED; exit' >$tmp/speed.zsh
export SPEED=$tmp/out/speed
open_shell $proj; send "zmodload zsh/datetime; source $tmp/speed.zsh"$'\r' 150; close_shell
read a b c <$SPEED
printf 'speed: load 10k commands %.1f ms, suggestion (worst case) %.2f ms, prompt %.2f ms\n' $a $b $c
(( a > 0 && a < 150 && b < 10 && c < 25 )); check "fast enough with 10,000 commands" ;;
*) print -u2 "unknown group: $group"; exit 2 ;;
esac

(( fails == 0 ))
