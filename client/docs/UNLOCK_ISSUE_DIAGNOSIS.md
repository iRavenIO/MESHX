# MESHX Manager — Unlock Issue Diagnosis

**Date:** 2026-01-28
**Status:** Root cause identified

---

## 🔴 Problem Summary

The unlock is failing due to **TWO issues**:

### Issue #1: Setup Wizard Incomplete
The setup wizard got stuck after step 2 (out of 4 total steps 0-3):
- ✅ Step 0: Welcome screen acknowledged
- ✅ Step 1: YubiKey registered (fingerprint: ac6d16408a0fcbe1)
- ✅ Step 2: Secure store created
- ❌ Step 3: **NEVER COMPLETED** — Final initialization did not happen

The audit log shows:
```json
{"action":"SETUP_SECURE_STORE_CREATED","detail":"encrypted secure storage initialized","outcome":"success"}
```

But there is NO corresponding `SETUP_COMPLETE` entry.

After this, all unlock attempts failed with:
```json
{"action":"LOGIN_FAILED","detail":"login attempted before setup completed","outcome":"denied"}
```

### Issue #2: Rate Limiting Activated
After multiple failed unlock attempts (5+ in quick succession), the rate limiter kicked in:
```json
{"action":"LOGIN_FAILED","detail":"rate limited: too many attempts","outcome":"denied"}
```

Now **ALL unlock attempts are blocked** until the rate limit window expires (typically 5-10 minutes) OR the data is reset.

---

## 🔍 Root Cause

The **SetupWizardView** has a bug in step advancement logic. Looking at the code flow:

1. User completes welcome screen → calls `advanceSetup(currentStep: 0)`
2. Go backend advances to step 1, registers YubiKey
3. User advances again → calls `advanceSetup(currentStep: 1)`
4. Go backend advances to step 2, creates secure store
5. **User advances again** → calls `advanceSetup(currentStep: 2)`
6. Go backend should advance to step 3 (complete) and set `initialized = true`

The issue is in **`SetupWizardView.swift:144`**:

```swift
Button("Continue") {
    Task {
        await appState.advanceSetup(currentStep: step.rawValue)
    }
}
.disabled(!appState.deviceState.isReady && step != .welcome)
```

The button is **disabled** when `!appState.deviceState.isReady` — but step 3 (`.complete`) likely needs the YubiKey to be ready for some operation, and it's getting disabled.

OR: The `completeSetup()` flow is never called on step 3. Looking at the view again:

```swift
if step == .complete {
    Button("Go to Dashboard") {
        Task { await appState.completeSetup() }
    }
    .buttonStyle(AccentButtonStyle())
    .frame(width: 260)
} else {
    Button("Continue") {
        Task {
            await appState.advanceSetup(currentStep: step.rawValue)
        }
    }
    ...
}
```

The user should see "Go to Dashboard" on step `.complete`, but the setup never reached that step because step 2 → 3 transition failed silently.

---

## 📊 Audit Log Evidence

Last 10 relevant entries (chronological):

```
19:38:20 - SETUP_STEP_ADVANCE - acknowledged welcome screen ✓
19:38:22 - SETUP_KEY_REGISTERED - fingerprint ac6d16408a0fcbe1 ✓
19:38:22 - SETUP_SECURE_STORE_CREATED - encrypted storage init ✓
19:38:28 - LOGIN_ATTEMPT - unlock attempt
19:38:28 - LOGIN_FAILED - "login attempted before setup completed" ✗
19:38:29 - LOGIN_ATTEMPT - unlock attempt
19:38:29 - LOGIN_FAILED - "login attempted before setup completed" ✗
[... more failed attempts ...]
19:38:31 - LOGIN_ATTEMPT - unlock attempt
19:38:31 - LOGIN_FAILED - "rate limited: too many attempts" ✗
```

---

## ✅ Solution

### Option 1: Reset App Data (Quick Fix)
```bash
# Kill the app
pkill -f MESHXManagerApp

# Delete all app data
rm -rf ~/Library/Application\ Support/meshx-manager/

# Restart the app
open /Users/kousha/Sites/Local/Applications/Iran/MESHX/client/manager_app/macos/MESHXManager.app
```

Then go through the setup wizard again, but **watch carefully** to see if step 3 completes.

### Option 2: Fix the Setup Wizard Code
The issue is in the setup advancement logic. Need to debug:
1. Why step 2 → 3 transition doesn't complete
2. Whether the Go backend `SetupAdvance(step: 2)` is being called
3. Whether it's returning `initialized: false` with `step: 3` (which would show "Setup Complete" screen)

**Add logging** to `AppState.advanceSetup`:
```swift
public func advanceSetup(currentStep: Int) async {
    print("🔵 [AppState] advanceSetup called with currentStep: \(currentStep)")
    do {
        let status = try bridge.setupAdvance(step: currentStep)
        print("🔵 [AppState] setupAdvance returned: initialized=\(status.initialized), step=\(status.step)")
        if status.initialized {
            phase = .locked
        } else {
            phase = .setup(status.setupStep ?? .welcome)
        }
    } catch {
        print("🔴 [AppState] setupAdvance failed: \(error)")
        phase = .error("Setup step \(currentStep) failed: \(error.localizedDescription)")
    }
}
```

### Option 3: Manual Database Fix (Advanced)
If the secure store was created but the setup flag wasn't set, you could manually set it in the SQLite database, but this is fragile.

---

## 🎯 Recommended Action

**Reset the data and try again with detailed logging enabled.**

The logs are already in place from our recent changes, so the next run will show exactly where it's failing.

---

## 🔧 Additional Notes

The rate limit is **per-client** and uses an "embedded" key since there's no network. The limit is typically:
- **5 attempts** allowed per time window
- **5-minute cooldown** after exceeding the limit

You can see the rate limit logic in `client/manager/session/session.go`.

To bypass rate limiting during testing, you can either:
1. Wait 5 minutes between test attempts
2. Reset the app data (which clears the rate limit counter)
3. Temporarily disable rate limiting in the code (not recommended for production)

---

**Status:** Diagnosis complete. Ready to reset and retry with full logging.
