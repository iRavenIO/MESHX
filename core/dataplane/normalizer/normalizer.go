package normalizer

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/iRavenIO/MESHX/core/gossip"
	"github.com/iRavenIO/MESHX/core/node/dataplane_adapter"
	"github.com/iRavenIO/MESHX/core/proto"
	"go.uber.org/zap"
)

var (
	ErrInvalidConfig = errors.New("normalizer: invalid configuration")
	ErrClosed        = errors.New("normalizer: normalizer closed")
	ErrSilent        = errors.New("normalizer: in silence period")
)

// TrafficNormalizer wraps SessionIO and applies traffic normalization
type TrafficNormalizer struct {
	// Wrapped session
	sessionIO dataplane_adapter.SessionIO
	remoteID  gossip.NodeID

	// Configuration
	cfg Config

	// Components
	sizer    *PacketSizer
	burst    *BurstController
	pacer    *PacketPacer
	backoff  *BackoffPolicy
	limiter  *RateLimiter
	metrics  *Metrics

	// State
	active    bool
	activeMu  sync.RWMutex
	ctx       context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup

	logger *zap.Logger
}

// New creates a new traffic normalizer wrapping the given SessionIO
func New(
	sessionIO dataplane_adapter.SessionIO,
	remoteID gossip.NodeID,
	cfg Config,
	logger *zap.Logger,
) (*TrafficNormalizer, error) {
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("invalid config: %w", err)
	}

	ctx, cancel := context.WithCancel(context.Background())

	tn := &TrafficNormalizer{
		sessionIO: sessionIO,
		remoteID:  remoteID,
		cfg:       cfg,
		sizer:     NewPacketSizer(cfg),
		burst:     NewBurstController(cfg),
		pacer:     NewPacketPacer(cfg),
		backoff:   NewBackoffPolicy(cfg),
		limiter:   NewRateLimiter(cfg.MaxThroughput),
		metrics:   NewMetrics(),
		active:    true,
		ctx:       ctx,
		cancel:    cancel,
		logger:    logger,
	}

	return tn, nil
}

// SendControl forwards control messages without normalization
func (tn *TrafficNormalizer) SendControl(ctx context.Context, msg *gossip.MessageEnvelope) error {
	if !tn.isActive() {
		return ErrClosed
	}

	// Control messages bypass normalization
	return tn.sessionIO.SendControl(ctx, msg)
}

// SendChunk sends a chunk with traffic normalization applied
func (tn *TrafficNormalizer) SendChunk(ctx context.Context, chunk *proto.Chunk) error {
	if !tn.isActive() {
		return ErrClosed
	}

	// Check if in silence period
	now := time.Now()
	if tn.backoff.IsSilent(now) {
		remaining := tn.backoff.GetSilenceRemaining(now)
		tn.logger.Debug("In silence period, dropping chunk",
			zap.Duration("remaining", remaining))
		return ErrSilent
	}

	// Check backoff
	canRetry, waitDuration := tn.backoff.ShouldRetry(now)
	if !canRetry {
		tn.logger.Debug("Backoff active, dropping chunk",
			zap.Duration("wait", waitDuration))
		return fmt.Errorf("backoff active, retry in %v", waitDuration)
	}

	// Apply normalization and send
	return tn.sendNormalized(ctx, chunk)
}

// sendNormalized applies traffic shaping and sends chunk
func (tn *TrafficNormalizer) sendNormalized(ctx context.Context, chunk *proto.Chunk) error {
	// Fragment chunk into normalized packet sizes
	payloadSize := len(chunk.E2ECiphertext)
	fragments := tn.sizer.FragmentPayload(payloadSize)

	tn.logger.Debug("Fragmenting chunk",
		zap.Int("payload_size", payloadSize),
		zap.Int("fragments", len(fragments)))

	// Send each fragment with normalization
	offset := 0
	for i, fragSize := range fragments {
		// Check burst availability
		canSend, allowedSize, burstWait := tn.burst.CanSend(fragSize)
		if !canSend {
			// Wait for burst interval
			tn.logger.Debug("Burst exhausted, waiting",
				zap.Duration("wait", burstWait))

			select {
			case <-time.After(burstWait):
				// Continue after wait
			case <-ctx.Done():
				return ctx.Err()
			case <-tn.ctx.Done():
				return ErrClosed
			}

			// Retry burst check
			canSend, allowedSize, _ = tn.burst.CanSend(fragSize)
			if !canSend {
				return fmt.Errorf("burst control failed")
			}
		}

		// Check rate limit
		canLimit, allowedBytes, limitWait := tn.limiter.CanSend(allowedSize)
		if !canLimit {
			select {
			case <-time.After(limitWait):
			case <-ctx.Done():
				return ctx.Err()
			case <-tn.ctx.Done():
				return ErrClosed
			}

			canLimit, allowedBytes, _ = tn.limiter.CanSend(allowedSize)
			if !canLimit {
				return fmt.Errorf("rate limit exceeded")
			}
		}

		// Enforce allowedBytes (may be less than fragSize due to limits)
		sendSize := allowedBytes
		if sendSize > fragSize {
			sendSize = fragSize
		}

		// Clamp to remaining payload bytes
		remaining := payloadSize - offset
		if sendSize > remaining {
			sendSize = remaining
		}

		// Wait for pacing delay
		pacingDelay := tn.pacer.WaitBeforeSend()
		if pacingDelay > 0 {
			tn.logger.Debug("Pacing delay",
				zap.Duration("delay", pacingDelay),
				zap.Int("fragment", i+1),
				zap.Int("total", len(fragments)))

			select {
			case <-time.After(pacingDelay):
			case <-ctx.Done():
				return ctx.Err()
			case <-tn.ctx.Done():
				return ErrClosed
			}
		}

		// Validate slice bounds before creating fragment
		if offset+sendSize > len(chunk.E2ECiphertext) {
			tn.logger.Error("Slice bounds error",
				zap.Int("offset", offset),
				zap.Int("sendSize", sendSize),
				zap.Int("payloadSize", payloadSize),
				zap.Int("chunkLen", len(chunk.E2ECiphertext)),
				zap.Int("fragment", i),
				zap.Ints("allFragments", fragments))
			return fmt.Errorf("slice bounds error: offset=%d sendSize=%d payloadSize=%d", offset, sendSize, payloadSize)
		}

		// Create fragment chunk
		fragChunk := &proto.Chunk{
			HopHeaderCiphertext: chunk.HopHeaderCiphertext,
			E2ECiphertext:       chunk.E2ECiphertext[offset : offset+sendSize],
		}

		// Send fragment
		sendStart := time.Now()
		err := tn.sessionIO.SendChunk(ctx, fragChunk)
		sendDuration := time.Since(sendStart)

		// Record metrics
		if err == nil {
			tn.metrics.RecordBytesSent(sendSize)
			tn.metrics.RecordThroughput(sendSize, sendDuration)
			tn.burst.RecordSent(sendSize)
			tn.limiter.RecordSent(sendSize)
			tn.pacer.RecordSent()
			tn.backoff.RecordAttempt(time.Now(), true, FailureNone)
		} else {
			// Record failure
			tn.metrics.RecordFailure(FailureUnknown)
			tn.backoff.RecordAttempt(time.Now(), false, FailureUnknown)
			return fmt.Errorf("failed to send fragment: %w", err)
		}

		offset += sendSize
	}

	return nil
}

