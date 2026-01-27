# Module 4 / Phase 3: Next Steps for Gossip Integration

## Current Status (Checkpoint)

✅ **Part 1/3 COMPLETE:** AdminState Implementation (commit e4d9b05)
- `core/adminstate/state.go` - Thread-safe admin state management
- 16 unit tests (all passing, race clean)
- Bounded storage with GC
- Epoch monotonicity, signature verification, split-view detection

## Remaining Work for Phase 3

### Part 2/3: Gossip Transport Integration

**Files to create/modify:**

1. **core/gossip/message.go** - Add MessageTypeAdminArtifact:
```go
const (
    MessageTypeUnknown MessageType = iota
    MessageTypePeerAnnounce
    MessageTypePeerLeave
    MessageTypePeerSuspect
    MessageTypePathHint
    MessageTypeAntiEntropy
    MessageTypePing
    MessageTypePong
    MessageTypeAdminArtifact  // NEW
)
```

2. **core/gossip/artifact_message.go** (NEW):
```go
package gossip

// AdminArtifactMessage carries admin artifacts via gossip
type AdminArtifactMessage struct {
    Artifacts []*admin.Artifact  // Max 10 per message
}

func EncodeAdminArtifactMessage(msg *AdminArtifactMessage) ([]byte, error)
func DecodeAdminArtifactMessage(data []byte) (*AdminArtifactMessage, error)
```

3. **core/gossip/fanout.go** - Add P0 priority for admin artifacts:
```go
// In GossipQueue:
func (gq *GossipQueue) EnqueueAdminArtifact(artifact *admin.Artifact, priority Priority) {
    // Admin artifacts go to P0 (highest priority)
    // ...
}
```

4. **core/gossip/antientropy.go** - Add artifact synchronization:
```go
// AntiEntropyDigest adds admin artifact summary
type AntiEntropyDigest struct {
    // ... existing fields ...
    MaxAdminEpoch uint64  // NEW
    ArtifactBloom []byte  // NEW (optional)
}

// Handle admin artifact sync requests
func SyncAdminArtifacts(localState *adminstate.AdminState, remoteDigest *AntiEntropyDigest) []*admin.Artifact
```

### Part 3/3: Validation and Integration

**Files to create/modify:**

1. **core/integration/artifact_handler.go** (NEW):
```go
package integration

// ArtifactHandler processes incoming admin artifacts from gossip
type ArtifactHandler struct {
    adminState *adminstate.AdminState
    gossipQueue *gossip.GossipQueue
}

func (ah *ArtifactHandler) ProcessIncomingArtifact(artifact *admin.Artifact) error {
    // 1. Validate artifact (signature, epoch, etc.)
    if err := ah.adminState.ValidateArtifact(artifact); err != nil {
        // Log security event
        return err
    }

    // 2. Apply to local admin state
    if err := ah.adminState.ApplyArtifact(artifact); err != nil {
        return err
    }

    // 3. Forward to neighbors (P0 fanout for 30s)
    ah.gossipQueue.EnqueueAdminArtifact(artifact, PriorityP0)

    return nil
}
```

2. **core/integration/coordinator.go** - Modify to check AdminState:
```go
// In ProcessGossipMessage, add:
func (c *Coordinator) ProcessGossipMessage(msg *gossip.MessageEnvelope, publicKey []byte) error {
    // ... existing code ...

    // NEW: Check admin authorization
    if !c.adminState.IsAuthorized(peer.NodeID) {
        if c.adminState.IsRevoked(peer.NodeID) {
            return ErrNodeRevoked
        }
        return ErrNodeUnauthorized
    }

    // Process message types...
    switch msg.Type {
    case gossip.MessageTypeAdminArtifact:
        return c.handleAdminArtifact(msg)
    // ... existing cases ...
    }
}

func (c *Coordinator) handleAdminArtifact(msg *gossip.MessageEnvelope) error {
    artifactMsg, err := gossip.DecodeAdminArtifactMessage(msg.Payload)
    if err != nil {
        return err
    }

    for _, artifact := range artifactMsg.Artifacts {
        c.artifactHandler.ProcessIncomingArtifact(artifact)
    }
    return nil
}
```

3. **core/membership/neighbor.go** - Add authorization check to handshake:
```go
// In AddPeer or similar:
func (nt *NeighborTable) ValidatePeer(nodeID NodeID, adminState *adminstate.AdminState) error {
    if adminState.IsRevoked(nodeID) {
        return ErrPeerRevoked
    }

    if !adminState.IsAuthorized(nodeID) {
        return ErrPeerUnauthorized
    }

    return nil
}
```

