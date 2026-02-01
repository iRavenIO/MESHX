package do

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/iRavenIO/MESHX/client/manager/provider"
)

// TokenKey is the storage key used for the DigitalOcean token.
const TokenKey = "meshx:provider:do:token"

// SecureStore abstracts credential storage so that Sprint 2
// can plug in OS-native backends (keychain, secret-service, DPAPI)
// without changing provider logic.
type SecureStore interface {
	GetSecret(ctx context.Context, key string) (string, error)
	SetSecret(ctx context.Context, key, value string) error
	DeleteSecret(ctx context.Context, key string) error
}

// TokenProvider wraps a SecureStore and provides typed access
// to the DigitalOcean provider token.
type TokenProvider struct {
	store SecureStore
}

// NewTokenProvider returns a TokenProvider backed by the given store.
func NewTokenProvider(store SecureStore) *TokenProvider {
	return &TokenProvider{store: store}
}

// GetToken retrieves the DO token from secure storage.
// Returns provider.ErrTokenMissing if no token is configured.
func (tp *TokenProvider) GetToken(ctx context.Context) (string, error) {
	val, err := tp.store.GetSecret(ctx, TokenKey)
	if err != nil {
		return "", fmt.Errorf("token retrieval failed: %w", err)
	}
	if val == "" {
		return "", provider.ErrTokenMissing
	}
	return val, nil
}

// SetToken stores the DO token. Returns an error if value is empty.
func (tp *TokenProvider) SetToken(ctx context.Context, value string) error {
	if value == "" {
		return errors.New("token value must not be empty")
	}
	return tp.store.SetSecret(ctx, TokenKey, value)
}

// ClearToken removes the DO token from secure storage.
func (tp *TokenProvider) ClearToken(ctx context.Context) error {
	return tp.store.DeleteSecret(ctx, TokenKey)
}

// redactToken returns an error with any occurrence of token replaced.
// If err is nil, returns nil. If token is empty, returns err unchanged.
// For *provider.StatusError the type is preserved so errors.Is still works.
func redactToken(err error, token string) error {
	if err == nil {
		return nil
	}
	if token == "" {
		return err
	}
	var se *provider.StatusError
	if errors.As(err, &se) {
		return &provider.StatusError{
			StatusCode: se.StatusCode,
			Message:    redactString(se.Message, token),
		}
	}
	return errors.New(redactString(err.Error(), token))
}

// redactString replaces all occurrences of secret within s.
func redactString(s, secret string) string {
	if secret == "" {
		return s
	}
	return strings.ReplaceAll(s, secret, "[REDACTED]")
}

// InMemoryStore is a test-only implementation of SecureStore.
type InMemoryStore struct {
	mu   sync.RWMutex
	data map[string]string
}

// NewInMemoryStore returns a ready-to-use InMemoryStore.
func NewInMemoryStore() *InMemoryStore {
	return &InMemoryStore{data: make(map[string]string)}
}

func (s *InMemoryStore) GetSecret(_ context.Context, key string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.data[key], nil
}

func (s *InMemoryStore) SetSecret(_ context.Context, key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.data[key] = value
	return nil
}

func (s *InMemoryStore) DeleteSecret(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data, key)
	return nil
}

// AccountTokenKey returns the storage key for a specific provider account.
func AccountTokenKey(accountID string) string {
	return "meshx:provider:do:account:" + accountID + ":token"
}

// MultiAccountTokenProvider manages tokens for multiple provider accounts.
type MultiAccountTokenProvider struct {
	store SecureStore
}

// NewMultiAccountTokenProvider returns a MultiAccountTokenProvider backed by the given store.
func NewMultiAccountTokenProvider(store SecureStore) *MultiAccountTokenProvider {
	return &MultiAccountTokenProvider{store: store}
}

// GetAccountToken retrieves the token for a specific provider account.
// Returns provider.ErrTokenMissing if no token is configured.
func (tp *MultiAccountTokenProvider) GetAccountToken(ctx context.Context, accountID string) (string, error) {
	key := AccountTokenKey(accountID)
	val, err := tp.store.GetSecret(ctx, key)
	if err != nil {
		return "", fmt.Errorf("token retrieval failed for account %s: %w", accountID, err)
	}
	if val == "" {
		return "", provider.ErrTokenMissing
	}
	return val, nil
}

// SetAccountToken stores the token for a specific provider account.
// Returns an error if value is empty.
func (tp *MultiAccountTokenProvider) SetAccountToken(ctx context.Context, accountID, value string) error {
	if accountID == "" {
		return errors.New("account ID must not be empty")
	}
	if value == "" {
		return errors.New("token value must not be empty")
	}
	key := AccountTokenKey(accountID)
	return tp.store.SetSecret(ctx, key, value)
}

// ClearAccountToken removes the token for a specific provider account.
func (tp *MultiAccountTokenProvider) ClearAccountToken(ctx context.Context, accountID string) error {
	key := AccountTokenKey(accountID)
	return tp.store.DeleteSecret(ctx, key)
}

// GetTokenFunc returns a token retrieval function for a specific account.
// This allows creating an Adapter bound to a specific account.
func (tp *MultiAccountTokenProvider) GetTokenFunc(accountID string) func(ctx context.Context) (string, error) {
	return func(ctx context.Context) (string, error) {
		return tp.GetAccountToken(ctx, accountID)
	}
}
