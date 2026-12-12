#!/usr/bin/env bash
# Verify a Core source bundle in a clean directory: extract it, check that
# every krewire/go.work member exists, and run `go mod verify` plus a
# CGO-free build for every workspace module.
#
# Usage: verify-source-bundle.sh <bundle.tar.gz> [work-dir]
#   work-dir defaults to a fresh mktemp directory (removed on exit).
set -euo pipefail

BUNDLE="$(cd "$(dirname "${1:?usage: verify-source-bundle.sh <bundle.tar.gz> [work-dir]}")" && pwd)/$(basename "$1")"
if [ -n "${2:-}" ]; then
  WORK="$2"; mkdir -p "${WORK}"
else
  WORK="$(mktemp -d)"; trap 'chmod -R u+w "${WORK}" 2>/dev/null; rm -rf "${WORK}"' EXIT
fi

tar -xzf "${BUNDLE}" -C "${WORK}"
roots=("${WORK}"/krewire-*/)
[ "${#roots[@]}" -eq 1 ] && [ -d "${roots[0]}" ] || { echo "error: expected one krewire-<version>/ root" >&2; exit 1; }
ROOT="${roots[0]%/}"
test -s "${ROOT}/SOURCE-WORKSPACE.json"
grep -qF '"contract": "workspace-complete"' "${ROOT}/SOURCE-WORKSPACE.json"

export GOWORK="${ROOT}/krewire/go.work" GOFLAGS="-mod=readonly" CGO_ENABLED=0
test -f "${GOWORK}"
members="$(cd "${ROOT}/krewire" && go work edit -json | sed -n 's/.*"DiskPath": "\(.*\)".*/\1/p')"
[ -n "${members}" ] || { echo "error: go.work declares no members" >&2; exit 1; }

fail=0
count=0
for m in ${members}; do
  dir="${ROOT}/krewire/${m}"
  if [ ! -f "${dir}/go.mod" ]; then
    echo "MISSING ${m}: no go.mod in bundle" >&2; fail=1; continue
  fi
  if ! (cd "${dir}" && go mod verify >/dev/null && go build ./...); then
    echo "FAIL ${m}" >&2; fail=1; continue
  fi
  count=$((count + 1))
done
[ "${fail}" -eq 0 ] || exit 1
echo "source bundle OK: ${count} workspace modules resolved, verified, and built ($(basename "${BUNDLE}"))"
