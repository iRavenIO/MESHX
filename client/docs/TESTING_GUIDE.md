# MESHX Manager — Testing Guide

**App Status:** Running (release build)
**Location:** `/Users/kousha/Sites/Local/Applications/Iran/MESHX/client/manager_app/macos/MESHXManager.app`

---

## Quick Start

The app is already running. If you need to restart it:

```bash
cd /Users/kousha/Sites/Local/Applications/Iran/MESHX/client
open manager_app/macos/MESHXManager.app
```

---

## What to Test

### 1. Initial Launch & Setup Wizard

**Expected behavior:**
- App opens as a native macOS window with title bar
- If first run: Setup wizard with 4 steps (Welcome → Detect YubiKey → Confirm Touch → Complete)
- YubiKey detection status shown in real-time
- Progress dots with animated glow ring on active step

**To test:**
1. The app should show either the Setup Wizard (first run) or Lock Screen (if already initialized)
2. Insert/remove YubiKey and watch the device status banner update

---

### 2. Lock Screen & Authentication

**Expected behavior:**
- Branded lock screen with "MESHX Manager" title
- Shield icon in circular badge
- Device status banner (absent/unsupported/ready)
- "Unlock with YubiKey" button (disabled when no YubiKey detected)
- Unlock requires YubiKey touch

**To test:**
1. With YubiKey inserted, click "Unlock with YubiKey"
2. Touch the YubiKey when prompted
3. App should transition to the Dashboard

---

### 3. Dashboard Sidebar Navigation

**Expected behavior:**
- NavigationSplitView with 6 sidebar items:
  - **Overview** (grid icon) — Summary cards
  - **Nodes** (server icon) — Node registry
  - **Provision** (package icon) — NEW: Template management + deployment
  - **Audit Log** (magnifying glass) — Event log
  - **Health** (heart pulse) — System health
  - **Settings** (gear) — NEW: Cloud provider settings
- Session countdown timer in sidebar footer (15:00 counting down)
- Lock button in sidebar footer
- Auto-lock when timer reaches 0:00

**To test:**
1. Click each sidebar item and verify the detail view updates
2. Watch the countdown timer
3. Click Lock to return to lock screen

---

### 4. Overview Tab

**Expected behavior:**
- 2×2 grid of cards:
  - **YubiKey** — Serial, algorithm, slot, status
  - **Health** — Status (green "ok"), uptime, node count, audit entry count
  - **Cloud Provider** — Token configured/not set, reachable status
  - **Nodes** — Registered count, activated count
- All cards auto-refresh on appear

**To test:**
1. Select "Overview" in sidebar
2. Verify each card shows live data or "Loading…" placeholders

---

### 5. Nodes Tab

**Expected behavior:**
- Search bar at top
- Refresh button
- List of nodes with role icons (relay/exit/client/observer/admin)
- Colored status badges (green=activated, red=revoked, blue=ingested, etc.)
- Empty state: "No nodes registered"

**To test:**
1. Select "Nodes" in sidebar
2. If nodes exist: try the search bar (filters by name or role)
3. Click refresh button

---

### 6. Provision Tab (NEW)

**Expected behavior:**
- Two sections: Templates + Deploy Node
- **Templates section:**
  - List of provision templates (or "No templates defined")
  - Each template shows: name, role, region, size slug
  - "+" button in header to add new template
  - Right-click context menu to delete template
  - Click template to select it (checkmark appears)
- **Deploy section:**
  - Node picker dropdown (shows all registered nodes)
  - "Preview Deployment" button (enabled when template + node selected)
  - Preview card shows: template details, region, size, image, tags
  - Acknowledgement text field: must type exact node name
  - "Apply — Deploy" button (red, destructive style)
  - Success card with droplet ID, IP address, firewall ID, created timestamp

**To test:**
1. Select "Provision" in sidebar
2. Click "+ Template" button to add a new template:
   - Name: `test-relay-nyc`
   - Role: `relay`
   - Region: `nyc1`
   - Size: `s-1vcpu-1gb`
   - Image ID: `123456` (any number)
   - Click "Save Template"
3. Create a test node first (go to Nodes tab and create one if needed)
4. Back in Provision tab: select the template, pick a node, click "Preview Deployment"
5. Type the node name in the confirmation field
6. Click "Apply — Deploy" (this will call the Go backend — may fail if DigitalOcean token not configured, which is expected)
7. Right-click a template and choose "Delete" to remove it

---

### 7. Audit Log Tab

**Expected behavior:**
- Filter text field at top
- Refresh button
- List of audit entries (newest first)
- Each entry shows:
  - Outcome icon (✓ success, ⚠ denied, ✗ error)
  - Action name in medium weight
  - Actor + node name (if applicable)
  - Detail text (secondary, 2 lines max)
  - Timestamp (formatted "MMM d HH:mm")
- Filter searches action, actor, and detail fields

