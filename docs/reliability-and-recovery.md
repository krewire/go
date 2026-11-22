# Operational Reliability, Service Level Objectives (SLOs) & Disaster Recovery

| Field | Value |
|---|---|
| Document ID | OPS-REL-001 |
| Title | Krewire Cloud Operational Reliability, Service Level Objectives (SLOs) & Disaster Recovery Runbook |
| Version | 1.0.0 (Canonical Operations Baseline) |
| Classification | Technical Operations & Reliability Guide |
| Date | 2026-11-21 |
| Status | Approved & Verified |
| Target Issue | `krewire/cloud#24` |
| Verification Test | `pkg/api/backup_drill_test.go` |

---

## 1. Executive Summary & Reliability Posture

Krewire Cloud orchestrates multi-tenant application workloads, reverse-proxy routing, and process supervision across hybrid cloud environments. Per **Pillar 2 (Sustainable / S2)** and **Pillar 1 (Secure / S1)**, platform reliability is founded on verified operational evidence rather than speculative availability claims.

This specification establishes:
- Standardized Service Level Indicators (SLIs) and measurable windows.
- Proposed baseline Service Level Objectives (SLOs) and actionable alerting thresholds.
- Service dependencies and degraded-mode behaviors.
- Automated backup and point-in-time disaster recovery protocols.
- Verified test results from automated recovery drills.
- Operational runbooks for incident detection, triage, and mitigation.

---

## 2. Service Level Indicators (SLIs) & Proposed SLOs

All SLIs have explicit operational definitions, defined measurement intervals, and designated instrumentation data sources:

| Indicator ID | Name | Operational Definition & Formula | Measurement Window | Data Source | Proposed SLO Target | Alert Threshold |
|---|---|---|---|---|---|---|
| `SLI-01` | **Control Plane Availability** | Proportion of successful control plane requests: $\frac{\text{Count}(\text{HTTP } 2xx, 3xx, 4xx)}{\text{Total Requests} - \text{Client Errors}(4xx)} \times 100\%$ | 30-Day Rolling Window | Edge Gateway Access Logs (`pkg/gateway`) | **$\ge 99.90\%$** | Error rate $> 0.1\%$ over 5 min window |
| `SLI-02` | **API Latency (p95 / p99)** | Elapsed wall-clock time from HTTP request receipt to response stream completion for `/api/v1/*`. | 5-Minute Sliding Window | API Middleware Metrics & Access Logs | **p95 $< 150\text{ ms}$, p99 $< 500\text{ ms}$** | p95 $> 300\text{ ms}$ for 10 min |
| `SLI-03` | **Deployment Success Rate** | Proportion of build and deploy operations reaching `running` state with verified passing health probes: $\frac{\text{Successful Deployments}}{\text{Total Triggered Deployments}} \times 100\%$ | 7-Day Rolling Window | SQLite Deployments Table (`status='running'`) | **$\ge 98.0\%$** | $\ge 2$ consecutive deployment failures for any tenant |
| `SLI-04` | **Restore Mean Time to Recover (MTTR)** | Wall-clock elapsed time required to restore all active workloads and bind edge routes following a node restart or failure. | Per Incident / Node Restart Event | Restore Audit Log (`pkg/api/restore.go`) | **$< 30\text{ seconds}$** | Any restore target unresolved after 45 seconds |
| `SLI-05` | **Worker Job Processing Reliability** | Proportion of background jobs processed to completion without timeout or unexpected exit: $\frac{\text{Jobs Completed}}{\text{Jobs Dispatched}} \times 100\%$ | 24-Hour Rolling Window | Supervisor Process Exit Codes | **$\ge 99.5\%$** | Worker failure rate $> 1.0\%$ over 15 min |

*Note: In accordance with project policy, availability percentages are proposals until validated by $\ge 90$ days of continuous production telemetry.*

---

## 3. Service Dependency Graph & Degraded Modes

Krewire Cloud components are decoupled behind clean boundaries. Failures in upstream or lateral systems trigger bounded degraded-mode operations:

```text
┌─────────────────────────────────────────────────────────────┐
│                 Cloud Service Dependencies                  │
└──────────────────────────────┬──────────────────────────────┘
                               │
       ┌───────────────────────┼───────────────────────┐
       ▼                       ▼                       ▼
 [ SQLite Control DB ]    [ Edge Gateway ]        [ Auth Platform ]
 (Local Persistent WAL)   (Reverse Proxy / SNI)   (OIDC / JWKS Tokens)
```

### Dependency Failure & Degraded Mode Matrix

| Dependency | Criticality | Failure Scenario | Degraded Mode Behavior | Recovery Action |
|---|---|---|---|---|
| **SQLite Store** (`CLOUD_DB_PATH`) | Critical | File lock timeout or disk full condition. | Read operations serve cached state; write operations fail closed (`HTTP 503`). Server refuses corrupted startup. | Rotate WAL, vacuum database, or restore from snapshot. |
| **Edge Gateway** (`pkg/gateway`) | Critical | Host proxy process termination or port conflict. | Workloads remain running locally on allocated loopback ports; external routing halts. | Supervisor automatically restarts gateway listener; routes re-register dynamically. |
| **Auth Service** (Lateral Peer) | Medium | Auth platform (`krewire/auth`) unreachable. | Existing valid sessions continue using cached JWKS public keys. New logins fail with `HTTP 401`. | Fall back to local PAT bearer token authentication or recovery admin key. |
| **Workload Process** (Supervised) | Low (Isolated) | Tenant application crashes or exits unexpectedly. | Other tenants unaffected. Supervisor records exit code, attempts exponential restart, and marks failed after 3 crashes. | Check deployment logs via `/api/v1/projects/:id/logs`; redeploy artifact. |

