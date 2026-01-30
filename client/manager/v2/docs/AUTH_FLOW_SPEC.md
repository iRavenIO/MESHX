# MESHX Manager Authentication Flow Specification

## Overview

MESHX Manager uses YubiKey PIV (Personal Identity Verification) for secure operator authentication. This document defines the authentication policy matrix, UX requirements, and technical implementation details.

## Policy Matrix

| Action Category | Authentication Required | YubiKey Touch |
|-----------------|------------------------|---------------|
| **Login (unlock panel)** | Operator Name + PIV PIN + YubiKey Touch | Yes |
| **Read-only pages** (dashboard, nodes list, audit log) | Active session only | No |
| **Authority actions** (artifact issuance, revocation, key rotation, cloud create/destroy) | Operator Name + explicit ACK + YubiKey Touch | Yes |
| **Provider token read/verify** | Session only | No |

## Login Flow

### Step 1: Device Detection

On page load, the login page detects YubiKey presence via `/api/auth/yubikey/detect`.

### Step 2: UX States

The login page displays one of three states:

#### State A: No YubiKey Detected
```
[Yellow Warning Box]
"No YubiKey detected"
"Insert your YubiKey and refresh the page."
[Refresh Detection Button]
```

#### State B: YubiKey Detected with Signing Key
```
[Green Success Box]
"YubiKey detected"
"Enter PIN and touch to unlock."
"ECDSA-P256 key" (or "Ed25519 key")
```

#### State C: YubiKey Detected but No Signing Key
```
[Red Error Box]
"YubiKey detected but no supported signing key present"
"Please configure a signing key in PIV slot 9C (Digital Signature)."
```

### Step 3: Login Form (State B only)

When YubiKey is present with a valid signing key:

1. **Operator Name** (required)
   - Text input field
   - Logged in audit records

2. **YubiKey PIN** (required, masked)
   - Password input field
   - Default PIV PIN is 123456 (should be changed)

3. **Submit Button States**:
   - Normal: "Unlock with YubiKey"
   - Waiting for touch: "Touch your YubiKey..." (with pulsing icon)
   - Processing: "Verifying..." (with spinner)

### Step 4: Challenge-Response

1. Frontend requests challenge token: `POST /api/auth/yubikey/challenge`
2. Frontend submits login: `POST /api/auth/yubikey/login`
   ```json
   {
     "operator": "operator_name",
     "pin": "******",
     "challenge_token": "abc123..."
   }
   ```
3. Backend verifies PIN, waits for touch (30s timeout), verifies signature
4. On success: Sets HttpOnly cookie with SameSite=Strict, 15-minute TTL
5. On failure: Returns error, logs audit entry (without secrets)

## Session Management

### Cookie Properties
- **Name**: `meshx_session`
- **HttpOnly**: `true` (prevents XSS access)
- **SameSite**: `Strict` (prevents CSRF)
- **Secure**: `false` (local-only access)
- **TTL**: 15 minutes (extended on activity)

### Session Expiration
- Sessions expire after 15 minutes of inactivity
- Each authenticated request extends the session
- Expired sessions require re-authentication with YubiKey

## Cryptographic Details

### Supported Key Types
1. **ECDSA P-256** (secp256r1) - Universal YubiKey support
2. **Ed25519** - YubiKey firmware 5.7+ only

### Signature Verification

**For ECDSA P-256:**
```
signature = Sign(SHA256(challenge))
verify = Verify(public_key, SHA256(challenge), signature)
```

**For Ed25519:**
```
signature = Sign(challenge)  // Ed25519 includes internal hashing
verify = Verify(public_key, challenge, signature)
```

### Key Fingerprint
```
fingerprint = SHA256(PKIX_Encode(public_key))
```
Stored in session metadata for audit trail.

## PIV Slot Usage

| Slot | Name | Usage | PIN Policy |
|------|------|-------|------------|
| 9C | Digital Signature | Login & Authority actions | Always (PIN required each time) |

