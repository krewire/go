#!/usr/bin/env bash
# Opt-in installer for the Krewire core pre-commit hook (krewire/krewire#168).
#
# Usage: .github/scripts/sh/install-hooks.sh [install|uninstall] [--force]
#
# Writes only this repository's hooks directory (`git rev-parse --git-path
# hooks`). It never runs `git config`, never touches global or system
# configuration, and refuses to write when core.hooksPath points outside the
# repository. An existing hook that this script did not write is kept unless
# --force is given (it is then backed up as pre-commit.krewire-backup).
#
# The hook runs on staged changes:
#   1. gofmt -l on staged .go files
#   2. go run ./conformance/cmd/archcheck with an incremental cache
# Bypass once with `git commit --no-verify`.
set -euo pipefail

ACTION="${1:-install}"
FORCE="${2:-}"
MARK="# krewire-core-pre-commit"

TOP="$(git rev-parse --show-toplevel)"
HOOKS="$(git rev-parse --path-format=absolute --git-path hooks)"
COMMON="$(git rev-parse --path-format=absolute --git-common-dir)"
case "$HOOKS" in
  "$TOP"/*|"$COMMON"/*) ;;
  *) echo "error: hooks directory $HOOKS is outside this repository (core.hooksPath?); not modifying it" >&2; exit 1 ;;
esac
HOOK="$HOOKS/pre-commit"

if [ "$ACTION" = "uninstall" ]; then
  if [ -f "$HOOK" ] && grep -q "$MARK" "$HOOK"; then
    rm -f "$HOOK"
    [ -f "$HOOK.krewire-backup" ] && mv "$HOOK.krewire-backup" "$HOOK"
    echo "removed $HOOK"
  else
    echo "no krewire pre-commit hook installed"
  fi
  exit 0
fi
[ "$ACTION" = "install" ] || { echo "usage: $0 [install|uninstall] [--force]" >&2; exit 2; }

if [ -e "$HOOK" ] && ! grep -q "$MARK" "$HOOK"; then
  if [ "$FORCE" != "--force" ]; then
    echo "error: $HOOK exists and was not written by this script; re-run with --force to back it up and replace it" >&2
    exit 1
  fi
  mv "$HOOK" "$HOOK.krewire-backup"
fi

mkdir -p "$HOOKS"
cat > "$HOOK" <<'HOOK_EOF'
#!/usr/bin/env bash
# krewire-core-pre-commit — installed by .github/scripts/sh/install-hooks.sh
set -euo pipefail
cd "$(git rev-parse --show-toplevel)"
staged="$(git diff --cached --name-only --diff-filter=ACMR -- '*.go')"
if [ -n "$staged" ]; then
  # shellcheck disable=SC2086
  unformatted="$(gofmt -l $staged)"
  if [ -n "$unformatted" ]; then
    echo "pre-commit: gofmt needed:" >&2
    echo "$unformatted" >&2
    exit 1
  fi
fi
cache="$(git rev-parse --path-format=absolute --git-path krewire-archcheck.cache)"
if ! go run ./devtools/conformance/cmd/archcheck -cache "$cache" > /tmp/krewire-archcheck.$$ 2>&1; then
  cat /tmp/krewire-archcheck.$$ >&2
  rm -f /tmp/krewire-archcheck.$$
  echo "pre-commit: architecture boundary violation (see above); bypass once with --no-verify" >&2
  exit 1
fi
rm -f /tmp/krewire-archcheck.$$
HOOK_EOF
chmod +x "$HOOK"
echo "installed $HOOK"
