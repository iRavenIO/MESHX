# Phase 9: Client Systems & Operator Interfaces - Architecture

**Version**: Phase 9 Design v1
**Date**: 2026-01-27
**Status**: DESIGN PHASE (Not Yet Implemented)

---

## Table of Contents

1. [Phase Transition Context](#phase-transition-context)
2. [Core Principle](#core-principle)
3. [Trust Boundaries](#trust-boundaries)
4. [System Architecture](#system-architecture)
5. [Component Specifications](#component-specifications)
6. [Data Flow Diagrams](#data-flow-diagrams)
7. [Interface Contracts](#interface-contracts)
8. [Security Properties](#security-properties)

---

## Phase Transition Context

### What Phase 8 Delivered (FROZEN)

Phase 8 implemented the **immutable zero-trust core**:

- ✅ Identity verification with Ed25519 certificates
- ✅ Session enforcement (fail-closed)
- ✅ Hybrid recovery (cache + peer suggestions)
- ✅ Fire-and-forget observability
- ✅ No central dependencies at runtime

**Phase 8 Status**: COMPLETE, FROZEN, READ-ONLY

### What Phase 9 Adds (NEW)

Phase 9 builds **client systems and operator interfaces** on top of Phase 8:

- Client bootstrap (enrollment, key storage, lifecycle)
- Client runtime (network participation, profile consumption)
- Admin panel (local-only, certificate issuance, policy generation)
- Operator UX (warnings, confirmations, audit visibility)

**Critical Constraint**: Phase 9 CANNOT modify Phase 8 core logic.

---

## Core Principle

> **Clients adapt to the core — the core never adapts to clients.**

Phase 8 defines the enforcement model. Phase 9 clients must conform to it.

### What This Means

- Clients CONSUME Phase 8 enforcement (they do NOT configure it)
- Clients RECEIVE certificates from admin (they do NOT self-issue)
- Clients PARTICIPATE in the network (they do NOT control it)
- Admin GENERATES policies (clients execute them verbatim)

### What This Prevents

- Client-side bypasses of enforcement
- Client-driven policy changes
- Adaptive client behavior outside config bounds
- Centralization via client coordination

---

## Trust Boundaries

### Boundary 1: Phase 8 Core ↔ Client Runtime

```
┌─────────────────────────────────────────┐
│         PHASE 8 CORE (TRUSTED)          │
│  - SessionGuard                         │
│  - RecoveryManager                      │
│  - Identity verification                │
│  - Metrics (read-only)                  │
└─────────────────────────────────────────┘
              ↕ (Trust Boundary)
┌─────────────────────────────────────────┐
│      CLIENT RUNTIME (UNTRUSTED)         │
│  - Enrollment bundle consumption        │
│  - Profile execution                    │
│  - Network participation                │
└─────────────────────────────────────────┘
```

**Enforcement**:
- Client CANNOT call SessionGuard.AdmitSession() directly
- Client CANNOT modify recovery logic
- Client CANNOT emit metrics that affect decisions
- Client RECEIVES enforcement decisions, does NOT make them

**How Enforced**:
- Phase 8 core is a separate package with controlled exports
- Client uses Phase 8 via **read-only API surface**
- No reflection, no unsafe, no FFI bypass

---

### Boundary 2: Admin Panel ↔ Network

```
┌─────────────────────────────────────────┐
│      ADMIN PANEL (LOCAL ONLY)           │
│  - Runs on operator's machine           │
│  - NO network connectivity              │
│  - Generates artifacts offline          │
└─────────────────────────────────────────┘
              ↕ (Air Gap)
┌─────────────────────────────────────────┐
│         MESHX NETWORK (RUNTIME)         │
│  - Gossip propagation                   │
│  - Peer discovery                       │
│  - Message routing                      │
└─────────────────────────────────────────┘
```

**Enforcement**:
- Admin panel DOES NOT connect to network
- Certificates are generated OFFLINE
- Operator manually transfers artifacts (USB, secure channel)
- No "deploy to network" automation

**How Enforced**:
- Admin panel binary has NO network imports
- Compilation flag prevents network code
- Audit logs show local-only operation

---

### Boundary 3: Client ↔ Admin

```
┌─────────────────────────────────────────┐
│           ADMIN (AUTHORITY)             │
│  - Holds admin private key              │
│  - Issues certificates                  │
│  - Revokes certificates                 │
└─────────────────────────────────────────┘
              ↕ (Authority Boundary)
┌─────────────────────────────────────────┐
│          CLIENT (SUBJECT)               │
│  - RECEIVES certificate                 │
│  - CANNOT self-issue                    │
│  - CANNOT modify certificate            │
└─────────────────────────────────────────┘
```

**Enforcement**:
- Clients do NOT have admin private key
- Clients CANNOT sign certificates
- All certificates verified by Phase 8 core
- Invalid certificates = denied by SessionGuard

**How Enforced**:
- Certificate verification in Phase 8 (frozen)
- No client code path to certificate generation
- Admin key stored offline, never on network nodes

---

## System Architecture

### High-Level Component View

```
┌──────────────────────────────────────────────────────────────────┐
│                      PHASE 9 COMPONENTS                          │
├──────────────────────────────────────────────────────────────────┤
│                                                                  │
│  ┌─────────────────┐       ┌──────────────────┐                │
│  │  CLIENT NODE    │       │   ADMIN PANEL    │                │
│  │  (Relay/Exit)   │       │  (Offline Tool)  │                │
│  ├─────────────────┤       ├──────────────────┤                │
│  │ - Bootstrap     │       │ - Cert Gen       │                │
│  │ - Key Storage   │       │ - Policy Gen     │                │
│  │ - Profile Exec  │       │ - Visibility UI  │                │
│  │ - Network Part. │       │ - Audit Logs     │                │
│  └─────────────────┘       └──────────────────┘                │
│         ↕                           ↕                           │
│  ┌─────────────────────────────────────────────┐               │
│  │         PHASE 8 CORE (READ-ONLY)            │               │
│  │  - SessionGuard, Recovery, Metrics          │               │
│  └─────────────────────────────────────────────┘               │
│                                                                  │
└──────────────────────────────────────────────────────────────────┘
```

---

## Component Specifications

### Component 1: Client Bootstrap System

**Purpose**: Securely onboard new client nodes using enrollment bundles.

**Inputs**:
- Enrollment bundle (admin-signed, contains: certificate, private key, seed list, config)
- Local passphrase (for key encryption)

**Outputs**:
- Encrypted key storage on disk
- Node identity loaded into Phase 8 core
- Ready to participate in network

**Trust Model**:
- Enrollment bundle MUST be signed by admin private key
- Bundle signature verified before extraction
- Private key encrypted at rest with user passphrase
- No network communication during bootstrap

**Security Properties**:
- Bundle tampering detected (signature check)
- Private key never stored in plaintext
- Passphrase never logged or stored
- Bootstrap failure = abort (no fallback)

**Non-Goals**:
- Auto-enrollment (operator must create bundle manually)
- Key recovery (lost passphrase = lost identity)
- Online enrollment (all offline)

---

### Component 2: Client Runtime

**Purpose**: Execute network participation using Phase 8 core.

**Responsibilities**:
- Load identity from encrypted storage
- Initialize Phase 8 core (SessionGuard, Recovery, Metrics)
- Consume behavior profile (normal or crisis mode)
- Participate in gossip, routing, and data plane

**Does NOT**:
- Modify enforcement logic
- Generate new certificates
- Adapt behavior beyond config bounds
- Coordinate with other clients

**Profile Consumption**:
- Profiles are admin-signed JSON files
- Profiles specify: degree targets, routing behavior, queue sizes
- Clients execute profiles verbatim (no interpretation)
- Invalid profile = reject and halt

**Phase 8 Integration**:
```go
// Client initializes Phase 8 core
node := phase8.NewNode(identity, config, logger)

// Client USES Phase 8 enforcement (read-only)
decision := node.CheckSession(peerID)

// Client CANNOT modify Phase 8
// node.sessionGuard = nil  // ← Compile error (private field)
```

---

### Component 3: Admin Panel (Offline Tool)

**Purpose**: Provide operators with safe, local-only tooling for network management.

**Capabilities**:
- **Certificate Management**: Issue, view, revoke certificates
- **Policy Generation**: Create behavior profiles (normal/crisis)
- **Network Visibility**: View nodes (role, region, health) via exported metrics
- **Audit Logs**: Track all admin actions locally

**UI Structure**:
```
┌────────────────────────────────────────┐
│         MESHX Admin Panel              │
├────────────────────────────────────────┤
│  1. Certificate Management             │
│     - Issue New Certificate            │
│     - Revoke Certificate               │
│     - View Active Certificates         │
│                                        │
│  2. Policy Management                  │
│     - Create Behavior Profile          │
│     - Sign Profile                     │
│     - Export for Distribution          │
│                                        │
│  3. Network Visibility (READ-ONLY)     │
│     - Import Metrics Export            │
│     - View Node Health                 │
│     - View Session Stats               │
│                                        │
│  4. Audit Log (LOCAL)                  │
│     - View All Admin Actions           │
│     - Export Audit Trail               │
└────────────────────────────────────────┘
```

**Critical Safety Features**:
- **No Network Access**: Panel cannot connect to network
- **Physical Confirmations**: Revocation requires typing node ID
- **Explicit Warnings**: Dangerous actions have multi-step confirmation
- **Offline Operation**: All operations work air-gapped

**Data Exchange**:
- **Input**: Metrics exports (JSON/CSV from nodes via USB/secure channel)
- **Output**: Certificates, profiles, revocations (files, not network push)

---

### Component 4: Enrollment Bundle Format

**Purpose**: Securely package identity for client distribution.

**Bundle Structure**:
```json
{
  "version": "1",
  "bundle_id": "uuid",
  "issued_at": "2026-01-27T00:00:00Z",
  "expires_at": "2027-01-27T00:00:00Z",

  "certificate": {
    "node_id": "hex(sha256(pubkey))",
    "public_key": "base64(ed25519_public)",
    "private_key": "base64(ed25519_private_encrypted)",
    "allowed_roles": ["relay"],
    "platform": "linux-amd64",
    "region": "region_eu_west",
    "cert_expiry": "2027-01-27T00:00:00Z",
    "admin_signature": "base64(ed25519_sig)"
  },

  "network_config": {
    "seed_nodes": [
      "seed1.example.com:8443",
      "seed2.example.com:8443"
    ],
    "bootstrap_profile": "normal_v1",
    "metrics_endpoint": "localhost:9090"
  },

  "bundle_signature": "base64(ed25519_sig_of_entire_bundle)"
}
```

**Security Properties**:
- Bundle signature covers entire bundle (prevents tampering)
- Private key encrypted with operator-provided passphrase
- Expiry enforced by Phase 8 SessionGuard
- Bundle is single-use (not reusable across nodes)

**Distribution Model**:
- Operator generates bundle offline
- Operator transfers bundle to target machine (USB, SSH, etc.)
- Client consumes bundle once, then deletes it
- No bundle reuse (each node gets unique bundle)

---

### Component 5: Key Storage

**Purpose**: Securely store client identity on disk.

**Storage Format**:
```
~/.meshx/
├── identity.enc          # Encrypted Ed25519 private key
├── identity.pub          # Ed25519 public key (plaintext OK)
├── certificate.json      # Admin-signed certificate
└── config.json           # Node configuration
```

**Encryption**:
- Private key encrypted with **AES-256-GCM**
- Key derivation: **PBKDF2(passphrase, salt=node_id, iterations=100k)**
- Nonce stored with ciphertext
- Auth tag verified on every decrypt

**Access Control**:
- Files owned by node user only (chmod 600)
- No world-readable permissions
- Passphrase NEVER stored (user must provide on startup)

**Threat Model**:
- ✅ Protects against disk theft (encrypted at rest)
- ✅ Protects against casual inspection
- ❌ Does NOT protect against memory dumps (passphrase in RAM)
- ❌ Does NOT protect against compromised node OS

---

### Component 6: Behavior Profiles

**Purpose**: Admin-controlled configuration for client behavior.

**Profile Structure**:
```json
{
  "profile_id": "normal_v1",
  "profile_type": "normal",
  "created_at": "2026-01-27T00:00:00Z",

  "gossip": {
    "target_degree": 8,
    "max_degree": 12,
    "fanout": 3,
    "gossip_interval_ms": 5000
  },

  "recovery": {
    "enabled": true,
    "min_peer_threshold": 3,
    "max_cycles_per_round": 5
  },

  "routing": {
    "max_concurrent_flows": 100,
    "chunk_size_bytes": 1024,
    "queue_depth": 1000
  },

  "admin_signature": "base64(ed25519_sig)"
}
```

**Crisis Profile** (Different Behavior):
```json
{
  "profile_id": "crisis_v1",
  "profile_type": "crisis",

  "gossip": {
    "target_degree": 4,    // Lower degree (less bandwidth)
    "max_degree": 6,
    "fanout": 2,
    "gossip_interval_ms": 10000  // Slower gossip
  },

  "recovery": {
    "enabled": true,
    "min_peer_threshold": 2,  // Lower threshold
    "max_cycles_per_round": 10  // More attempts
  },

  "routing": {
    "max_concurrent_flows": 50,  // Lower capacity
    "chunk_size_bytes": 512,      // Smaller chunks
    "queue_depth": 500
  }
}
```

**Profile Switching**:
- Operator broadcasts new profile via gossip
- Clients verify admin signature
- Clients apply new profile (bounded changes only)
- No client-side decision to switch (admin-controlled)

**Security Properties**:
- Profiles are admin-signed (verified before application)
- Profiles CANNOT disable enforcement
- Profiles CANNOT modify Phase 8 core
- Invalid profile = rejected and logged

---

## Data Flow Diagrams

### Flow 1: Client Enrollment

```
┌─────────────┐
│   OPERATOR  │
└──────┬──────┘
       │ 1. Generate enrollment bundle (offline)
       ↓
┌─────────────────┐
│  ADMIN PANEL    │
│  - Create cert  │
│  - Sign bundle  │
└──────┬──────────┘
       │ 2. Transfer bundle (USB/SSH)
       ↓
┌─────────────────┐
│  CLIENT NODE    │
│  - Verify sig   │
│  - Decrypt key  │
│  - Store locally│
└──────┬──────────┘
       │ 3. Initialize Phase 8 core
       ↓
┌─────────────────┐
│  PHASE 8 CORE   │
│  - Load identity│
│  - Start enforce│
└─────────────────┘
```

**Trust Flow**:
- Admin generates trust (certificate)
- Client receives trust (bundle)
- Phase 8 enforces trust (SessionGuard)

**Attack Surface**:
- Bundle transfer (mitigated by signature verification)
- Passphrase entry (mitigated by local-only operation)
- Key storage (mitigated by encryption at rest)

---

### Flow 2: Network Participation

```
┌─────────────────┐
│  CLIENT NODE    │
└──────┬──────────┘
       │ 1. Load identity + profile
       ↓
┌─────────────────┐
│  PHASE 8 CORE   │
│  - SessionGuard │
│  - Recovery     │
└──────┬──────────┘
       │ 2. Connect to seeds
       ↓
┌─────────────────┐
│   SEED NODES    │
│  - Handshake    │
│  - Verify cert  │
└──────┬──────────┘
       │ 3. Session admitted
       ↓
┌─────────────────┐
│  MESHX NETWORK  │
│  - Gossip       │
│  - Routing      │
└─────────────────┘
```

**Trust Flow**:
- Client proves identity (certificate)
- Seed verifies identity (Phase 8 SessionGuard)
- Session admitted only if certificate valid

**Attack Surface**:
- Seed impersonation (mitigated by mutual authentication)
- MitM during handshake (mitigated by TLS + identity binding)
- Compromised client (mitigated by Phase 8 enforcement on ALL nodes)

---

### Flow 3: Admin Panel Visibility

```
┌─────────────────┐
│  CLIENT NODES   │
│  - Export metrics│
└──────┬──────────┘
       │ 1. Periodic metrics export (to file)
       ↓
┌─────────────────┐
│  OPERATOR       │
│  - Collect files│
│  - Transfer USB │
└──────┬──────────┘
       │ 2. Import into admin panel
       ↓
┌─────────────────┐
│  ADMIN PANEL    │
│  - Parse metrics│
│  - Display UI   │
└─────────────────┘
```

**Trust Flow**:
- Nodes export metrics (read-only, no PII)
- Operator manually collects (air gap preserved)
- Admin panel displays (no network access)

**Attack Surface**:
- Metrics tampering (mitigated by read-only use, not authoritative)
- File exfiltration during transfer (operator responsibility)

---

## Interface Contracts

### Contract 1: Phase 8 Core → Client Runtime

**Exported API** (Phase 8 provides to clients):

```go
// Node initialization (client calls once on startup)
func NewNode(identity *Identity, config *Config, logger *zap.Logger) (*Node, error)

// Node lifecycle (client manages)
func (n *Node) Start() error
func (n *Node) Stop() error

// Session queries (client can read, not write)
func (n *Node) GetActivePeers() []NodeID
func (n *Node) GetPeerCount() int

// Message sending (client uses for application data)
func (n *Node) SendMessage(peerID NodeID, data []byte) error

// Metrics access (client can export, not modify)
func (n *Node) ExportMetrics() ([]byte, error)
```

**NOT Exported** (clients CANNOT access):
```go
// SessionGuard internals (private)
type SessionGuard struct { /* private fields */ }

// Recovery internals (private)
type RecoveryManager struct { /* private fields */ }

// Direct admission (not exposed)
func (sg *SessionGuard) AdmitSession(...) // ← private
```

**Enforcement**:
- Go package visibility (internal vs exported)
- No reflection allowed (compile-time check)
- API surface documented and frozen

---

### Contract 2: Admin Panel → Operator

**Admin Panel CLI**:

```bash
# Certificate management
meshx-admin cert issue --role relay --region eu_west --out cert.json
meshx-admin cert revoke --cert-id <id> --reason "compromised" --out revoke.json
meshx-admin cert list

# Bundle generation
meshx-admin bundle create --cert cert.json --seeds seeds.txt --out bundle.enc

# Policy management
meshx-admin profile create --type normal --out normal_v1.json
meshx-admin profile sign --profile normal_v1.json --out normal_v1.signed.json

# Visibility
meshx-admin visibility import --metrics metrics.json
meshx-admin visibility show

# Audit
meshx-admin audit log
meshx-admin audit export --out audit.csv
```

**Safety Features**:
- All dangerous operations require `--confirm` flag
- Revocations require typing node ID (no copy-paste)
- Audit log includes operator identity + timestamp
- No "undo" (all actions are final)

---

## Security Properties

### Property 1: Client Compromise Does Not Weaken Network

**Threat**: Attacker compromises a client node.

**Mitigations**:
- Compromised client CANNOT bypass Phase 8 enforcement
- Compromised client CANNOT issue fake certificates
- Compromised client CANNOT disable other nodes
- Compromised client's traffic is still encrypted and verified

**Limits**:
- Admin MUST revoke compromised node's certificate
- Revocation propagates via gossip (eventual consistency)
- Compromised node can participate until revocation received

**Invariant**: One bad client ≠ compromised network

---

### Property 2: Admin Panel Compromise Does Not Grant Network Access

**Threat**: Attacker compromises admin panel machine.

**Mitigations**:
- Admin panel has NO network connectivity
- Admin private key stored offline (HSM recommended)
- Certificates are files (not pushed to network)
- Attacker gains ability to issue certs, but NOT deploy them

**Limits**:
- If admin key stolen, attacker CAN issue certs offline
- Operator MUST rotate admin key if compromise detected

**Invariant**: Admin panel ≠ network control (air gap preserved)

---

### Property 3: Enrollment Bundle Theft is Bounded

**Threat**: Attacker steals enrollment bundle.

**Mitigations**:
- Private key in bundle is encrypted with passphrase
- Bundle has expiry (limited time window)
- Bundle is single-use (not reusable)
- Operator SHOULD delete bundle after use

**Limits**:
- If passphrase weak, attacker can decrypt key
- If bundle not deleted, theft risk persists

**Recommendation**: Bundles transferred via secure channel, deleted immediately after use.

---

### Property 4: Profile Switching Cannot Disable Enforcement

**Threat**: Attacker pushes malicious profile to disable enforcement.

**Mitigations**:
- Profiles MUST be admin-signed
- Profiles CANNOT modify Phase 8 core
- Profile values are bounded (min/max enforced)
- Invalid profile = rejected and logged

**Example**:
```json
{
  "recovery": {
    "enabled": false  // ← Client rejects (enforcement required)
  }
}
```

**Invariant**: Profile switching ≠ enforcement bypass

---

## Conclusion

Phase 9 architecture is designed to:

✅ **Preserve Phase 8 guarantees** (zero-trust, fail-closed, no central dependencies)
✅ **Provide client onboarding** (enrollment bundles, key storage)
✅ **Enable operator control** (admin panel, local-only)
✅ **Prevent client-side bypasses** (read-only API, bounded profiles)

**Next Steps**: Detailed sprint planning for Phase 9 implementation.
