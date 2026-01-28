// Package admin implements the Admin Operator installer for MESHX.
//
// The admin installer securely initializes an Admin Operator environment.
// It enforces YubiKey presence and PIV slot allocation per
// PHASE_11_KEYS_AND_YUBIKEY.md.
//
// Security invariants:
//   - Admin signing key is generated ON the YubiKey. The seed never enters
//     application memory in production mode.
//   - PIV slot allocation is fixed: 9A=signing (touch-required),
//     9B=rotation grace, 9C=identity (reserved for node use), 9D=reserved.
//   - No network access. No background processes.
//   - All operations produce explicit success or failure — no silent paths.
package admin

import (
	"crypto/ed25519"
	"fmt"
	"time"
)

// PIVSlot identifies a YubiKey PIV slot.
type PIVSlot int

const (
	// SlotSignature is PIV slot 9A — admin signing key (touch-required).
	SlotSignature PIVSlot = 0x9A
	// SlotKeyManagement is PIV slot 9B — rotation grace holding.
	SlotKeyManagement PIVSlot = 0x9B
	// SlotCardAuth is PIV slot 9C — node identity (no-touch).
	SlotCardAuth PIVSlot = 0x9C
	// SlotReserved is PIV slot 9D — reserved for future use.
	SlotReserved PIVSlot = 0x9D
)

func (s PIVSlot) String() string {
	switch s {
	case SlotSignature:
		return "9A (Signature — admin signing, touch-required)"
	case SlotKeyManagement:
		return "9B (Key Management — rotation grace)"
	case SlotCardAuth:
		return "9C (Card Auth — node identity)"
	case SlotReserved:
		return "9D (Reserved)"
	default:
		return fmt.Sprintf("unknown(0x%02X)", int(s))
	}
}

// TouchPolicy defines whether a PIV slot requires physical touch.
type TouchPolicy int

const (
	// TouchRequired means every operation on this slot requires YubiKey touch.
	TouchRequired TouchPolicy = iota
	// TouchNotRequired means the slot can be used without physical touch.
	TouchNotRequired
)

func (tp TouchPolicy) String() string {
	if tp == TouchRequired {
		return "TOUCH-REQUIRED"
	}
	return "NO-TOUCH"
}

// SlotSpec describes a PIV slot's purpose and policy.
type SlotSpec struct {
	Slot        PIVSlot
	Purpose     string
	Touch       TouchPolicy
	Occupied    bool               // Whether this slot should be populated after setup.
	PublicKey   ed25519.PublicKey   // Populated after key generation (nil if not yet set).
}

// YubiKeyState represents the detected state of a connected YubiKey.
type YubiKeyState struct {
	Present      bool
	SerialNumber string
	FirmwareVer  string
	Slots        map[PIVSlot]*SlotSpec
	Errors       []string
	IsValid      bool
}

// TouchTimeout is the maximum time to wait for a YubiKey touch.
const TouchTimeout = 30 * time.Second

// DetectYubiKey probes for a connected YubiKey and reports its state.
//
// In production, this interfaces with the system's PIV driver.
// The detection logic is abstracted behind YubiKeyDetector for testability.
func DetectYubiKey(detector YubiKeyDetector) *YubiKeyState {
	state := &YubiKeyState{
		Slots: map[PIVSlot]*SlotSpec{
			SlotSignature:     {Slot: SlotSignature, Purpose: "Admin signing key", Touch: TouchRequired},
			SlotKeyManagement: {Slot: SlotKeyManagement, Purpose: "Rotation grace holding", Touch: TouchNotRequired},
			SlotCardAuth:      {Slot: SlotCardAuth, Purpose: "Node identity key", Touch: TouchNotRequired},
			SlotReserved:      {Slot: SlotReserved, Purpose: "Reserved", Touch: TouchNotRequired},
		},
		IsValid: true,
	}

	if err := detector.Detect(state); err != nil {
		state.Errors = append(state.Errors, err.Error())
		state.IsValid = false
		return state
	}

	if !state.Present {
		state.Errors = append(state.Errors, "YubiKey not detected — NO-GO for admin installer")
		state.IsValid = false
	}

	return state
}

// ValidateSlotAllocation checks that PIV slots conform to the fixed allocation
// policy. Returns an error if any slot is misconfigured.
func ValidateSlotAllocation(state *YubiKeyState) error {
	if !state.Present {
		return fmt.Errorf("YubiKey not present — cannot validate slot allocation")
	}

	// Slot 9A must be available for signing key generation.
	sig, ok := state.Slots[SlotSignature]
	if !ok {
		return fmt.Errorf("slot 9A not reported by YubiKey driver")
	}
	if sig.Touch != TouchRequired {
		return fmt.Errorf("slot 9A must have touch-required policy")
	}

	// Slot 9C must not be used for admin operations (reserved for node identity).
	cardAuth, ok := state.Slots[SlotCardAuth]
	if !ok {
		return fmt.Errorf("slot 9C not reported by YubiKey driver")
	}
	if cardAuth.Purpose != "Node identity key" {
		return fmt.Errorf("slot 9C must be reserved for node identity, got: %s", cardAuth.Purpose)
	}

	return nil
}

// YubiKeyDetector abstracts hardware detection for testability.
// Production implementations use the system PIV driver.
// Test implementations return controlled state.
type YubiKeyDetector interface {
	// Detect populates the YubiKeyState with hardware information.
	// Sets Present=true if a YubiKey is found; false otherwise.
	Detect(state *YubiKeyState) error
}

// StubYubiKeyDetector is a test implementation that returns a controlled state.
type StubYubiKeyDetector struct {
	ShouldBePresent bool
	SerialNumber    string
	FirmwareVer     string
	SlotOccupied    map[PIVSlot]bool // Which slots are already occupied.
	DetectError     error            // If set, Detect returns this error.
}

// Detect implements YubiKeyDetector for testing.
func (d *StubYubiKeyDetector) Detect(state *YubiKeyState) error {
	if d.DetectError != nil {
		return d.DetectError
	}

	state.Present = d.ShouldBePresent
	if d.ShouldBePresent {
		state.SerialNumber = d.SerialNumber
		state.FirmwareVer = d.FirmwareVer
		for slot, spec := range state.Slots {
			if d.SlotOccupied != nil && d.SlotOccupied[slot] {
				spec.Occupied = true
			}
		}
	}
	return nil
}
