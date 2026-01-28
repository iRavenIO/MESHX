# Phase 12 — MESHX-Manager Architecture

## Overview

MESHX-Manager is a **local-only operator panel** delivered as a single Go binary. It orchestrates the full operator workflow (key setup → enrollment → artifact issuance → distribution helpers → activation → observability) without introducing new authority, network exposure, or autonomous actions.

```
sudo ./meshx-manager --data-dir /opt/meshx/manager
```

Panel accessible at: `http://127.0.0.1:9090`

---

## Non-Negotiable Invariants

| # | Invariant | Enforcement |
|---|-----------|-------------|
| 1 | Loopback-only | `validateLoopback()` rejects non-127.0.0.1 at config time. `loopbackListener` rejects non-loopback at `accept()` level. |
| 2 | No new authority | Manager only composes existing Phase 8–11 libraries. It never signs, activates, or propagates artifacts autonomously. |
| 3 | Phase 8–11 frozen | Manager package imports Phase 8–11 as read-only consumers. No modifications to prior packages. |
| 4 | YubiKey for signing | Any action producing authority artifacts requires YubiKey touch (Sprint 2). |
| 5 | Deterministic + auditable | Every operation → audit entry + artifact OR explicit error. Audit log is append-only NDJSON. |
| 6 | No auto-activation | No `/activate`, `/propagate`, `/push` endpoints exist. Activation is always explicit operator command. |

---

## Binary Structure

```
cmd/meshx-manager/main.go          Entry point, flag parsing, signal handling
manager/
  server.go                        Loopback HTTP server, route registration
  server_test.go                   Loopback enforcement, no-mutation, no-auto-activation tests
  audit/
    audit.go                       Append-only NDJSON audit logger
    audit_test.go                  Ordered, complete, immutable, permission tests
  store/
    registry.go                    Local JSON node registry (atomic writes)
    registry_test.go               CRUD, persistence, validation, permission tests
  ui/
    render.go                      Deterministic HTML rendering (no JS)
  workflows/                       (Sprint 2+) Wrappers around meshx-admin / meshx-activate
  yubikey/                         (Sprint 2+) Touch-required operations
```

---

## HTTP Routes (Sprint 1)

| Route | Method | Purpose | Mutates State? |
|-------|--------|---------|----------------|
| `/` | GET | Dashboard landing page | No |
| `/nodes` | GET | Node registry listing | No |
| `/audit` | GET | Audit log viewer | No |
| `/health` | GET | Liveness check | No |

Sprint 2 will add POST endpoints for node creation, artifact issuance, etc. — all gated by confirmation gates.

---

## Audit Log

- **File:** `<data-dir>/audit.log`
- **Format:** NDJSON (one JSON object per line)
- **Mode:** Append-only (`O_APPEND`). No truncation path in application code.
- **Permissions:** `0600` (owner read/write only)
- **Fields:** `timestamp`, `actor`, `action`, `detail`, `node_name`, `outcome`, `error`
- **Outcomes:** `success`, `error`, `denied`

Every write, read, and operation attempt produces exactly one entry.

---

## Node Registry

- **File:** `<data-dir>/node_registry.json`
- **Format:** JSON with version field
- **Writes:** Atomic (write to `.tmp`, then `rename`)
- **Permissions:** `0600`
- **Fields per node:** `name`, `role`, `platform`, `region` (country-level), `endpoints`, `notes`, `enrollment_status`, `created_at`, `updated_at`

### Enrollment Status Lifecycle

```
not_enrolled → artifact_created → ingested → activated
                                            ↘ revoked
```

### Valid Roles

`client`, `relay`, `exit`, `observer`, `admin`

---

## Security Design

### Loopback Enforcement (two layers)

1. **Config validation:** `validateLoopback()` parses the bind address and rejects anything that isn't `127.0.0.1` or `::1`.
2. **Accept-level filter:** `loopbackListener` wraps the TCP listener. Every accepted connection's `RemoteAddr` is checked. Non-loopback connections are `Close()`d before any HTTP processing.

### No Mutation Guarantee

- All current endpoints are GET-only (read).
- The server has no reference to activation pipelines, runtime state, or network interfaces.
- Tests explicitly verify that no forbidden endpoints exist (`/activate`, `/propagate`, `/push`, `/deploy`).

### HTTP Hardening

- `ReadTimeout`: 5s
- `WriteTimeout`: 10s
- `IdleTimeout`: 30s
- No keep-alive beyond idle timeout.

---

## Phase Boundaries

```
Phase 8–11:  All packages READ-ONLY. No imports into manager write back.
Phase 12:    manager/, cmd/meshx-manager/, docs/PHASE_12_*.md — NEW CODE ONLY
```

---

## Sprint Plan

| Sprint | Scope | Status |
|--------|-------|--------|
| 1 | Skeleton + Safety (server, audit, registry, UI, tests) | ✓ Complete |
| 2 | YubiKey + Authority Workflows | Pending |
| 3 | Activation Orchestration | Pending |
| 4 | Observability + Operator Experience | Pending |
