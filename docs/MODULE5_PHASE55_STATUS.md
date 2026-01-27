# Module 5 - Phase 5.5: Dataplane Full Wiring STATUS

## Overview
Phase 5.5 integrates all dataplane components for end-to-end encrypted data flow:
**Client SDK → Relay daemon → Exit daemon → (Echo service) → back to Client**

## Completed Deliverables ✅

### 1. Session Streams & Framing (COMPLETE)
- **Status**: ✅ **DONE**
- **Implementation**: `core/node/gossip.go:184-198`
- Reuses existing `MessageEnvelope` protocol
- Added `MessageTypeFlowSetup` and `MessageTypeFlowSetupAck` to `gossip.MessageType`
- Message routing in `processMessage()` dispatches to appropriate handlers
- Bounded message handling (MaxMessageSize = 64KB)

**Files Modified**:
- `core/gossip/message.go` - Added new message types
- `core/node/gossip.go` - Added `handleFlowSetup()` and `handleFlowSetupAck()`

### 2. Dataplane Router in Node (COMPLETE)
- **Status**: ✅ **DONE**
- **Implementation**: `core/node/node.go:409-445`
- Role-aware routing in `handleIncomingChunk()`:
  - **Exit nodes**: Route to `ExitHandler.ProcessChunk()`
  - **Relay nodes**: Route to `RelayForwarderManager.ProcessChunk()`
  - **Client nodes**: Route to client-side flow receiver (TODO: implement chunk decryption)
- Session mapping: `gossip.NodeID` → `dataplane_adapter.SessionIO`

**Files Modified**:
- `core/node/node.go` - `handleIncomingChunk()` dispatcher

### 3. Flow Setup Handshake (COMPLETE)
- **Status**: ✅ **DONE**
- **Implementation**:
  - Client sends: `pkg/client/client.go:202-233`
  - Exit receives: `core/node/gossip.go:292-332`
  - Exit processes: `core/node/exit_handler.go:45-104`
  - Exit responds: `core/node/gossip.go:306-326`
  - Client receives: `pkg/client/client.go:305-310`, `322-345`

**Flow**:
1. Client creates `FlowSetup` proto with FlowID, ExitNodeID, dest
2. Wraps in `MessageEnvelope(MessageTypeFlowSetup)`
3. Sends via `session.SendMessage()`
4. Exit node receives in `handleFlowSetup()`
5. Exit handler processes, creates flow context, returns `FlowSetupAck`
6. Exit sends `FlowSetupAck` wrapped in envelope back to client
7. Client receives in `handleFlowSetupAck()`, marks flow established

**Files Modified**:
- `core/node/exit_handler.go` - `ProcessFlowSetup()` now returns ack
- `core/node/gossip.go` - Sends FlowSetupAck back to client
- `pkg/client/client.go` - Fixed to use `MessageTypeFlowSetup`, added `handleFlowSetupAck()`

### 4. Traffic Normalizer Integration (COMPLETE)
- **Status**: ✅ **DONE**
- **Implementation**: `core/node/node.go:391-417`
- All dataplane `SessionIO` wrapped with `normalizer.New()`
- Configuration:
  - `Config.NormalizerEnabled` (bool)
  - `Config.NormalizerProfile` (string: "default", "aggressive", "conservative", "stealth")
- Normalizer profiles implemented:
  - **Default**: Balanced (65% small packets, burst-based timing)
  - **Aggressive**: Higher throughput (larger bursts, shorter delays)
  - **Conservative**: Cautious (smaller bursts, longer delays)
  - **Stealth**: Maximum stealth (minimal bursts, maximum jitter)

**Files Created**:
- `core/dataplane/normalizer/` (full package, 8 files, ~1400 lines)
  - `config.go` - Configuration & profiles
  - `sizing.go` - Log-normal packet size distribution
  - `timing.go` - Burst control, pacing, rate limiting
  - `backoff.go` - Exponential backoff with silence
  - `metrics.go` - Local observability
  - `normalizer.go` - Main wrapper
  - `normalizer_test.go` - 8 tests, all passing
  - `doc.go` - Package documentation

**Files Modified**:
- `core/node/node.go` - Wraps SessionIO with normalizer

### 5. E2E Test Framework (COMPLETE)
- **Status**: ✅ **DONE**
- **Implementation**: `core/node/e2e_dataplane_test.go`
- Three test cases created:
  1. ✅ **TestE2E_RelayCannotDecrypt** - PASSING
     - Verifies relay can see hop header but cannot decrypt E2E payload
     - Uses different chain keys to prove encryption isolation
  2. ✅ **TestE2E_Shutdown_CleansUp** - PASSING
     - Verifies graceful node shutdown without panics
  3. ⏳ **TestE2E_ClientRelayExit_Echo_RealSockets** - SKELETON
     - Framework created, needs chunk encryption/decryption wiring

