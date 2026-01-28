# MESHX v1.0 — Tag and Repository Lock

**Execute ONLY after** `EXECUTION_CLOSURE_PLAYBOOK.md` final declaration
has been signed by the operator.

---

## 1 — Pre-Tag Verification

Run these checks immediately before tagging. All must pass.

```bash
cd /path/to/MESHX/client

# 1. Clean working tree
git status
# Expected: "nothing to commit, working tree clean"

# 2. HEAD is on main
git branch --show-current
# Expected: main

# 3. HEAD is at or after 236e6ec (execution closure commit)
git log --oneline -1
# Expected: 236e6ec or later

# 4. All tests pass
go test -race -count=1 ./...
# Expected: all PASS, 0 failures

# 5. All binaries build cleanly
go build -o /dev/null ./cmd/meshx-client
go build -o /dev/null ./cmd/meshx-manager
go build -o /dev/null ./cli/meshx-activate
go build -o /dev/null ./cli/meshx-admin
# Expected: no errors

# 6. Vet is clean
go vet ./...
# Expected: no output

# 7. Execution ground truth doc exists
test -f docs/EXECUTION_GROUND_TRUTH.md && echo "EXISTS" || echo "MISSING"
# Expected: EXISTS

# 8. Closure playbook exists
test -f docs/EXECUTION_CLOSURE_PLAYBOOK.md && echo "EXISTS" || echo "MISSING"
# Expected: EXISTS

# 9. CI workflow exists
test -f .github/workflows/build-and-test.yml && echo "EXISTS" || echo "MISSING"
# Expected: EXISTS
```

All 9 checks must pass before proceeding.

---

## 2 — Create and Push v1.0 Tag

```bash
# Create annotated tag (records tagger identity and timestamp)
git tag -a v1.0 -m "MESHX v1.0 — Execution closure verified

Phases 8–13 complete and frozen.
All execution steps verified by operator.
Repository locked for operations only."

# Verify tag
git tag -v v1.0
git log v1.0 --oneline -1

# Push tag to remote
git push origin v1.0
```

---

## 3 — Repository Lock (GitHub)

After the tag is pushed, apply the following GitHub repository protections:

### 3.1 — Branch Protection on `main`

Settings → Branches → Add rule for `main`:

- [ ] **Require a pull request before merging** — enabled
- [ ] **Require status checks to pass** — enabled (require: `Build & Test`)
- [ ] **Require signed commits** — enabled
- [ ] **Prevent force pushes** — enabled
- [ ] **Prevent deletion of branch** — enabled
- [ ] **Lock branch** — enabled (no direct pushes)

### 3.2 — Tag Protection

Settings → Code and automation → Tags:

- [ ] **Protect matching tags: `v*`** — enabled
- [ ] **Prevent force pushes** — enabled
- [ ] **Prevent deletion** — enabled

### 3.3 — Repository-Level Protections

Settings → General → Danger Zone:

- [ ] **Archive this repository** — DO NOT archive yet (operations continue)
- [ ] **Transfer ownership** — DO NOT transfer

Settings → Security:

- [ ] **Dependabot alerts** — enabled
- [ ] **Secret scanning** — enabled (if available)

### 3.4 — CODEOWNERS (Optional)

Create `.github/CODEOWNERS` if needed:

```
# All code requires review from the operations team
* @meshx-ops-team
```

---

## 4 — Post-Lock Verification

```bash
# Verify tag exists on remote
git ls-remote --tags origin | grep v1.0

# Verify branch protection (attempt direct push — must fail)
echo "test" >> /tmp/test-lock.txt
# This should NOT be possible on main without a PR

# Pull and verify clean state
git fetch origin
git log origin/main --oneline -1
```

---

## 5 — Operations-Only Transition

After v1.0 is tagged and locked:

| Activity | Allowed? | Process |
|----------|----------|---------|
| Fix critical security bug | YES | Emergency PR with 2 reviewers + CI green |
| Add new feature | NO | Requires new phase definition and approval |
| Update documentation | YES | PR to docs/ only |
| Update CI pipeline | YES | PR to .github/ only |
| Change any Phase 8–13 code | NO | Frozen. Requires explicit phase authorization |
| Provision new nodes | YES | Follow RUNBOOKS.md |
| Replace failed nodes | YES | Follow RUNBOOKS.md Runbook 7 |
| Rotate keys | YES | Follow RUNBOOKS.md Runbook 2 |

---

## Execution Log

```
v1.0 Tagged:    _______________
Tagger:         _______________
Branch locked:  [ ] YES
Tags protected: [ ] YES
Dependabot:     [ ] YES

MESHX is OPERATIONAL.
Development has stopped.
Operations have begun.
```
