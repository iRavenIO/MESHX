# meshx-admin: MESHX Phase 7 Crisis Operations CLI

## Overview

`meshx-admin` is the operator control surface for MESHX Phase 7 Crisis Mode. It provides explicit, auditable control over the complete crisis decision loop:

1. **Observe**: Issue signed TestPlans to selected nodes
2. **Evidence**: Collect and verify encrypted reports
3. **Analyze**: Aggregate results and identify patterns
4. **Decide**: Generate signed AppliedConfigs based on evidence
5. **Enforce**: Control enforcement, monitor status, and handle rollback

## Philosophy

- **No implicit actions**: Every operation is explicit
- **No hidden defaults**: All parameters must be specified
- **No unsigned operations**: All actions are cryptographically signed
- **Operator mistakes fail loudly**: Invalid operations are rejected with clear error messages

## Installation

```bash
# Build from source
go build -o meshx-admin cmd/meshx-admin/main.go

# Install globally (optional)
go install github.com/iRavenIO/MESHX/cmd/meshx-admin@latest
```

## Command Structure

```
meshx-admin
├── testplan          # TestPlan management (Observe)
│   ├── issue         # Issue signed TestPlan
│   ├── list          # List issued TestPlans
│   └── status        # Show TestPlan status
├── reports           # Report collection (Evidence)
│   ├── collect       # Collect encrypted reports
│   ├── verify        # Verify node signatures
│   └── aggregate     # Generate summary statistics
├── config            # AppliedConfig management (Decide)
│   ├── issue         # Issue signed AppliedConfig
│   ├── list          # List issued configs
│   └── status        # Show config application status
├── rollback          # Rollback & revocation (Enforce)
│   ├── issue         # Issue rollback config
│   ├── revoke        # Revoke active config
│   └── verify        # Verify rollback completion
└── node              # Node inspection (Monitor)
    ├── inspect       # Inspect node status
    ├── list          # List all nodes
    ├── health        # Check node health
    └── explain       # Explain behavior provenance
```

## Usage Examples

### 1. Issue a TestPlan (Observe)

```bash
meshx-admin testplan issue \
  --targets role:client,region:IR \
  --tests TEST_EXIT_PROBE_HTTPS,TEST_CURTAIN_DETECT \
  --duration 12h \
  --rationale "Investigating reported HTTPS blocking in IR region" \
  --sign-key operator.key
```

**Output**: Signed TestPlan JSON file (e.g., `plan-001.json`)

### 2. Collect Reports (Evidence)

```bash
meshx-admin reports collect --plan-id plan-001
meshx-admin reports verify --plan-id plan-001
meshx-admin reports aggregate --plan-id plan-001
```

**Output**: Aggregated statistics showing test results across target nodes

### 3. Issue AppliedConfig (Decide)

```bash
meshx-admin config issue \
  --from-testplan plan-001 \
  --targets role:client,region:IR \
  --actions enable_dtn,adjust_chunk_size:8 \
  --duration 24h \
  --rationale "88% HTTPS blocking detected, enable DTN for survivability" \
  --sign-key operator.key
```

**Output**: Signed AppliedConfig JSON file (e.g., `config-001.json`)

### 4. Monitor Application

```bash
meshx-admin config status --config-id config-001
meshx-admin node inspect --node-id node-client-001 --show-active-configs
```

**Output**: Status showing which nodes applied the config successfully

### 5. Rollback (if needed)

```bash
# Issue rollback config with inverse actions
meshx-admin rollback issue \
  --original-config config-001 \
  --targets role:client,region:IR \
  --rationale "Excessive queue growth observed, reverting DTN" \
  --sign-key operator.key

# Or revoke immediately without rollback
meshx-admin rollback revoke \
  --config-id config-001 \
  --rationale "False positive in test results" \
  --sign-key operator.key

# Verify rollback success
meshx-admin rollback verify \
  --rollback-config rollback-config-001 \
  --original-config config-001
```

### 6. Explain Behavior (Audit)

```bash
meshx-admin node explain \
  --node-id node-client-001 \
  --behavior dtn_enabled
```

**Output**: Complete audit trail showing:
- **WHY**: Links to TestPlan evidence
- **WHO**: Operator identity
- **FROM**: TestPlan ID and test results
- **UNTIL**: Expiration timestamp

## Command Reference

### Global Flags

- `--verbose, -v`: Verbose output
- `--debug`: Debug output
- `--version`: Show version

### testplan issue

**Required flags:**
- `--targets`: Node selection (e.g., `role:client,region:IR`)
- `--tests`: Comma-separated test IDs
- `--duration`: Plan validity (e.g., `12h`, `24h`)
- `--rationale`: Human explanation (required for audit)
- `--sign-key`: Path to operator Ed25519 private key

**Optional flags:**
- `--mode`: Operation mode (`normal` or `emergency`, default: `normal`)

### config issue

**Required flags:**
- `--from-testplan`: TestPlan ID (provenance tracking)
- `--targets`: Node selection
- `--actions`: Comma-separated actions (e.g., `enable_dtn,adjust_chunk_size:8`)
- `--duration`: Config validity (e.g., `24h`, `48h`)
- `--rationale`: Human explanation (required for audit)
- `--sign-key`: Path to operator Ed25519 private key

**Allowlisted Actions:**
1. `set_behavior_profile` - Set behavior profile (baseline, cautious, aggressive, stealth, crisis)
2. `adjust_chunk_size` - Adjust chunk size (4-64 KB)
3. `adjust_backoff_profile` - Adjust backoff profile
4. `enable_dtn` - Enable Delay-Tolerant Networking
5. `disable_dtn` - Disable Delay-Tolerant Networking
6. `adjust_exit_preference_weights` - Adjust exit node preferences
7. `adjust_probe_budget` - Adjust probing budget
8. `adjust_bandwidth_cap` - Adjust bandwidth cap (within platform limits)

