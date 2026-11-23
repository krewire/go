# Tenant Workload Execution & Isolation Boundary Specification

| Field | Value |
|---|---|
| Document ID | SEC-ISO-001 |
| Title | Krewire Cloud Tenant Workload Execution & Isolation Boundary Specification |
| Version | 2.0.0 |
| Classification | Platform Security & Isolation Specification |
| Date | 2026-11-23 |
| Status | Enforced; untrusted multi-tenancy only on hosts that pass the conformance suite (section 9) |
| Issues | `krewire/krewire#143` (supersedes the `cloud#26` version of this document) |
| Code | `pkg/supervisor` (policy, sandbox, seccomp, egress proxy), `pkg/api/provenance.go`, `pkg/runner/confine.go` |

Krewire Cloud is a single-node PaaS. This document states what separates a tenant
workload from the host, the control plane and other tenants in each supported mode, how
that is enforced, and what is **not** covered. Anything not listed as enforced here is not
a guarantee.

---

## 1. Threat model

The attacker is a tenant (or an AI agent acting for one) who controls the source code of a
workload and therefore the code that runs. The attacker can also call the Cloud API with
the tenant's own credentials. The host operator and the Cloud server binary are trusted.

| Boundary | Asset to protect | Attack | Control (strict_enforced) |
|---|---|---|---|
| Host | Host files, processes, kernel, other services on the host | Read host files, signal or ptrace host processes, load modules, change the clock, exhaust CPU, memory, PIDs or disk | Mount namespace with a minimal read-only root; PID namespace; no capabilities; seccomp deny-list; cgroup v2 limits; size-limited `/tmp` |
| Control plane | Cloud API on loopback, SQLite DB, `CLOUD_WEBHOOK_SECRET`, server binary | Connect to `127.0.0.1:<api port>`, read the DB or env, overwrite `/proc/1/exe` | Network namespace (no route to host loopback); minimal environment; DB and binary not in the filesystem view; init is non-dumpable |
| Tenant | Other tenants' sources, artifacts, `/tmp`, ports | Read a sibling's files, connect to a sibling's port, build a sibling's code into one's own binary | Per-workload mount and network namespaces; build confinement (no symlink/`replace`/`go.work` escapes) |
| Network | Internet, internal networks, cloud metadata (169.254.169.254) | Exfiltrate data, scan internal networks, reach the metadata endpoint, DNS-rebind an allowed name to loopback | No interface except loopback; egress only through the allow-list proxy, which only dials public addresses for host-name rules |
| Filesystem | Host and sibling data; disk capacity | Write outside the workload, fill the disk | Read-only root, only `/tmp` writable (tmpfs, size-capped, charged to the memory limit) |
| Credentials | Session cookies, PATs, server env, other tenants' secrets | Receive a user's Krewire session through the gateway; read server env | Gateway strips Krewire cookies/PATs; workload env is an allow-list plus the project's own variables |

Out of scope: a malicious host operator, kernel vulnerabilities that escape namespaces
and seccomp (see section 8), and physical or hypervisor attacks.

## 2. Trust modes

`CLOUD_ISOLATION_MODE` selects one policy for the whole server. The decision is made in
one function, `Supervisor.Admit`, which every launch path calls: API and toolchain
deploys, agent deploys, Git webhooks and restores after a restart.

| Deployment | Mode | Trusted tenant | Untrusted tenant | Profile |
|---|---|---|---|---|
| Trusted single-tenant | `trusted_only` (default) | runs | rejected (`403`) | `host_process` |
| Trusted multi-tenant | `trusted_only` (default) | runs | rejected (`403`) | `host_process` |
| Untrusted multi-tenant | `strict_enforced` | runs sandboxed | runs sandboxed | `namespace_sandbox` |
| Local development | `permissive_dev` | runs | runs | `host_process` |

- `trusted_only` stays the default. Tenants are created trusted (`is_trusted=true`); a
  superadmin marks a tenant untrusted with `PUT /api/v1/tenants/{id}/trust`.
- `strict_enforced` sandboxes **every** workload, trusted or not. There is no fallback to
  host processes: if the sandbox is not verified, every launch fails with `503`.
- `permissive_dev` runs untrusted code as host processes. The server refuses to start in
  this mode unless development authentication is on (`CLOUD_DEV_AUTH=true` or
  `--dev-auth`).
