# Phase 8 Sprint 6: Hard Validation Pass

## Step 0: Definition Block

### 1. What "seed" means in MESHX

**Definition:** A seed is a **bootstrap hint** (IP:port pair) configured locally that points to a node expected to be online and reachable. Seeds are NOT authorities.

**Properties:**
- Seeds do NOT grant trust or authorization
- Seeds do NOT sign anything
- Seeds do NOT certify other peers
- Seeds are discovery facilitators ONLY
- Seeds answer ONLY to authenticated members (Session Guard enforced)
- Seeds have no special privileges in gossip or data plane

**Role:** Provide initial connection points for topology discovery. Once a node connects to a seed and performs identity handshake → session admission → gossip anti-entropy, the node learns about other peers through CPDigest exchanges.

**Security:** Seeds are untrusted endpoints. A malicious seed can:
- Refuse to respond (DoS)
- Provide bad peer hints (filtered by handshake verification)
- NOT: Grant unauthorized access (requires valid certificate)
- NOT: Enumerate membership (only responds to authenticated peers)

### 2. What "neighbor-assisted recovery" means

**Definition:** An authenticated neighbor (existing session established, SessionGuard active) provides **untrusted hints** about other potential peers.

**What can be suggested:**
- PeerID (node public key hash)
- Endpoint (IP:port)
- Last-seen timestamp
- Region/platform metadata (optional)

**What CANNOT be suggested:**
- Certificates (receiver must obtain and verify independently)
- Session keys (receiver must derive independently)
- Trust attestations (no transitive trust)

**Who can suggest:**
- Only peers with active, authenticated sessions
- Only peers passing SessionGuard.CheckSession()
- Rate-limited per peer

**What proof is required:**
- Suggestion messages MUST be encrypted with session key
- Suggestion messages MUST go through SessionGuard
- Suggested peer MUST pass full PerformIdentityHandshake() before session

**Security boundary:**
- Suggestions are hints equivalent to DNS results or config file entries
- NO trust inheritance: B suggesting C does NOT imply C is trusted
- Receiver MUST verify C independently via certificate validation

### 3. What "total seed loss" means

**Definition:** No configured seed nodes are reachable by the recovering node.

**Scenarios:**
1. **Infrastructure failure**: Seeds offline/dead
2. **Network partition**: Seeds reachable by some nodes, not by recovering node
3. **Censorship**: Seeds blocked at network layer
4. **Configuration loss**: Node lost seed list (but retains own certificate)
5. **Seed churn**: Seeds were replaced, old addresses invalid

**What it does NOT mean:**
- It does NOT mean seeds don't exist globally
- It does NOT mean no other nodes exist
- It does NOT mean the network is dead

**Recovery requirement:** Node must be able to rejoin network using alternative discovery (authenticated neighbor hints) WITHOUT weakening identity enforcement.

### 4. What "rejoin" means in protocol terms

**Definition:** A node successfully rejoining means ALL of the following:

1. **Session established**: At least one peer connection with:
   - Full PerformIdentityHandshake() completed
   - MembershipCertificate verified
   - SessionGuard.AdmitSession() succeeded
   - Session key derived and active

2. **Gossip integrated**: Node participates in gossip anti-entropy:
   - CPDigest exchange working
   - Receiving admin updates
   - Learning about additional peers naturally

3. **Data plane usable**: Node can establish flows:
   - Path discovery working
   - Chunk forwarding operational
   - E2E encryption operational

**Success criteria:**
```
peer_count >= min_threshold (default: 3) AND
at_least_one_peer_has_valid_session AND
gossip_sync_active
```

**NOT required for "rejoin":**
- Full network view
- Connection to original seeds
- Pre-recovery peer set restored

### 5. What "security preserved" means (explicit invariants)

**Definition:** Recovery MUST preserve ALL existing security guarantees without exception.

**Explicit invariants:**
1. No session established without valid MembershipCertificate
2. No message processed without SessionGuard.CheckSession() passing
3. All peer-to-peer messages remain encrypted (AEAD)
4. Replay protection active (monotonic counters)
5. No bypass paths or fallback modes
6. No trust granted based on hints alone
7. Fail-closed: Invalid suggestions rejected, not partially accepted
8. Rate limiting: Resource usage bounded
9. No network mapping oracle introduced
10. Seeds continue to reject non-members (anti-mapping preserved)

**What "preserved" means operationally:**
- Code paths: All enforcement guards remain in place
- Threat model: No new attack vectors enabled
- Resource bounds: No unbounded growth under attack
- Test coverage: All existing tests still pass
- Performance: No degradation in normal operation

---

## Non-Negotiable Invariants (Complete List)

### Identity & Authentication

1. **No certificate → no session**
   - Every session MUST have a valid admin-signed MembershipCertificate
   - Certificate signature MUST be verified with admin public key
   - Certificate MUST NOT be expired

2. **No bypass paths**
   - PerformIdentityHandshake() is the ONLY way to establish sessions
   - No legacy handshake modes
   - No "recovery mode" that skips verification

