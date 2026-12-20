#!/usr/bin/env bash
# Restarts Voice Board from this folder: stops the running server, then starts
# the soundboard binary next to this script in the background, detached from
# the shell so it keeps running after you log out.
#
#   unzip -o soundboard.zip && ./deploy.sh
#
# Settings come from ./soundboard.env (same format as soundboard.env.example),
# which must set SOUNDBOARD_PASSWORD. Output goes to ./soundboard.log and the
# process id to ./soundboard.pid.
set -euo pipefail

cd "$(dirname "$0")"
APP=soundboard
PIDFILE=$APP.pid
LOG=$APP.log

if [[ ! -f $APP.env ]]; then
	echo "No $APP.env here. First time? Run:"
	echo "  cp $APP.env.example $APP.env && chmod 600 $APP.env"
	echo "then set SOUNDBOARD_PASSWORD in $APP.env and run ./deploy.sh again."
	exit 1
fi
set -a
# shellcheck disable=SC1090
. "./$APP.env"
set +a
if [[ -z ${SOUNDBOARD_PASSWORD:-} || $SOUNDBOARD_PASSWORD == change-me* ]]; then
	echo "Set SOUNDBOARD_PASSWORD in $(pwd)/$APP.env before starting; the board would be open to anyone."
	exit 1
fi

running_pids() {
	if [[ -f $PIDFILE ]] && kill -0 "$(cat "$PIDFILE")" 2>/dev/null; then
		cat "$PIDFILE"
	else
		pgrep -x "$APP" || true
	fi
}

pids=$(running_pids)
if [[ -n $pids ]]; then
	echo "Stopping $APP (pid $(echo $pids))"
	kill $pids 2>/dev/null || true
	for _ in $(seq 20); do
		pids=$(running_pids)
		[[ -z $pids ]] && break
		sleep 0.5
	done
	if [[ -n $pids ]]; then
		echo "Still running after 10s; forcing it to stop"
		kill -9 $pids 2>/dev/null || true
	fi
fi
rm -f "$PIDFILE"

chmod +x "./$APP"
nohup "./$APP" >>"$LOG" 2>&1 </dev/null &
pid=$!
disown "$pid"
echo "$pid" >"$PIDFILE"

sleep 1
if ! kill -0 "$pid" 2>/dev/null; then
	echo "$APP exited right after starting. Last lines of $LOG:"
	tail -n 20 "$LOG"
	rm -f "$PIDFILE"
	exit 1
fi
echo "Started $APP (pid $pid) on ${SOUNDBOARD_ADDR:-localhost:8080}; logging to $(pwd)/$LOG"
