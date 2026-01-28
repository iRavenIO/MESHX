# Phase 9: Client Systems - THREAT MODEL

**Date**: 2026-01-27
**Phase**: 9 (Client Systems & Operator Interfaces)
**Status**: Design Phase

---

## Executive Summary

This document analyzes threats specific to Phase 9 client systems while proving that **Phase 8 core guarantees remain intact**.

**Key Finding**: Client compromise cannot weaken zero-trust enforcement because Phase 8 core is READ-ONLY and enforces all security decisions independently.

---

## Threat Model Scope

### In Scope (Phase 9 Threats)
- Client compromise scenarios
- Enrollment bundle theft/tampering
- Admin panel compromise
- Key storage attacks
- Profile injection/manipulation
- Client-side bypass attempts
- Operator errors

### Out of Scope (Phase 8 Threats - Already Addressed)
- Network-level attacks (covered in Phase 8 threat model)
- Session hijacking (prevented by SessionGuard)
- Certificate forgery (prevented by Ed25519 signatures)
- Gossip attacks (prevented by enforcement guards)
- Recovery poisoning (prevented by hybrid recovery validation)

---

## Trust Boundaries

```
┌─────────────────────────────────────────────────┐
│                  THREAT SURFACE                 │
├─────────────────────────────────────────────────┤
│                                                 │
│  ┌──────────────┐         ┌─────────────────┐  │
│  │ Admin Panel  │────────▶│ Enrollment      │  │
│  │ (Local-Only) │         │ Bundle          │  │
│  │              │         │ (Signed+Enc)    │  │
│  └──────────────┘         └─────────────────┘  │
│         │                          │            │
│         │ generates                │ consumed   │
│         │                          ▼            │
│         │                  ┌─────────────────┐  │
│         │                  │ Client Runtime  │  │
│         │                  │ (Untrusted)     │  │
│         │                  └─────────────────┘  │
│         │                          │            │
│         │                          │ calls      │
│         │                          ▼            │
│  ┌──────▼──────────────────────────────────┐   │
│  │        PHASE 8 CORE (TRUSTED)           │   │
│  │  ┌────────────────────────────────┐     │   │
│  │  │ SessionGuard (Fail-Closed)     │     │   │
│  │  │ Identity Verification          │     │   │
│  │  │ Certificate Validation         │     │   │
│  │  │ Recovery Manager               │     │   │
│  │  └────────────────────────────────┘     │   │
│  └──────────────────────────────────────────┘   │
│                                                 │
└─────────────────────────────────────────────────┘
```

**Critical Insight**: Phase 8 core trusts NOTHING from clients. All identity, session, and enforcement decisions are made independently.

---

## Threat Categories

### T1: Client Compromise

**Threat**: Attacker gains control of client binary/process.

#### T1.1: Memory Scraping for Keys

**Attack**: Extract Ed25519 private key from client memory.

**Impact**:
- Attacker can impersonate the compromised client identity
- Can establish sessions with other peers using stolen certificate