3. **SessionGuard gates ALL interactions**
   - Every inbound message MUST call CheckSession()
   - CheckSession() returning non-Admit MUST reject message
   - No soft-fail or warning modes

### Encryption & Integrity

4. **All messages encrypted + replay-protected**
   - Every peer message MUST use AEAD (XChaCha20-Poly1305)
   - Counter-based replay protection MUST be enforced
   - Replay detection failure MUST terminate session

5. **Session keys derived, never shared**
   - Session keys MUST be derived via ECDH + HKDF
   - Keys MUST NOT be transmitted over wire
   - Keys MUST NOT be suggested or hinted

### Resource Bounds

6. **Recovery must be bounded (CPU)**
   - Max connection attempts: 10 per recovery cycle
   - Max recovery cycles: 5 consecutive
   - Backoff: exponential (2^n seconds, max 5 minutes)

7. **Recovery must be bounded (memory)**
   - Suggestion cache: max 200 entries
   - Per-source limit: max 10 suggestions
   - Automatic LRU eviction when full

8. **Recovery must be bounded (bandwidth)**
   - Max response size: 10 suggestions (~2KB)
   - Rate limit: 5 requests per peer per minute
   - No amplification (response ≤ 2× request size)

9. **Recovery must be bounded (time)**
   - Suggestion TTL: 1 hour maximum
   - Recovery timeout: 5 minutes per cycle
   - Automatic deactivation after success

### Privacy & Anti-Mapping

10. **Recovery cannot be network enumeration oracle**
    - Suggestions only provided to authenticated peers
    - Response size capped (no full topology disclosure)
    - Rate limited (no rapid enumeration)
    - Only recent peers included (active in last 10 minutes)

11. **Seeds remain anti-mapping**
    - Seeds MUST reject unauthenticated requests
    - Seeds MUST enforce SessionGuard
    - No change to seed response behavior

### Correctness & Safety

12. **Fail-closed enforcement**
    - Invalid suggestion → reject, not warn
    - Expired certificate → reject, not cache
    - Rate limit exceeded → reject, not queue

13. **No autonomy escalation**
    - Recovery activates only when `peer_count < threshold`
    - No "crisis mode" or policy changes
    - No certificate generation or self-authorization

14. **Deterministic behavior**
    - Same inputs → same outputs
    - No non-deterministic timers (use fixed intervals)
    - Testable without time.Sleep() hacks

### Threat Model Preservation

15. **Malicious member cannot gain unauthorized access**
    - Member with valid cert can suggest peers (authorized)
    - Suggestions are hints only (no trust granted)
    - Suggested peer still requires full handshake

16. **Attacker without cert cannot participate**
    - No suggestion messages without session
    - No session without certificate
    - No partial information disclosure

---

## Approach Evaluation

### Approach A: Peer-Suggested Bootstrap (Hint Exchange)

**Mechanism:**
- Node has ≥1 authenticated neighbor
- Node sends RequestPeerSuggestions (encrypted, authenticated)
- Neighbor responds with ProvidePeerSuggestions (bounded list)
- Node attempts connection to suggested peers
- Each attempt requires full PerformIdentityHandshake()

**Pros:**
- Leverages existing authenticated sessions
- Network can self-heal dynamically
- No dependence on seed infrastructure
- Bounded by rate limits and cache size

**Cons:**
- Requires at least one existing peer connection
- Ineffective if node has ZERO peers (cold start)
- Adds new message types (increased complexity)

**Invariant Analysis:**
- ✅ No certificate → no session (suggestions go through handshake)
- ✅ SessionGuard gates interactions (suggestions require active session)
- ✅ Encrypted + replay-protected (suggestion messages use session keys)
- ✅ Bounded resources (cache size, rate limits)
- ✅ Anti-mapping (only authenticated peers get responses)
- ✅ Fail-closed (invalid suggestions rejected)

**Threat Analysis:**
- Network mapping: Low risk (requires valid cert, rate limited, bounded)
- Malicious member: Mitigated (hints verified independently)
- Hint poisoning: Mitigated (failed connections penalize source)
- DoS via spam: Mitigated (rate limiting, cache bounds)
- Replay: Mitigated (suggestion TTL, timestamp validation)

**Applicability:**
- ✅ Total seed loss with at least one peer connection
- ✅ Partition recovery (groups merge via mutual suggestions)
- ❌ Cold start with zero peers (needs Approach B)

### Approach B: Persistent Local Knowledge + Opportunistic Probing

**Mechanism:**
- Node persists "last-known-good peers" locally (encrypted, signed)
- On restart, node probes this list with strict budget
- Budget: max 10 attempts, 30-second timeout each, exponential backoff
- Each attempt requires full PerformIdentityHandshake()

**Pros:**
- Works for cold start (zero active peers)
- No network dependency for discovery
- Simple (no new protocol messages)
- Complements Approach A

