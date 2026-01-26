package dataplane

import (
	"bytes"
	"crypto/rand"
	"testing"
)

func TestChunkCrypto_EncryptDecrypt(t *testing.T) {
	// Generate test flow
	var flowID FlowID
	rand.Read(flowID[:])

	var chainKey [32]byte
	rand.Read(chainKey[:])

	// Create crypto instances for uplink and downlink
	cryptoUp, err := NewChunkCrypto(flowID, DirectionUplink, chainKey)
	if err != nil {
		t.Fatalf("NewChunkCrypto uplink: %v", err)
	}

	cryptoDown, err := NewChunkCrypto(flowID, DirectionDownlink, chainKey)
	if err != nil {
		t.Fatalf("NewChunkCrypto downlink: %v", err)
	}

	testPayload := []byte("hello world this is a test payload")

	// Test uplink encryption/decryption
	seq := uint64(42)
	ciphertext, err := cryptoUp.Encrypt(seq, testPayload, nil)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	plaintext, err := cryptoUp.Decrypt(seq, ciphertext, nil)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}

	if !bytes.Equal(plaintext, testPayload) {
		t.Errorf("Decrypted payload mismatch")
	}

	// Test that downlink crypto cannot decrypt uplink ciphertext
	_, err = cryptoDown.Decrypt(seq, ciphertext, nil)
	if err == nil {
		t.Error("Expected decryption to fail with wrong direction key")
	}
}

func TestChunkCrypto_NonceDeterminism(t *testing.T) {
	var flowID FlowID
	rand.Read(flowID[:])

	var chainKey [32]byte
	rand.Read(chainKey[:])

	crypto, err := NewChunkCrypto(flowID, DirectionUplink, chainKey)
	if err != nil {
		t.Fatalf("NewChunkCrypto: %v", err)
	}

	testPayload := []byte("deterministic nonce test")
	seq := uint64(123)

	// Encrypt same payload with same seq twice
	ct1, err := crypto.Encrypt(seq, testPayload, nil)
	if err != nil {
		t.Fatalf("Encrypt 1: %v", err)
	}

	ct2, err := crypto.Encrypt(seq, testPayload, nil)
	if err != nil {
		t.Fatalf("Encrypt 2: %v", err)
	}

	// Ciphertexts should be identical (deterministic nonce)
	if !bytes.Equal(ct1, ct2) {
		t.Error("Ciphertexts differ with same seq (nonce should be deterministic)")
	}
}

func TestChunkCrypto_NonceUniqueness(t *testing.T) {
	var flowID FlowID
	rand.Read(flowID[:])

	var chainKey [32]byte
	rand.Read(chainKey[:])

	crypto, err := NewChunkCrypto(flowID, DirectionUplink, chainKey)
	if err != nil {
		t.Fatalf("NewChunkCrypto: %v", err)
	}

	testPayload := []byte("unique nonce test")

	// Encrypt with different seq numbers
	ct1, err := crypto.Encrypt(1, testPayload, nil)
	if err != nil {
		t.Fatalf("Encrypt seq=1: %v", err)
	}

	ct2, err := crypto.Encrypt(2, testPayload, nil)
	if err != nil {
		t.Fatalf("Encrypt seq=2: %v", err)
	}

	// Ciphertexts must be different (different nonces)
	if bytes.Equal(ct1, ct2) {
		t.Error("Ciphertexts identical with different seq (nonces not unique)")
	}
}

func TestChunkCrypto_TamperDetection(t *testing.T) {
	var flowID FlowID
	rand.Read(flowID[:])

	var chainKey [32]byte
	rand.Read(chainKey[:])

	crypto, err := NewChunkCrypto(flowID, DirectionUplink, chainKey)
	if err != nil {
		t.Fatalf("NewChunkCrypto: %v", err)
	}

	testPayload := []byte("tamper detection test")
	seq := uint64(99)

	ciphertext, err := crypto.Encrypt(seq, testPayload, nil)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	// Tamper with ciphertext
	tamperedCiphertext := make([]byte, len(ciphertext))
	copy(tamperedCiphertext, ciphertext)
	tamperedCiphertext[len(tamperedCiphertext)/2] ^= 0xFF // Flip bits

	// Decryption should fail (auth tag verification)
	_, err = crypto.Decrypt(seq, tamperedCiphertext, nil)
	if err == nil {
		t.Error("Expected decryption to fail with tampered ciphertext")
	}
}

