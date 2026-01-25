package gossip

import (
	"context"
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/iRavenIO/MESHX/internal/membership"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestNewGossipQueue(t *testing.T) {
	queue := NewGossipQueue(10, 20, 30)
	assert.NotNil(t, queue)

	p0, p1, p2 := queue.Size()
	assert.Equal(t, 0, p0)
	assert.Equal(t, 0, p1)
	assert.Equal(t, 0, p2)
}

func TestGossipQueueEnqueueDequeue(t *testing.T) {
	queue := NewGossipQueue(10, 10, 10)
	defer queue.Close()

	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	msg, err := NewGossipMessage(MsgTypePing, key.NodeID(), &Ping{SeqNo: 1})
	require.NoError(t, err)

	item := &GossipItem{
		Message:  msg,
		Priority: PriorityP0,
		Deadline: time.Now().Add(1 * time.Minute),
	}

	err = queue.Enqueue(item)
	require.NoError(t, err)

	p0, _, _ := queue.Size()
	assert.Equal(t, 1, p0)

	ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
	defer cancel()

	dequeued, err := queue.Dequeue(ctx)
	require.NoError(t, err)
	assert.Equal(t, item.Message.Type, dequeued.Message.Type)
}

func TestGossipQueuePriorityOrdering(t *testing.T) {
	queue := NewGossipQueue(10, 10, 10)
	defer queue.Close()

	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	// Enqueue P2, P1, P0
	msg2, _ := NewGossipMessage(MsgTypePing, key.NodeID(), &Ping{SeqNo: 2})
	item2 := &GossipItem{
		Message:  msg2,
		Priority: PriorityP2,
		Deadline: time.Now().Add(1 * time.Minute),
	}
	queue.Enqueue(item2)

	msg1, _ := NewGossipMessage(MsgTypePing, key.NodeID(), &Ping{SeqNo: 1})
	item1 := &GossipItem{
		Message:  msg1,
		Priority: PriorityP1,
		Deadline: time.Now().Add(1 * time.Minute),
	}
	queue.Enqueue(item1)

	msg0, _ := NewGossipMessage(MsgTypePing, key.NodeID(), &Ping{SeqNo: 0})
	item0 := &GossipItem{
		Message:  msg0,
		Priority: PriorityP0,
		Deadline: time.Now().Add(1 * time.Minute),
	}
	queue.Enqueue(item0)

	ctx := context.Background()

	// Should dequeue P0 first
	dequeued, err := queue.Dequeue(ctx)
	require.NoError(t, err)
	ping, _ := DecodePing(dequeued.Message.Payload)
	assert.Equal(t, uint64(0), ping.SeqNo)
}

func TestGossipQueueFull(t *testing.T) {
	queue := NewGossipQueue(1, 1, 1)
	defer queue.Close()

	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	msg, _ := NewGossipMessage(MsgTypePing, key.NodeID(), &Ping{})
	item := &GossipItem{
		Message:  msg,
		Priority: PriorityP0,
		Deadline: time.Now().Add(1 * time.Minute),
	}

	// First should succeed
	err = queue.Enqueue(item)
	require.NoError(t, err)

	// Second should fail (queue full)
	err = queue.Enqueue(item)
	assert.ErrorIs(t, err, ErrQueueFull)
}

func TestGossipQueueExpired(t *testing.T) {
	queue := NewGossipQueue(10, 10, 10)
	defer queue.Close()

	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	msg, _ := NewGossipMessage(MsgTypePing, key.NodeID(), &Ping{})
	item := &GossipItem{
		Message:  msg,
		Priority: PriorityP0,
		Deadline: time.Now().Add(-1 * time.Second), // Already expired
	}

	queue.Enqueue(item)

	// Add a non-expired item
	msg2, _ := NewGossipMessage(MsgTypePing, key.NodeID(), &Ping{SeqNo: 2})
	item2 := &GossipItem{
		Message:  msg2,
		Priority: PriorityP0,
		Deadline: time.Now().Add(1 * time.Minute),
	}
	queue.Enqueue(item2)

	ctx := context.Background()

	// Should skip expired and return non-expired
	dequeued, err := queue.Dequeue(ctx)
	require.NoError(t, err)
	ping, _ := DecodePing(dequeued.Message.Payload)
	assert.Equal(t, uint64(2), ping.SeqNo)
}

func TestNewFanoutScheduler(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nm := membership.NewNeighborManager(8, 16, logger)

	scheduler := NewFanoutScheduler(nm, 5, 1*time.Second, logger)
	assert.NotNil(t, scheduler)

	scheduler.Stop()
}

func TestFanoutSchedulerGossip(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nm := membership.NewNeighborManager(8, 16, logger)

	scheduler := NewFanoutScheduler(nm, 5, 100*time.Millisecond, logger)
	scheduler.Start()
	defer scheduler.Stop()

	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	msg, _ := NewGossipMessage(MsgTypePing, key.NodeID(), &Ping{})
	err = scheduler.Gossip(msg, PriorityP0, 1*time.Minute)
	require.NoError(t, err)

	p0, _, _ := scheduler.queue.Size()
	assert.Equal(t, 1, p0)
}