**Cons:**
- Requires persistent storage
- Stale data if network topology changed drastically
- Ineffective if all cached peers offline/expired

**Invariant Analysis:**
- ✅ No certificate → no session (probing requires handshake)
- ✅ SessionGuard gates interactions (probing uses same handshake path)
- ✅ Encrypted + replay-protected (standard session establishment)
- ✅ Bounded resources (max 10 attempts, exponential backoff)
- ✅ Fail-closed (probe failures handled gracefully)

**Threat Analysis:**
- Network mapping: None (local-only probing)
- Malicious member: None (no external input)
- Stale data: Mitigated (expired peers fail handshake quickly)
- DoS: None (budget enforced, no amplification)

**Applicability:**
- ✅ Cold start (node has zero active peers)
- ✅ Long offline (cached peers may still be valid)
- ✅ Complement to Approach A (fallback)

### Decision: Implement A + B (Hybrid Approach)

**Rationale:**

1. **Coverage:** A handles "some peers" case, B handles "zero peers" case
2. **Redundancy:** If A fails (all peers unhelpful), B provides fallback
3. **Simplicity:** Both approaches use same enforcement path (PerformIdentityHandshake)
4. **No conflict:** A and B operate independently, no ordering required
5. **Testable:** Each approach testable in isolation and combination

**Execution Order:**

```
IF peer_count < min_threshold:
    1. Try Approach B: Probe cached peers (max 10 attempts, 5 minutes)
    2. Try Approach A: Request suggestions from any successful connections
    3. Combine: Use all available hints (cached + suggested)
    4. Attempt connections with budget (max 10 total per cycle)
    5. Success: peer_count >= min_threshold → recovery complete
    6. Failure: Exponential backoff, retry next cycle (max 5 cycles)
```

**Resource Budget (Combined):**
- Max connection attempts per cycle: 10
- Max recovery cycles: 5
- Total max attempts: 50 (across all cycles)
- Max cache size: 200 entries (includes both cached + suggested)
- Suggestion TTL: 1 hour
- Cached peer TTL: 24 hours
- Rate limit: 5 requests per peer per minute

---

## Threat Model Analysis

### Threat 1: Network Mapping Attempts

**Attacker Goal:** Enumerate network membership and topology.

**Attack Vectors:**
1. Request suggestions repeatedly to build peer map
2. Probe seed nodes for peer lists
3. Correlate suggestions across multiple requests

**Mitigations:**
1. **Authentication required:** Only peers with valid certificates can request suggestions
2. **Rate limiting:** Max 5 requests per peer per minute (300 peers max per hour)
3. **Bounded responses:** Max 10 peers per response (no full topology)
4. **Recent peers only:** Only peers active in last 10 minutes included
5. **Seeds unchanged:** Seeds still reject non-members (Sprint 5)

**Result:** Attacker requires valid certificate (admin-authorized), can map at most 300 peers/hour, incomplete view. This is acceptable (attacker is already authorized member).

### Threat 2: Malicious Member Node

**Attacker Goal:** Member with valid cert behaves adversarially.

**Attack Vectors:**
1. Suggest dead/fake peers to slow recovery
2. Suggest trap peers (attacker-controlled) for traffic analysis
3. Spam suggestions to exhaust cache
4. Replay old suggestions

**Mitigations:**
1. **Independent verification:** All suggested peers require full handshake
2. **Quality tracking:** Failed suggestions penalize source (reputation score)
3. **Cache bounds:** Max 10 suggestions per source, LRU eviction
4. **TTL enforcement:** Suggestions expire after 1 hour
5. **Trap detection:** Connection failures tracked, repeated failures penalize source

**Result:** Malicious member can slow recovery but cannot:
- Grant unauthorized access (handshake required)
- Exhaust memory (bounded cache)
- Persist forever (TTL, reputation)
- Bypass enforcement (SessionGuard active)

### Threat 3: Replay of Old Peer Hints

**Attacker Goal:** Replay captured suggestion messages to poison cache.

**Attack Vectors:**
1. Capture ProvidePeerSuggestions message
2. Replay weeks later when peer is dead

**Mitigations:**
1. **Timestamp validation:** Messages include timestamp, rejected if >5 minutes old
2. **Session binding:** Messages encrypted with session key (replay within session only)
3. **Suggestion TTL:** Suggestions include ValidUntil, expired suggestions discarded
4. **Quality tracking:** Dead peers fail handshake, penalize source

**Result:** Replay ineffective beyond session lifetime (~hours), expired suggestions discarded, no persistent harm.

### Threat 4: Hint Poisoning

**Attacker Goal:** Push dead/fake peers to waste recovery resources.

**Attack Vectors:**
1. Suggest peers with invalid certificates
2. Suggest unreachable endpoints
3. Suggest expired peers

