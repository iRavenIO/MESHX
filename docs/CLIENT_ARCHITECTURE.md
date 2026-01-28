# MESHX Client Architecture (Phase 6.0 Sprint 4)

**Document Version:** Phase 6.0 Complete
**Last Updated:** 2026-01-27
**Status:** Production Ready

---

## Purpose

This document defines how MESHX clients behave on different platforms, why platform constraints exist, and how configuration precedence works.

**Core Philosophy:**
Different platforms have different risk profiles. Architecture must reflect reality, not wishful thinking.

---

## Platform Capability Matrix

### Mobile Platforms (Android, iOS)

**Hard Constraints:**
- **Allowed Roles:** CLIENT ONLY
- **Default Role:** CLIENT
- **Max Bandwidth:** 5 Mbps
- **Max Flows:** 4 concurrent
- **Max Object Size:** 64 KB
- **DTN Allowed:** Yes (essential for mobile)
- **Optimized For:** Battery life, not throughput

**Why CLIENT ONLY?**

Mobile devices CANNOT be relay or exit nodes. This is a **hard security constraint**, not a configuration option.

**Reasons:**

1. **Network Instability**
   - WiFi ↔ Cellular switching breaks connections
   - Mobile IPs change frequently (CGNAT, roaming)
   - Background restrictions prevent reliable forwarding

2. **Battery Constraints**
   - Relay/exit roles drain battery rapidly
   - Background network activity killed by OS
   - Users will disable app if battery impact is high

3. **User Mobility**
   - Device moves between locations (home, work, transit)
   - Unpredictable connectivity patterns
   - Cannot provide stable relay service

4. **Security Risk**
   - User may not understand they're forwarding traffic
   - Compromised device becomes attack vector
   - Minimal surface area = better security posture

**Design Decision:**
Mobile = CLIENT ONLY. No exceptions. No admin override.

---

### Desktop Platforms (Windows, macOS, Linux)

**Hard Constraints:**
- **Allowed Roles:** CLIENT, RELAY, EXIT
- **Default Role:** CLIENT
- **Relay/Exit Requires:** AdminPolicy + User Opt-In
- **Max Bandwidth:** 100 Mbps (default, can be raised by admin)
- **Max Flows:** 50 concurrent
- **Max Object Size:** 1024 KB (1 MB)
- **DTN Allowed:** Yes
- **Optimized For:** Balanced (not saturating like server)

**Why Requires Admin + User?**

Desktop devices CAN relay/exit, but only with explicit authorization:

1. **Admin Authorization (AdminPolicy)**
   - Operator must sign policy allowing relay/exit
   - Time-bounded (policies expire)
   - Cryptographically verified (Ed25519 signatures)

2. **User Opt-In (ClientConfig)**
   - User must explicitly enable relay/exit in settings
   - User sees warning about implications
   - User can disable at any time

**Rationale:**
Desktop devices have stable power and network, but user must understand and consent to forwarding traffic.

---

### Server Platforms (VPS, Dedicated Hardware)

**Hard Constraints:**
- **Allowed Roles:** CLIENT, RELAY, EXIT
- **Default Role:** RELAY (servers exist to forward)
- **Relay/Exit Requires:** AdminPolicy (no user override)
- **Max Bandwidth:** Unlimited (0 = no cap)
- **Max Flows:** 10,000 concurrent
- **Max Object Size:** 2048 KB (2 MB)
- **DTN Allowed:** No (always connected)
- **Optimized For:** Maximum throughput

**Why No User Preferences?**

Servers are operator-controlled infrastructure. AdminPolicy dictates all behavior.

---

## Configuration Resolution Model

MESHX uses a **three-layer configuration model** with strict precedence:

```
Platform Capabilities (Hard Limits)
        ↓
AdminPolicy (Operator Constraints)
        ↓
ClientConfig (User Preferences)
```

### Precedence Rules

1. **Platform > Admin > User**
   Platform capabilities are hard limits that cannot be exceeded.

2. **Admin Can Restrict, Not Expand**
   AdminPolicy cannot grant capabilities the platform doesn't have.

3. **User Can Only Lower, Not Raise**
   User preferences can make things more conservative, never less.

### Resolution Algorithm

For each setting:
```
effective_value = min(platform_cap, admin_cap, user_pref)
```

**Example: Bandwidth**

- Platform: 100 Mbps (hard cap)
- Admin: 50 Mbps (policy constraint)
- User: 20 Mbps (personal limit)
- **Result:** 20 Mbps (minimum wins)

**Example: Role Selection**

- Platform: [CLIENT, RELAY, EXIT] (desktop)
- Admin: [CLIENT, RELAY] (no exit allowed)
- User: EnableRelay=true
- **Result:** RELAY (all constraints satisfied)