func TestChunkCrypto_ReplayDetection(t *testing.T) {
	var flowID FlowID
	rand.Read(flowID[:])

	var chainKey [32]byte
	rand.Read(chainKey[:])

	crypto, err := NewChunkCrypto(flowID, DirectionUplink, chainKey)
	if err != nil {
		t.Fatalf("NewChunkCrypto: %v", err)
	}

	testPayload := []byte("replay test")

	// Encrypt with seq=100
	ct100, err := crypto.Encrypt(100, testPayload, nil)
	if err != nil {
		t.Fatalf("Encrypt seq=100: %v", err)
	}

	// Decrypt with correct seq=100
	_, err = crypto.Decrypt(100, ct100, nil)
	if err != nil {
		t.Fatalf("Decrypt seq=100: %v", err)
	}

	// Try to decrypt same ciphertext with wrong seq (replay with different seq)
	_, err = crypto.Decrypt(101, ct100, nil)
	if err == nil {
		t.Error("Expected decryption to fail with wrong seq (nonce mismatch)")
	}
}

func TestChunkCrypto_MaxPayloadSize(t *testing.T) {
	var flowID FlowID
	rand.Read(flowID[:])

	var chainKey [32]byte
	rand.Read(chainKey[:])

	crypto, err := NewChunkCrypto(flowID, DirectionUplink, chainKey)
	if err != nil {
		t.Fatalf("NewChunkCrypto: %v", err)
	}

	// Test max allowed payload
	maxPayload := make([]byte, MaxChunkPayloadSize)
	rand.Read(maxPayload)

	_, err = crypto.Encrypt(1, maxPayload, nil)
	if err != nil {
		t.Errorf("Encrypt max payload: %v", err)
	}

	// Test oversized payload
	oversizedPayload := make([]byte, MaxChunkPayloadSize+1)
	_, err = crypto.Encrypt(2, oversizedPayload, nil)
	if err == nil {
		t.Error("Expected error for oversized payload")
	}

	// Test empty payload
	_, err = crypto.Encrypt(3, []byte{}, nil)
	if err == nil {
		t.Error("Expected error for empty payload")
	}
}

func TestHopCrypto_EncryptDecrypt(t *testing.T) {
	var hopKey [32]byte
	rand.Read(hopKey[:])

	hopCrypto, err := NewHopCrypto(hopKey)
	if err != nil {
		t.Fatalf("NewHopCrypto: %v", err)
	}

	testHeader := []byte("hop header test data")

	// Encrypt
	ciphertext, err := hopCrypto.EncryptHopHeader(testHeader)
	if err != nil {
		t.Fatalf("EncryptHopHeader: %v", err)
	}

	// Decrypt
	plaintext, err := hopCrypto.DecryptHopHeader(ciphertext)
	if err != nil {
		t.Fatalf("DecryptHopHeader: %v", err)
	}

	if !bytes.Equal(plaintext, testHeader) {
		t.Error("Decrypted header mismatch")
	}
}

func TestHopCrypto_TamperDetection(t *testing.T) {
	var hopKey [32]byte
	rand.Read(hopKey[:])

	hopCrypto, err := NewHopCrypto(hopKey)
	if err != nil {
		t.Fatalf("NewHopCrypto: %v", err)
	}

	testHeader := []byte("tamper test")

	ciphertext, err := hopCrypto.EncryptHopHeader(testHeader)
	if err != nil {
		t.Fatalf("EncryptHopHeader: %v", err)
	}

	// Tamper with ciphertext
	tamperedCiphertext := make([]byte, len(ciphertext))
	copy(tamperedCiphertext, ciphertext)
	tamperedCiphertext[len(tamperedCiphertext)/2] ^= 0x01

	// Decryption should fail
	_, err = hopCrypto.DecryptHopHeader(tamperedCiphertext)
	if err == nil {
		t.Error("Expected decryption to fail with tampered ciphertext")
	}
}