**To test:**
1. Select "Audit Log" in sidebar
2. Refresh to load latest entries
3. Type something in the filter field (e.g., "LOGIN" or "operator")
4. Verify the list filters in real-time

---

### 8. Health Tab

**Expected behavior:**
- Refresh button at top
- Sections with uppercase headers:
  - **STATUS** — Overall (green "OK"), started at, uptime
  - **NODE REGISTRY** — Registry OK, node count
  - **AUDIT LOG** — Audit OK, entry count
  - **CLOUD PROVIDER** — Token configured (Yes/No)
- Each row: label (150pt) + value with color

**To test:**
1. Select "Health" in sidebar
2. Click refresh to reload health details
3. Verify all subsystems show OK status

---

### 9. Settings Tab (NEW)

**Expected behavior:**
- **Cloud Provider** section:
  - Status card showing:
    - Token: "Configured" (green) or "Not set" (orange)
    - Hint: partial token string if configured
    - Reachable: "Yes" (green) or "No" (orange)
  - Secure text field for pasting DigitalOcean token
  - "Save Token" button (primary blue, disabled when field empty)
  - "Clear Token" button (bordered, only shown when token configured)
  - Loading spinner while saving/clearing
  - Error message if save/clear fails

**To test:**
1. Select "Settings" in sidebar
2. View current token status
3. Paste a test token (or random string) into the secure field
4. Click "Save Token" — should show spinner, then update status card
5. Click "Clear Token" — should show spinner, then update status card to "Not set"

---

### 10. Session Auto-Lock

**Expected behavior:**
- 15-minute countdown starts when unlocked
- Timer shown in sidebar footer (format: `14:32`)
- Timer turns red when < 60 seconds remaining
- Auto-lock at 0:00 — returns to lock screen without confirmation

**To test:**
1. Unlock the app
2. Watch the countdown timer (starts at 15:00)
3. Wait for it to count down (or manually lock/unlock to restart the timer)
4. Verify auto-lock behavior at 0:00

---

## Current Limitations (Expected)

1. **No YubiKey → Most features disabled**
   - If no YubiKey is detected, you cannot unlock or complete setup
   - This is expected — the app requires a YubiKey with PIV signing key

2. **No DigitalOcean token → Provision will fail**
   - Template creation works (stored locally)
   - Preview works (reads local template)
   - Apply will fail with API error (expected — needs valid DO token in Settings)

3. **No backend subsystems running → Empty data**
   - If the Go core hasn't initialized manager subsystems, lists will be empty
   - This is expected for initial testing without full deployment

4. **Workflow UI not implemented**
   - Bridge methods exist (`workflowPreview`, `workflowApply`)
   - No dedicated view yet — planned for future sprint

---

## Keyboard Shortcuts

- **Cmd+W** — Close window (quits app)
- **Cmd+Q** — Quit application
- **Tab** / **Shift+Tab** — Navigate form fields

---

## Troubleshooting

### App won't launch or shows terminal output
**Solution:** You must use `open MESHXManager.app`, not run the binary directly.

### "Library load failed" error on launch
**Solution:** Ensure `libmanagercore.dylib` is in `MESHXManager.app/Contents/MacOS/`:
```bash
cd /Users/kousha/Sites/Local/Applications/Iran/MESHX/client
ls -la manager_app/macos/MESHXManager.app/Contents/MacOS/
```
You should see a symlink: `libmanagercore.dylib -> ../../../../managerbridge/libmanagercore.dylib`

### Window doesn't activate or stays in background
**Solution:** The `.app` bundle `Info.plist` is required. Verify it exists:
```bash
cat manager_app/macos/MESHXManager.app/Contents/Info.plist
```

### Changes not reflected after rebuild
**Solution:** Copy the new binary to the .app bundle:
```bash
cd /Users/kousha/Sites/Local/Applications/Iran/MESHX/client
pkill -f MESHXManagerApp
cp manager_app/macos/.build/release/MESHXManagerApp \
   manager_app/macos/MESHXManager.app/Contents/MacOS/MESHXManagerApp
open manager_app/macos/MESHXManager.app
```

---

## Final Checklist

Before considering testing complete, verify:

- [ ] App launches as native macOS GUI window
- [ ] Setup wizard works (if first run)
- [ ] Lock screen shows YubiKey status in real-time
- [ ] Unlock with YubiKey touch works
- [ ] All 6 sidebar tabs are visible and selectable
- [ ] Overview cards show data
- [ ] Nodes list is searchable and refreshable
- [ ] **NEW:** Provision tab allows template CRUD
- [ ] **NEW:** Provision preview/apply workflow functions
- [ ] Audit log filters work
- [ ] Health detail sections load
- [ ] **NEW:** Settings tab shows provider status
- [ ] **NEW:** Settings allows token save/clear
- [ ] Session countdown timer works
- [ ] Auto-lock at 0:00 works
- [ ] Manual lock button works
- [ ] No HTTP references in code (CI guard passes)
- [ ] All 28 unit tests pass

---

**Ready to test!** The app is currently running at PID 7498.
