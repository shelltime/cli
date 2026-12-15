#!/usr/bin/env zsh

# Check if shelltime command exists
if ! command -v shelltime &> /dev/null
then
    echo "Warning: shelltime command not found. Please install it to track shell usage."
else
    shelltime gc
fi

# Create a timestamp for the session when the shell starts
SESSION_ID=$(date +%Y%m%d%H%M%S)

# Set by preexec and consumed by the next precmd. Empty means this prompt
# does not follow a command we tracked (shell startup, or enter on a blank
# line). fc -ln -1 would otherwise repeat the previous history entry.
typeset -g _SHELLTIME_LAST_CMD=""

# Fast path: hand the event straight to a running daemon over its socket, from
# the shell itself. Starting `shelltime track` costs a process and the Go
# runtime (several milliseconds) twice per command; writing to the socket from
# zsh costs tens of microseconds. The message is the one `shelltime track` sends
# (daemon.SendTrackEvent). Anything this can't do as track would returns 1, and
# the caller runs `shelltime track`, which then takes its usual path:
#   - zsh without the socket or datetime module
#   - no daemon listening on the default socket (track then stores locally)
#   - a line that mentions the vault and a value: track hides the value first
#   - a control character other than tab, CR or LF in the line
typeset -g _SHELLTIME_SOCKET=/tmp/shelltime.sock
typeset -g _SHELLTIME_FAST=0
if zmodload zsh/net/socket 2>/dev/null && zmodload zsh/datetime 2>/dev/null; then
    _SHELLTIME_FAST=1
fi

# _shelltime_json_string escapes $1 as the body of a JSON string into REPLY.
_shelltime_json_string() {
    emulate -L zsh
    local s=$1
    s=${s//\\/\\\\}
    s=${s//\"/\\\"}
    s=${s//$'\n'/\\n}
    s=${s//$'\r'/\\r}
    s=${s//$'\t'/\\t}
    [[ $s == *[[:cntrl:]]* ]] && return 1
    REPLY=$s
}

# _shelltime_send TYPE CMD [RESULT]
_shelltime_send() {
    emulate -L zsh
    (( _SHELLTIME_FAST )) || return 1
    [[ -S $_SHELLTIME_SOCKET ]] || return 1
    [[ $2 == *vault* && $2 == *value* ]] && return 1
    [[ $SESSION_ID == <-> ]] || return 1
    local REPLY cmd host user ts tz ssh=false fd rc
    # One read of the clock: each expansion of $epochtime reads it again.
    local -a now
    now=($epochtime)
    local nsec=${(l:9::0:)now[2]}
    _shelltime_json_string "$2" || return 1
    cmd=$REPLY
    _shelltime_json_string "$HOST" || return 1
    host=$REPLY
    _shelltime_json_string "$USER" || return 1
    user=$REPLY
    [[ -n $SSH_CONNECTION || -n $SSH_CLIENT || -n $SSH_TTY ]] && ssh=true
    strftime -s ts '%Y-%m-%dT%H:%M:%S' $now[1]
    strftime -s tz '%z' $now[1]
    ts="$ts.$nsec${tz[1,3]}:${tz[4,5]}"
    zsocket $_SHELLTIME_SOCKET 2>/dev/null || return 1
    fd=$REPLY
    print -rn -u $fd -- "{\"type\":\"$1\",\"payload\":{\"command\":{\"shell\":\"zsh\",\"sid\":$SESSION_ID,\"cmd\":\"$cmd\",\"hn\":\"$host\",\"un\":\"$user\",\"t\":\"$ts\",\"result\":${3:-0},\"phase\":0,\"ppid\":$PPID,\"ssh\":$ssh},\"recordingTimeNano\":$now[1]$nsec}}" 2>/dev/null
    rc=$?
    exec {fd}>&-
    return rc
}

# Define the preexec function
preexec() {
    local CMD=$1
    # Check if command starts with exit, logout, or reboot
    if [[ $CMD =~ ^(exit|logout|reboot) ]]; then
        return
    fi

    _SHELLTIME_LAST_CMD=$CMD
    _shelltime_send track_pre "$CMD" && return
    shelltime track -s=zsh -id=$SESSION_ID -cmd="$CMD" -p=pre --ppid=$PPID &> /dev/null
}

# Define the postexec function (in zsh, it's called precmd)
precmd() {
    local LAST_RESULT=$?
    local CMD=$_SHELLTIME_LAST_CMD
    _SHELLTIME_LAST_CMD=""
    if [[ -z $CMD ]]; then
        return
    fi
    # Check if command starts with exit, logout, or reboot
    if [[ $CMD =~ ^(exit|logout|reboot) ]]; then
        return
    fi
    _shelltime_send track_post "$CMD" $LAST_RESULT && return
    shelltime track -s=zsh -id=$SESSION_ID -cmd="$CMD" -p=post -r=$LAST_RESULT --ppid=$PPID &> /dev/null
}