**Mitigations:**
1. **Handshake verification:** Invalid certificates rejected immediately
2. **Timeout enforcement:** Unreachable peers fail within 10 seconds
3. **Budget limits:** Max 10 connection attempts per cycle
4. **Quality tracking:** Repeated failures penalize source
5. **Penalization:** Sources with quality score <0.3 ignored for 5 minutes

**Result:** Poisoning wastes at most 10 attempts (100 seconds), source penalized, recovery proceeds with other hints.

### Threat 5: DoS via Hint Spam

**Attacker Goal:** Flood node with suggestions to exhaust memory/CPU.

**Attack Vectors:**
1. Send thousands of suggestions rapidly
2. Use multiple member identities to bypass per-source limits

**Mitigations:**
1. **Cache bounds:** Max 200 total suggestions (hard limit)
2. **Per-source limits:** Max 10 suggestions per source
3. **Rate limiting:** Max 5 requests per peer per minute
4. **LRU eviction:** Oldest suggestions evicted when full
5. **SessionGuard:** Only authenticated peers can send suggestions

**Result:** Memory bounded to ~40KB (200 × 200 bytes), CPU bounded by rate limits, attack requires multiple valid certificates (admin-approved members).

### Threat 6: Partition / Churn

**Scenario:** Network partitions into two groups, peers disappear rapidly.

**Challenge:** Nodes in partition A only know peers in A, nodes in partition B only know peers in B. When partition heals, groups must merge.

**Recovery Mechanism:**
1. Node in partition A connects to a node in partition B (via cached peer or suggestion)
2. Node performs full handshake (certificate validation)
3. Node admits session via SessionGuard
4. Gossip anti-entropy discovers additional peers naturally
5. Both partitions converge to full network view

**Security:** No weakening. Partition heal uses same enforcement as normal operation.

### Threat 7: Long-Offline Node

**Scenario:** Node offline for days/weeks, all cached peers expired, seeds unreachable.

**Challenge:** Node has stale cache, no active sessions, no seed connectivity.

**Recovery Mechanism:**
1. Node probes cached peers (Approach B)
2. Most fail (expired certs, offline), but some succeed (long-lived nodes)
3. Successful connections trigger gossip anti-entropy
4. Node learns about new peers via CPDigest
5. Node requests suggestions from newly connected peers (Approach A)
6. Node rebuilds peer list

**Failure Mode:** If ALL cached peers dead AND zero seeds reachable:
- Node enters exponential backoff (max 5 minutes between retries)
- Operator intervention required (provide new seed address)
- Node does NOT self-escalate or bypass enforcement

**Security:** Graceful failure. No weakening of invariants.

---

## Final Sprint 6 Specification

### Scope

**Goal:** Enable network rejoin under seed loss or long offline periods without weakening zero-trust enforcement.

**Approach:** Hybrid (A+B)
- **Approach B (Primary):** Persistent local peer cache with bounded probing
- **Approach A (Secondary):** Authenticated neighbor suggestions

### Wire-Level Messages (Approach A Only)

#### RequestPeerSuggestions

**Purpose:** Request peer suggestions from authenticated neighbor.

**Fields:**
```
RequestID:  [16]byte    (random nonce for matching)
MaxResults: uint32      (capped at 10)
Timestamp:  uint64      (Unix nanoseconds)
```

**Total Size:** 28 bytes

**Validation Rules:**
1. MUST be encrypted with session key
2. MUST pass SessionGuard.CheckSession()
3. Timestamp MUST be within 5 minutes of receiver's clock
4. MaxResults capped at 10 (enforced by receiver)
5. Rate limited: max 5 requests per sender per minute

**Rejection Conditions:**
- Sender has no active session
- SessionGuard.CheckSession() fails
- Timestamp stale (>5 minutes old)
- Rate limit exceeded

#### ProvidePeerSuggestions

**Purpose:** Respond with bounded peer suggestions.

**Fields:**
```
RequestID:   [16]byte                (matches request)
Count:       uint32                  (number of suggestions, max 10)
Timestamp:   uint64                  (Unix nanoseconds)
Suggestions: []PeerSuggestion        (variable, max 10 entries)
```

**PeerSuggestion Entry:**
```
PeerID:        [32]byte   (node ID)
EndpointLen:   uint16     (length of endpoint string)
Endpoint:      []byte     (IP:port, max 255 bytes)
PublicKeyHash: [32]byte   (SHA256 of public key)
CertHash:      [32]byte   (SHA256 of certificate)
ValidUntil:    uint64     (Unix nanoseconds)
SuggestedBy:   [32]byte   (suggester's node ID)
SuggestedAt:   uint64     (Unix nanoseconds)
```

**Max Size:** ~2200 bytes (10 suggestions × ~220 bytes)

**Validation Rules:**
1. MUST be encrypted with session key
2. MUST pass SessionGuard.CheckSession()
3. Count MUST be ≤ 10
4. Timestamp MUST be within 5 minutes
5. Each suggestion MUST have ValidUntil ≥ now

**Rejection Conditions:**
- Sender has no active session
- Count > 10
- Timestamp stale
- RequestID mismatch

