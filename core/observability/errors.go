package observability

import "errors"

var (
	// Config validation errors
	ErrInvalidWindowSize          = errors.New("observability: invalid window size")
	ErrInvalidMaxEntries          = errors.New("observability: invalid max entries")
	ErrInvalidPruneInterval       = errors.New("observability: invalid prune interval")
	ErrInvalidMaxEntriesPerReport = errors.New("observability: invalid max entries per report")
	ErrInvalidIPPrivacyMode       = errors.New("observability: invalid IP privacy mode (must be 'disabled', 'coarse', or 'hashed')")
)
