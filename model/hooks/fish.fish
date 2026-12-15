#!/usr/bin/env fish

# Check if shelltime CLI exists
if not command -v shelltime > /dev/null
    echo "Warning: shelltime CLI not found. Please install it to enable time tracking."
else
    # Detached from the tty: this runs while fish is still probing the terminal
    # (OSC 11 / CPR / DA1) at startup, and must not sit on the input queue.
    shelltime gc < /dev/null
end

# Create a timestamp for the session when the shell starts
set -g SESSION_ID (date +%Y%m%d%H%M%S)

# Capture parent process ID at shell startup (fish doesn't have native $PPID)
set -g FISH_PPID (ps -o ppid= -p %self | string trim)

# Fast path. Running `shelltime track` in the foreground before and after every
# command costs the Go runtime's start (several milliseconds) twice, and fish
# can't write to the daemon's socket itself. So while a daemon socket is there,
# fish_preexec sends nothing, and fish_postexec hands the finished command to one
# `shelltime track -p=both` in the background: it sends the pre and the post, the
# start taken from $CMD_DURATION, and the prompt waits only for the spawn. The job
# is disowned, so fish never reports it, though $last_pid names it. Without a
# socket, track runs as before. track still hides a vault value and falls back to
# the local store without a daemon, as it does for the foreground calls.
set -g __shelltime_socket /tmp/shelltime.sock
# 1 when fish_preexec left the command's pre to fish_postexec
set -g __shelltime_deferred 0

# Define the preexec function
function fish_preexec --on-event fish_preexec
    set -g __shelltime_deferred 0
    if string match -q 'exit*' -- $argv; or string match -q 'logout*' -- $argv; or string match -q 'reboot*' -- $argv
        return
    end

    if test -S $__shelltime_socket
        set -g __shelltime_deferred 1
        return
    end
    shelltime track -s=fish -id=$SESSION_ID -cmd="$argv" -p=pre --ppid=$FISH_PPID < /dev/null > /dev/null 2>&1
end

# Define the postexec function
function fish_postexec --on-event fish_postexec
    set -g LAST_RESULT $status
    set -l duration $CMD_DURATION
    set -l deferred $__shelltime_deferred
    set -g __shelltime_deferred 0
    if string match -q 'exit*' -- $argv; or string match -q 'logout*' -- $argv; or string match -q 'reboot*' -- $argv
        return
    end
    # This event is triggered before each prompt, which is after each command
    if test "$deferred" = 1
        string match -qr '^[0-9]+$' -- $duration; or set duration 0
        command shelltime track -s=fish -id=$SESSION_ID -cmd="$argv" -p=both -r=$LAST_RESULT --ppid=$FISH_PPID --duration="$duration"ms < /dev/null > /dev/null 2>&1 &
        disown $last_pid 2>/dev/null
        return
    end
    shelltime track -s=fish -id=$SESSION_ID -cmd="$argv" -p=post -r=$LAST_RESULT --ppid=$FISH_PPID < /dev/null > /dev/null 2>&1
end
