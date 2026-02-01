package do

import (
	"context"
	"fmt"
	"testing"

	"github.com/iRavenIO/MESHX/client/manager/provider"
)

func TestTokenProvider_GetToken_Success(t *testing.T) {
	store := NewInMemoryStore()
	_ = store.SetSecret(context.Background(), TokenKey, "test-tok-123")
	tp := NewTokenProvider(store)

	tok, err := tp.GetToken(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tok != "test-tok-123" {
		t.Errorf("got %q, want %q", tok, "test-tok-123")
	}
}

func TestTokenProvider_GetToken_Missing(t *testing.T) {
	store := NewInMemoryStore()
	tp := NewTokenProvider(store)

	_, err := tp.GetToken(context.Background())
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if err != provider.ErrTokenMissing {
		t.Errorf("got %v, want %v", err, provider.ErrTokenMissing)
	}
}

func TestTokenProvider_SetAndGet(t *testing.T) {
	store := NewInMemoryStore()
	tp := NewTokenProvider(store)

	if err := tp.SetToken(context.Background(), "abc-xyz"); err != nil {
		t.Fatalf("set: %v", err)
	}
	tok, err := tp.GetToken(context.Background())
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if tok != "abc-xyz" {
		t.Errorf("got %q, want %q", tok, "abc-xyz")
	}
}

func TestTokenProvider_SetToken_Empty(t *testing.T) {
	store := NewInMemoryStore()
	tp := NewTokenProvider(store)

	err := tp.SetToken(context.Background(), "")
	if err == nil {
		t.Fatal("expected error for empty token, got nil")
	}
}

func TestTokenProvider_ClearToken(t *testing.T) {
	store := NewInMemoryStore()
	tp := NewTokenProvider(store)

	_ = tp.SetToken(context.Background(), "to-be-cleared")

	if err := tp.ClearToken(context.Background()); err != nil {
		t.Fatalf("clear: %v", err)
	}

	_, err := tp.GetToken(context.Background())
	if err != provider.ErrTokenMissing {
		t.Errorf("after clear, got %v, want ErrTokenMissing", err)
	}
}

func TestRedactToken_Basic(t *testing.T) {
	orig := fmt.Errorf("HTTP 401: bearer %s invalid", "secret-token-val")
	redacted := redactToken(orig, "secret-token-val")
	if redacted == nil {
		t.Fatal("expected non-nil error")
	}
	msg := redacted.Error()
	if contains(msg, "secret-token-val") {
		t.Errorf("token leaked in redacted message: %s", msg)
	}
	if !contains(msg, "[REDACTED]") {
		t.Errorf("expected [REDACTED] in message: %s", msg)
	}
}

func TestRedactToken_NilError(t *testing.T) {
	result := redactToken(nil, "some-token")
	if result != nil {
		t.Errorf("expected nil, got %v", result)
	}
}

func TestRedactToken_EmptyToken(t *testing.T) {
	orig := fmt.Errorf("some error")
	result := redactToken(orig, "")
	if result.Error() != orig.Error() {
		t.Errorf("expected unchanged error, got %q", result.Error())
	}
}

func TestRedactString_Basic(t *testing.T) {
	got := redactString("url?token=abc123&foo=bar", "abc123")
	if contains(got, "abc123") {
		t.Errorf("secret leaked: %s", got)
	}
	if !contains(got, "[REDACTED]") {
		t.Errorf("missing redaction marker: %s", got)
	}
}

func TestInMemoryStore_RoundTrip(t *testing.T) {
	s := NewInMemoryStore()
	ctx := context.Background()

	if err := s.SetSecret(ctx, "k1", "v1"); err != nil {
		t.Fatalf("set: %v", err)
	}
	got, err := s.GetSecret(ctx, "k1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got != "v1" {
		t.Errorf("got %q, want %q", got, "v1")
	}
}

func TestInMemoryStore_Delete(t *testing.T) {
	s := NewInMemoryStore()
	ctx := context.Background()

	_ = s.SetSecret(ctx, "k2", "v2")
	_ = s.DeleteSecret(ctx, "k2")

	got, _ := s.GetSecret(ctx, "k2")
	if got != "" {
		t.Errorf("after delete, got %q, want empty", got)
	}
}

func TestInMemoryStore_GetMissing(t *testing.T) {
	s := NewInMemoryStore()

	got, err := s.GetSecret(context.Background(), "nonexistent")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "" {
		t.Errorf("expected empty string for missing key, got %q", got)
	}
}

// --- Multi-Account Token Provider Tests ---

func TestMultiAccountTokenProvider_SetAndGet(t *testing.T) {
	store := NewInMemoryStore()
	tp := NewMultiAccountTokenProvider(store)
	ctx := context.Background()

	// Set token for account-1
	if err := tp.SetAccountToken(ctx, "account-1", "token-for-account-1"); err != nil {
		t.Fatalf("set: %v", err)
	}

	// Get token for account-1
	tok, err := tp.GetAccountToken(ctx, "account-1")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if tok != "token-for-account-1" {
		t.Errorf("got %q, want %q", tok, "token-for-account-1")
	}
}

func TestMultiAccountTokenProvider_MultipleAccounts(t *testing.T) {
	store := NewInMemoryStore()
	tp := NewMultiAccountTokenProvider(store)
	ctx := context.Background()

	// Set tokens for different accounts
	_ = tp.SetAccountToken(ctx, "account-1", "token-1")
	_ = tp.SetAccountToken(ctx, "account-2", "token-2")
	_ = tp.SetAccountToken(ctx, "account-3", "token-3")

	// Verify each account has its own token
	tok1, _ := tp.GetAccountToken(ctx, "account-1")
	tok2, _ := tp.GetAccountToken(ctx, "account-2")
	tok3, _ := tp.GetAccountToken(ctx, "account-3")

	if tok1 != "token-1" {
		t.Errorf("account-1 got %q, want %q", tok1, "token-1")
	}
	if tok2 != "token-2" {
		t.Errorf("account-2 got %q, want %q", tok2, "token-2")
	}
	if tok3 != "token-3" {
		t.Errorf("account-3 got %q, want %q", tok3, "token-3")
	}
}

func TestMultiAccountTokenProvider_GetMissing(t *testing.T) {
	store := NewInMemoryStore()
	tp := NewMultiAccountTokenProvider(store)

	_, err := tp.GetAccountToken(context.Background(), "nonexistent-account")
	if err != provider.ErrTokenMissing {
		t.Errorf("got %v, want %v", err, provider.ErrTokenMissing)
	}
}

func TestMultiAccountTokenProvider_SetEmptyToken(t *testing.T) {
	store := NewInMemoryStore()
	tp := NewMultiAccountTokenProvider(store)

	err := tp.SetAccountToken(context.Background(), "account-1", "")
	if err == nil {
		t.Fatal("expected error for empty token, got nil")
	}
}

func TestMultiAccountTokenProvider_SetEmptyAccountID(t *testing.T) {
	store := NewInMemoryStore()
	tp := NewMultiAccountTokenProvider(store)

	err := tp.SetAccountToken(context.Background(), "", "some-token")
	if err == nil {
		t.Fatal("expected error for empty account ID, got nil")
	}
}

func TestMultiAccountTokenProvider_ClearToken(t *testing.T) {
	store := NewInMemoryStore()
	tp := NewMultiAccountTokenProvider(store)
	ctx := context.Background()

	_ = tp.SetAccountToken(ctx, "account-1", "token-to-clear")
	_ = tp.SetAccountToken(ctx, "account-2", "token-to-keep")

	// Clear account-1
	if err := tp.ClearAccountToken(ctx, "account-1"); err != nil {
		t.Fatalf("clear: %v", err)
	}

	// account-1 should be missing
	_, err := tp.GetAccountToken(ctx, "account-1")
	if err != provider.ErrTokenMissing {
		t.Errorf("after clear, got %v, want ErrTokenMissing", err)
	}

	// account-2 should still exist
	tok, err := tp.GetAccountToken(ctx, "account-2")
	if err != nil {
		t.Fatalf("account-2 should still exist: %v", err)
	}
	if tok != "token-to-keep" {
		t.Errorf("account-2 got %q, want %q", tok, "token-to-keep")
	}
}

func TestMultiAccountTokenProvider_GetTokenFunc(t *testing.T) {
	store := NewInMemoryStore()
	tp := NewMultiAccountTokenProvider(store)
	ctx := context.Background()

	_ = tp.SetAccountToken(ctx, "account-x", "token-x-value")

	// Get a token function for account-x
	tokenFunc := tp.GetTokenFunc("account-x")

	// The function should return the correct token
	tok, err := tokenFunc(ctx)
	if err != nil {
		t.Fatalf("tokenFunc: %v", err)
	}
	if tok != "token-x-value" {
		t.Errorf("tokenFunc got %q, want %q", tok, "token-x-value")
	}
}

func TestAccountTokenKey(t *testing.T) {
	key := AccountTokenKey("my-account")
	expected := "meshx:provider:do:account:my-account:token"
	if key != expected {
		t.Errorf("got %q, want %q", key, expected)
	}
}

// helper
func contains(s, substr string) bool {
	return len(s) > 0 && len(substr) > 0 && (len(s) >= len(substr)) && stringContains(s, substr)
}

func stringContains(s, sub string) bool {
	for i := 0; i <= len(s)-len(sub); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
