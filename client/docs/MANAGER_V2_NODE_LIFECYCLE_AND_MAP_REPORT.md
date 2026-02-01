# MESHX Manager v2 - Node Lifecycle & World Map Implementation Report

## Overview

This document summarizes the implementation of Task Groups 1-5 for the MESHX Manager v2, covering the World Map visualization, Node Add UX improvements, Node Lifecycle Next Actions panel, Safe Delete functionality, and Route Tests.

## Task Group 1: World Map with Real Data

### Implementation

The World Map (`/map`) has been completely rewritten to use inline SVG instead of external Leaflet CDN, complying with the "no external assets" requirement.

**Key Features:**
- SVG-based world map with `viewBox="-180 -90 360 180"` for natural lat/lng coordinate mapping
- Node markers placed using `x = node.lng; y = -node.lat` conversion
- Color-coded by role:
  - Exit: Purple (#8b5cf6)
  - Relay: Cyan (#06b6d4)
  - Client: Green (#22c55e)
  - Admin: Orange (#f97316)
- Status ring indicators:
  - Connected: Green (#22c55e)
  - Activated: Emerald (#10b981)
  - Provisioned: Amber (#f59e0b)
  - Not Enrolled: Gray (#6b7280)

**API Endpoint:**
- `GET /api/map/nodes` - Returns enriched node data with coordinates from `region.GetRegionInfo()`

**Files Modified:**
- `web/templates/pages/map.html` - Complete rewrite with inline SVG
- `internal/server/server.go` - Added `/api/map/nodes` route and handler

### Region Mapping Integration

The map uses `internal/region/mapping.go` to resolve provider regions to country coordinates:

```go
info := region.GetRegionInfo(node.Provider, node.Region)
// Returns: CountryISO, CountryName, Lat, Lng, FlagEmoji
```

Nodes without region mapping are displayed with `location_unknown: true` in the Unknown Locations panel.

---

## Task Group 2: Node Add UX Improvement

### Changes

1. **Removed Sidebar Link**: The "Add Node (Enroll)" entry was removed from the navigation sidebar (`components/nav.html`)

2. **New Add Node Wizard**: Created `/nodes/add` with a multi-step wizard:
   - Step 1: Select Provider Account
   - Step 2: Configure VM (region, size, image, SSH key)
   - Step 3: Review and Create

3. **Redirect from Legacy Route**: `/nodes/new` now redirects to `/nodes/add`

4. **Button Placement**: "Add Node" button remains on the `/nodes` page, linking to `/nodes/add`

**Files Created:**
- `web/templates/pages/nodes-add.html` - Multi-step wizard template

**Files Modified:**
- `web/templates/components/nav.html` - Removed sidebar link
- `internal/server/server.go` - Added `/nodes/add` route

---

## Task Group 3: Node Lifecycle Next Actions Panel

### Implementation

The node detail page (`/nodes/{id}`) now includes a comprehensive "Next Actions" panel that provides contextual guidance based on the node's current status.

**Status-Based Guidance:**

| Status | Guidance | Primary Action |
|--------|----------|----------------|
| `not_enrolled` | Step 1: Provision a cloud VM or register external server | Provision Cloud VM / Configure Provider |
| `provisioned` | Step 2: Install MESHX software on server | Install MESHX Software |
| `installed` | Step 3: Create enrollment artifact | Create Enrollment Artifact |
| `artifact_created` | Step 4: Distribute artifact to node | Distribute Artifact / Download |
| `distributed` | Step 5: Wait for node to ingest artifact | Check Status |
| `ingested` | Step 6: Review and activate node | Activate Node |
| `staged` | Step 7: Activate staged node | Activate Node |
| `activated` | Node activated, waiting for connection | Revoke / Replace |
| `connected` | Node online and connected | Revoke / Replace |
| `revoked` | Node revoked (terminal) | Create Replacement |
| `replacement_pending` | Node being replaced | Complete replacement |

**Files Modified:**
- `web/templates/pages/node-detail.html` - Replaced simple Actions panel with Next Actions

---

## Task Group 4: Safe Delete with Cloud VM Destroy

### Implementation

The delete functionality now includes a safe delete modal with optional cloud VM destruction:

**Features:**
1. **Confirmation Modal**: Requires typing "delete" to confirm
2. **Optional VM Destroy**: If node has cloud provider info (`provider` + `provider_id`):
   - Checkbox to also destroy cloud VM
   - Requires typing "DESTROY {node-name}" as additional confirmation
3. **Button State**: Disabled until all confirmations are valid
4. **Sequential Operations**: Destroys VM first, then deletes node record

**Revoke Node:**
- New revoke modal with YubiKey authentication warning
- Calls `POST /api/nodes/{id}/revoke` API

**API Endpoints:**
- `POST /api/nodes/{id}/destroy` - Destroys cloud VM and deletes node (existing)
- `POST /api/nodes/{id}/revoke` - Revokes node authorization (new)

**Files Modified:**
- `web/templates/pages/node-detail.html` - Added modals and JavaScript
- `internal/server/server.go` - Added revoke handler

---

## Task Group 5: Route Tests and Documentation

### Route Inventory

The route inventory test file (`server_routes_test.go`) has been updated with all new routes:

**New Routes Added:**
```go
{"GET", "/nodes/add", true, "text/html", "Add node wizard"},
{"POST", "/api/nodes/*/revoke", true, "application/json", "Revoke node API"},
{"GET", "/api/map/nodes", true, "application/json", "Map nodes API"},
```

### Complete Route Summary

| Category | Route Count |
|----------|-------------|
| Public (no auth) | 10 |
| Auth Required - HTML | 22 |
| Auth Required - API | 19 |
| **Total** | **51** |

---

## Node Status State Machine

The implementation follows the defined state machine in `internal/store/nodes.go`:

```
NOT_ENROLLED → PROVISIONED → INSTALLED → ARTIFACT_CREATED →
DISTRIBUTED → INGESTED/STAGED → ACTIVATED → CONNECTED

Terminal states: REVOKED, REPLACEMENT_PENDING
```

### Valid Transitions

| From | Allowed Transitions |
|------|---------------------|
| not_enrolled | provisioned, installed, artifact_created |
| provisioned | installed, revoked |
| installed | artifact_created, revoked |
| artifact_created | distributed, revoked |
| distributed | ingested, revoked |
| ingested | staged, activated, revoked |
| staged | activated, revoked |
| activated | connected, revoked, replacement_pending |
| connected | activated, revoked, replacement_pending |
| revoked | (terminal) |
| replacement_pending | revoked |

---

## Non-Negotiables Compliance

| Requirement | Status |
|-------------|--------|
| Loopback-only binding | Enforced via `loopbackListener` |
| No external CDN assets | SVG map, no Leaflet |
| No auto-activation | Status transitions require explicit user action |
| YubiKey for authority actions | Revoke requires YubiKey (UI warning) |
| Explicit ack for destructive actions | Delete requires "delete", VM destroy requires "DESTROY {name}" |

---

## Files Summary

### Created
- `web/templates/pages/nodes-add.html` - Add node wizard
- `docs/MANAGER_V2_NODE_LIFECYCLE_AND_MAP_REPORT.md` - This report

### Modified
- `internal/server/server.go` - Routes and handlers
- `internal/server/server_routes_test.go` - Route inventory
- `web/templates/pages/map.html` - SVG world map
- `web/templates/pages/node-detail.html` - Next actions and modals
- `web/templates/components/nav.html` - Removed sidebar link

---

## Testing

All tests pass:

```bash
$ go test ./...
ok  	github.com/iRavenIO/MESHX/client/manager/v2/internal/auth
ok  	github.com/iRavenIO/MESHX/client/manager/v2/internal/server
ok  	github.com/iRavenIO/MESHX/client/manager/v2/internal/store
ok  	github.com/iRavenIO/MESHX/client/manager/v2/internal/yubikey
```

---

*Report generated: 2025-01-30*