- An unknown `CLOUD_ISOLATION_MODE` value is a startup error, not a silent default.

## 3. Guarantees per profile

| Property | `host_process` | `namespace_sandbox` |
|---|---|---|
| Identity | server user, or `CLOUD_WORKLOAD_UID` when the server is root | uid 0 inside a user namespace, mapped to `CLOUD_WORKLOAD_UID` (root server, required) or the server's uid; no capabilities in any set |
| Process isolation | own process group | own PID namespace; the sandbox init is PID 1; host processes are invisible |
| Filesystem view | whole host filesystem, subject to Unix permissions | fresh tmpfs root, read-only: `/app/workload` (copy of the binary), `/etc/ssl/certs`, `/etc/pki/tls/certs`, `/etc/ssl/cert.pem`, `/usr/share/zoneinfo` (read-only, if present), `/dev/{null,zero,full,random,urandom}`, a new `/proc`, `/run/krewire` (its own control sockets, read-only) and a writable tmpfs `/tmp` |
| Network | host network namespace (loopback shared with the control plane and other workloads) | own network namespace with only `lo`; ingress via a Unix-socket relay; egress only via the allow-list proxy |
| Environment | `PATH HOME TMPDIR TZ LANG SSL_CERT_FILE SSL_CERT_DIR` from the server, project variables, `PORT` | `PATH=/app HOME=/tmp TMPDIR=/tmp`, `TZ`/`LANG` from the server, project variables, `PORT`, and `HTTP(S)_PROXY` when egress is allow-listed |
| Memory | optional `RLIMIT_AS`; RSS check | cgroup `memory.max`, `memory.swap.max=0`, `memory.oom.group=1` |
| CPU | none | cgroup `cpu.max` |
| Processes | optional `RLIMIT_NPROC` (per host UID) | cgroup `pids.max` |
| Disk | none | `/tmp` tmpfs `size=`; the root is read-only |
| Syscalls | unrestricted | seccomp filter (section 4.5) plus `no_new_privs` |
| Observability | PID and RSS | `GET /api/v1/deployments/{id}/usage`: memory current/peak/limit, OOM kills, pids current/limit/limit hits, CPU usage/throttling/limit, `/tmp` used/limit, egress allowed/denied |

## 4. The namespace sandbox (`strict_enforced`, Linux only)

### 4.1 Launch

The server re-executes its own binary (`/proc/self/exe`, argv[0] `krewire-sandbox-init`)
with `clone(CLONE_NEWUSER|NEWNS|NEWPID|NEWNET|NEWIPC|NEWUTS|NEWCGROUP)`, placed directly
into a fresh cgroup with `CLONE_INTO_CGROUP`, so the limits apply before the first
instruction. The workload binary is copied into a per-workload control directory
(`<state dir>/sXXXX`, mode 0700) first, so the sandbox never resolves the artifact's
host path and the file cannot be swapped underneath it. A root server clears its
supplementary groups in the child; the child dies with the server (`PDEATHSIG`).

### 4.2 Filesystem

The init makes all mounts private, builds the root described in section 3 on a 1 MiB
tmpfs, mounts a new procfs, `pivot_root`s into it, detaches the old root and remounts `/`
read-only. Bind mounts are `nosuid,nodev` and read-only. Nothing else of the host is
reachable by path. Inherited file descriptors are closed on exec.

### 4.3 Network

Only `lo` exists. The server listens on `127.0.0.1:<port>` and relays each connection to
a Unix socket whose listener the init holds; the init relays it to the workload's `PORT`
on the sandbox loopback. Health probes and the gateway are unchanged.

Egress is denied by default: there is no route out. `CLOUD_SANDBOX_EGRESS_ALLOW` enables
an HTTP proxy in the server (CONNECT for TLS and other TCP, absolute-form for plain HTTP),
reached through `/run/krewire/eg.sock` and exposed inside as `HTTP_PROXY`/`HTTPS_PROXY`
on `127.0.0.1:3128`. Entries are `host:port`, `*.domain:port` (subdomains only),
`IP:port`, `[IPv6]:port` or `CIDR:port`. Host-name rules only connect if **every**
resolved address is public (not loopback, private, link-local, CGNAT or benchmarking), so
DNS cannot point an allowed name at the control plane or the metadata endpoint; private
targets need an explicit IP/CIDR rule. The resolved address is dialled directly. Raw UDP,
ICMP and DNS from the workload are not possible; the proxy resolves names.

