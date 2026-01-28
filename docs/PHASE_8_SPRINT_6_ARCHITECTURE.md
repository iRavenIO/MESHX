# Phase 8 Sprint 6: Neighbor-Assisted Recovery Architecture

## Overview

This document describes the neighbor-assisted recovery mechanism that enables nodes to rejoin the MESHX network after total seed loss or extended offline periods, **without introducing any new trust assumptions**.

## Problem Statement

### Scenarios Requiring Recovery

1. **Total Seed Loss**: All configured seed nodes are unreachable (network partition, infrastructure failure)
2. **Long Offline Period**: Node was offline so long that all cached peers are gone
3. **Network Churn**: Extreme peer turnover leaves node with no valid neighbors
4. **Configuration Loss**: Node loses its peer list but retains its own identity certificate

### Current Limitation

Without seeds, a node cannot discover any peers to connect to. Even if neighbors know of other reachable peers, there's no mechanism to share this information.

## Design Goals

### Security Requirements (Non-Negotiable)

1. **Zero-Trust Preserved**: No new trust assumptions introduced
2. **Fail-Closed**: Invalid suggestions are rejected, not partially accepted
3. **No Bypasses**: All recovery paths go through full identity verification
4. **No Autonomy**: No learning, policy decisions, or self-escalation
5. **Abuse-Resistant**: Attackers cannot use recovery for network mapping or amplification

### Functional Requirements

1. **Seed-Independence**: Network can self-heal without seed availability
2. **Bounded Resources**: Suggestion cache has hard limits (memory, size, TTL)
3. **Rate-Limited**: Protection against suggestion spam
4. **Simple**: Minimal complexity, easy to verify correctness

## Architecture

### Component Overview

```
┌─────────────────────────────────────────────────────────────┐
│ Node A (Isolated)                                           │
│                                                             │
│  ┌──────────────────┐      ┌──────────────────┐           │
│  │ RecoveryManager  │──────│ SuggestionCache  │           │
│  └────────┬─────────┘      └──────────────────┘           │
│           │                                                 │
│           │ Request suggestions                            │
└───────────┼─────────────────────────────────────────────────┘
            │
            │ (Encrypted, Authenticated)
            │
┌───────────▼─────────────────────────────────────────────────┐
│ Node B (Authenticated Neighbor)                             │
│                                                             │
│  ┌──────────────────┐      ┌──────────────────┐           │
│  │ RecoveryProtocol │──────│ Known Peers      │           │
│  └────────┬─────────┘      └──────────────────┘           │
│           │                                                 │
│           │ Provide suggestions (bounded)                  │
└───────────┼─────────────────────────────────────────────────┘
            │
            │ PeerSuggestion { PeerID, Endpoint, PubKeyHash, CertHash }
            │
┌───────────▼─────────────────────────────────────────────────┐
│ Node A (Attempts Connection)                                │
│                                                             │
│  ┌──────────────────────────────────────────────┐          │
│  │ PerformIdentityHandshake(suggested_peer)     │          │
│  │   ├─ Verify MembershipCertificate            │          │
│  │   ├─ Check admin signature                   │          │
│  │   ├─ AdmitSession via SessionGuard           │          │
│  │   └─ Full zero-trust enforcement             │          │
│  └──────────────────────────────────────────────┘          │
└─────────────────────────────────────────────────────────────┘
```

### Data Structures

#### PeerSuggestion

```go
type PeerSuggestion struct {
    PeerID        gossip.NodeID  // Suggested peer's node ID
    Endpoint      string          // IP:port where peer can be reached
    PublicKeyHash [32]byte        // SHA256(peer's Ed25519 public key)
    CertHash      [32]byte        // SHA256(peer's MembershipCertificate)
    ValidUntil    time.Time       // Expiry time for this suggestion
    SuggestedBy   gossip.NodeID   // Who suggested this peer
    SuggestedAt   time.Time       // When suggestion was made
}
```

**Key Properties:**
- All fields are **untrusted hints**
- `PublicKeyHash` and `CertHash` are used for pre-filtering, NOT verification
- Actual verification happens during handshake
- Suggestions expire via `ValidUntil` (default: 1 hour)

#### SuggestionCache