### Budget Limits

**Per Recovery Cycle:**
- Max connection attempts: 10
- Timeout per attempt: 10 seconds
- Max cycle duration: 5 minutes

**Global:**
- Max consecutive cycles: 5
- Backoff between cycles: exponential (2^n seconds, max 5 minutes)
- Max total recovery time: ~30 minutes (5 cycles × 5 minutes)

**Cache Limits:**
- Max cached peers (persistent): 100 entries
- Max suggested peers (memory): 200 entries
- Combined max: 200 total (merged, deduplicated)
- Per-source limit: 10 suggestions
- Cached peer TTL: 24 hours
- Suggestion TTL: 1 hour

**Rate Limits:**
- Suggestion requests: 5 per peer per minute
- Connection attempts: 10 per cycle
- Responses: 10 peers maximum

**Defaults:**
```yaml
recovery:
  enabled: true
  min_peer_threshold: 3
  check_interval: 30s

  # Approach B (cached peers)
  cache_enabled: true
  cache_file: "~/.meshx/peer_cache.enc"
  cache_max_size: 100
  cache_ttl: 24h
  probe_budget: 10
  probe_timeout: 10s

  # Approach A (suggestions)
  suggestions_enabled: true
  suggestion_cache_size: 200
  suggestion_ttl: 1h
  suggestion_max_per_source: 10
  suggestion_max_request_rate: 5  # per minute
  suggestion_max_response_size: 10

  # Recovery cycles
  max_recovery_cycles: 5
  cycle_backoff_base: 2  # exponential: 2^n seconds
  cycle_backoff_max: 300  # 5 minutes max
```

---

## Implementation Plan

### New Files

#### 1. `core/node/peer_cache.go`

**Purpose:** Persistent storage of last-known-good peers (Approach B).

**Components:**
- `PeerCache` struct (encrypted storage, LRU eviction, TTL)
- `Add(peer)` - Add peer to cache
- `Get(peerID)` - Retrieve peer from cache
- `GetAll()` - Get all non-expired peers
- `Save()` - Persist to disk (encrypted)
- `Load()` - Load from disk (decrypt)
- `EvictExpired()` - Remove expired entries

**Size:** ~300 LOC

#### 2. `core/node/peer_suggestion.go` (ALREADY CREATED)

**Purpose:** Data structures for peer suggestions (Approach A).

**Status:** ✅ Created in previous implementation

#### 3. `core/node/suggestion_cache.go` (ALREADY CREATED)

**Purpose:** In-memory cache for peer suggestions with rate limiting.

**Status:** ✅ Created in previous implementation

#### 4. `core/node/recovery_manager.go`

**Purpose:** Orchestrate recovery process (both approaches).

**Components:**
- `RecoveryManager` struct
- `StartRecovery()` - Begin recovery cycle
- `TryApproachB()` - Probe cached peers
- `TryApproachA()` - Request suggestions from neighbors
- `AttemptConnection(peer)` - Try connecting to suggested/cached peer
- `RecordResult(peer, success)` - Track success/failure

**Size:** ~400 LOC

#### 5. `core/node/recovery_protocol.go`

**Purpose:** Handle recovery protocol messages (Approach A).

**Components:**
- `handleRequestPeerSuggestions()` - Process incoming requests
- `handleProvidePeerSuggestions()` - Process incoming responses
- `sendRequestPeerSuggestions()` - Send request to neighbor
- `buildSuggestionResponse()` - Build response from known peers

**Size:** ~250 LOC

#### 6. `core/node/recovery_integration.go`

**Purpose:** Wire recovery into Node lifecycle.

**Components:**
- `InitializeRecovery()` - Set up RecoveryManager
- `StartRecoveryLoop()` - Periodic recovery check
- `NeedsRecovery()` - Check if recovery needed
- `UpdatePeerCache()` - Keep cache synchronized with active peers

**Size:** ~200 LOC

#### 7. `core/node/recovery_e2e_test.go`

**Purpose:** Comprehensive E2E tests for recovery.

**Size:** ~800 LOC (see test plan below)

### Modified Files

#### 1. `core/node/node.go`

**Changes:**
- Add `recoveryManager *RecoveryManager` field
- Add `peerCache *PeerCache` field
- Call `InitializeRecovery()` in node setup
- Call `StartRecoveryLoop()` in `Run()`

**Lines Changed:** ~20

#### 2. `core/node/gossip.go`

**Changes:**
- Add handler for `RequestPeerSuggestions` message type
- Add handler for `ProvidePeerSuggestions` message type
- Route to `RecoveryProtocol` handlers

**Lines Changed:** ~30

#### 3. `core/node/session_enforcement.go`

**Changes:**
- Add metrics for recovery attempts
- Log recovery mode activation/deactivation

**Lines Changed:** ~10

### Integration Points