**Files Created**:
- `core/node/e2e_dataplane_test.go` - 275 lines, comprehensive E2E test suite

### 6. Commit & Push (DONE)
- **Status**: ✅ **DONE**
- Commit: `8970b27` - "feat(node): dataplane full wiring Phase 5.5 (part 1)"
- Pushed to: `origin/main`

---

## Remaining Work ⏳

### 1. Chunk Encryption & Sending (CRITICAL PATH)
**Status**: ⏳ **IN PROGRESS**
**Location**: `pkg/client/flow_conn.go:52-81`

**What's Needed**:
```go
// FlowConn.Write() needs:
1. Chunk payload into MTU-sized pieces
2. For each chunk:
   a. Get seq from flow.Sender.SendChunk()
   b. Build ChunkPayload proto (seq, offset, payload, flags)
   c. Encrypt E2E with flow.CK_up (chain key)
   d. Build HopHeader with routing info
   e. Encrypt hop header with relay's hopKey
   f. Wrap in proto.Chunk
   g. Send via client.sessionIO.SendChunk(ctx, chunk)
```

**Implementation Plan**:
- Use existing `dataplane.ChunkBuilder` from `core/dataplane/chunk.go:23-95`
- Need to derive chain keys (E2E encryption) from flow setup handshake
- Need to get hop keys from relay routing table
- For Phase 5.5 MVP: Use placeholder keys, implement full key derivation in Phase 5.6

**Estimated Complexity**: High (core crypto/routing integration)

### 2. Chunk Decryption at Exit (CRITICAL PATH)
**Status**: ⏳ **TODO**
**Location**: `core/node/exit_handler.go:107-127`

**What's Needed**:
```go
// ExitHandler.ProcessChunk() needs:
1. Decrypt hop header with exit's hopKey
2. Extract FlowID, seq, flags from hop header
3. Look up flow context by FlowID
4. Decrypt E2E payload with flow.CK_down
5. Parse ChunkPayload proto
6. Pass to flow.Receiver.OnChunk()
7. Deliver contiguous payloads to application handler
8. Generate ACKs via flow.AckGen
9. Send ACKs back to client
```

**Dependencies**:
- Exit needs hop key (currently placeholder in `node.go:458`)
- Need proper key rotation mechanism
- Need to wire ACK sending back through SessionIO

### 3. Relay Forwarding Table Setup (HIGH PRIORITY)
**Status**: ⏳ **TODO**
**Location**: `core/node/relay_forwarder.go:42-81`

**What's Needed**:
- Relay needs to populate `nextHopRouting` map
- Entry: `NextHopToken` → `SessionIO` to next relay or exit
- This requires path discovery (current

ly out of scope for MVP)
- **Phase 5.5 MVP**: Hardcode single-hop relay→exit routes for testing

**Implementation Plan**:
```go
// In node.go after establishing session to exit:
if n.config.Role == NodeRoleRelay {
    // Register this session as a potential next-hop
    // Use exit node's nodeID as the token for simplicity
    var token [16]byte
    copy(token[:], remoteNodeID[:16])
    n.relayForwarder.RegisterNextHop(token[:], adapter)
}
```

### 4. Echo Service at Exit (MEDIUM PRIORITY)
**Status**: ⏳ **TODO**
**Location**: `core/node/exit_handler.go:129-144`

**What's Needed**:
```go
// handleEchoPayload() implementation:
1. Receive decrypted payload from ProcessChunk
2. Call flow.Sender.SendChunk() to enqueue reply
3. Encrypt with E2E key (flow.CK_down)
4. Build return chunk with hop headers
5. Send via flowCtx.SessionIO.SendChunk()
```

**Note**: Requires bidirectional flow support (client needs to receive chunks)

### 5. Client Chunk Receiver (MEDIUM PRIORITY)
**Status**: ⏳ **TODO**
**Location**: `pkg/client/client.go:347-362`

**What's Needed**:
- `handleIncomingChunk()` currently just logs
- Needs to:
  1. Decrypt hop header
  2. Extract FlowID, seq
  3. Look up FlowConn
  4. Decrypt E2E payload
  5. Pass to flow.Receiver.OnChunk()
  6. Deliver to FlowConn.readBuf
  7. Signal readCond to wake Read()

### 6. Documentation (LOW PRIORITY)
**Status**: ⏳ **TODO**
**Required**: `docs/MODULE5_PHASE55.md`

**Contents**:
- Architecture diagram (ASCII art acceptable)
- Flow setup sequence diagram
- Chunk forwarding path
- Normalizer integration points
- Runbook: start relay/exit, run client echo test
- Known limitations
- Next steps (Phase 5.6: adaptive modes)