### 4.4 Privileges

After setup the init locks securebits (`NOROOT`, `NO_SETUID_FIXUP`, `KEEP_CAPS`,
`NO_CAP_AMBIENT_RAISE`, all locked), drops every capability from the bounding, ambient,
inheritable, permitted and effective sets on every thread, sets `no_new_privs`, and makes
itself non-dumpable (so the workload can neither ptrace it nor open `/proc/1/exe`,
`/proc/1/root` or `/proc/1/environ`).

### 4.5 Seccomp

A classic-BPF filter, installed on all threads (`SECCOMP_FILTER_FLAG_TSYNC`) and
inherited by the workload, returns `EPERM` for: `mount umount2 pivot_root chroot unshare
setns open_tree move_mount fsopen fsconfig fsmount fspick mount_setattr open_by_handle_at
name_to_handle_at ptrace process_vm_readv process_vm_writev pidfd_getfd process_madvise
kcmp keyctl add_key request_key bpf perf_event_open userfaultfd io_uring_setup
io_uring_enter io_uring_register kexec_load kexec_file_load init_module finit_module
delete_module reboot swapon swapoff acct quotactl quotactl_fd syslog settimeofday
clock_settime adjtimex clock_adjtime lookup_dcookie vhangup` (plus `iopl ioperm uselib` on
amd64), `clone` with any namespace flag, and `socket(AF_VSOCK)`. `clone3` returns `ENOSYS`
so runtimes fall back to `clone`. Other architectures (32-bit compat, x32) are killed.
It is a deny-list over the namespace and capability boundary, not an allow-list. Only
amd64 and arm64 are supported; elsewhere the preflight fails.

### 4.6 Lifecycle and cleanup

The init is PID 1: it forwards `SIGTERM/SIGINT/SIGHUP/SIGQUIT` to the workload, reaps all
processes and exits with the workload's status; the kernel then kills anything left in
the PID namespace. The server reaps the init, writes `cgroup.kill`, removes the cgroup
(killing stragglers on kernels without `cgroup.kill`), closes the ingress listener and
egress proxy and deletes the control directory, before `Stop` returns. A crash is
restarted under the same policy (the same backoff and 5-restarts-in-5-minutes limit as
host processes). An OOM kills the whole sandbox (`memory.oom.group`).

### 4.7 Preflight

`SetIsolation` (at startup) runs a preflight and the server refuses to start if it fails:
supported architecture, a root server has `CLOUD_WORKLOAD_UID`, user namespaces enabled,
binary built with `CGO_ENABLED=0`, cgroup v2 with `cpu`, `memory` and `pids` delegated,
then a real probe sandbox that verifies from inside: all capability sets empty,
`NoNewPrivs: 1`, `Seccomp: 2`, PID 1, only `lo`, the host control directory invisible,
root read-only, `unshare(CLONE_NEWUSER)` and `mount` denied, no internet egress.

### 4.8 Cgroups

With `CLOUD_SANDBOX_CGROUP_ROOT` unset the server delegates its own cgroup: it moves
itself into `<own>/krewire-server` and creates workloads under `<own>/krewire-workloads`.
This needs a writable cgroup with no other processes (systemd: `Delegate=yes`; Docker:
`--cgroupns=private` with a writable cgroup mount). Otherwise set
`CLOUD_SANDBOX_CGROUP_ROOT` to a delegated, empty cgroup v2 directory.

## 5. Builds

Builds run `go build` on the host as the server user in every mode; the build is **not**
sandboxed. It gets an explicit environment with toolchain-steering project variables
removed, `CGO_ENABLED=0` and `GOWORK=off`, so no package code runs during the build. For
`namespace_sandbox` launches the build is also confined to the tenant's source tree:
symlinks resolving outside it, `go.mod` `replace` directives with local paths outside it,
and `go.work` files fail the deployment before `go build` starts. Module downloads still
use the server's `GOPROXY` and network; set `GOFLAGS=-mod=vendor` or `GOPROXY=off` on the
server to forbid them.