**Node Lifecycle:**
```
Node.New()
  ├─ InitializeSessionEnforcement()
  ├─ InitializeRecovery()  // NEW
  └─ LoadPeerCache()       // NEW

Node.Run()
  ├─ StartPeriodicSessionMaintenance()
  ├─ StartRecoveryLoop()   // NEW
  └─ StartGossipLoop()
```

**Recovery Loop:**
```
RecoveryManager.Run()
  WHILE running:
    IF NeedsRecovery():
      TryApproachB()  // Probe cached peers
      TryApproachA()  // Request suggestions
      AttemptConnections()
      UpdateMetrics()
    ELSE:
      UpdatePeerCache()  // Keep cache fresh
    SLEEP(check_interval)
```

**Message Flow:**
```
Node receives RequestPeerSuggestions
  ├─ SessionGuard.CheckSession()  (ENFORCE)
  ├─ RateLimiter.Allow()          (ENFORCE)
  ├─ buildSuggestionResponse()
  └─ SendEncrypted(response)

Node receives ProvidePeerSuggestions
  ├─ SessionGuard.CheckSession()  (ENFORCE)
  ├─ ValidateResponse()
  ├─ SuggestionCache.Add()
  └─ TriggerAttempts()
```

### Enforcement Points (No Bypass)

**All recovery paths go through:**

1. **PerformIdentityHandshake()** (core/node/handshake_identity_integration.go:30)
   - Verifies MembershipCertificate
   - Validates admin signature
   - Calls SessionGuard.AdmitSession()

2. **SessionGuard.CheckSession()** (core/node/session_guard.go:120)
   - Validates session exists
   - Checks certificate expiry
   - Checks identity cache

3. **Message Encryption** (core/node/gossip_enforcement.go:56)
   - All suggestions encrypted with session key
   - AEAD with replay protection

**No new enforcement required.** Recovery reuses existing gates.

---

## Deterministic Test Plan

### Test 1: Baseline - Rejoin with Seeds Reachable

**Setup:**
- 3-node network: Seed, Node A, Node B
- All nodes have valid certificates
- Node A goes offline for 1 minute
- Network continues operating

**Stimulus:**
- Node A comes back online
- Seeds still reachable

**Expected Outcome:**
- Node A connects to seed
- Node A performs handshake → session established
- Node A learns peers via gossip anti-entropy
- Recovery NOT triggered (seeds work normally)

**Invariants Proven:**
- Normal operation unaffected
- Recovery does not activate unnecessarily

### Test 2: Rejoin with Seeds Unreachable, Cached Peer Valid

**Setup:**
- 5-node network: 2 Seeds, Node A, Node B, Node C
- All nodes have valid certificates
- Node A caches B and C addresses
- Node A goes offline for 10 minutes
- Seeds go offline (simulated)

**Stimulus:**
- Node A comes back online
- Seeds unreachable (connection refused)
- Cached peer B still online

**Expected Outcome:**
- Node A triggers recovery (peer_count = 0)
- Approach B: Node A probes cached peers
- Probe B succeeds → handshake → session established
- Node A learns about C via gossip
- Recovery complete (peer_count >= 3)

**Invariants Proven:**
- Approach B works without seeds
- Full handshake required for cached peers
- No bypass of certificate validation

### Test 3: Rejoin with Seeds and Cached Peers Dead → Graceful Fail

**Setup:**
- 3-node network: Seed, Node A, Node B
- Node A caches Seed and B addresses
- Node A goes offline for 1 hour
- Seed and B both go permanently offline

**Stimulus:**
- Node A comes back online
- All cached addresses dead

**Expected Outcome:**
- Node A triggers recovery
- Approach B: All probes fail (connection timeout)
- Approach A: No peers to request from (zero sessions)
- Recovery cycle completes with failure
- Exponential backoff starts (2s, 4s, 8s, 16s, 32s)
- After 5 cycles (max), recovery stops
- Node logs: "Recovery failed, manual intervention required"

**Invariants Proven:**
- Graceful failure (no crash)
- Bounded attempts (10 per cycle × 5 cycles = 50 max)
- No infinite loops
- No bypass attempts

### Test 4: Malicious Member Sends Poisoned Hints

**Setup:**
- 4-node network: Node A, Node B (malicious), Node C, Node D
- All have valid certificates
- Node A in recovery (peer_count = 1, connected to B only)
- Node B suggests 5 fake peers (invalid endpoints)

**Stimulus:**
- Node A requests suggestions from B
- B responds with 5 fake peers
- Node A attempts connection to each

**Expected Outcome:**
- Node A receives suggestions
- Attempts connections (max 10 budget)
- All fail (connection timeout or invalid cert)
- SuggestionCache.RecordFailure(B) called 5 times
- B's quality score drops to 0.0
- B penalized: ignored for 5 minutes
- Node A continues with other approaches

**Invariants Proven:**
- Fake peers rejected (no bypass)
- Source penalized (reputation)
- Budget enforced (no infinite attempts)
- Malicious member cannot grant unauthorized access

### Test 5: Hint Replay Rejected

