# Phase 0 · Step 04 — SafeRoot Workspace Confinement

Status: implemented for the agent workflow apply path (krewire/krewire#163).
Requirements REQ-F1…F4 from the [threat model](process-threat-model.md).

## API

`sec.OpenSafeWorkspace(root)` opens the workspace once with `os.Root`; every
method resolves names relative to that descriptor at the moment of the call.

| Method | Behaviour |
|---|---|
| `ReadFile`, `ReadDir` | confined read |
| `WriteFile`, `WriteFileAtomic` | exclusive temp file (`O_CREATE\|O_EXCL`) in the target directory, `fsync`, root-relative rename; failure removes the temp file and leaves the previous target untouched; a symlink at the target is replaced, never followed |
| `EditFile` | read + exact replacement + atomic write, keeps permissions |
| `Mkdir` | confined `MkdirAll` |
| `Remove`, `RemoveAll` | confined; a symlink is removed itself, its target never; the root cannot be removed |
| `CleanRel` | rejects `..` traversal, absolute paths outside the root, drive letters (`C:`), UNC paths (`\\host\share`), NUL bytes |

Errors are typed: `errors.Is(err, sec.ErrPathTraversal)` for escapes,
`sec.ErrInvalidPath` for malformed input, `fs.ErrNotExist` passes through.
`os.Root` errors name only the workspace-relative path; tests assert that no
host path appears in error text.

## Integrated call sites

- `toolchain/workflow/runner.go` `applyFile` (engine `write_file` /
  `delete_file`) now uses `SafeWorkspace`; `toolchain/policy` `Authorize`
  keeps its `sec.SafePath` pre-check as an early, advisory denial.
  `TestApplyFileIsConfined` fails against the previous `os.*` implementation.

No other agent- or task-controlled mutation site exists in core or krew at
the snapshot in the threat model §2.3. Trusted host-side writes (build
outputs, caches) are out of scope.

## Tests (`sec/saferoot_test.go`)

Lexical traversal, absolute/volume/UNC names, escaping directory/file/
absolute/dangling/nested symlinks, atomic-write failure, typed and
host-path-free errors, and a relative symlink swap race (the test logs how
many writes landed inside, so it cannot pass vacuously). Every case checks
that outside sentinel files are unchanged.

## Platform guarantees and limits

| Platform | Guarantee |
|---|---|
| Linux, macOS | descriptor-relative resolution; symlinks may not leave the root; absolute symlinks refused |
| Windows | handle-relative resolution; reserved device names refused; symlink tests skip when the account cannot create links |
| js/wasm | `os.Root` is TOCTOU-vulnerable (`go doc os.Root`); not a supported confinement platform |
| all | bind mounts, `/proc`, and hard links that already exist inside the root are **not** blocked; `Chmod/Chown/Chtimes` are not exposed because `os.Root` documents a race for them |

SafeRoot confines this process's file operations only. It does not constrain
a child process; process containment is #164.