## 6. Launch provenance and AI agents

`POST /api/v1/deploy` accepts an optional `provenance` object:

```json
{
  "project_id": "proj_...",
  "source_dir": "...",
  "provenance": {
    "origin": "agent",
    "client": "krew/0.4.0",
    "task_id": "task-7",
    "agent_id": "krew-agent",
    "agent_run_id": "run-2",
    "approval_id": "appr-9",
    "approval_decision": "approved",
    "approved_by": "usr_lead",
    "policy_context": {"policy": "deploy-v1"}
  }
}
```

- `origin` is `api` (default), `console`, `toolchain` or `agent`. Webhook deploys are
  recorded as `git_webhook`. The actor and session are taken from the authenticated
  request; the isolation mode and profile from the admission decision. Clients cannot set
  them.
- Agent launches need `task_id`, `agent_run_id`, `approval_id` and
  `approval_decision: "approved"` (`403` otherwise), and `agent_id`/`agent_run_id` are
  refused under any other origin.
- Provenance never changes authorization or isolation. Agent and toolchain launches use
  the same endpoint, RBAC permission (`deploy` on `apps`), tenant check, `Admit` decision,
  build confinement, sandbox and limits as a human's. There is no agent-only launch path.
- Every decision, admitted or denied, is written to the audit ledger as
  `cloud.workload.launch` with the provenance, the isolation mode and profile, and the
  reason for a denial. If the record cannot be written the launch does not run (`503`).
  Restores are audited with the original deployment's provenance.
- Provenance is stored on the deployment (`GET /api/v1/deployments/{id}` returns it) and
  attached to the running instance as labels.
- `pkg/agentruntime` (agent task sandboxes, [agent-runtime-sandbox.md](agent-runtime-sandbox.md))
  is a library that no Cloud API endpoint calls; it cannot start Cloud workloads, so it
  is not a second launch path.

## 7. Non-Linux hosts

The namespace sandbox needs Linux. On macOS, Windows and the BSDs `strict_enforced` is
refused at startup, so untrusted tenants cannot run at all (`trusted_only` rejects them).
`trusted_only` and `permissive_dev` work as before; workload UIDs need a Unix host and a
root server, rlimits need Linux.

## 8. Residual risks and limits

These are **not** covered; plan around them.

- **Shared kernel.** The sandbox is namespaces, cgroups, capabilities and seccomp, not a
  VM. A kernel vulnerability reachable through the allowed syscalls can escape it. Use a
  VM or a gVisor/Kata runtime per tenant for hostile tenants with high-value neighbours.
- **One host UID for all sandboxes.** Every sandbox maps to the same host UID
  (`CLOUD_WORKLOAD_UID`, or the server's UID when not root). Separation between sandboxes
  relies on namespaces, not UIDs. Without root the server and its workloads even share a
  UID; run the server as root with `CLOUD_WORKLOAD_UID` in production.
- **Rootless mode is not verified by the conformance run**: the reference host restricts
  unprivileged user namespaces (AppArmor `apparmor_restrict_unprivileged_userns=1`), so
  the preflight fails there, as intended.
- **Seccomp is a deny-list.** Syscalls not listed are allowed.
- **Provenance is client-asserted.** The approval reference is recorded and required for
  agent launches, but Cloud cannot verify it against an approval service, and an agent
  holding a human's PAT can claim `origin: "toolchain"` (it cannot send agent fields
  without `origin: "agent"`). Binding agent identity to credentials belongs to Auth.
- **Builds run on the host** (section 5).
- **Egress allow-list is server-wide** and HTTP-proxy based. It cannot be set per tenant
  or project, and workloads must honour `HTTP(S)_PROXY`.
- **No disk quota** on the source root and build artifacts; `trusted_only` workloads have
  no CPU, memory or disk limits beyond rlimits.
- **Docker deployment** of the server with `strict_enforced` was verified with
  `--privileged --cgroupns=private` only; finer-grained capability sets are not verified.
  The default `docker-compose.yml` keeps `trusted_only`.
- **Source root TOCTOU.** Anyone with write access to `<CLOUD_SOURCE_ROOT>/<tenant>` can
  race the confinement check; do not give tenants direct write access to it.

