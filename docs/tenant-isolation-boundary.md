# Tenant Workload Execution & Isolation Boundary Specification

| Field | Value |
|---|---|
| Document ID | SEC-ISO-001 |
| Title | Krewire Cloud Tenant Workload Execution & Isolation Boundary Specification |
| Version | 1.0.0 (Canonical Isolation Architecture) |
| Classification | Platform Security & Isolation Specification |
| Date | 2026-11-21 |
| Status | Approved & Enforced |
| Target Issue | `krewire/cloud#26` (ref P1 Isolation Boundary) |
| Verification Test | `pkg/api/tenant_isolation_boundary_test.go` |

---

## 1. Problem Statement & Threat Model

Krewire Cloud orchestrates and supervises application workloads deployed by multiple tenants. By default, supervised workloads run as host child processes (`host_process` profile) managed by `pkg/supervisor`.

While host process execution provides lightweight process groups, non-root user execution (`CLOUD_WORKLOAD_UID`), and Linux rlimits (`RLIMIT_NOFILE`, `RLIMIT_NPROC`, `RLIMIT_AS`), **host process supervision does not constitute container virtualization or full kernel namespace isolation**.

### Threat Surfaces & Attacker Capabilities
1. **Tenant-to-Host Attack Surface**:
   - *Filesystem Access*: Shared root filesystem accessible subject only to Unix file permissions. Malicious code could attempt to read host configurations or write to world-writable locations (`/tmp`, `/dev/shm`).
   - *Privilege Escalation*: Kernel vulnerabilities or setuid binaries on the host system could be targeted to achieve host root execution.
   - *Host Denial of Service*: Fork bombs, CPU starvation, or socket exhaustion.
2. **Tenant-to-Tenant Attack Surface**:
   - *Network Egress & Loopback Sniffing*: Workloads bound to `127.0.0.1` share the host network namespace. An adversarial tenant could attempt to probe or connect to internal ports allocated to sibling tenant workloads or control plane services.
   - *Inter-Process Communication*: Shared IPC mechanisms (POSIX shared memory, semaphores) if not isolated.

---

## 2. Supported Execution Profiles & Prerequisites

Krewire Cloud defines two explicit execution profiles:

| Profile | Description | Kernel & Runtime Prerequisites | Supported Tenancy Posture |
|---|---|---|---|
| `host_process` | Supervised host child process with dedicated process group, unprivileged UID/GID, and Linux rlimits. | Linux/Unix OS; `CLOUD_WORKLOAD_UID` set; root server for setuid switching; Linux `prlimit(2)`. | **Trusted Tenants Only** (`IsTrusted: true`) or Single-Tenant Dedicated Host. |
| `container_sandbox` | Kernel namespaces (mount, PID, net, IPC, user), read-only rootfs, non-root user, dropped capabilities (`CAP_DROP ALL`), seccomp syscall filter, and cgroups. | Linux kernel with user namespace support (`CLONE_NEWUSER`), cgroups v2, and container runtime or Bubblewrap sandbox. | **Untrusted Multi-Tenant Shared Hosting**. |

---

## 3. Strict Enforcement & Fail-Closed Guardrails

Per **Pillar 1: Secure (S1)**, Krewire Cloud enforces fail-closed defaults across deployment and recovery phases:

### 3.1 Isolation Modes (`CLOUD_ISOLATION_MODE`)
- **`trusted_only` (Default Production Mode)**:
  - Only tenants explicitly marked with `IsTrusted: true` are permitted to deploy workloads in `host_process` mode.
  - Deployment attempts by untrusted tenants (`IsTrusted: false`) are rejected at the API boundary with `HTTP 403 Forbidden` (`supervisor.ErrUntrustedTenantDeploymentRejected`).
  - Workload restoration on startup skips untrusted tenants with an explicit audit log.
- **`permissive_dev` (Local Development Only)**:
  - Permits untrusted tenants in local development environments. Must **never** be enabled on production hosts.
- **`strict_enforced` (Hardened Sandbox Required)**:
  - Mandates verified `container_sandbox` isolation. Any deployment lacking container prerequisites fails closed with `ErrMissingIsolationPrerequisites`.

### 3.2 Tenant Trust Management API
Tenant trust posture is restricted to the platform `superadmin` role:
```http
PUT /api/v1/tenants/:id/trust
Authorization: Bearer <superadmin_pat_or_session>
Content-Type: application/json

{
  "trusted": true
}
```
Non-admin roles (`developer`, `org_admin`, `viewer`) attempting to mutate trust status receive `HTTP 403 Forbidden`.

---

## 4. Build-Time vs Runtime Boundary Isolation

Isolation controls are separated across lifecycle phases:

```text
┌─────────────────────────────────────────────────────────────┐
│                 Lifecycle Isolation Matrix                  │
├───────────────────┬─────────────────────────────────────────┤
│ Phase             │ Isolation Enforcements                  │
├───────────────────┼─────────────────────────────────────────┤
│ Build Phase       │ • Explicit allowlisted environment vars │
│ (pkg/runner)      │ • No server secrets in build context    │
│                   │ • Scoped directory inside source root   │
│                   │ • Pure-Go compilation (CGO_ENABLED=0)   │
├───────────────────┼─────────────────────────────────────────┤
│ Runtime Phase     │ • Dedicated process group (SIGTERM/KILL)│
│ (pkg/supervisor)  │ • Unprivileged UID (10001:10001)        │
│                   │ • Linux rlimits (FDs, procs, memory)    │
│                   │ • Fail-closed tenant trust validation   │
│                   │ • Stripped session/PAT gateway cookies  │
└───────────────────┴─────────────────────────────────────────┘
```

---

## 5. Verified Test Evidence

The isolation boundary is continuously validated by automated integration test suites:
- `TestTenantIsolation_UntrustedTenantRejectedInHostMode`: Verifies untrusted tenant deployment is blocked with `403 Forbidden`.
- `TestTenantIsolation_PermissiveDevModeAllowsUntrusted`: Verifies dev escape hatch works only when explicitly opted into.
- `TestTenantIsolation_RestoreSkipsUntrustedTenant`: Verifies disaster recovery preserves tenant trust boundaries.
- `TestTenantIsolation_APITrustEndpointEnforcesRBAC`: Verifies strict role-based access control on trust mutation.