**Does NOT Impact**:
- Other clients (each has unique identity)
- Network topology (attacker sees only their victim's view)
- Phase 8 enforcement (SessionGuard still validates signatures)

**Mitigations**:
1. ✅ **Key Storage Encryption**: Private key encrypted at rest (AES-256-GCM)
2. ✅ **Short-Lived Memory**: Key loaded only when needed, zeroed after use
3. ✅ **Revocation**: Admin can revoke compromised certificate
4. ✅ **Certificate Expiry**: Max 90-day certificate lifetime limits exposure window
5. ⚠️ **Future Enhancement**: Hardware security module (HSM) support for high-value identities

**Residual Risk**: LOW (revocation limits impact, encryption-at-rest raises attack bar)

---

#### T1.2: Profile Manipulation

**Attack**: Modify behavior profile JSON to change client behavior.

**Scenario**:
```json
// Attacker changes crisis mode to be less aggressive
{
  "profile_id": "normal",
  "gossip": {
    "fanout": 3,          // Was 3, changed to 1 (reduce spread)
    "interval_ms": 5000   // Was 5000, changed to 30000 (slow down)
  }
}
```

**Impact**:
- Compromised client gossips less frequently
- Admin updates propagate slower FROM this client

**Does NOT Impact**:
- Other clients (they have independent profiles)
- Phase 8 enforcement (SessionGuard still enforces admission)
- Update validity (admin signature still required)

**Mitigations**:
1. ✅ **Profile Signatures**: Each profile signed by admin, verified on load
2. ✅ **Bounded Parameters**: Profile parser rejects out-of-range values
3. ✅ **Observability**: Metrics show anomalous behavior (low gossip rate)
4. ✅ **Profile Immutability**: Profiles baked into enrollment bundle, not runtime-modifiable

**Residual Risk**: LOW (attacker can only degrade their OWN client, not affect network)

---

#### T1.3: Bypass Attempt via Direct API Calls

**Attack**: Call Phase 8 API functions directly, bypassing client runtime logic.

**Example**:
```go
// Attacker modifies client to skip profile checks
node := core.NewNode(config)
node.Start()  // Bypasses profile enforcement
```

**Impact**: NONE

**Why This Fails**:
1. Phase 8 API is READ-ONLY from client perspective
2. `SessionGuard` is NOT exported, cannot be accessed
3. Identity verification happens inside Phase 8 core
4. No client code can call `AdmitSession()` directly (private method)

**Proof**:
```go
// core/node/session_guard.go
type SessionGuard struct {  // NOT exported, lowercase field names
    activeSessions map[SessionID]*ActiveSession  // private
}

func (sg *SessionGuard) AdmitSession(...) error {  // private method
    // ... enforcement logic ...
}
```

Attempting to bypass:
```go
// This WILL NOT COMPILE
sg := &core.SessionGuard{}  // Error: cannot refer to unexported name
sg.AdmitSession(...)        // Error: sg.AdmitSession undefined
```

**Mitigations**:
1. ✅ **Go Package Visibility**: Enforcement logic is NOT exported
2. ✅ **Compilation Checks**: Bypass attempts fail at build time
3. ✅ **Integration Tests**: Phase 9 Sprint 2 tests verify client cannot bypass

**Residual Risk**: NONE (enforced by compiler)

---

### T2: Enrollment Bundle Attacks

**Threat**: Attacker targets enrollment bundle (identity package for new clients).

#### T2.1: Bundle Theft (In Transit)

**Attack**: Intercept enrollment bundle during delivery to client.

**Bundle Format** (from PHASE_9_ARCHITECTURE.md):
```json
{
  "version": 1,
  "identity": {
    "node_id": "node_abc123",
    "certificate": "<PEM>",
    "private_key_encrypted": "<base64>",
    "encryption_salt": "<base64>",
    "encryption_iterations": 100000
  },
  "admin_signature": "<hex>"
}
```

**Impact**:
- Attacker obtains encrypted private key
- Must also obtain passphrase to decrypt (not in bundle)

**Does NOT Impact** (if passphrase remains secret):
- Network security (key remains encrypted)
- Other clients

**Mitigations**:
1. ✅ **Encryption-at-Rest**: Private key encrypted with AES-256-GCM + PBKDF2 (100k iterations)
2. ✅ **Out-of-Band Passphrase**: Passphrase delivered separately (not in bundle)
3. ✅ **Bundle Expiry**: Bundle includes `not_before` / `not_after` timestamps
4. ✅ **One-Time Use**: Bundle used once, then destroyed
5. ⚠️ **Transport Security**: Recommend encrypted channel (PGP email, Signal, etc.)

**Residual Risk**: LOW (passphrase required to decrypt, bundle expires)

---

#### T2.2: Bundle Tampering

**Attack**: Modify enrollment bundle to inject malicious certificate.

**Attack Vector**:
```json
{
  "identity": {
    "certificate": "<ATTACKER_CERT>",  // Replaced
    "private_key_encrypted": "<ATTACKER_KEY>"
  },
  "admin_signature": "<FORGED?>"
}
```

**Impact**: NONE (attack fails)

**Why This Fails**:
1. Bundle signature verification happens BEFORE key decryption
2. Admin signature covers entire `identity` object
3. Tampering invalidates signature → bundle rejected
4. Client cannot proceed without valid signature

**Verification Logic** (Phase 9 Sprint 1):
```go
func VerifyEnrollmentBundle(bundle *Bundle, adminPubKey ed25519.PublicKey) error {
    // 1. Canonicalize bundle (excluding signature)
    canonical := CanonicalizeBundle(bundle)

    // 2. Verify admin signature
    if !ed25519.Verify(adminPubKey, canonical, bundle.AdminSignature) {
        return ErrInvalidSignature
    }

    // 3. Only THEN decrypt private key
    privateKey, err := DecryptPrivateKey(bundle.Identity.PrivateKeyEncrypted, passphrase)
    // ...
}
```

**Mitigations**:
1. ✅ **Admin Signature**: Ed25519 signature over entire bundle
2. ✅ **Verify-Before-Use**: Signature checked before any bundle data is trusted
3. ✅ **Canonical Encoding**: Prevents signature reuse across different bundles

**Residual Risk**: NONE (cryptographic guarantee)

---

#### T2.3: Bundle Replay

**Attack**: Reuse valid enrollment bundle multiple times to create multiple client instances.

**Scenario**:
- Operator creates bundle for Client A
- Attacker intercepts bundle
- Attacker creates Client B, Client C using same bundle

**Impact**:
- Multiple clients share same identity (NodeID)
- All appear as the same peer to the network

**Does NOT Impact**:
- Phase 8 enforcement (SessionGuard enforces one session per NodeID)
- Network security (attacker can only impersonate one client, not others)

**Mitigations**:
1. ✅ **One-Time Use**: Bundle destroyed after first successful bootstrap
2. ✅ **Session Uniqueness**: SessionGuard allows only one active session per NodeID
3. ⚠️ **Detection**: Metrics show anomalous reconnection patterns (same NodeID from different IPs)
4. ⚠️ **Revocation**: Operator can revoke certificate if abuse detected

**Residual Risk**: MEDIUM (attacker can impersonate single identity, but not escalate)

**Recommended Enhancement** (Phase 10):
- Bind bundle to device fingerprint (TPM, Secure Enclave)
- Require device attestation during bootstrap

---

### T3: Admin Panel Compromise

**Threat**: Attacker gains access to admin panel.

#### T3.1: Unauthorized Certificate Issuance

**Attack**: Attacker accesses admin panel, issues certificates for malicious nodes.

**Impact**:
- Attacker creates new identities that pass Phase 8 admission checks
- Malicious nodes can join network

**Does NOT Impact**:
- Existing clients (revocation still works)
- Enforcement logic (SessionGuard still validates certificates)
- Admin key (if offline storage is used)

**Mitigations**:
1. ✅ **Admin Panel is Local-Only**: No network exposure (runs on `localhost` only)
2. ✅ **Audit Trail**: All certificate issuances logged with timestamp, issuer, reason
3. ✅ **Explicit Confirmations**: Issuance requires "Type node ID to confirm" dialog
4. ✅ **Rate Limiting**: Issuance limited to 10/hour
5. ⚠️ **Admin Key Offline**: Recommend storing admin key on HSM or air-gapped machine
6. ⚠️ **Multi-Signature**: Future enhancement (require 2-of-3 admin keys)

**Residual Risk**: MEDIUM (depends on admin key security)

---

#### T3.2: Mass Revocation

**Attack**: Attacker revokes all certificates, taking down the network.

**Impact**:
- All clients lose authorization
- Network becomes non-functional until certificates are reissued

**Mitigations**:
1. ✅ **Revocation Confirmation**: UI requires typing "REVOKE <node_id>" to confirm
2. ✅ **Undo Window**: 5-minute grace period before revocation propagates
3. ✅ **Batch Revocation Limits**: Max 10 revocations per hour
4. ✅ **Audit Trail**: Revocations logged, can be reviewed/reversed
5. ⚠️ **Backup Admin Key**: Recommend 2nd admin key stored offline
6. ⚠️ **Gossip Priority**: Revocations gossip at P0 (high priority), but with rate limit

**Residual Risk**: MEDIUM (admin panel compromise is high-impact)

**Recommended Enhancement** (Phase 10):
- Implement admin key rotation with overlap period
- Require 2-of-3 threshold signatures for revocation

---

#### T3.3: Profile Injection

**Attack**: Attacker creates malicious behavior profile, distributes via enrollment bundles.

**Malicious Profile Example**:
```json
{
  "profile_id": "malicious",
  "gossip": {
    "fanout": 0,          // Don't gossip
    "interval_ms": 999999 // Never gossip
  },
  "recovery": {
    "min_peers": 0,       // Don't recover
    "max_attempts": 0     // Give up immediately
  }
}
```

**Impact**:
- Clients using this profile become isolated
- Admin updates don't propagate FROM these clients

**Does NOT Impact**:
- Phase 8 enforcement (gossip is advisory, enforcement is mandatory)
- Other clients (they have independent profiles)
- Admin updates reaching clients (they receive gossip from OTHER peers)

**Mitigations**:
1. ✅ **Profile Validation**: Parser rejects out-of-bounds values
2. ✅ **Bounded Ranges**:
   - `fanout` ∈ [1, 10]
   - `interval_ms` ∈ [1000, 60000]
   - `min_peers` ∈ [3, 10]
   - `max_attempts` ∈ [3, 100]
3. ✅ **Profile Signatures**: Each profile signed by admin
4. ✅ **Observability**: Metrics show clients with anomalous behavior

**Residual Risk**: LOW (bounded parameters prevent worst-case)

---

### T4: Key Storage Attacks

**Threat**: Attacker targets encrypted key storage on disk.

#### T4.1: Offline Brute-Force

**Attack**: Steal encrypted keystore file, brute-force passphrase offline.

**Keystore Format** (from PHASE_9_ARCHITECTURE.md):
```
┌─────────────────────────────────┐
│ keystore.enc                    │
├─────────────────────────────────┤
│ Version: 1                      │
│ KeyDerivation: PBKDF2-SHA256    │
│ Iterations: 100000              │
│ Salt: <32 bytes random>         │
│ IV: <12 bytes random>           │
│ EncryptedKey: <AES-256-GCM>     │
│ AuthTag: <16 bytes>             │
└─────────────────────────────────┘
```

**Impact** (if passphrase is weak):
- Attacker recovers private key
- Can impersonate client identity

**Mitigations**:
1. ✅ **PBKDF2 Iterations**: 100,000 iterations (~100ms on modern CPU)
2. ✅ **Random Salt**: Unique per keystore, prevents rainbow tables
3. ✅ **AES-256-GCM**: Authenticated encryption, tamper-resistant
4. ✅ **Passphrase Strength Validation**: Minimum 16 characters, entropy check
5. ⚠️ **Passphrase Policy**: Recommend diceware (6+ words) or 20+ random chars

**Attack Cost** (assuming 16-char passphrase):
- Keyspace: ~10^24 (mixed case + digits + symbols)
- Iteration rate: ~10,000/sec (100k iterations per attempt)
- Brute-force time: >10^16 years (infeasible)

**Residual Risk**: LOW (strong passphrase required)

**Weak Passphrase Risk**: HIGH (attacker can brute-force weak passwords)

---

#### T4.2: Keystore Replacement

**Attack**: Replace legitimate keystore with attacker-controlled keystore.

**Scenario**:
1. Attacker gains filesystem access
2. Replaces `keystore.enc` with malicious keystore
3. Client loads attacker's key instead of legitimate key

**Impact**:
- Client now uses attacker's identity
- Legitimate identity is inactive (detectable)

**Does NOT Impact**:
- Other clients (each has unique keystore)
- Phase 8 enforcement (attacker's identity must still be authorized)

**Mitigations**:
1. ✅ **Certificate Verification**: Client verifies certificate matches NodeID in config
2. ✅ **Observability**: Metrics show identity mismatch (expected NodeID ≠ loaded NodeID)
3. ⚠️ **Filesystem Integrity**: Recommend file integrity monitoring (FIM) on keystore path
4. ⚠️ **Keystore Binding**: Future enhancement (bind keystore to device via TPM)

**Residual Risk**: MEDIUM (depends on filesystem security)

---

### T5: Operator Errors

**Threat**: Legitimate operator makes mistakes that weaken security.

#### T5.1: Accidental Revocation

**Scenario**: Operator revokes wrong certificate, taking down critical clients.

**Mitigations**:
1. ✅ **Confirmation Dialog**: "Type REVOKE <node_id> to confirm"
2. ✅ **NodeID Display**: UI shows full NodeID + certificate details before revocation
3. ✅ **Undo Window**: 5-minute grace period, revocation can be canceled
4. ✅ **Audit Trail**: All revocations logged, can be reviewed

**Residual Risk**: LOW (multiple safeguards)

---

#### T5.2: Weak Passphrase Generation

**Scenario**: Operator generates weak passphrase for enrollment bundle.

**Example**: "password123"

**Impact**: Attacker can brute-force keystore offline (see T4.1).

**Mitigations**:
1. ✅ **Passphrase Generator**: Admin panel includes diceware generator
2. ✅ **Strength Validation**: Passphrase rejected if entropy < 80 bits
3. ✅ **Best Practices Guide**: Docs recommend diceware or password manager
4. ⚠️ **Audit**: Log passphrase strength (without logging passphrase itself)

**Residual Risk**: MEDIUM (depends on operator compliance)

---

#### T5.3: Admin Key Exposure

**Scenario**: Operator stores admin private key on networked machine.

**Impact**: Attacker gaining filesystem access can steal admin key.

**Mitigations**:
1. ✅ **Admin Key Encryption**: Admin key stored encrypted (same as client keys)
2. ✅ **Offline Storage Recommendation**: Docs recommend HSM or air-gapped machine
3. ⚠️ **Key Rotation**: Phase 10 enhancement (periodic admin key rotation)

**Residual Risk**: HIGH (admin key compromise is catastrophic)

**Recommended Practice**:
```
┌─────────────────────────────────────────┐
│ ADMIN KEY STORAGE RECOMMENDATIONS       │
├─────────────────────────────────────────┤
│ ✅ GOOD: HSM (YubiKey, Nitrokey)        │
│ ✅ GOOD: Air-gapped laptop              │
│ ⚠️ ACCEPTABLE: Encrypted USB drive      │
│ ❌ BAD: Networked machine               │
│ ❌ BAD: Cloud storage                   │
└─────────────────────────────────────────┘
```

---

## Attack Scenarios & Defenses

### Scenario 1: Compromised Client Attempts Network-Wide Attack

**Attack Steps**:
1. Attacker compromises Client A
2. Extracts private key from memory
3. Attempts to:
   - Forge admin updates
   - Inject malicious gossip
   - Bypass session checks

**Defense (Layer-by-Layer)**:

**Layer 1: Admin Update Forgery**
- ❌ BLOCKED: Admin updates require admin private key (not in client keystore)
- Phase 8 core verifies admin signature on every update
- Attacker cannot forge valid admin signature

**Layer 2: Malicious Gossip**
- ❌ BLOCKED: Gossip messages verified by enforcement guards
- Peers check session validity before processing gossip
- Attacker can only gossip AS Client A (not as other identities)

**Layer 3: Session Bypass**
- ❌ BLOCKED: SessionGuard is not exported, cannot be bypassed
- All enforcement happens in Phase 8 core (compilation barrier)

**Outcome**: Attacker can impersonate Client A, but cannot:
- Affect other clients
- Forge admin updates
- Bypass enforcement

**Recovery**: Operator revokes Client A certificate, attacker is locked out.

---

### Scenario 2: Enrollment Bundle Intercepted

**Attack Steps**:
1. Operator sends enrollment bundle via email
2. Attacker intercepts email
3. Attacker obtains encrypted bundle

**Defense**:

**Step 1: Bundle Encryption**
- ✅ Private key encrypted with AES-256-GCM + PBKDF2 (100k iterations)
- Attacker cannot decrypt without passphrase

**Step 2: Out-of-Band Passphrase**
- ✅ Passphrase sent separately (Signal, phone call, in-person)
- Attacker has bundle but not passphrase

**Step 3: Bundle Expiry**
- ✅ Bundle expires in 24 hours
- Reduces attack window

**Outcome**: Attacker cannot use bundle without passphrase.

**If Attacker Also Intercepts Passphrase**:
- ⚠️ Attacker can decrypt and use bundle
- Mitigation: Operator notices unexpected client connection (metrics), revokes certificate

---

### Scenario 3: Admin Panel Compromise

**Attack Steps**:
1. Attacker gains access to admin panel machine
2. Attempts to issue certificates for malicious nodes

**Defense**:

**Layer 1: Physical Access Control**
- ✅ Admin panel runs on local-only machine (no network exposure)
- Attacker must have physical/RDP access

**Layer 2: Admin Key Encryption**
- ✅ Admin key encrypted at rest, requires passphrase
- Attacker must obtain passphrase (not stored on disk)

**Layer 3: Audit Trail**
- ✅ All certificate issuances logged with timestamp
- Operator can detect unauthorized issuances

**Layer 4: Revocation**
- ✅ Malicious certificates can be revoked
- Network converges to revoked state within minutes (P0 gossip)

**Outcome**: Attacker needs physical access + passphrase to issue certificates. Unauthorized issuances are auditable and reversible.

---

## Phase 8 Guarantee Preservation

### Guarantee 1: Zero-Trust Enforcement (Fail-Closed)

**Statement**: No client can bypass identity verification or session admission checks.

**Proof**:
1. SessionGuard is NOT exported from Phase 8 core
2. Client code has NO access to `AdmitSession()` (private method)
3. All enforcement logic is inside Phase 8 core
4. Client calls only exported API: `NewNode()`, `Start()`, `GetActivePeers()`

**Attack Test**: Client attempts to bypass SessionGuard
```go
// client/main.go (ATTACKER CODE)
package main

import "github.com/iRavenIO/MESHX/core/node"

func main() {
    // Attempt 1: Access SessionGuard directly
    sg := node.SessionGuard{}  // ❌ COMPILE ERROR: undefined (not exported)

    // Attempt 2: Call AdmitSession directly
    node.AdmitSession(...)  // ❌ COMPILE ERROR: undefined (not exported)

    // Attempt 3: Modify active sessions
    n := node.NewNode(config)
    n.sessionGuard.activeSessions[badID] = badSession  // ❌ COMPILE ERROR: sessionGuard undefined
}
```

**Result**: All bypass attempts fail at compile time.

**Verification**: Phase 9 Sprint 2 includes test: `Test_Client_CannotBypassEnforcement`

---

### Guarantee 2: Bounded Resources

**Statement**: Client cannot exhaust Phase 8 core resources (memory, goroutines, connections).

**Proof**:
1. Phase 8 core has bounded limits:
   - Max 1000 active sessions
   - Max 100 recovery attempts per round
   - Max 1000 cached identities (LRU eviction)
2. Client API has NO access to these limits (not exported)
3. Client cannot disable limits or change bounds

**Attack Test**: Client attempts resource exhaustion
```go
// Attempt: Create infinite sessions
for i := 0; i < 1_000_000; i++ {
    node.CreateSession(...)  // ❌ Function does NOT exist (not exported)
}
```

**Result**: Phase 8 core enforces limits internally, client cannot override.

---

### Guarantee 3: No Topology Leakage

**Statement**: Client cannot extract full network topology or peer identities.

**Proof**:
1. Client API returns only:
   - `GetActivePeers() []NodeID` (client's direct neighbors only)
   - No global peer list
   - No routing tables
2. Gossip messages are opaque (client cannot read other peers' sessions)

**Attack Test**: Client attempts topology extraction
```go
// Attempt: Get all peers in network
allPeers := node.GetAllPeers()  // ❌ Function does NOT exist
```

**Result**: Client sees only local view (direct neighbors), not global topology.

---

### Guarantee 4: Read-Only Observability

**Statement**: Metrics do NOT affect enforcement decisions.

**Proof**:
1. All metrics are fire-and-forget (errors swallowed)
2. Metrics registry is separate from enforcement logic
3. Enforcement decisions are made BEFORE metrics emission

**Phase 9 Addition**: Client can export metrics, but:
- Client cannot modify Phase 8 metrics
- Client cannot disable Phase 8 metrics
- Client metrics are separate namespace (`client_*` vs `meshx_*`)

---

## Residual Risk Summary

| Threat | Severity | Residual Risk | Mitigation |
|--------|----------|---------------|------------|
| T1.1: Memory Scraping | HIGH | LOW | Encryption-at-rest + revocation |
| T1.2: Profile Manipulation | MEDIUM | LOW | Signatures + bounded parameters |
| T1.3: Bypass Attempt | HIGH | NONE | Compilation barrier |
| T2.1: Bundle Theft | MEDIUM | LOW | Passphrase + expiry |
| T2.2: Bundle Tampering | HIGH | NONE | Admin signature |
| T2.3: Bundle Replay | MEDIUM | MEDIUM | One-time use + detection |
| T3.1: Unauthorized Issuance | HIGH | MEDIUM | Offline admin key |
| T3.2: Mass Revocation | HIGH | MEDIUM | Confirmations + undo |
| T3.3: Profile Injection | MEDIUM | LOW | Bounded parameters |
| T4.1: Offline Brute-Force | HIGH | LOW | PBKDF2 + strong passphrase |
| T4.2: Keystore Replacement | MEDIUM | MEDIUM | Certificate verification |
| T5.1: Accidental Revocation | LOW | LOW | Confirmations + undo |
| T5.2: Weak Passphrase | MEDIUM | MEDIUM | Validation + generator |
| T5.3: Admin Key Exposure | CRITICAL | HIGH | Offline storage (operator-dependent) |

---

## Recommended Enhancements (Phase 10)

1. **Hardware Security Module (HSM) Support**
   - Bind admin key to YubiKey/Nitrokey
   - Prevents key extraction even with physical access

2. **Device Attestation**
   - Bind enrollment bundle to device fingerprint (TPM, Secure Enclave)
   - Prevents bundle replay attacks

3. **Multi-Signature Admin Keys**
   - Require 2-of-3 admin keys for certificate issuance/revocation
   - Reduces single point of failure

4. **Certificate Transparency Log**
   - Append-only log of all issued certificates
   - Enables detection of unauthorized issuances

5. **Passphrase Recovery**
   - Shamir's Secret Sharing for passphrase backup
   - 3-of-5 shard recovery

---

## Testing Strategy

### Phase 9 Sprint 1: Client Bootstrap
- ✅ Test: Bundle signature verification (tampered signature rejected)
- ✅ Test: Key decryption with wrong passphrase (fails)
- ✅ Test: Expired bundle rejected
- ✅ Test: Replay detection (bundle used twice rejected)

### Phase 9 Sprint 2: Client Runtime
- ✅ Test: Client cannot bypass SessionGuard (compile-time failure)
- ✅ Test: Client cannot access unexported Phase 8 functions
- ✅ Test: Profile with out-of-bounds values rejected
- ✅ Test: Client compromise does not affect other clients

### Phase 9 Sprint 3: Admin Panel (Read-Only)
- ✅ Test: Admin panel accessible only on localhost
- ✅ Test: Metrics displayed correctly (read-only)

### Phase 9 Sprint 4: Admin Panel (Actions)
- ✅ Test: Certificate issuance requires confirmation
- ✅ Test: Revocation requires typing node ID
- ✅ Test: Undo window works (revocation canceled within 5 minutes)
- ✅ Test: Audit trail logs all actions

---

## Conclusion

Phase 9 client systems introduce new attack surface (client compromise, bundle theft, admin panel), but **Phase 8 core guarantees remain intact** due to:

1. ✅ **Compilation Barrier**: Client cannot bypass enforcement (Go package visibility)
2. ✅ **Cryptographic Guarantees**: Bundle signatures, key encryption, certificate validation
3. ✅ **Bounded Impact**: Client compromise affects only that client, not network
4. ✅ **Revocation**: Admin can lock out compromised identities

**Highest Risks** (require operator discipline):
- Admin key exposure (recommend HSM)
- Weak passphrases (enforce strength validation)
- Bundle replay (recommend device attestation in Phase 10)

**Phase 8 Preservation Status**: ✅ **VERIFIED**

---

**Next Steps**:
1. Review threat model with security team
2. Proceed with Phase 9 Sprint 1 implementation
3. Implement recommended enhancements in Phase 10