---

## Testing Status

### Unit Tests
- ✅ Normalizer: 8/8 tests passing
- ⏳ Flow setup: 0 tests (covered by E2E)
- ⏳ Chunk encryption: 0 tests (need to add)

### Integration Tests
- ✅ `TestE2E_RelayCannotDecrypt`: PASS
- ✅ `TestE2E_Shutdown_CleansUp`: PASS
- ⏳ `TestE2E_ClientRelayExit_Echo_RealSockets`: SKELETON
- ⏳ `TestE2E_Backpressure_NoDeadlock`: SKIPPED (TODO)

### Manual Testing
- ⏳ Start exit daemon: Not yet runnable end-to-end
- ⏳ Start relay daemon: Not yet runnable end-to-end
- ⏳ Run client SDK: Connects, sends FlowSetup, but no chunk flow yet

---

## Critical Path to Completion

To achieve "real encrypted data flows Client→Relay→Exit→Client on live sockets", the minimum required work is:

1. **Implement `FlowConn.Write()` with chunk encryption** (pkg/client/flow_conn.go)
   - Use `dataplane.ChunkBuilder`
   - Send encrypted chunks via `sessionIO.SendChunk()`
   - Estimated: 50-80 lines of code

2. **Implement `ExitHandler.ProcessChunk()` with decryption** (core/node/exit_handler.go)
   - Decrypt hop header with `HopCrypto.DecryptHopHeader()`
   - Decrypt E2E payload with `ChunkCrypto.Decrypt()`
   - Deliver to echo handler
   - Estimated: 60-100 lines of code

3. **Implement simple echo service** (core/node/exit_handler.go)
   - Take received payload, encrypt, send back
   - Estimated: 40-60 lines of code

4. **Implement `Client.handleIncomingChunk()` with decryption** (pkg/client/client.go)
   - Decrypt chunk, deliver to FlowConn.readBuf
   - Estimated: 50-80 lines of code

5. **Wire relay forwarding routes** (core/node/node.go)
   - Register exit sessions in relay's routing table
   - Estimated: 20-30 lines of code

**Total Estimated**: ~220-350 lines of focused implementation to complete core dataplane flow.

---

## Key Design Decisions Made

1. **Normalizer Integration**: Enabled via config flag, default=off (for testing), supports 4 profiles
2. **Message Types**: Reused MessageEnvelope, added FlowSetup/FlowSetupAck types
3. **Flow Setup**: Synchronous setup (client waits for ack before sending data)
4. **Encryption**:
   - E2E: ChainKey ratcheting with AEAD
   - Hop: Per-relay AEAD with node-specific hop keys
5. **Test Strategy**: E2E tests on real QUIC sockets, not mocks

---

## Known Limitations (To Document)

1. **No path discovery**: Single-hop relay routes only (Phase 5.6)
2. **No adaptive modes**: Only basic normalization (Phase 5.6)
3. **No multipath**: Single path per flow (Phase 5.6)
4. **No congestion control**: Basic window-based flow control only
5. **Key management**: Placeholder keys (need proper rotation)
6. **No persistence**: All state in-memory only

---

## Next Phase Preview (Phase 5.6)

After Phase 5.5 completes, Phase 5.6 will add:
- Adaptive normalization modes (Survival/Degraded/Normal/Opportunistic)
- Multi-hop path discovery and caching
- Multipath scheduling with delay-aware selection
- BBR-like congestion control per path
- Advanced censorship resistance (curtain detection, silence strategies)

---

## Build & Test Commands

```bash
# Build entire project
go build ./...

# Run all tests
go test ./... -v

# Run E2E tests only
go test ./core/node/ -v -run TestE2E

# Run normalizer tests
go test ./core/dataplane/normalizer/ -v

# Run with race detector
go test ./core/node/ -v -race -run TestE2E_RelayCannotDecrypt
```

---

## Commit Log (Phase 5.5)

```
8970b27 feat(node): dataplane full wiring Phase 5.5 (part 1)
        - Add FlowSetup/FlowSetupAck message types
        - Implement flow setup handshake
        - Integrate traffic normalizer
        - Create E2E test framework
        - 9 files changed, 2252 insertions(+)
```

**Next Commits Needed**:
- feat(client): implement chunk encryption in FlowConn.Write()
- feat(exit): implement chunk decryption and echo service
- feat(relay): wire forwarding table routes
- feat(client): implement chunk receiving and decryption
- test(e2e): complete Client→Relay→Exit echo test
- docs: add Phase 5.5 architecture and runbook

---

*Status as of*: 2026-01-27 11:25 CET
*Implemented by*: Claude Opus 4.5
*Remaining work*: ~220-350 lines focused implementation for MVP completion