**Example: Role Blocked**

- Platform: [CLIENT] (mobile)
- Admin: [CLIENT, RELAY] (allows relay)
- User: EnableRelay=true
- **Result:** CLIENT (platform overrides everything)

---

## ClientConfig Structure

User preferences are captured in `ClientConfig`:

```go
type ClientConfig struct {
    // Role preferences
    EnableRelay bool
    EnableExit  bool

    // Resource preferences (can lower, not raise)
    PreferredBandwidthMbps *int
    PreferredMaxFlows      *int

    // Exit preferences (soft hints)
    PreferredExitRegions []string // ISO codes
    AvoidedExitRegions   []string
    AllowInternalExits   bool

    // Behavioral preferences
    AggressiveRampUp bool
    ConservativeMode bool

    // DTN preferences
    EnableDTN           bool
    MaxDTNQueueSizeMB   int
}
```

### User Preferences Are Soft Hints

**Key Principle:**
User preferences guide behavior but CANNOT break survivability.

**Examples:**

✅ **User Can:**
- Prefer exits in Europe
- Avoid exits in certain countries
- Lower bandwidth cap
- Enable conservative mode

❌ **User CANNOT:**
- Force specific exit (fail-open if unavailable)
- Exceed platform bandwidth cap
- Enable roles platform doesn't support
- Break fail-open behavior

---

## Exit Preference Semantics

### Preferred Exit Regions

**User Says:** "I prefer exits in Germany and Netherlands"