## 9. Conformance suite

Untrusted shared-host multi-tenancy is supported **only** in `strict_enforced` mode, on a
host where this suite passes. Until it passes on your host, treat Krewire Cloud as safe for
trusted tenants only.

```sh
# On the target host, as the user the server runs as, with a delegated cgroup:
CGO_ENABLED=0 KREWIRE_REQUIRE_SANDBOX=1 KREWIRE_TEST_CGROUP_ROOT=/sys/fs/cgroup/<delegated> \
  go test -count=1 -run 'Sandbox|StrictEnforced|Egress|Admit|Provenance' \
  ./pkg/supervisor ./pkg/api
```

`KREWIRE_REQUIRE_SANDBOX=1` turns "sandbox unavailable" skips into failures.

| Test | Covers |
|---|---|
| `TestSandboxPreflightAndBoundary` | preflight; host secret file, sibling `/tmp`, `/etc/shadow`, `/proc/1/{environ,root,exe}` unreadable; binary and root read-only; no server env; no connection to the control plane, a sibling port, the internet or 169.254.169.254; caps empty, `NoNewPrivs`, seccomp; `unshare`, `mount`, `ptrace`, `chroot`, `AF_VSOCK` denied; `kill(1, SIGKILL)` survives |
| `TestSandboxEgressAllowList` | allowed destination reachable via proxy; other port and unlisted host `403`; direct connection impossible; counters |
| `TestSandboxResourceLimits` | limits reported; `/tmp` `ENOSPC`; fork bomb stops at `pids.max`; CPU throttled; OOM kills the sandbox and is reported |
| `TestSandboxCrashRecoveryAndCleanup` | crash restarts sandboxed on the same port; old cgroup removed; after stop no cgroup, state dir or port left |
| `TestStrictEnforced_UntrustedTenantRunsSandboxed` | API deploy of an untrusted tenant runs sandboxed; usage endpoint; symlink escape fails the build; launches audited |
| `TestLaunchProvenance_*`, `TestBuildProvenance` | agent approval requirement; toolchain vs agent audit records; no bypass for untrusted tenants; strict mode without sandbox fails closed |
| `TestTenantIsolation_*`, `TestAdmit_PolicyMatrix` | `trusted_only` rejection, restore uses the same policy, trust endpoint RBAC |
| `TestEgressAuthorize`, `TestEgressProxyConnect`, `TestCheckSourceConfinement` | allow-list matching, DNS rebinding, build escapes |

Reference run (2026-11-23): Linux 6.8.0 arm64, cgroup v2, server as root with
`CLOUD_WORKLOAD_UID=10001`, in a `--privileged --cgroupns=private` container: all pass.

## 10. Configuration

| Variable | Default | Meaning |
|---|---|---|
| `CLOUD_ISOLATION_MODE` | `trusted_only` | `trusted_only`, `strict_enforced` or `permissive_dev` (needs dev auth); anything else fails startup |
| `CLOUD_WORKLOAD_UID`, `CLOUD_WORKLOAD_GID` | unset | host UID/GID for workloads; required for `strict_enforced` with a root server |
| `CLOUD_SANDBOX_MEMORY_MB` | `512` | `memory.max` per workload (min 16) |
| `CLOUD_SANDBOX_CPU_PERCENT` | `100` | `cpu.max` quota, 100 = one CPU |
| `CLOUD_SANDBOX_PIDS` | `256` | `pids.max` (processes and threads, min 8) |
| `CLOUD_SANDBOX_TMP_MB` | `64` | size of the writable `/tmp` |
| `CLOUD_SANDBOX_EGRESS_ALLOW` | empty (deny) | comma-separated egress allow-list (section 4.3) |
| `CLOUD_SANDBOX_CGROUP_ROOT` | own cgroup | delegated cgroup v2 directory for workload cgroups |
| `CLOUD_SANDBOX_STATE_DIR` | `$TMPDIR/krewire-sandbox-<uid>` | control sockets; must be owned by the server and not group/world-writable |
| `CLOUD_WORKLOAD_RLIMIT_*` | unset | rlimits; in the sandbox they are set by the init before the workload starts |

`CLOUD_SANDBOX_*` variables are rejected unless `CLOUD_ISOLATION_MODE=strict_enforced`.