```go
type SuggestionCache struct {
    suggestions    map[gossip.NodeID]*PeerSuggestion
    maxSize        int           // Hard limit (default: 200)
    ttl            time.Duration // Suggestion lifetime (default: 1 hour)
    rateLimiter    map[gossip.NodeID]*RateLimiter
    maxPerSource   int           // Max suggestions per peer (default: 10)
    maxRequestRate int           // Max requests per peer per minute (default: 5)
}
```

**Security Properties:**
- Bounded size prevents memory exhaustion
- TTL prevents stale suggestions
- Per-source rate limiting prevents spam
- Request rate limiting prevents amplification

### Protocol Messages

#### RequestPeerSuggestions

```go
type RequestPeerSuggestions struct {
    RequestID   [16]byte       // Random nonce for request tracking
    MaxResults  int            // Max peers requested (capped at 10)
    Timestamp   time.Time      // Request timestamp (replay protection)
}
```

**Enforcement:**
- MUST be encrypted with session key
- MUST be sent over authenticated session
- Rate limited: max 5 requests per peer per minute
- Response size capped: max 10 suggestions per response

#### ProvidePeerSuggestions

```go
type ProvidePeerSuggestions struct {
    RequestID   [16]byte
    Suggestions []*PeerSuggestion  // Bounded to 10 max
    Timestamp   time.Time
}
```

**Enforcement:**
- MUST be encrypted with session key
- MUST be sent over authenticated session
- Suggestions filtered to exclude requester
- Only peers with recent activity included (active in last 10 minutes)

### Recovery Flow

#### Step 1: Trigger Conditions

Recovery mode activates when:
```
(peer_count < min_threshold) AND (seed_reachable == 0)
```

Default: `peer_count < 3` and no seeds available

#### Step 2: Request Suggestions

```
FOR EACH authenticated_neighbor:
    IF rate_limit_ok(neighbor):
        send(RequestPeerSuggestions)
        wait_for(ProvidePeerSuggestions, timeout=5s)
        add_to_cache(suggestions)
```

**Key Point:** Only authenticated neighbors can participate. Unauthenticated peers cannot send or receive recovery messages.

#### Step 3: Validate Suggestions

```
FOR EACH suggestion IN cache:
    IF suggestion.ValidUntil < now():
        discard(suggestion)
    IF already_connected(suggestion.PeerID):
        discard(suggestion)
    IF suggestion_attempts(suggestion.PeerID) > max_retries:
        discard(suggestion)
```

#### Step 4: Attempt Connection

```
FOR EACH valid_suggestion:
    result = PerformIdentityHandshake(suggestion.Endpoint)
    IF result.success:
        session = AdmitSession(result.peerID, result.sessionKey)
        recovery_complete = (peer_count >= min_threshold)
        BREAK IF recovery_complete
    ELSE:
        mark_failed(suggestion)
        penalize_source(suggestion.SuggestedBy)
```

**Critical Enforcement Point:** `PerformIdentityHandshake()` performs full certificate validation. If the peer doesn't have a valid admin-signed certificate, connection is rejected.

#### Step 5: Recovery Success

Recovery succeeds when:
```
peer_count >= min_threshold
```

At this point, normal gossip anti-entropy will discover additional peers naturally.

### Security Proof

**Theorem:** Neighbor-assisted recovery does not weaken zero-trust enforcement.

**Proof:**

1. **Suggestions are hints only**
   - PeerSuggestion is equivalent to a DNS result or config file entry
   - Contains no authority, no signature, no proof of membership
   - Receiving a suggestion grants no privileges

2. **Full verification required**
   - Every suggested peer goes through `PerformIdentityHandshake()`
   - Handshake requires valid `MembershipCertificate`
   - Certificate signature is verified with admin public key
   - If verification fails, connection is rejected (fail-closed)

3. **No trust inheritance**
   - Node B suggesting peer C does NOT imply C is trusted
   - Node A must independently verify C's certificate
   - B's authenticity does not transfer to C

4. **Attack analysis**
   - Attacker without valid cert: Rejected at handshake (certificate validation fails)
   - Attacker with valid cert: Already authorized by admin (legitimate member)
   - Therefore: Recovery cannot grant unauthorized access

5. **Equivalence to seed bootstrap**
   - Seed bootstrap: Config file → Connect → PerformIdentityHandshake
   - Neighbor recovery: Suggestion → Connect → PerformIdentityHandshake
   - Security-wise: Identical enforcement path

