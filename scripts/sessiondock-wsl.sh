#!/usr/bin/env bash
# SessionDock launcher for WSL (WSLg).
# Usage: ~/sessiondock [any extra args passed to the binary]
set -u

DIR="$(cd "$(dirname "$0")" && pwd)"
BIN="$DIR/sessiondock-linux-amd64"
if [ ! -x "$BIN" ] && [ -x "$DIR/../bin/sessiondock-linux-amd64" ]; then
  BIN="$DIR/../bin/sessiondock-linux-amd64"
fi
LOG_DIR="$HOME/.cache/sessiondock"
LOG="$LOG_DIR/sessiondock.log"

if [ ! -x "$BIN" ]; then
  echo "找不到可执行文件: $BIN" >&2
  echo "请先复制 bin/sessiondock-linux-amd64 到 $DIR" >&2
  exit 1
fi

mkdir -p "$LOG_DIR"

# Drop stale instances so an old/duplicate window can't interfere.
pkill -f "[s]essiondock-linux-amd64" 2>/dev/null || true
sleep 0.5

# Safe WebKitGTK/Mesa settings for WSLg (software rendering + no DMA-BUF).
export WEBKIT_DISABLE_DMABUF_RENDERER=1
export LIBGL_ALWAYS_SOFTWARE=1
export WEBKIT_DISABLE_COMPOSITING_MODE=1
# ~/.bashrc often exports GALLIUM_DRIVER=d3d12 for WSLg; that aborts with
# EGL_NOT_INITIALIZED when the user cannot open /dev/dri/card0. Force llvmpipe.
export GALLIUM_DRIVER=llvmpipe

cd "$HOME" || exit 1
setsid nohup "$BIN" "$@" > "$LOG" 2>&1 < /dev/null &
PID=$!

sleep 1.5
if kill -0 "$PID" 2>/dev/null; then
  echo "SessionDock 已启动 (PID $PID)，日志: $LOG"
else
  echo "SessionDock 启动失败，日志最后 20 行:" >&2
  tail -20 "$LOG" >&2
  exit 1
fi
