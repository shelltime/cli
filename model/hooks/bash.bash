#!/bin/bash

# Source bash-preexec.sh if it exists
if [ -f "bash-preexec.sh" ]; then
    source "bash-preexec.sh"
else
    # Attempt to find bash-preexec.sh in the same directory as this script
    _SHELLTIME_HOOK_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
    if [ -f "$_SHELLTIME_HOOK_DIR/bash-preexec.sh" ]; then
        source "$_SHELLTIME_HOOK_DIR/bash-preexec.sh"
    else
        echo "Warning: bash-preexec.sh not found. Pre-execution hooks will not work."
        return 1
    fi
fi

# Check if shelltime CLI exists
if ! command -v shelltime &> /dev/null
then
    echo "Warning: shelltime CLI not found. Please install it to enable time tracking."
else
    shelltime gc
fi

# Create a timestamp for the session when the shell starts
SESSION_ID=$(date +%Y%m%d%H%M%S)
LAST_COMMAND=""

# Fast path. Running `shelltime track` in the foreground before and after every
# command costs the Go runtime's start (several milliseconds) twice, and bash
# can't write to the daemon's socket itself. So while a daemon socket is there,
# preexec only notes when the command started, and precmd hands the finished
# command to one `shelltime track -p=both` in the background: it sends the pre
# and the post, with the times bash took, and the prompt waits only for the fork.
# It runs inside ( ... ), so it is no job of this shell and leaves $! alone.
# Without $EPOCHREALTIME (bash before 5.0) or a socket, track runs as before.
# track still hides a vault value and falls back to the local store without a
# daemon, as it does for the foreground calls.
_SHELLTIME_SOCKET=/tmp/shelltime.sock
# Microseconds when the command started, set when preexec left its pre to precmd
_SHELLTIME_START=""

# Function to be executed before each command
preexec_invoke_cmd() {
    local CMD="$1"
    LAST_COMMAND="$CMD"
    # Check if command starts with exit, logout, or reboot
    if [[ "$CMD" =~ ^(exit|logout|reboot) ]]; then
        return
    fi

    # Avoid tracking shelltime commands themselves to prevent loops
    if [[ "$CMD" =~ ^shelltime ]]; then
        return
    fi

    _SHELLTIME_START=${EPOCHREALTIME:-}
    _SHELLTIME_START=${_SHELLTIME_START/[.,]/}
    if [[ -n "$_SHELLTIME_START" && "$_SHELLTIME_START" != *[!0-9]* && -S "$_SHELLTIME_SOCKET" ]]; then
        return
    fi
    _SHELLTIME_START=""
    shelltime track -s=bash -id=$SESSION_ID -cmd="$CMD" -p=pre --ppid=$PPID &> /dev/null
}

# Function to be executed after each command (before prompt)
precmd_invoke_cmd() {
    local LAST_RESULT=$?
    # BASH_COMMAND in precmd is the *previous* command
    local CMD="$LAST_COMMAND"
    local START="$_SHELLTIME_START"
    # Consume it. precmd also runs for an empty prompt (the user pressed
    # enter), and leaving LAST_COMMAND set would record the same command again.
    LAST_COMMAND=""
    _SHELLTIME_START=""
    # Check if command starts with exit, logout, or reboot
    if [[ "$CMD" =~ ^(exit|logout|reboot) ]]; then
        return
    fi

    # Avoid tracking shelltime commands themselves to prevent loops
    if [[ "$CMD" =~ ^shelltime ]]; then
        return
    fi

    # Ensure CMD is not empty or the precmd_invoke_cmd itself
    if [ -z "$CMD" ] || [ "$CMD" == "precmd_invoke_cmd" ]; then
        return
    fi

    if [[ -n "$START" ]]; then
        local END=${EPOCHREALTIME:-}
        END=${END/[.,]/}
        ( shelltime track -s=bash -id=$SESSION_ID -cmd="$CMD" -p=both -r=$LAST_RESULT --ppid=$PPID --end-us=$END --duration=$((END - START))us < /dev/null &> /dev/null & )
        return
    fi
    shelltime track -s=bash -id=$SESSION_ID -cmd="$CMD" -p=post -r=$LAST_RESULT --ppid=$PPID &> /dev/null
}

# Succeeds when the function name in $1 is one of the other arguments.
_shelltime_has_hook() {
    local fn="$1" hook
    shift
    for hook in "$@"; do
        if [ "$hook" == "$fn" ]; then
            return 0
        fi
    done
    return 1
}

# Set the functions for bash-preexec, once. Sourcing this file again (as
# `source ~/.bashrc` does) would otherwise register them twice and every
# command would be tracked twice.
if ! _shelltime_has_hook preexec_invoke_cmd "${preexec_functions[@]:-}"; then
    preexec_functions+=(preexec_invoke_cmd)
fi
if ! _shelltime_has_hook precmd_invoke_cmd "${precmd_functions[@]:-}"; then
    precmd_functions+=(precmd_invoke_cmd)
fi
unset -f _shelltime_has_hook