**Conclusion:** Recovery preserves zero-trust. QED.

### Abuse Resistance

#### Attack Vector: Suggestion Spam

**Threat:** Malicious peer floods node with fake suggestions to exhaust memory.

**Mitigations:**
1. Cache bounded to 200 entries (hard limit)
2. Per-source limit: max 10 suggestions from any peer
3. TTL: suggestions expire after 1 hour
4. Rate limiting: max 5 requests per peer per minute
5. LRU eviction: oldest suggestions dropped first

**Result:** Memory usage bounded to ~40KB (200 × 200 bytes). Spam cannot cause OOM.

#### Attack Vector: Network Mapping

**Threat:** Attacker requests suggestions to discover network topology.

**Mitigations:**
1. Only authenticated peers can request suggestions
2. Responses bounded to 10 peers maximum
3. Only peers with recent activity included (active in last 10 minutes)
4. No full topology disclosure
5. Request rate limited to 5/minute

**Result:** Attacker learns at most 10 peers per request, 50 peers per minute. Requires valid certificate to participate.

#### Attack Vector: Amplification

**Threat:** Attacker uses recovery protocol to amplify traffic (DDoS).

**Mitigations:**
1. Response size capped at 10 suggestions (~2KB)
2. Requests must be encrypted/authenticated (computational cost)
3. Rate limited to 5 requests per minute
4. No open relays or unauthenticated endpoints

**Result:** No amplification factor. Each request costs more than response.

#### Attack Vector: Fake Peer Injection

**Threat:** Attacker suggests fake peers to poison cache.

**Mitigations:**
1. Suggestions are pre-filtered but not trusted
2. Connection attempt requires full certificate validation
3. Failed connections penalize suggestion source
4. Repeated failures reduce trust in source

**Result:** Fake peers are discovered at handshake and rejected. Source reputation degrades.

### Performance Characteristics

**Memory Overhead:**
- SuggestionCache: ~40KB (200 entries × 200 bytes)
- RateLimiter state: ~10KB (100 peers × 100 bytes)
- Total: ~50KB per node

**Network Overhead:**
- Request: ~100 bytes
- Response: ~2KB (10 suggestions × 200 bytes)
- Frequency: Only during recovery (rare)

**Latency:**
- Request-response RTT: ~5ms (local network)
- Handshake attempt: ~50ms per peer
- Full recovery: <5 seconds (typical)

## Integration Points

### Node Lifecycle

```
Node.Run():
    InitializeSessionEnforcement()
    StartPeriodicSessionMaintenance()
    StartRecoveryManager()  // NEW

RecoveryManager.Run():
    WHILE running:
        IF needs_recovery():
            TryRecoveryViaNeighbors()
        SLEEP(recovery_check_interval)  // Default: 30 seconds
```

### Message Handlers

```
Node.handleMessage(msg):
    CASE RequestPeerSuggestions:
        IF NOT EnforcementEnabled():
            REJECT("Session enforcement required")
        IF NOT CheckSession(sender):
            REJECT("Invalid session")
        IF NOT RateLimitOK(sender):
            REJECT("Rate limit exceeded")

        suggestions = GetRecentPeers(msg.MaxResults)
        response = ProvidePeerSuggestions(suggestions)
        SendEncrypted(sender, response)

    CASE ProvidePeerSuggestions:
        IF NOT CheckSession(sender):
            REJECT("Invalid session")

        AddToCache(msg.Suggestions)
```

### Gossip Integration

Recovery operates alongside existing gossip anti-entropy:
- Gossip discovers peers via CPDigest exchange (normal operation)
- Recovery discovers peers via neighbor suggestions (fallback)
- Both paths converge to PerformIdentityHandshake()

## Monitoring & Observability

### Metrics to Export

```
meshx_recovery_attempts_total{result="success|failure"}
meshx_recovery_suggestions_received_total{source="peer_id"}
meshx_recovery_suggestions_cached{status="valid|expired|rejected"}
meshx_recovery_handshake_attempts_total{result="success|failure"}
meshx_recovery_mode_active{value="0|1"}
```

### Debug Logs