func TestDeriveFlowKeys(t *testing.T) {
	var masterKey [32]byte
	rand.Read(masterKey[:])

	var flowID FlowID
	rand.Read(flowID[:])

	ckUp1, ckDown1, err := DeriveFlowKeys(masterKey, flowID)
	if err != nil {
		t.Fatalf("DeriveFlowKeys 1: %v", err)
	}

	// Derive again with same inputs
	ckUp2, ckDown2, err := DeriveFlowKeys(masterKey, flowID)
	if err != nil {
		t.Fatalf("DeriveFlowKeys 2: %v", err)
	}

	// Should be deterministic
	if !bytes.Equal(ckUp1[:], ckUp2[:]) {
		t.Error("CK_up not deterministic")
	}

	if !bytes.Equal(ckDown1[:], ckDown2[:]) {
		t.Error("CK_down not deterministic")
	}

	// Up and down keys should be different
	if bytes.Equal(ckUp1[:], ckDown1[:]) {
		t.Error("CK_up and CK_down are identical (should differ)")
	}
}

// PR-4.1: Nonce correctness tests

func TestChunkCrypto_NonceLength(t *testing.T) {
	var flowID FlowID
	rand.Read(flowID[:])

	var chainKey [32]byte
	rand.Read(chainKey[:])

	crypto, err := NewChunkCrypto(flowID, DirectionUplink, chainKey)
	if err != nil {
		t.Fatalf("NewChunkCrypto: %v", err)
	}

	// Nonce must be exactly 12 bytes (ChaCha20-Poly1305 requirement)
	nonce := crypto.constructNonce(42)
	if len(nonce) != 12 {
		t.Errorf("Nonce length: got %d, want 12", len(nonce))
	}
}

func TestChunkCrypto_NonceDeterminism12Bytes(t *testing.T) {
	var flowID FlowID
	rand.Read(flowID[:])

	var chainKey [32]byte
	rand.Read(chainKey[:])

	crypto, err := NewChunkCrypto(flowID, DirectionUplink, chainKey)
	if err != nil {
		t.Fatalf("NewChunkCrypto: %v", err)
	}

	seq := uint64(123)

	// Construct nonce twice with same parameters
	nonce1 := crypto.constructNonce(seq)
	nonce2 := crypto.constructNonce(seq)

	// Must be identical (deterministic)
	if !bytes.Equal(nonce1[:], nonce2[:]) {
		t.Error("Nonces differ with same seq (should be deterministic)")
	}

	// Must be exactly 12 bytes
	if len(nonce1) != 12 {
		t.Errorf("Nonce length: got %d, want 12", len(nonce1))
	}
}

func TestChunkCrypto_NonceUniquenessAcrossSeq(t *testing.T) {
	var flowID FlowID
	rand.Read(flowID[:])

	var chainKey [32]byte
	rand.Read(chainKey[:])

	crypto, err := NewChunkCrypto(flowID, DirectionUplink, chainKey)
	if err != nil {
		t.Fatalf("NewChunkCrypto: %v", err)
	}

	// Generate nonces for different seq numbers
	nonces := make(map[string]bool)
	for seq := uint64(0); seq < 100; seq++ {
		nonce := crypto.constructNonce(seq)
		nonceStr := string(nonce[:])

		if nonces[nonceStr] {
			t.Errorf("Duplicate nonce for seq=%d", seq)
		}
		nonces[nonceStr] = true
	}
}

func TestChunkCrypto_NonceDirectionSeparation(t *testing.T) {
	var flowID FlowID
	rand.Read(flowID[:])

	var chainKey [32]byte
	rand.Read(chainKey[:])

	cryptoUp, err := NewChunkCrypto(flowID, DirectionUplink, chainKey)
	if err != nil {
		t.Fatalf("NewChunkCrypto uplink: %v", err)
	}

	cryptoDown, err := NewChunkCrypto(flowID, DirectionDownlink, chainKey)
	if err != nil {
		t.Fatalf("NewChunkCrypto downlink: %v", err)
	}

	seq := uint64(42)

	// Same flowID and seq, different direction
	nonceUp := cryptoUp.constructNonce(seq)
	nonceDown := cryptoDown.constructNonce(seq)

	// Nonces must differ (direction separation)
	if bytes.Equal(nonceUp[:], nonceDown[:]) {
		t.Error("Uplink and downlink nonces are identical (should differ)")
	}
}

