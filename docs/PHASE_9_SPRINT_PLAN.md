# Phase 9: Client Systems & Operator Interfaces - Sprint Plan

**Version**: Phase 9 Design v1
**Date**: 2026-01-27
**Status**: DESIGN PHASE (Execution Pending)

---

## Sprint Overview

Phase 9 is divided into **4 controlled sprints**:

| Sprint | Focus | Duration Estimate | Risk Level |
|--------|-------|-------------------|------------|
| Sprint 1 | Client Bootstrap & Identity | 2-3 weeks | MEDIUM |
| Sprint 2 | Client Runtime Integration | 2-3 weeks | HIGH |
| Sprint 3 | Admin Panel (Read-Only) | 2 weeks | LOW |
| Sprint 4 | Admin Panel (Controlled Actions) | 2-3 weeks | HIGH |

**Total Estimated Duration**: 8-11 weeks

---

## Sprint 1: Client Bootstrap & Identity

### Objective

Implement secure client onboarding using admin-signed enrollment bundles.

### Scope

**IN SCOPE**:
- Enrollment bundle format (JSON schema)
- Bundle signature verification
- Private key encryption/decryption (AES-256-GCM + PBKDF2)
- Local key storage (~/.meshx/)
- Bootstrap CLI tool
- Bundle generation (admin-side)

**OUT OF SCOPE**:
- Network participation (Sprint 2)
- Auto-enrollment (explicitly forbidden)
- Key recovery mechanisms
- Online enrollment

### Deliverables

#### 1.1: Enrollment Bundle Format

**File**: `pkg/enrollment/bundle.go`

```go
type EnrollmentBundle struct {
    Version     string              `json:"version"`
    BundleID    string              `json:"bundle_id"`
    IssuedAt    time.Time           `json:"issued_at"`
    ExpiresAt   time.Time           `json:"expires_at"`
    Certificate CertificateData     `json:"certificate"`
    NetworkConfig NetworkConfigData `json:"network_config"`
    Signature   []byte              `json:"bundle_signature"`
}

func (b *EnrollmentBundle) Verify(adminPubKey ed25519.PublicKey) error
func (b *EnrollmentBundle) IsExpired() bool
```

**Tests**:
- Valid bundle signature verification
- Invalid signature rejection
- Expired bundle rejection
- Tampered bundle detection

---

#### 1.2: Key Storage

**File**: `pkg/identity/keystorage.go`

```go
type KeyStorage struct {
    storageDir string
}

func (ks *KeyStorage) Save(privKey ed25519.PrivateKey, passphrase string) error
func (ks *KeyStorage) Load(passphrase string) (ed25519.PrivateKey, error)
func (ks *KeyStorage) Exists() bool
```

**Encryption**:
- AES-256-GCM for private key
- PBKDF2 for key derivation (100k iterations)
- Salt = SHA256(node_id)
- Nonce stored with ciphertext

**File Permissions**:
- `identity.enc`: chmod 600
- `identity.pub`: chmod 644
- `certificate.json`: chmod 644

**Tests**:
- Encrypt/decrypt roundtrip
- Wrong passphrase rejection
- File permission enforcement
- Concurrent access safety

---

#### 1.3: Bootstrap CLI

**File**: `cmd/meshx-bootstrap/main.go`

```bash
# Client bootstraps from bundle
meshx-bootstrap --bundle bundle.enc --passphrase-stdin

# Prompts:
# Enter passphrase: ****
# Verifying bundle signature...
# Decrypting private key...
# Saving identity to ~/.meshx/
# Bootstrap complete.
```

**Safety Features**:
- Passphrase from stdin only (never command line)
- Bundle deleted after successful bootstrap
- Verification before any writes
- Abort on any error (no partial state)

**Tests**:
- Valid bundle bootstrap
- Invalid bundle rejection
- Wrong passphrase handling
- Idempotency (re-bootstrap detection)

---

#### 1.4: Bundle Generation (Admin-Side)

**File**: `cmd/meshx-admin/cmd/bundle.go`

```bash
# Admin generates bundle
meshx-admin bundle create \
  --cert cert.json \
  --seeds seeds.txt \
  --profile normal_v1.json \
  --passphrase-stdin \
  --out bundle.enc

# Prompts:
# Enter passphrase for key encryption: ****
# Signing bundle...
# Bundle created: bundle.enc
```