```
INFO: Recovery mode activated (peer_count=1, threshold=3)
DEBUG: Requesting suggestions from peer 0x1234... (attempt 1/3)
DEBUG: Received 7 suggestions from peer 0x1234...
DEBUG: Attempting connection to suggested peer 0x5678...
INFO: Handshake succeeded with peer 0x5678... (recovery progress: 2/3)
INFO: Recovery complete (peer_count=3)
```

## Testing Strategy

### Unit Tests

1. **SuggestionCache**
   - Bounded size enforcement
   - TTL expiration
   - Rate limiting per source
   - LRU eviction

2. **RecoveryProtocol**
   - Message serialization
   - Request/response matching
   - Bounds enforcement

### Integration Tests

1. **Total Seed Loss**
   - 3-node network, seeds go down
   - Node A loses all peers except B
   - A requests suggestions from B
   - A connects to suggested peer C
   - Verify: A recovers full connectivity

2. **Long Offline Period**
   - Node A offline for 2 hours
   - All cached peers expired
   - A reconnects, uses recovery
   - Verify: A rebuilds peer list

3. **Malicious Suggestions**
   - Attacker suggests fake peers (no valid certs)
   - Node attempts handshake, all fail
   - Verify: Fake peers rejected, attacker penalized

4. **Rate Limit Enforcement**
   - Attacker spams suggestion requests
   - Verify: Requests blocked after limit

5. **Cache Bounds**
   - Flood node with 1000 suggestions
   - Verify: Cache capped at 200, memory bounded

### E2E Tests

1. **Recovery Under Churn**
   - 10-node network with 50% churn rate
   - Seeds unreachable
   - Verify: All nodes maintain connectivity via recovery

2. **Mixed Valid/Invalid Peers**
   - Suggestions include 50% expired certs, 50% valid
   - Verify: Invalid peers filtered, valid peers connected

3. **Replay Attack**
   - Replay old suggestion messages
   - Verify: Rejected (timestamp validation)

## Configuration

```yaml
recovery:
  enabled: true
  min_peer_threshold: 3          # Trigger recovery below this
  check_interval: 30s            # How often to check if recovery needed
  suggestion_ttl: 1h             # Suggestion cache lifetime
  max_cache_size: 200            # Hard limit on cached suggestions
  max_per_source: 10             # Max suggestions from one peer
  max_request_rate: 5            # Max requests per peer per minute
  max_response_size: 10          # Max peers per response
  handshake_timeout: 10s         # Timeout per connection attempt
  max_retry_per_peer: 3          # Max retries for same suggestion
```

## Migration & Rollout

### Phase 1: Implementation
- Add RecoveryManager, SuggestionCache, protocol messages
- Wire into Node lifecycle
- Disabled by default

### Phase 2: Testing
- Enable in test networks
- Verify zero-trust preservation
- Stress test with synthetic churn

### Phase 3: Opt-In Rollout
- Enable via config flag
- Monitor metrics
- Gather feedback

### Phase 4: Default Enable
- After 2 weeks of stable operation
- Recovery becomes standard behavior

## Threat Model Update

**New Attack Surfaces:**
- Recovery protocol messages (encrypted, authenticated)
- Suggestion cache (bounded, rate-limited)

**Mitigations:**
- All messages go through SessionGuard
- Cache has hard resource bounds
- Rate limiting prevents abuse
- Full verification required for suggested peers

**Risk Assessment:**
- **Network mapping:** Low (requires valid cert, rate limited, bounded responses)
- **Amplification:** None (request cost > response cost)
- **Memory exhaustion:** None (hard bounds)
- **Unauthorized access:** None (full cert validation required)

**Conclusion:** No new security risks introduced. Zero-trust preserved.

## Summary

Neighbor-assisted recovery enables network self-healing under seed loss while maintaining absolute zero-trust guarantees. The mechanism treats peer suggestions as untrusted hints that must pass full identity verification. Security-wise, recovery is equivalent to seed-based bootstrap: both converge to the same enforcement path (`PerformIdentityHandshake → AdmitSession → CheckSession`).

The system is abuse-resistant through bounded caches, rate limiting, and TTL enforcement. Memory and network overhead are minimal. Recovery activates automatically when connectivity drops below threshold and deactivates once sufficient peers are reachable.

**Key Insight:** This is not a new trust model—it's a new peer discovery mechanism that feeds into the existing zero-trust enforcement pipeline.