### rollback issue

**Required flags:**
- `--original-config`: Config ID being rolled back
- `--targets`: Node selection (should match original)
- `--rationale`: Human explanation
- `--sign-key`: Path to operator private key
- `--duration`: Rollback config validity (default: `1h`)

### node inspect

**Required flags:**
- `--node-id`: Node ID to inspect

**Optional flags:**
- `--show-active-configs`: Include detailed active config list
- `--show-audit-log`: Include recent audit entries

### node explain

**Required flags:**
- `--node-id`: Node ID to explain

**Optional flags:**
- `--behavior`: Specific behavior to explain (e.g., `dtn_enabled`, `chunk_size`)

## Safety Guarantees

### 1. Signature Verification
All TestPlans and AppliedConfigs are Ed25519-signed. Nodes verify signatures before execution.

### 2. Time-Bounded Enforcement
All configs have explicit expiration times. Auto-expiration is enforced at the node level.

### 3. Platform Hard Limits
Platform limits cannot be overridden:
- Mobile: 5 Mbps max bandwidth
- Desktop: 100 Mbps max bandwidth
- Server: Unlimited

### 4. Allowlisted Actions
Only 8 pre-defined actions are allowed. Unknown actions are rejected, not executed.

### 5. Provenance Tracking
Every AppliedConfig links to TestPlan evidence via `--from-testplan`.

### 6. Complete Audit Trail
All operations create audit records answering:
- **WHY**: Links to evidence
- **WHO**: Operator identity
- **FROM**: Source TestPlan
- **UNTIL**: Expiration time

## MVP Status

**Current Implementation:**
- ✅ Complete CLI structure with all commands
- ✅ Flag validation and required parameter enforcement
- ✅ Signature creation (ephemeral keys in MVP)
- ✅ JSON output for TestPlans and AppliedConfigs
- ✅ Help text and examples for all commands

**Not Yet Implemented (Post-MVP):**
- ⏳ Control plane integration (report collection, node queries)
- ⏳ Persistent key management (currently generates ephemeral keys)
- ⏳ Report decryption with operator private key
- ⏳ Real-time node status queries
- ⏳ Audit log persistence and querying

**MVP Stubs:**
- `reports collect/verify/aggregate`: Show structure, no actual control plane queries
- `node inspect/list/health`: Show structure, no actual node queries
- `node explain`: Show example output, no real provenance tracing
- `rollback verify`: Show structure, no actual verification

## Implementation Files

```
cmd/meshx-admin/
├── main.go                    # Entry point (23 lines)
└── cmd/
    ├── root.go                # Root command + global flags (94 lines)
    ├── testplan.go            # TestPlan commands (243 lines)
    ├── reports.go             # Report commands (131 lines)
    ├── config.go              # AppliedConfig commands (256 lines)
    ├── rollback.go            # Rollback commands (255 lines)
    └── node.go                # Node inspection commands (305 lines)

Total: ~1307 lines of CLI code
```

## Design Decisions

### 1. Required Flags for Critical Operations
All crisis operations require `--rationale` to ensure operator intent is captured.

### 2. No Implicit Defaults
No "all nodes" shortcuts. Operators must explicitly specify `--targets`.

### 3. Unsigned Operations Rejected
All crisis operations require `--sign-key`. No operations can be issued without signatures.

### 4. Fail-Loud Philosophy
Invalid operations fail with clear error messages, not silent ignores.

### 5. MVP Stubs Show Structure
Commands that require control plane integration show expected output structure but don't implement full functionality yet.

## Security Considerations

### Key Management
- **Current (MVP)**: Ephemeral keys generated per operation
- **Production**: Operators should use HSM or secure key storage
- **Recommended**: YubiKey or similar hardware security module

### Signature Verification
- All TestPlans: Signed with operator key
- All AppliedConfigs: Signed with operator key
- All Reports: Signed with node identity key (verified by operator)

### Rationale Requirements
- All crisis operations require human explanation
- Rationale captured in audit trail
- Supports post-incident review

## Testing

```bash
# Build CLI
go build -o meshx-admin cmd/meshx-admin/main.go

# Test help output
./meshx-admin --help
./meshx-admin testplan --help
./meshx-admin config issue --help

# Test TestPlan issuance (MVP - uses ephemeral key)
./meshx-admin testplan issue \
  --targets role:client,region:IR \
  --tests TEST_EXIT_PROBE_HTTPS \
  --duration 12h \
  --rationale "Testing CLI" \
  --sign-key /tmp/test.key

# Verify output file
cat plan-*.json | jq .
```

## Future Enhancements

### Phase 7.5: Control Plane Integration
- Implement real report collection from control plane
- Implement real node status queries
- Implement real provenance tracing for `node explain`

### Phase 7.6: Key Management
- Implement secure key storage
- Support HSM integration
- Implement key rotation

### Phase 7.7: Advanced Features
- Implement batch operations (multiple configs at once)
- Implement config templates (reusable patterns)
- Implement dry-run mode (validate without executing)

## Documentation

For more information:
- **Crisis Decision Flow**: `docs/PHASE_7_CRISIS_DECISION_FLOW.md`
- **AppliedConfig Schema**: `docs/PHASE_7_APPLIED_CONFIG.md`
- **E2E Test Report**: `test/integration/PHASE7_E2E_TEST_REPORT.md`

## Support

For questions or issues with the CLI:
- Check the documentation: `docs/PHASE_7_*.md`
- Review examples in this README
- Check E2E test code: `test/integration/phase7_e2e_test.go`