// OnChunk registers a callback for incoming chunks
func (tn *TrafficNormalizer) OnChunk(handler func(from gossip.NodeID, chunk *proto.Chunk)) {
	tn.sessionIO.OnChunk(handler)
}

// Close closes the normalizer
func (tn *TrafficNormalizer) Close() error {
	tn.activeMu.Lock()
	if !tn.active {
		tn.activeMu.Unlock()
		return nil
	}
	tn.active = false
	tn.activeMu.Unlock()

	tn.cancel()
	tn.wg.Wait()

	return tn.sessionIO.Close()
}

// IsClosed returns whether the normalizer is closed
func (tn *TrafficNormalizer) IsClosed() bool {
	return !tn.isActive() || tn.sessionIO.IsClosed()
}

// GetStats returns session statistics (includes normalization overhead)
func (tn *TrafficNormalizer) GetStats() dataplane_adapter.SessionIOStats {
	// Get underlying session stats
	baseStats := tn.sessionIO.GetStats()

	// Add drops from backoff attempts
	attempts := uint64(tn.backoff.GetAttemptCount())

	return dataplane_adapter.SessionIOStats{
		ChunksSent:     baseStats.ChunksSent,
		ChunksReceived: baseStats.ChunksReceived,
		ChunksDropped:  baseStats.ChunksDropped + attempts,
		QueueSize:      baseStats.QueueSize,
	}
}

// GetNormalizerMetrics returns normalization-specific metrics
func (tn *TrafficNormalizer) GetNormalizerMetrics() Stats {
	return tn.metrics.GetStats()
}

// RecordFailure records a failure type (for external failure detection)
func (tn *TrafficNormalizer) RecordFailure(ft FailureType) {
	tn.metrics.RecordFailure(ft)
	tn.backoff.RecordAttempt(time.Now(), false, ft)

	// Log significant failures
	switch ft {
	case FailureCurtain:
		tn.logger.Warn("Curtain detected, entering silence",
			zap.Duration("silence", tn.backoff.GetSilenceRemaining(time.Now())))
	case FailureHandshake:
		tn.logger.Warn("Handshake failure, entering silence",
			zap.Duration("silence", tn.backoff.GetSilenceRemaining(time.Now())))
	case FailureRST:
		tn.logger.Info("RST received",
			zap.Int("count", tn.backoff.GetFailureCount(FailureRST)))
	}
}

// RecordHandshake records a handshake attempt
func (tn *TrafficNormalizer) RecordHandshake(success bool) {
	tn.metrics.RecordHandshakeAttempt(success)
}

// UpdateConfig updates normalizer configuration (thread-safe)
func (tn *TrafficNormalizer) UpdateConfig(cfg Config) error {
	if err := cfg.Validate(); err != nil {
		return err
	}

	tn.activeMu.Lock()
	defer tn.activeMu.Unlock()

	tn.cfg = cfg

	// Update components
	tn.sizer = NewPacketSizer(cfg)
	tn.burst = NewBurstController(cfg)
	tn.pacer = NewPacketPacer(cfg)
	tn.backoff = NewBackoffPolicy(cfg)
	tn.limiter = NewRateLimiter(cfg.MaxThroughput)

	tn.logger.Info("Normalizer config updated")

	return nil
}

func (tn *TrafficNormalizer) isActive() bool {
	tn.activeMu.RLock()
	defer tn.activeMu.RUnlock()
	return tn.active
}