**Security**:
- Admin key used for bundle signature
- Private key encrypted with user-provided passphrase
- Bundle has 1-year expiry (configurable)
- Single-use (bundle_id tracked)

**Tests**:
- Bundle creation with valid cert
- Bundle signature verification
- Expiry date enforcement
- Bundle_id uniqueness

---

### Acceptance Criteria

✅ Operator can generate enrollment bundle offline
✅ Client can bootstrap from bundle with passphrase
✅ Private key encrypted at rest (verified by inspection)
✅ Bundle tampering detected and rejected
✅ All file permissions correct (600/644)

### Risks

**MEDIUM**: Key storage security depends on passphrase strength
**Mitigation**: Enforce minimum passphrase length (12 chars), recommend using passphrase manager

**MEDIUM**: Bundle transfer security
**Mitigation**: Document secure transfer methods (SSH, USB), recommend deletion after use

---

## Sprint 2: Client Runtime Integration

### Objective

Integrate client with Phase 8 core for network participation.

### Scope

**IN SCOPE**:
- Client node initialization
- Phase 8 core integration (read-only API)
- Profile consumption (normal/crisis)
- Gossip participation
- Metrics export

**OUT OF SCOPE**:
- Modifying Phase 8 core (FORBIDDEN)
- Adaptive behavior beyond profiles
- Auto-discovery (uses seeds from bundle)
- Client coordination

### Deliverables

#### 2.1: Client Node Implementation

**File**: `cmd/meshx-client/main.go`

```go
func main() {
    // Load identity from storage
    identity, err := loadIdentity(passphrase)

    // Load profile
    profile, err := loadProfile(profilePath)

    // Initialize Phase 8 core (READ-ONLY API)
    node, err := phase8.NewNode(identity, profile.ToConfig(), logger)

    // Start node
    node.Start()

    // Run until signal
    <-shutdownChan
    node.Stop()
}
```

**Phase 8 Integration**:
```go
// Client USES Phase 8 core
type Phase8API interface {
    Start() error
    Stop() error
    SendMessage(peerID NodeID, data []byte) error
    GetActivePeers() []NodeID
    ExportMetrics() ([]byte, error)
}

// Client CANNOT access internals
// phase8.SessionGuard{} // ← Compile error (private)
```

**Tests**:
- Node startup with valid identity
- Node startup with invalid identity (rejected)
- Phase 8 core initialization
- Graceful shutdown

---

#### 2.2: Profile Execution

**File**: `pkg/client/profile.go`

```go
type Profile struct {
    ProfileID   string `json:"profile_id"`
    ProfileType string `json:"profile_type"` // normal, crisis
    Gossip      GossipConfig
    Recovery    RecoveryConfig
    Routing     RoutingConfig
    Signature   []byte `json:"admin_signature"`
}

func (p *Profile) Verify(adminPubKey ed25519.PublicKey) error
func (p *Profile) ToConfig() *phase8.Config
```

**Profile Validation**:
```go
// Bounded values enforced
func (p *Profile) Validate() error {
    if p.Gossip.TargetDegree < 3 || p.Gossip.TargetDegree > 20 {
        return errors.New("degree out of bounds")
    }
    if p.Recovery.MinPeerThreshold < 2 || p.Recovery.MinPeerThreshold > 10 {
        return errors.New("threshold out of bounds")
    }
    // ... all values bounded
}
```

**Profile Switching**:
- Client receives new profile via gossip
- Client verifies admin signature
- Client validates bounds
- Client applies (restart with new config)
- Invalid profile = rejected + logged

**Tests**:
- Valid profile verification
- Invalid signature rejection
- Out-of-bounds value rejection
- Profile switching

---

#### 2.3: Metrics Export

**File**: `pkg/client/metrics.go`

```go
func ExportMetricsToFile(node *phase8.Node, outputPath string) error {
    metricsData, err := node.ExportMetrics()
    // Write to JSON file
    return writeFile(outputPath, metricsData)
}
```

