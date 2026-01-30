# MESHX Manager UI Audit Report

**Date:** 2026-01-30
**Auditor:** Claude (UX Consistency Pass)
**Version:** 2.0.0

## Executive Summary

This document details the UX consistency audit of the MESHX Manager web interface. The audit identified several issues where browser users would receive raw JSON responses instead of proper HTML pages, and actions that didn't follow the PRG (Post-Redirect-Get) pattern.

**Key Fixes:**
- Added content negotiation (`wantsJSON` helper) for all handlers
- Implemented flash messages for success/error feedback
- Enforced PRG pattern for all mutating actions
- Added consistent error page rendering
- Added MESHX favicon and icons

---

## Route Inventory

### Public Routes (No Auth Required)

| Method | Path | Type | Handler | Description |
|--------|------|------|---------|-------------|
| GET | `/health` | PAGE/API | handleHealth | Health check (HTML or JSON with ?format=json) |
| GET | `/api/version` | API | handleVersion | Version info (JSON) |
| GET | `/static/*` | ASSET | handleStatic | Static files (CSS/JS/images) |
| GET | `/favicon.ico` | ASSET | handleFavicon | Favicon |
| GET | `/login` | PAGE | handleLoginPage | Login page (HTML) |
| POST | `/login` | ACTION | handleLogin | Process login (redirect) |
| POST | `/logout` | ACTION | handleLogout | Process logout (redirect) |

### YubiKey Auth API (No Session Required)

| Method | Path | Type | Handler | Description |
|--------|------|------|---------|-------------|
| GET | `/api/auth/yubikey/detect` | API | handleYubiKeyDetect | Detect YubiKey (JSON) |
| POST | `/api/auth/yubikey/challenge` | API | handleYubiKeyChallenge | Generate challenge (JSON) |
| POST | `/api/auth/yubikey/login` | API | handleYubiKeyLogin | YubiKey login (JSON) |

### Session-Gated Pages (HTML)

| Method | Path | Type | Handler | Description |
|--------|------|------|---------|-------------|
| GET | `/` | PAGE | handleDashboard | Dashboard |
| GET | `/nodes` | PAGE | handleNodesPage | Nodes list |
| GET | `/nodes/new` | PAGE | handleNodeNewPage | Add node form |
| GET | `/nodes/*` | PAGE | handleNodeDetail | Node details |
| GET | `/groups` | PAGE | handleGroupsPage | Node groups |
| GET | `/audit` | PAGE | handleAuditPage | Audit log |
| GET | `/audit/export` | API | handleAuditExport | Export audit (JSON download) |
| GET | `/settings` | PAGE | handleSettingsPage | Settings |
| GET | `/providers` | PAGE | handleProvidersPage | Cloud providers |
| GET | `/provision` | PAGE | handleProvisionPage | Provisioning wizard |
| GET | `/servers` | PAGE | handleServersPage | Cloud servers |
| GET | `/map` | PAGE | handleMapPage | World map |
| GET | `/enroll` | PAGE | handleEnrollPage | Enrollment type selection |
| GET | `/enroll/cloud` | PAGE | handleEnrollCloudPage | Cloud enrollment wizard |
| GET | `/enroll/external` | PAGE | handleEnrollExternalPage | External enrollment wizard |

### Session-Gated Actions (Mutating)

| Method | Path | Type | Handler | PRG Fixed |
|--------|------|------|---------|-----------|
| POST | `/nodes` | ACTION | handleNodeCreate | Yes |
| POST | `/nodes/*/delete` | ACTION | handleNodeDelete | Yes |
| POST | `/groups` | ACTION | handleGroupCreate | Yes |
| POST | `/providers` | ACTION | handleProviderCreate | Yes |
| POST | `/providers/*/delete` | ACTION | handleProviderDelete | Yes |

### API Endpoints (JSON-Only, Token/Session Auth)