// PR-4.1: Associated data tampering tests

func TestChunkCrypto_AssociatedDataTamperDetection(t *testing.T) {
	var flowID FlowID
	rand.Read(flowID[:])

	var chainKey [32]byte
	rand.Read(chainKey[:])

	crypto, err := NewChunkCrypto(flowID, DirectionUplink, chainKey)
	if err != nil {
		t.Fatalf("NewChunkCrypto: %v", err)
	}

	testPayload := []byte("test payload for AD tamper")
	seq := uint64(100)

	// Encrypt with correct AD
	ciphertext, err := crypto.Encrypt(seq, testPayload, nil)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	// Try to decrypt with correct seq (should succeed)
	_, err = crypto.Decrypt(seq, ciphertext, nil)
	if err != nil {
		t.Fatalf("Decrypt with correct seq: %v", err)
	}

	// Try to decrypt with wrong seq (AD mismatch, should fail)
	_, err = crypto.Decrypt(seq+1, ciphertext, nil)
	if err == nil {
		t.Error("Expected decryption to fail with wrong seq (AD mismatch)")
	}

	// Try with different direction (AD mismatch, should fail)
	cryptoDown, err := NewChunkCrypto(flowID, DirectionDownlink, chainKey)
	if err != nil {
		t.Fatalf("NewChunkCrypto downlink: %v", err)
	}

	_, err = cryptoDown.Decrypt(seq, ciphertext, nil)
	if err == nil {
		t.Error("Expected decryption to fail with wrong direction (AD mismatch)")
	}
}

func TestChunkCrypto_CiphertextTamperDetection(t *testing.T) {
	var flowID FlowID
	rand.Read(flowID[:])

	var chainKey [32]byte
	rand.Read(chainKey[:])

	crypto, err := NewChunkCrypto(flowID, DirectionUplink, chainKey)
	if err != nil {
		t.Fatalf("NewChunkCrypto: %v", err)
	}

	testPayload := []byte("test payload for ciphertext tamper")
	seq := uint64(50)

	ciphertext, err := crypto.Encrypt(seq, testPayload, nil)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}

	// Tamper with ciphertext body
	tamperedCiphertext := make([]byte, len(ciphertext))
	copy(tamperedCiphertext, ciphertext)
	tamperedCiphertext[len(tamperedCiphertext)/2] ^= 0xFF

	// Decryption must fail (AEAD auth tag verification)
	_, err = crypto.Decrypt(seq, tamperedCiphertext, nil)
	if err == nil {
		t.Error("Expected decryption to fail with tampered ciphertext")
	}

	// Tamper with auth tag
	tamperedTag := make([]byte, len(ciphertext))
	copy(tamperedTag, ciphertext)
	tamperedTag[len(tamperedTag)-1] ^= 0x01

	_, err = crypto.Decrypt(seq, tamperedTag, nil)
	if err == nil {
		t.Error("Expected decryption to fail with tampered auth tag")
	}
}

func BenchmarkChunkCrypto_Encrypt(b *testing.B) {
	var flowID FlowID
	rand.Read(flowID[:])

	var chainKey [32]byte
	rand.Read(chainKey[:])

	crypto, err := NewChunkCrypto(flowID, DirectionUplink, chainKey)
	if err != nil {
		b.Fatalf("NewChunkCrypto: %v", err)
	}

	payload := make([]byte, 4096) // 4 KB payload
	rand.Read(payload)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = crypto.Encrypt(uint64(i), payload, nil)
	}
}

func BenchmarkChunkCrypto_Decrypt(b *testing.B) {
	var flowID FlowID
	rand.Read(flowID[:])

	var chainKey [32]byte
	rand.Read(chainKey[:])

	crypto, err := NewChunkCrypto(flowID, DirectionUplink, chainKey)
	if err != nil {
		b.Fatalf("NewChunkCrypto: %v", err)
	}

	payload := make([]byte, 4096)
	rand.Read(payload)

	ciphertext, err := crypto.Encrypt(0, payload, nil)
	if err != nil {
		b.Fatalf("Encrypt: %v", err)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = crypto.Decrypt(0, ciphertext, nil)
	}
}