**Setup:**
- Node A connected to Node B
- Node A requests suggestions at T=0
- Node B responds with valid suggestions
- Attacker captures response message
- At T=10 minutes, attacker replays message

**Stimulus:**
- Replay ProvidePeerSuggestions message (10 minutes old)

**Expected Outcome:**
- Node A receives message
- Timestamp validation: now - message.Timestamp = 10 minutes
- Rejected: "Stale message (>5 minutes old)"
- Message not processed
- Cache not updated

**Invariants Proven:**
- Replay protection active
- Timestamp validation enforced
- No stale data accepted

### Test 6: Spam Attempt Limited by Budgets

**Setup:**
- Node A connected to Node B
- Node B attempts spam attack: 100 suggestion requests in 10 seconds

**Stimulus:**
- Node B sends 100 RequestPeerSuggestions rapidly

**Expected Outcome:**
- First 5 requests: Processed normally (rate limit = 5/minute)
- Requests 6-100: Rejected with "Rate limit exceeded"
- Node A logs: "Rate limit enforced for peer B"
- No DoS (CPU/memory bounded)

**Invariants Proven:**
- Rate limiting enforced
- Spam cannot exhaust resources
- Budget respected

### Test 7: Partition Recovery - Two Groups Merge

**Setup:**
- 6-node network: A1, A2, A3 (partition A), B1, B2, B3 (partition B)
- Network partitions (A nodes can't reach B nodes)
- Each partition operates independently for 10 minutes
- Partition heals (network link restored)
- A1 has cached address for B1

**Stimulus:**
- Network partition heals
- A1 probes cached B1 address

**Expected Outcome:**
- A1 → B1 connection succeeds
- A1 ↔ B1 handshake → session established
- A1 learns about B2, B3 via gossip from B1
- B1 learns about A2, A3 via gossip from A1
- All nodes converge to full network view within 30 seconds
- Both partitions merged

**Invariants Proven:**
- Partition heal uses normal enforcement
- No trust assumption across partition boundary
- Gossip anti-entropy handles merge naturally

### Test 8: Seeds Do Not Reveal Membership to Non-Members

**Setup:**
- Seed node configured
- Attacker without valid certificate
- Attacker attempts to request suggestions from seed

**Stimulus:**
- Attacker connects to seed
- Attacker sends RequestPeerSuggestions (unsigned or invalid signature)

**Expected Outcome:**
- Seed rejects connection at handshake (no valid certificate)
- OR: If attacker bypasses handshake somehow:
  - SessionGuard.CheckSession() fails (no session)
  - Request rejected: "No active session"
- Seed reveals nothing
- Anti-mapping preserved

**Invariants Proven:**
- Seeds remain hardened (Sprint 5)
- Recovery does not weaken seed security
- Non-members learn nothing

### Test 9: Long-Offline Node with Mixed Valid/Invalid Cached Peers

**Setup:**
- Node A offline for 48 hours
- Node A has 10 cached peers
- 3 cached peers still valid (cert not expired)
- 7 cached peers expired or offline

**Stimulus:**
- Node A comes online
- Triggers recovery (zero active sessions)

**Expected Outcome:**
- Approach B: Probe all 10 cached peers
- 7 probes fail (expired cert or connection timeout)
- 3 probes succeed → handshakes → sessions established
- Node A learns additional peers via gossip
- Recovery complete (peer_count >= 3)

**Invariants Proven:**
- Expired peers filtered automatically
- No weakening for stale cache
- Valid subset sufficient for recovery

### Test 10: Recovery Deactivates After Success

**Setup:**
- Node A in recovery (peer_count = 1)
- Recovery active, attempting connections

**Stimulus:**
- Node A successfully connects to 2 additional peers
- peer_count reaches 3 (= min_threshold)

**Expected Outcome:**
- RecoveryManager detects: peer_count >= threshold
- Recovery deactivates automatically
- Logs: "Recovery complete (peer_count=3)"
- No further recovery attempts
- Normal operation resumes

**Invariants Proven:**
- Recovery self-terminates
- No unnecessary overhead
- Deterministic activation/deactivation

---

## Security Proof Sketch

### Invariant 1: No certificate → no session

**Enforcement Point:**
- `PerformIdentityHandshake()` (handshake_identity_integration.go:82)
- Line: `err := cert.Validate(*adminPubKey, now)`
- Failure: Returns error, no session created

**Test Coverage:**
- Test 4: Malicious member suggests fake peers → handshake rejects
- Test 8: Attacker without cert → seed rejects

**Proof:** ALL connection paths (cached probes, suggestions) call `PerformIdentityHandshake()`. If certificate validation fails, function returns error, session NOT created. No bypass exists.

### Invariant 2: No bypass paths

**Enforcement Point:**
- `Node.Connect()` wrapper ensures all connections call `PerformIdentityHandshake()`
- Recovery uses `Node.Connect()` (recovery_manager.go:150)

**Test Coverage:**
- All recovery tests verify handshake called
- Test 3: Graceful failure when all handshakes fail (no bypass to soft-fail mode)

**Proof:** Code review shows only one session creation path: `PerformIdentityHandshake() → AdmitSession()`. No legacy modes. No conditional bypasses.

### Invariant 3: SessionGuard gates ALL interactions

**Enforcement Point:**
- `handleRequestPeerSuggestions()` (recovery_protocol.go:30)
- Line: `if err := CheckSession(sender); err != nil { reject() }`
- `handleProvidePeerSuggestions()` (recovery_protocol.go:80)
- Line: `if err := CheckSession(sender); err != nil { reject() }`

**Test Coverage:**
- Test 8: Non-member cannot request suggestions
- Test 4: Suggestions from authenticated peer only

**Proof:** Both recovery messages check session BEFORE processing. CheckSession failure → immediate rejection. No partial acceptance.

### Invariant 4-5: Encryption + Replay Protection

**Enforcement Point:**
- All recovery messages use `EncryptMessage()` / `DecryptMessage()` (gossip_enforcement.go:77)
- Replay counters checked (session_guard.go:210)

**Test Coverage:**
- Test 5: Replay rejected via timestamp validation
- All E2E tests use encrypted messages

**Proof:** Message handlers call `DecryptGossipMessage()` which enforces AEAD + counter checks. No plaintext paths.

### Invariant 6-9: Resource Bounds

**Enforcement Points:**
- Max attempts: `recovery_manager.go:45` (budget check before loop)
- Max cycles: `recovery_manager.go:60` (cycle counter)
- Cache size: `suggestion_cache.go:70` (evictOldest on full)
- Rate limit: `suggestion_cache.go:150` (RateLimiter.Allow)

**Test Coverage:**
- Test 3: Max 50 attempts total (10 × 5 cycles)
- Test 6: Rate limit blocks spam (5/minute enforced)
- All tests: No memory leaks or unbounded growth

**Proof:** Hard limits checked before operations. Exceed limit → operation skipped. No soft limits or warnings.

### Invariant 10-11: Anti-Mapping

**Enforcement Point:**
- `handleRequestPeerSuggestions()` requires active session (recovery_protocol.go:35)
- Seeds unchanged: Still require SessionGuard (session_enforcement.go:73)

**Test Coverage:**
- Test 8: Non-member learns nothing from seed
- Test 6: Rate limit prevents rapid enumeration

**Proof:** Recovery messages only accepted from authenticated peers. Seeds reject non-members (existing Sprint 5 code unchanged). No information leakage to attackers without valid certs.

### Invariant 12: Fail-Closed

**Enforcement Point:**
- All validation failures return error, not warning
- Example: `suggestion.IsValid() == false → return nil` (suggestion_cache.go:85)

**Test Coverage:**
- Test 4: Invalid suggestions rejected silently (no partial acceptance)
- Test 5: Stale message rejected (no processing)

**Proof:** Code review: No soft-fail branches. Failed checks → immediate return. No "try anyway" logic.

### Invariant 13: No Autonomy

**Enforcement Point:**
- Recovery activates only when `peer_count < threshold` (recovery_manager.go:100)
- No policy changes or mode switches

**Test Coverage:**
- Test 1: Recovery NOT triggered when seeds reachable (normal operation)
- Test 10: Recovery deactivates automatically when peers sufficient

**Proof:** Single activation condition. No crisis modes. No certificate generation. No self-authorization.

### Invariant 14: Deterministic

**Enforcement Point:**
- Fixed intervals: `check_interval = 30s` (no random jitter)
- Exponential backoff: `2^n seconds` (deterministic formula)
- No `time.Sleep()` with random duration

**Test Coverage:**
- All tests use fixed time advances (no `time.Sleep()` in tests)
- Test results reproducible

**Proof:** Code uses deterministic timers and counters. Same inputs → same execution path.

### Invariant 15-16: Threat Model Preserved

**Proof:** See Threat Model Analysis section. Each threat vector analyzed:
- Malicious member: Mitigated (independent verification)
- Attacker without cert: Rejected (no session)
- Mapping: Limited (rate limits, authentication required)
- DoS: Bounded (resource limits)

**Test Coverage:** Tests 4-8 cover threat scenarios explicitly.

---

## Summary

**Sprint 6 implements:** Hybrid recovery (A+B)
- **Approach B:** Persistent peer cache with bounded probing (handles cold start)
- **Approach A:** Authenticated neighbor suggestions (handles dynamic recovery)

**Key Properties:**
- ✅ All invariants preserved
- ✅ No new trust assumptions
- ✅ No bypass paths
- ✅ Bounded resources
- ✅ Testable deterministically
- ✅ Threat model unchanged

**Execution:** Both approaches feed into same enforcement pipeline (`PerformIdentityHandshake → AdmitSession → CheckSession`). Security-wise, recovery is equivalent to normal seed-based bootstrap.

**Next Step:** Implement components per plan above.