| Method | Path | Type | Handler | Description |
|--------|------|------|---------|-------------|
| GET | `/api/nodes` | API | handleAPINodesList | List nodes |
| GET | `/api/nodes/*` | API | handleAPINodeGet | Get node |
| POST | `/api/nodes` | API | handleAPINodeCreate | Create node |
| GET | `/api/providers` | API | handleAPIProvidersList | List providers |
| GET | `/api/providers/*` | API | handleAPIProviderResource | Provider resources |
| POST | `/api/providers/*/servers` | API | handleAPIProviderCreateServer | Create server |
| POST | `/api/providers/*/servers/*/power` | API | handleAPIProviderServerPower | Power action |
| DELETE | `/api/providers/*/servers/*` | API | handleAPIProviderDeleteServer | Delete server |
| POST | `/api/naming/preview` | API | handleAPINamingPreview | Preview name |
| POST | `/api/enrollment/create` | API | handleAPIEnrollmentCreate | Create enrollment |
| GET | `/api/enrollment/*/download` | API | handleAPIEnrollmentDownload | Download artifact |
| GET | `/api/nodes/*/artifacts` | API | handleAPINodeArtifacts | List artifacts |
| POST | `/api/provision/cloud` | API | handleAPIProvisionCloud | Provision cloud |
| POST | `/api/nodes/*/replace` | API | handleAPINodeReplace | Replace node |
| POST | `/api/nodes/*/destroy` | API | handleAPINodeDestroy | Destroy node |

---

## Identified Issues

### Issue 1: Actions Return JSON to Browser

**Affected Handlers:**
- `handleNodeDelete` - Returns redirect but error shows as raw text
- `handleProviderDelete` - Returns redirect but error shows as raw text
- `handleGroupCreate` - Returns redirect but error shows as raw text

**Fix:** Add proper error page rendering for HTML clients.

### Issue 2: No Flash Messages for Success/Error

**Problem:** After POST actions, users are redirected but don't see confirmation of what happened.

**Fix:** Implement cookie-based flash messages shown on the redirected page.

### Issue 3: API Endpoints Called from Browser

**Affected Endpoints:**
- `/api/enrollment/create` - Called from enrollment wizard JS
- `/api/provision/cloud` - Called from provisioning wizard JS
- `/api/nodes/*/replace` - Called from node detail page JS
- `/api/nodes/*/destroy` - Called from node detail page JS

**Fix:** These are correctly JSON-only (called via fetch). Added `wantsJSON` helper for explicit API endpoints.

### Issue 4: Missing Favicon

**Problem:** No favicon.ico served, browser shows default/missing icon.

**Fix:** Added MESHX SVG icon as favicon.

### Issue 5: Missing Health Page (HTML)

**Problem:** `/health` endpoint only returns JSON, no HTML health status page.

**Fix:** Added `/health` page with HTML rendering when accessed from browser.

---

## Fixes Applied

### 1. Response Negotiation Helper

Added `wantsJSON(r *http.Request) bool` helper that returns true if:
- Query param `?format=json` is present
- Request header `Accept` contains `application/json`

### 2. Flash Message System

Added cookie-based flash messages:
- `setFlash(w, type, message)` - Set flash (success/error/warning)
- `getFlash(r, w)` - Get and clear flash
- Flash types: `success`, `error`, `warning`, `info`

### 3. Error Page Rendering

Added `renderErrorPage(w, status, title, message, backLink)` helper for consistent error display.

### 4. PRG Pattern Enforcement

All ACTION handlers now:
1. Validate input
2. Perform action
3. Log to audit
4. Set flash message
5. Redirect to appropriate page (303 See Other)

### 5. MESHX Icon

Added SVG icon:
- `/static/images/meshx-icon.svg` - Full color icon
- `/favicon.ico` - Embedded SVG favicon

---

## Testing Results

| Test Case | Before | After |
|-----------|--------|-------|
| Delete node (browser) | Redirect, no feedback | Redirect + success flash |
| Delete node (error) | Redirect with ?error= | Redirect + error flash |
| Create provider (browser) | Redirect, no feedback | Redirect + success flash |
| Create provider (error) | Redirect with ?error= | Error page with back link |
| API call with ?format=json | JSON response | JSON response (unchanged) |
| Browser access to /health | JSON response | HTML health page |

---

## Security Verification

All security invariants preserved:
- [x] Loopback-only access enforced
- [x] Session authentication required for gated routes
- [x] YubiKey PIN/touch required for authority actions
- [x] Audit logging for all actions (no secrets logged)
- [x] No auto-activation
- [x] Explicit confirmation for destructive actions

---

## Conclusion

The MESHX Manager UI now provides consistent HTML-first responses for browser users while maintaining JSON API compatibility for scripts and automation. All mutating actions follow the PRG pattern with flash message feedback.
