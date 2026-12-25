# Phase 0 · Step 06 — Secret Resolution and Stream Masking

Status: implemented for sandboxed execution (krewire/krewire#165).
Requirements REQ-S1…S3 and REQ-P2 from the [threat model](process-threat-model.md).

## Operational standard

1. **Declare by reference.** A secret is declared as `KEY=${env:NAME}` — in a
   gate's `env` (`contract.Gate.Env`) or in `sandbox.Spec.Secrets`. This is the
   ADR-001 §2.1 syntax, kept under every option of the
   [configuration decision](../decisions/project-configuration-contract.md);
   no other syntax exists. Embedded references (`Bearer ${env:X}`) and other
   schemes are rejected.
2. **Resolve at execution time, fail closed.** `sec.ResolveSecretRefs` reads
   only declared references. A missing, empty, shorter-than-4-byte, malformed,
   or reserved-target (`LD_PRELOAD`, …) declaration aborts the run
   (`start_error` / gate `blocked`) before anything starts. Undeclared host
   variables are never read.
3. **Memory only.** Resolved values live in a `sec.ResolvedSecrets` (its
   `String`/`GoString` print a count, not values) and in the child's
   environment. Evidence `Command` records the declaration
   (`DEPLOY_TOKEN=${env:CI_DEPLOY_SECRET}`), never the value; errors name
   variables, never values.
4. **Mask before any sink.** `sandbox.Run` puts `sec.MaskingWriter` in front
   of both the capture buffer and the streamed `Spec.Output`, registering
   every resolved value plus `Spec.Mask` literals (the approval secret for
   engine commands, `ExecRunner.Secrets` for gates).
5. **Heuristic second layer.** Captured output is also passed through
   `policy.Redact` → `sec.RedactSensitiveOutput` (token, AWS key, PEM, URI
   credential patterns) before it becomes evidence. This layer runs after
   capture and does **not** apply to the streamed `Spec.Output`.

## Masker behaviour (`sec.MaskingWriter`)

- Secrets are matched longest first, so a shorter secret never splits a longer one.
- At most `longest secret − 1` bytes are held between writes (bounded memory).
- `Flush`/`Close` emit held bytes as `[REDACTED]`: a stream cut mid-secret
  (killed process) never leaks the partial value. `Write` after `Close` fails.
- Values shorter than 4 bytes are not masked (they would destroy ordinary
  output); the resolver rejects them instead.

## Tests

`sec/mask_stream_test.go`: split at every byte offset and byte-at-a-time,
overlapping and repeated secrets, 1 MiB random-chunk stream with a carry
bound assertion, partial secret at close, write-after-close.
`sec/secretref_test.go`: resolution, missing/malformed/embedded/other-scheme/
short/reserved declarations, all-or-nothing, no value in errors or `%#v`.
`toolchain/sandbox`: a child prints a declared secret split across two
writes with a pause and on stderr; capture, streamed sink, and `%+v` of the
result contain no part of it (the test fails if masking is disabled);
missing reference fails closed. `toolchain/workflow`: the resolved gate
secret appears in no evidence field and the reference does.

## Benchmark

`go test ./sec -run '^$' -bench MaskingWriter -benchmem -count=5`: 1 MiB stream,
4 KiB writes, 8 secrets, a secret every 100 lines.
Environment: darwin/arm64, Apple M1, Go 1.27.4, core at the commit that adds
this document.

| Statistic (5 runs) | ns/op | MB/s | B/op | allocs/op |
|---|---|---|---|---|
| median | 7 089 349 | 147.9 | 1 944 416 | 489 |
| min / max | 6 171 322 / 9 230 569 | 113.6 / 169.9 | — | 489 |

The cost is dominated by the carry/suffix scan and `bytes.ReplaceAll`
copies; it is linear in stream length and secret count.

## Limitations and remediation

- Masking is literal: transformed values (base64, URL-encoded, reversed,
  split across stdout and stderr *at the same byte*) are not detected. Pattern
  redaction catches only the listed credential shapes.
- The child itself holds the value and can write it to a file or the network
  (see #164 platform limits).
- If a value leaks: rotate the credential at its issuer first, then purge the
  artifact (CI logs, evidence ledgers), then add a regression test with the
  leaked shape.
