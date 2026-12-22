#!/bin/sh
# Sync embedded TypeScript runtime artifacts from the canonical krewire/ts repository.
# Usage: sh ./sync.sh   (override source with KREWIRE_TS_DIR=/path/to/ts/ui)
set -eu

SCRIPT_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
SRC_DIR="${KREWIRE_TS_DIR:-$SCRIPT_DIR/../../../ts/ui}"
DST_DIR="$SCRIPT_DIR/embedded"

if [ ! -d "$SRC_DIR/browser/behaviors" ] || [ ! -d "$SRC_DIR/src/effects" ]; then
  echo "sync.sh: canonical krewire/ts source not found at $SRC_DIR" >&2
  exit 1
fi

rm -rf "$DST_DIR/behaviors" "$DST_DIR/reactive" "$DST_DIR/effects"
mkdir -p "$DST_DIR/behaviors" "$DST_DIR/reactive" "$DST_DIR/effects"

cp -R "$SRC_DIR/browser/behaviors/"* "$DST_DIR/behaviors/"
cp -R "$SRC_DIR/browser/reactive/"* "$DST_DIR/reactive/"
cp -R "$SRC_DIR/src/effects/"* "$DST_DIR/effects/"
cp "$SRC_DIR/src/effects.ts" "$DST_DIR/effects.ts"
cp "$SRC_DIR/src/runtime.ts" "$DST_DIR/runtime.ts"

if command -v git >/dev/null 2>&1 && git -C "$SRC_DIR" rev-parse --short HEAD >/dev/null 2>&1; then
  SHA="$(git -C "$SRC_DIR" rev-parse --short HEAD)"
else
  SHA="unknown"
fi
printf "source=krewire/ts\ncommit=%s\n" "$SHA" > "$DST_DIR/.source"

echo "synced go/ui/ts/embedded from krewire/ts ($SHA)"