**Export Format**:
```json
{
  "node_id": "hex(first8bytes)",
  "exported_at": "2026-01-27T00:00:00Z",
  "active_sessions": 5,
  "recovery_active": false,
  "cache_sizes": {
    "identity": 50,
    "peer": 20
  },
  "counters": {
    "session_admission_total": {"admit": 100, "deny_*": 5},
    "recovery_attempts_total": {"success": 10, "failure": 1}
  }
}
```

**Privacy**:
- No peer IDs exported (only counts)
- No topology information
- Aggregate statistics only

**Tests**:
- Metrics export to file
- JSON format validation
- No PII in export

---

### Acceptance Criteria

✅ Client initializes with Phase 8 core
✅ Client participates in gossip
✅ Client consumes profiles (normal/crisis)
✅ Client exports metrics to file
✅ Phase 8 core remains read-only (verified by compilation)

### Risks

**HIGH**: Client runtime bugs could cause network instability
**Mitigation**: Extensive integration testing, gradual rollout (1 → 10 → 100 nodes)

**HIGH**: Profile bounds enforcement
**Mitigation**: Strict validation, reject any out-of-bounds profile

---

## Sprint 3: Admin Panel (Read-Only)

### Objective

Build local-only admin dashboard for network visibility (NO write operations yet).

### Scope