---

## 4. Backup & Disaster Recovery Architecture

### 4.1 Backup Scope & Assets
1. **Control Plane State Database**:
   - Location: `CLOUD_DB_PATH` (default `/var/lib/krewire-cloud/cloud.db`).
   - Contents: Tenants, projects, deployment history, active port mappings, custom domain routes, and environment secrets.
   - Mechanism: SQLite online zero-lock snapshot via `VACUUM INTO '<destination>'`.
2. **Compiled Deployment Artifacts**:
   - Location: `/var/lib/krewire-cloud/artifacts/<deployment_id>/<binary>`.
   - Contents: Single static pure-Go binaries with cryptographic SHA-256 checksums.

### 4.2 Backup Schedule & Retention Policy
- **Automated Cadence**: Automated daily snapshot at 02:00 UTC. Pre-migration backup triggered automatically before schema migrations.
- **Retention**: 30 rolling daily snapshots on local disk; off-site mirror synced to encrypted object storage.
- **Integrity Validation**: Automated SHA-256 checksum generated and stored in `<backup>.sha256` alongside every backup file.

---

## 5. Verified Disaster Recovery Drill Protocol

The disaster recovery and restore procedure is verified by automated integration tests (`cloud/pkg/api/backup_drill_test.go`):

### 5.1 Drill Lifecycle Steps
1. **Online Snapshot Generation**:
   ```sql
   VACUUM INTO '/var/backups/krewire-cloud/cloud_snapshot_20261121.db';
   ```
2. **Catastrophic Failure Simulation**:
   - Primary cloud server process terminated.
   - Primary database file unlinked/corrupted.
3. **Environment Reconstruction**:
   - Backup file restored to designated `CLOUD_DB_PATH`.
   - Standby cloud server started with `--restore` enabled.
4. **Automated Workload Restoration**:
   - `s.RestoreWorkloads(ctx)` inspects `ListRestoreTargets()`.
   - Validates each deployment binary against recorded SHA-256 hash.
   - Allocates new dynamic loopback ports (avoiding port collisions).
   - Executes health probes (`GET /` or TCP connect within 30s timeout).
   - Atomically binds incoming host routes in `gateway.Router`.
5. **Functional Verification**:
   - Restored applications respond with `HTTP 200 OK` and correct environment variables.

### 5.2 Recorded Automated Drill Evidence
- **Test Suite**: `TestDisasterRecovery_OnlineBackupAndRestoreDrill`
- **Result**: **PASS** (Execution time: 0.58s)
- **Artifact Verification**: 100% SHA-256 cryptographic match.
- **Fail-Closed Verification**: `TestDisasterRecovery_DegradedModeAndMissingDependency` verified that missing or corrupted artifacts are marked `failed` and return `HTTP 404 Not Found` rather than hanging or leaking routes.

---

## 6. Incident Runbooks

### Runbook 1: Control Plane Unresponsive / High Error Rate (`SLI-01` Breach)
1. **Detection**: Alert fires for `Error rate > 0.1% for 5 min` or health probe timeout.
2. **Diagnosis**:
   ```bash
   # Check service process status
   ps aux | grep krewire-cloud-server
   # Inspect recent supervisor and API error logs
   journalctl -u krewire-cloud -n 100 --no-pager
   # Verify SQLite database connectivity and integrity
   sqlite3 /var/lib/krewire-cloud/cloud.db "PRAGMA integrity_check;"
   ```
3. **Mitigation**:
   - If SQLite lock is stuck: stop service, verify no orphan process holds `.db-wal`, restart service.
   - If memory limit exceeded: restart service (`systemctl restart krewire-cloud`).

### Runbook 2: Node Failure & Complete Disaster Recovery
1. **Detection**: Host hardware failure or unrecoverable disk crash.
2. **Recovery Execution**:
   ```bash
   # 1. Provision replacement node and install krewire-cloud-server
   sudo apt-get install -y krewire-cloud-server
   
   # 2. Retrieve latest valid backup snapshot and verify checksum
   cp /mnt/backups/cloud_snapshot_latest.db /var/lib/krewire-cloud/cloud.db
   sha256sum -c /mnt/backups/cloud_snapshot_latest.db.sha256
   
   # 3. Synchronize deployment build artifacts
   rsync -avz /mnt/backups/artifacts/ /var/lib/krewire-cloud/artifacts/
   
   # 4. Start cloud service with restore enabled
   systemctl start krewire-cloud
   
   # 5. Verify restored workload statuses
   curl -s http://127.0.0.1:8080/api/v1/health
   journalctl -u krewire-cloud | grep "restore: project"
   ```

### Runbook 3: Corrupt or Missing Deployment Artifact
1. **Detection**: `restore: project <id> deployment <id> failed: build artifact does not match SHA-256`.
2. **Diagnosis**: Artifact was modified, deleted, or partially written.
3. **Mitigation**:
   - Route fails closed (safe behavior, returns `404`).
   - Trigger a fresh deployment from git commit via CLI:
     ```bash
     krew deploy --project <project_slug> --commit <commit_sha>
     ```