**System Behavior:**
- Score DE/NL exits higher (+0.5 bonus)
- Still consider other exits if DE/NL unavailable
- Health trumps preference (won't use unhealthy DE exit)
- **Fail-Open:** If only US exit available, use it

**UI Text:**
> "Exit preference is a hint, not a guarantee. The system will use your preferred regions when available and healthy."

### Avoided Exit Regions

**User Says:** "Avoid exits in Russia and China"

**System Behavior:**
- Penalize RU/CN exits (-0.3 score)
- Still consider them if all other exits burned
- **Fail-Open:** If only RU exit available, use it

**UI Text:**
> "Avoided regions are deprioritized but not blocked. If all other exits fail, the system will use avoided regions to maintain connectivity."

### Internal Exits

**User Says:** "Do not use internal exits (inside Iran)"

**System Behavior:**
- Penalize IR exits significantly (-0.4 score)
- Prefer external exits
- **Fail-Open:** If all external exits burned, use internal

**UI Text:**
> "Internal exits (located inside censored region) are avoided by default but used as last resort for survivability."

---

## UI/UX Semantics (For Client Implementers)

### Role Configuration UI

**Mobile:**
```
[✓] Client Mode
    Connect to MESHX network as a client

[ ] Relay Mode (Not Available)
    Your device cannot act as a relay due to platform limitations

[ ] Exit Mode (Not Available)
    Your device cannot act as an exit due to platform limitations
```

**Desktop:**
```
[✓] Client Mode
    Connect to MESHX network as a client

[ ] Relay Mode (Requires Operator Authorization)
    Forward traffic for other users
    ⚠️ Requires signed admin policy and increases bandwidth usage

[ ] Exit Mode (Requires Operator Authorization)
    Act as exit point for other users
    ⚠️ Requires signed admin policy and visible IP address
```

### Bandwidth Configuration UI

```
Bandwidth Limit: [____] Mbps

Platform Maximum: 100 Mbps
Admin Policy Cap: 50 Mbps (set by operator)
Your Preference:  [20] Mbps

ℹ️ You can set a lower limit to reduce data usage.
   You cannot exceed the operator's cap (50 Mbps).
```

### Exit Preference UI

```
Preferred Exit Regions: [DE] [NL] [CH]
Avoided Exit Regions:   [RU] [CN]

ℹ️ Preferences guide exit selection but do not guarantee routing.
   If your preferred exits are unavailable or unhealthy, the system
   will automatically select the best available alternative.

[ ] Allow internal exits (within censored region)
```

---

## Security Constraints and Rationale

### Why AdminPolicy is Mandatory for Relay/Exit

**Threat Model:**

1. **Accidental Exposure**
   User enables relay without understanding implications
   → Bandwidth exhaustion, IP blocking, legal risk

2. **Compromised Device**
   Malware enables relay role on user's device
   → Network becomes attack vector

3. **Operator Control**
   Operator needs to control network growth
   → Prevent uncontrolled relay proliferation

**Mitigation:**
AdminPolicy (signed, time-bounded) ensures operator explicitly authorizes each relay/exit.

### Why Mobile Cannot Relay/Exit (Deep Dive)

**Background Restrictions:**
- iOS: Background network limited to 30s bursts
- Android: Doze mode kills background network
- Result: Cannot provide reliable forwarding

**Battery Drain:**
- Relay: ~20-30% battery drain per hour
- Exit: ~30-40% battery drain per hour
- User perception: "This app kills my battery"

**Network Instability:**
- WiFi → Cellular switch: 2-5s connection drop
- IP change: Existing flows break
- CGNAT: Port mapping changes
- Result: Frequent connection failures

**Security:**
- Mobile malware prevalence higher than desktop
- User may not notice background network activity
- Compromised device = network attack vector

**Decision:**
Mobile = CLIENT ONLY is a **security and reliability decision**, not a performance optimization.

### Why Preferences Are Soft

**Survivability Principle:**
Network must survive even if user preferences are unsatisfiable.

**Scenarios:**

1. **All Preferred Exits Burned**
   User prefers DE/NL, but all are blocked
   → System uses US exit (fail-open)

2. **Bandwidth Cap Too Low**
   User sets 1 Mbps cap, but Mode C needs 10 KB/s minimum
   → System uses minimum viable bandwidth

3. **DTN Disabled During Blackout**
   User disables DTN, but Mode D requires it
   → System enables DTN automatically (survivability override)

**Philosophy:**
User intent is respected when possible, overridden when necessary for survival.

---

## Testing and Validation

### Test Coverage (Phase 6.0 Sprint 4)

**Platform Capabilities:**
- ✅ Mobile: CLIENT ONLY enforced (3 tests)
- ✅ Desktop: All roles allowed with admin (3 tests)
- ✅ Server: High-throughput profile (3 tests)

**Config Resolution:**
- ✅ Role precedence (Platform > Admin > User) (3 tests)
- ✅ Bandwidth precedence (min of all caps) (2 tests)
- ✅ Flow precedence (min of all caps) (2 tests)
- ✅ Exit preference merging (2 tests)
- ✅ Internal exit handling (2 tests)
- ✅ Validation (prevent impossible configs) (3 tests)

**Total:** 20 tests passing, 0 failures

---

## Future Work (Post-Phase 6.0)

### Phase 6.x: Learning Layer

- Multi-armed bandit for policy selection
- Experience gossip (nodes share what works)
- Evolutionary search (offline optimization)

See `docs/PHASE_5.8_VISION.md` for details.

### Not Planned

❌ User-controlled automatic role promotion
❌ Bypassing admin policy with user settings
❌ Hard exit preferences (no fail-open)
❌ Removing platform constraints

---

## Reference Implementation

### Creating a Desktop Client

```go
// Detect platform
platform := node.DetectPlatform()

// Get capabilities
caps := node.GetPlatformCapabilities(platform)

// Load user config
clientConfig := node.NewDefaultClientConfig()
clientConfig.EnableRelay = true // User opts into relay
clientConfig.PreferredExitRegions = []string{"DE", "NL"}

// Load admin policy (signed by operator)
adminPolicy := loadAdminPolicy() // From network or local cache

// Resolve effective config
resolver := node.NewConfigResolver(platform, logger)
resolved, err := resolver.ResolveConfig(adminPolicy, clientConfig)

// Use resolved config
if resolved.ActiveRole == node.NodeRoleRelay {
    log.Info("Acting as relay with admin authorization")
}
```

### Creating a Mobile Client

```go
// Mobile is always CLIENT
platform := node.PlatformMobile
caps := node.GetPlatformCapabilities(platform)

// User config (relay/exit ignored on mobile)
clientConfig := node.NewDefaultClientConfig()
clientConfig.PreferredExitRegions = []string{"US"}

// Resolve (role forced to CLIENT)
resolver := node.NewConfigResolver(platform, logger)
resolved, err := resolver.ResolveConfig(nil, clientConfig)

// Result: Always CLIENT
assert(resolved.ActiveRole == node.NodeRoleClient)
```

---

## Summary

**Key Takeaways:**

1. **Platform capabilities are hard limits** (cannot be overridden)
2. **AdminPolicy provides operator control** (signed, time-bounded)
3. **User preferences guide, not command** (can restrict, not expand)
4. **Mobile = CLIENT ONLY** (security and reliability)
5. **Desktop can relay/exit** (with admin + user consent)
6. **Preferences are soft hints** (fail-open for survivability)

**Architecture Principle:**
Reflect reality in design. Mobile devices are not reliable relays. Preferences are not guarantees. Survival overrides everything.

---

## Contact

Questions? Issues? See main project documentation or raise issue.

**Status:** Production Ready (Phase 6.0 Complete)