Slot 9C was chosen because:
- Default PIN policy is "Always" (most secure)
- Designed for digital signatures
- Supports touch policy configuration

## Audit Events

### Event Types (logged)
- `LOGIN_ATTEMPT` - Login attempt started
- `LOGIN_SUCCESS` - Successful authentication
- `LOGIN_FAILED(reason)` - Failed authentication with reason code
- `LOGOUT` - User logged out
- `SESSION_EXPIRED` - Session expired
- `AUTHORITY_ACK` - Authority action acknowledged

### Failure Reasons (machine-readable)
- `NO_DEVICE` - No YubiKey connected
- `NO_KEY` - No signing key in slot 9C
- `PIN_INVALID` - Wrong PIN entered
- `PIN_LOCKED` - PIN locked (too many attempts)
- `TOUCH_TIMEOUT` - User didn't touch YubiKey in time
- `RATE_LIMITED` - Too many login attempts
- `EMPTY_OPERATOR` - Operator name not provided
- `VERIFY_FAILED` - Signature verification failed
- `INVALID_TOKEN` - Challenge token invalid/expired

### What is NEVER logged
- PIN values
- Nonce/challenge bytes
- Signatures
- Raw key material
- Provider API tokens

## Authority Actions

Sensitive operations requiring additional YubiKey confirmation:

1. **Artifact Issuance** - Creating enrollment artifacts
2. **Artifact Revocation** - Revoking node access
3. **Key Rotation** - Rotating cryptographic keys
4. **Cloud Server Create** - Provisioning cloud infrastructure
5. **Cloud Server Destroy** - Deleting cloud infrastructure

### Authority ACK Flow
1. User initiates sensitive action
2. Modal prompts for YubiKey PIN
3. User enters PIN and touches YubiKey
4. Action proceeds only after successful verification
5. `AUTHORITY_ACK` event logged

## Error Messages (Verbatim)

### Login Page States
- **State A**: "No YubiKey detected — insert it and refresh."
- **State B**: "YubiKey detected — enter PIN and touch to unlock."
- **State C**: "YubiKey detected but no supported signing key present."

### Login Errors
- "Invalid PIN"
- "Touch timeout - please touch your YubiKey"
- "Too many login attempts, please try again later"
- "No YubiKey detected"
- "No signing key in YubiKey slot 9C"

## API Endpoints

### Detection
```
GET /api/auth/yubikey/detect
Response: { "status": "present"|"absent"|"nokey", "key_info": {...} }
```

### Challenge Generation
```
POST /api/auth/yubikey/challenge
Response: { "token": "abc123..." }
```

### Login
```
POST /api/auth/yubikey/login
Body: { "operator": "...", "pin": "...", "challenge_token": "..." }
Response: { "success": true, "operator": "..." } or { "success": false, "error": "..." }
```

## Rate Limiting

- **Max attempts**: 5 per IP within lockout window
- **Lockout duration**: 5 minutes
- **Reset**: Successful login clears rate limit for IP

## YubiKey Setup Requirements

For MESHX Manager authentication, operators must:

1. Have a YubiKey 5 series (or compatible) device
2. Generate or import a signing key in PIV slot 9C:
   ```bash
   # Generate ECDSA P-256 key
   ykman piv keys generate -a ECCP256 9c public.pem
   ykman piv certificates generate -s "MESHX Operator" 9c public.pem
   ```
3. Change the default PIN from 123456:
   ```bash
   ykman piv access change-pin
   ```
4. (Optional) Enable touch policy:
   ```bash
   ykman piv keys generate -a ECCP256 --touch-policy ALWAYS 9c public.pem
   ```

## Security Considerations

1. **Local-only access**: Server binds to 127.0.0.1 only
2. **No password storage**: Authentication relies entirely on YubiKey
3. **PIN never transmitted in plaintext logs**
4. **Challenge tokens expire after 2 minutes**
5. **Session cookies are HttpOnly and SameSite=Strict**
6. **Rate limiting prevents PIN brute force**