**IN SCOPE**:
- Local web UI (runs on operator's machine)
- Metrics import and visualization
- Certificate listing (read-only)
- Audit log viewing

**OUT OF SCOPE**:
- Certificate issuance (Sprint 4)
- Revocation (Sprint 4)
- Network connectivity (explicitly forbidden)
- Auto-deployment

### Deliverables

#### 3.1: Admin Panel UI

**Technology Stack**:
- Backend: Go HTTP server (local-only, no external network)
- Frontend: Static HTML/JS (no CDN dependencies, all bundled)
- Database: SQLite (local audit log)

**File**: `cmd/meshx-admin-panel/main.go`

```go
func main() {
    // Start HTTP server on localhost ONLY
    addr := "127.0.0.1:8080"
    http.ListenAndServe(addr, handler)
}
```

**Safety**:
- Bind to 127.0.0.1 ONLY (not 0.0.0.0)
- No external dependencies (all assets bundled)
- Compilation flag prevents non-localhost binding

**Tests**:
- Server binds to localhost only
- External access rejected
- All assets served from local filesystem

---

#### 3.2: Metrics Visualization

**UI Route**: `/metrics`

**Features**:
- Import metrics JSON files
- Display aggregate statistics
- Show node health (role, region, active sessions)
- Time-series graphs (if multiple exports)

**Data Flow**:
```
Operator collects metrics.json files from nodes (USB/SSH)
↓
Operator imports via UI: "Import Metrics"
↓
Panel parses JSON, stores in SQLite
↓
Panel displays graphs/tables
```

**Privacy**:
- No peer IDs displayed
- Aggregate counts only
- Region/role labels OK (no PII)

**Tests**:
- Import valid metrics JSON
- Display statistics correctly
- Reject malformed JSON

---

#### 3.3: Certificate Listing (Read-Only)

**UI Route**: `/certificates`

**Features**:
- List all issued certificates (from local DB)
- Show: node_id (first 8 bytes), role, region, issued_at, expires_at, status
- Filter by: role, region, status (active/expired/revoked)
- Search by node_id

**No Actions** (read-only in Sprint 3):
- Cannot issue
- Cannot revoke
- Cannot modify

**Tests**:
- List certificates
- Filter by status
- Search by node_id

---

#### 3.4: Audit Log Viewing

**UI Route**: `/audit`

**Features**:
- View all admin actions (cert issuance, revocations, profile creation)
- Filter by: action type, date range
- Export to CSV

**Audit Log Schema**:
```sql
CREATE TABLE audit_log (
    id INTEGER PRIMARY KEY,
    timestamp TEXT NOT NULL,
    operator TEXT NOT NULL,  -- System user who ran command
    action TEXT NOT NULL,    -- issue_cert, revoke_cert, create_profile
    target TEXT,             -- node_id, profile_id
    details TEXT,            -- JSON blob with action details
    result TEXT NOT NULL     -- success, failure
);
```

**Tests**:
- Audit entries created for all actions
- Export to CSV
- Filter by date range

---

### Acceptance Criteria

✅ Admin panel runs on localhost only
✅ Metrics import and visualization working
✅ Certificate listing (read-only) working
✅ Audit log viewable
✅ No network access (verified by code inspection + tests)

### Risks

**LOW**: UI bugs (non-security-critical in read-only mode)

---

## Sprint 4: Admin Panel (Controlled Actions)

### Objective

Add write operations to admin panel with explicit safety features.

### Scope

**IN SCOPE**:
- Certificate issuance UI
- Certificate revocation UI (with confirmations)
- Profile generation UI
- Bundle creation UI
- Audit trail for all actions

**OUT OF SCOPE**:
- Automated deployment (operator manually transfers artifacts)
- Batch operations (one cert at a time)
- Undo functionality (all actions final)

### Deliverables

#### 4.1: Certificate Issuance UI

**UI Route**: `/certificates/issue`

**Form Fields**:
- Role: [relay, exit] (dropdown, required)
- Region: [region_*] (dropdown, required)
- Platform: [linux-amd64, darwin-arm64, ...] (dropdown, required)
- Expiry: [1 year] (default), [2 years], [custom]

**Workflow**:
1. Operator fills form
2. Operator clicks "Issue Certificate"
3. Panel displays preview: "You are about to issue a certificate for: role=relay, region=eu_west, expires=2027-01-27"
4. Operator confirms: "Yes, Issue Certificate"
5. Panel generates cert, signs with admin key
6. Panel saves cert.json to Downloads folder
7. Panel logs action to audit log

**Safety Features**:
- Two-step confirmation (preview + confirm)
- Admin key required (passphrase prompt)
- Audit log entry
- Certificate file saved locally (not pushed to network)

**Tests**:
- Issue certificate with valid inputs
- Reject invalid inputs
- Audit log entry created
- Admin signature verified

---

#### 4.2: Certificate Revocation UI

**UI Route**: `/certificates/revoke`

**Workflow**:
1. Operator searches for certificate by node_id
2. Operator clicks "Revoke"
3. Panel displays WARNING: "Revocation is PERMANENT and IMMEDIATE. Type the node ID to confirm."
4. Operator types node ID manually (no copy-paste)
5. Operator confirms: "Yes, Revoke"
6. Panel generates revocation.json, signs with admin key
7. Panel saves revocation.json to Downloads folder
8. Panel logs action to audit log
9. Panel updates certificate status to "revoked" locally

**Safety Features**:
- **Explicit warning** (red text, large font)
- **Manual typing** of node ID (prevents accidental click)
- **No undo** (stated clearly in UI)
- **Audit log** with operator identity
- **Two-step confirmation**

**Revocation Format**:
```json
{
  "revocation_id": "uuid",
  "node_id": "hex(...)",
  "revoked_at": "2026-01-27T00:00:00Z",
  "reason": "operator-provided text",
  "admin_signature": "base64(...)"
}
```

**Tests**:
- Revoke certificate
- Wrong node ID typed = rejection
- Audit log entry created
- Revocation file signed correctly

---

#### 4.3: Profile Generation UI

**UI Route**: `/profiles/create`

**Form Fields**:
- Profile Type: [normal, crisis] (dropdown)
- Gossip Degree: [slider, 3-20]
- Recovery Threshold: [slider, 2-10]
- Routing Queue Depth: [slider, 100-2000]
- (other bounded parameters)

**Workflow**:
1. Operator selects profile type
2. Operator adjusts sliders (bounded values)
3. Operator clicks "Generate Profile"
4. Panel displays preview (JSON)
5. Operator confirms
6. Panel signs profile with admin key
7. Panel saves profile.json to Downloads folder
8. Panel logs action to audit log

**Safety Features**:
- All values bounded (min/max enforced)
- Preview before generation
- Admin signature required
- Audit log entry

**Tests**:
- Create normal profile
- Create crisis profile
- Out-of-bounds values rejected
- Profile signature verified

---

#### 4.4: Bundle Creation UI

**UI Route**: `/bundles/create`

**Form Fields**:
- Certificate: [select from issued certs]
- Profile: [select from profiles]
- Seed Nodes: [textarea, one per line]
- Passphrase: [password input]

**Workflow**:
1. Operator selects certificate
2. Operator selects profile
3. Operator enters seed node list
4. Operator enters passphrase for private key encryption
5. Operator clicks "Create Bundle"
6. Panel encrypts private key with passphrase
7. Panel signs bundle with admin key
8. Panel saves bundle.enc to Downloads folder
9. Panel logs action to audit log
10. Panel displays: "Bundle created. Transfer securely to target node. DELETE bundle after use."

**Safety Features**:
- Passphrase strength check (min 12 chars)
- Warning about secure transfer
- Warning to delete after use
- Audit log entry

**Tests**:
- Create bundle with valid inputs
- Weak passphrase rejected
- Bundle signature verified
- Audit log entry created

---

### Acceptance Criteria

✅ Operator can issue certificates via UI
✅ Operator can revoke certificates with explicit confirmations
✅ Operator can generate profiles via UI
✅ Operator can create enrollment bundles via UI
✅ All actions logged to audit trail
✅ All dangerous actions have multi-step confirmation

### Risks

**HIGH**: UX mistakes lead to accidental revocations
**Mitigation**: Manual typing confirmation, explicit warnings, audit trail

**HIGH**: Admin key exposure if panel compromised
**Mitigation**: Passphrase-protected admin key, local-only operation, HSM recommended

---

## Sprint Dependencies

```
Sprint 1 (Bootstrap)
  ↓
Sprint 2 (Client Runtime) ← depends on Sprint 1
  ↓
Sprint 3 (Admin Read-Only) ← independent of Sprint 1-2
  ↓
Sprint 4 (Admin Actions) ← depends on Sprint 3
```

**Parallelization Opportunity**:
- Sprint 1 and Sprint 3 can run in parallel (independent)
- Sprint 2 depends on Sprint 1
- Sprint 4 depends on Sprint 3

---

## Testing Strategy

### Unit Tests

- All components have unit tests
- Coverage target: >80%
- Focus on security-critical paths (signature verification, bounds checking)

### Integration Tests

- Sprint 2: Client + Phase 8 core integration
- Sprint 4: Admin panel + client enrollment flow

### E2E Tests

- Full flow: Bundle creation → Bootstrap → Network participation
- Crisis mode: Profile switch → Client behavior change
- Revocation: Issue cert → Revoke → Network rejection

### Security Tests

- Bundle tampering detection
- Invalid signature rejection
- Out-of-bounds profile rejection
- Phase 8 API boundary enforcement (compilation check)

---

## Rollout Plan

### Phase 9 Rollout Stages

1. **Sprint 1 Complete**: Enrollment system ready (operator can create bundles)
2. **Sprint 2 Complete**: Client runtime ready (limited deployment: 1-10 nodes)
3. **Sprint 3 Complete**: Admin panel read-only (operator visibility)
4. **Sprint 4 Complete**: Admin panel full (operator control)

### Production Readiness Checklist

- [ ] All sprint tests pass
- [ ] Security audit complete
- [ ] Operator documentation complete
- [ ] Incident response plan documented
- [ ] Admin key backup procedure documented
- [ ] Revocation propagation verified (E2E test)

---

## Success Metrics

### Sprint 1 Success

- Operator can generate enrollment bundles in <5 minutes
- Client bootstrap success rate: 100% (with valid bundle)
- Zero bundle signature bypasses (verified by tests)

### Sprint 2 Success

- Client connects to network within 30 seconds (with valid identity)
- Phase 8 core API boundary preserved (compilation check passes)
- Profile bounds enforced (100% rejection of out-of-bounds profiles)

### Sprint 3 Success

- Admin panel loads on localhost within 1 second
- Metrics import success rate: 100% (with valid JSON)
- Zero network access attempts (verified by audit)

### Sprint 4 Success

- Certificate issuance time: <2 minutes (operator workflow)
- Revocation confirmation workflow: 100% (no accidental revocations)
- Audit log completeness: 100% (all actions logged)

---

## Conclusion

Phase 9 sprint plan provides:

✅ **Clear execution path** (4 sprints, 8-11 weeks)
✅ **Controlled risk** (staged rollout, extensive testing)
✅ **Phase 8 preservation** (read-only API, no core modifications)
✅ **Operator safety** (explicit confirmations, audit trails)

**Next**: Threat Model (client-focused)