### Integration Tests Required

**File:** `core/integration/artifact_integration_test.go`

```go
func TestArtifactDissemination_ValidArtifact(t *testing.T) {
    // 1. Create 3 nodes with shared admin key
    // 2. Node A creates AddNode artifact
    // 3. Node A gossips to Node B
    // 4. Verify Node B applies artifact to AdminState
    // 5. Verify Node B forwards to Node C
    // 6. Verify all nodes have same AdminState
}

func TestArtifactValidation_InvalidSignature(t *testing.T) {
    // 1. Create artifact with wrong admin key
    // 2. Send via gossip
    // 3. Verify receiver rejects and increments security counter
}

func TestRevocationPropagation_DisconnectsPeer(t *testing.T) {
    // 1. Add node via artifact
    // 2. Establish connection
    // 3. Issue RevokeNode artifact
    // 4. Gossip propagates revocation
    // 5. Verify connection terminates within timeout
}

func TestPartialPropagation_StrictMode(t *testing.T) {
    // 1. Node A knows about Node X (has AddNode artifact)
    // 2. Node B does NOT know about Node X
    // 3. Node X attempts handshake with Node B
    // 4. Verify Node B rejects (strict mode)
}

func TestBoundedStorage_GCWorks(t *testing.T) {
    // 1. Create 100 artifacts
    // 2. Gossip to node
    // 3. Configure MaxEpochs=10
    // 4. Trigger GC
    // 5. Verify only last 10 epochs retained
    // 6. Verify revocations always kept
}
```

## Configuration Integration

**File:** `core/config.go` (or wherever main config lives)

```yaml
admin:
  keyset_path: /etc/meshx/admin_keyset.json
  strict_authorization: true
  artifact_gc:
    max_epochs: 10000
    max_age: 720h  # 30 days
    max_artifacts: 50000
    max_bytes: 67108864  # 64MB
    gc_interval: 1h

gossip:
  admin_artifacts:
    max_per_message: 10
    max_bytes_per_message: 16384
```

## Documentation to Write

1. **docs/MODULE4_PHASE3_GOSSIP_INTEGRATION.md**
   - Artifact lifecycle (create → sign → disseminate → validate → apply)
   - Propagation guarantees (probabilistic eventual consistency)
   - Safety under partial dissemination
   - Strict vs permissive modes
   - Threat model (withholding, replay, split-view)
   - Recovery from split-view

2. Update **docs/MODULE4_PROGRESS.md**
   - Mark Phase 3 complete
   - Add test counts
   - Update progress to 60%

## Success Criteria

Phase 3 is complete when:
- ✅ AdminState implemented (Part 1/3 - DONE)
- ⏳ Admin artifacts flow via gossip (Part 2/3)
- ⏳ Nodes validate and apply artifacts (Part 3/3)
- ⏳ Authorization checks in handshake
- ⏳ Revocation disconnects peers
- ⏳ All integration tests passing (race clean)
- ⏳ Configuration plumbed through
- ⏳ Documentation written

## Estimated Work

- Part 2/3 (Gossip Transport): ~400 lines implementation, ~200 lines tests
- Part 3/3 (Validation & Integration): ~300 lines implementation, ~400 lines tests
- Configuration: ~50 lines
- Documentation: ~1,000 lines
- **Total**: ~2,350 lines

## Next Commit

After completing Part 2/3 and Part 3/3:

```
Module 4 / Phase 3 (Parts 2-3/3): Gossip Integration & Validation

Integrates AdminState with Module 3 gossip for artifact dissemination:

**Gossip Transport (Part 2/3):**
- MessageTypeAdminArtifact message type
- AdminArtifactMessage payload (max 10 artifacts per message)
- P0 priority fanout for admin artifacts
- Anti-entropy synchronization for artifacts

**Validation & Integration (Part 3/3):**
- ArtifactHandler: validate, apply, forward
- Coordinator: check AdminState during message processing
- Membership: authorization check in handshake
- Configuration: admin artifact settings

**Integration Tests:**
- Artifact dissemination (valid/invalid)
- Revocation propagation
- Partial propagation safety (strict mode)
- Bounded storage GC
- 5 integration tests (all passing, race clean)

**Total Phase 3: 1,400 lines implementation, 650 lines tests**

Co-Authored-By: Claude Opus 4.5 <noreply@anthropic.com>
```

---

**Status:** Ready to continue with Part 2/3 (Gossip Transport Integration)
