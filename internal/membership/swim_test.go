package membership

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestNewSWIMProtocol(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nm := NewNeighborManager(8, 16, logger)

	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	swim := NewSWIMProtocol(nm, key.NodeID(), 1*time.Second, 500*time.Millisecond, 5*time.Second, logger)
	assert.NotNil(t, swim)
	assert.Equal(t, uint64(0), swim.incarnation)
	assert.Equal(t, uint64(0), swim.seqNo)
}

func TestSWIMStartStop(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nm := NewNeighborManager(8, 16, logger)

	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	swim := NewSWIMProtocol(nm, key.NodeID(), 100*time.Millisecond, 50*time.Millisecond, 1*time.Second, logger)

	swim.Start()
	time.Sleep(50 * time.Millisecond)
	swim.Stop()
}

func TestSWIMIncarnationNumber(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nm := NewNeighborManager(8, 16, logger)

	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	swim := NewSWIMProtocol(nm, key.NodeID(), 1*time.Second, 500*time.Millisecond, 5*time.Second, logger)

	inc1 := swim.IncarnationNumber()
	assert.Equal(t, uint64(1), inc1)

	inc2 := swim.IncarnationNumber()
	assert.Equal(t, uint64(2), inc2)
}

func TestSWIMHandlePing(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nm := NewNeighborManager(8, 16, logger)

	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	swim := NewSWIMProtocol(nm, key.NodeID(), 1*time.Second, 500*time.Millisecond, 5*time.Second, logger)

	senderKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	swim.HandlePing(senderKey.NodeID(), 1, 0)

	state, exists := swim.GetMemberState(senderKey.NodeID())
	assert.True(t, exists)
	assert.Equal(t, MemberStateAlive, state)
}

func TestSWIMHandleAck(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nm := NewNeighborManager(8, 16, logger)

	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	swim := NewSWIMProtocol(nm, key.NodeID(), 1*time.Second, 500*time.Millisecond, 5*time.Second, logger)

	senderKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	swim.HandleAck(senderKey.NodeID(), 1, 0)

	state, exists := swim.GetMemberState(senderKey.NodeID())
	assert.True(t, exists)
	assert.Equal(t, MemberStateAlive, state)
}

func TestSWIMMarkSuspect(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nm := NewNeighborManager(8, 16, logger)

	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	swim := NewSWIMProtocol(nm, key.NodeID(), 1*time.Second, 500*time.Millisecond, 5*time.Second, logger)

	targetKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	swim.markSuspect(targetKey.NodeID())

	state, exists := swim.GetMemberState(targetKey.NodeID())
	assert.True(t, exists)
	assert.Equal(t, MemberStateSuspect, state)
}

func TestSWIMMarkFailed(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nm := NewNeighborManager(8, 16, logger)

	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	swim := NewSWIMProtocol(nm, key.NodeID(), 1*time.Second, 500*time.Millisecond, 5*time.Second, logger)

	targetKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	// First add as alive
	swim.updateMember(targetKey.NodeID(), 0, MemberStateAlive)

	// Then mark failed
	swim.markFailed(targetKey.NodeID())

	state, exists := swim.GetMemberState(targetKey.NodeID())
	assert.True(t, exists)
	assert.Equal(t, MemberStateFailed, state)
}

func TestSWIMSuspicionTimeout(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nm := NewNeighborManager(8, 16, logger)

	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	swim := NewSWIMProtocol(nm, key.NodeID(), 1*time.Second, 500*time.Millisecond, 100*time.Millisecond, logger)

	targetKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	// Mark as suspect
	swim.markSuspect(targetKey.NodeID())

	state, _ := swim.GetMemberState(targetKey.NodeID())
	assert.Equal(t, MemberStateSuspect, state)

	// Wait for suspicion timeout
	time.Sleep(150 * time.Millisecond)

	// Process suspicions
	swim.processSuspicions()

	// Should be failed now
	state, _ = swim.GetMemberState(targetKey.NodeID())
	assert.Equal(t, MemberStateFailed, state)
}

func TestSWIMUpdateMemberIncarnation(t *testing.T) {
	logger, _ := zap.NewDevelopment()
	nm := NewNeighborManager(8, 16, logger)

	key, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	swim := NewSWIMProtocol(nm, key.NodeID(), 1*time.Second, 500*time.Millisecond, 5*time.Second, logger)

	memberKey, err := crypto.GenerateIdentityKey()
	require.NoError(t, err)

	// Add with incarnation 0
	swim.updateMember(memberKey.NodeID(), 0, MemberStateAlive)

	member, exists := swim.members[memberKey.NodeID()]
	assert.True(t, exists)
	assert.Equal(t, uint64(0), member.Incarnation)

	// Update with higher incarnation
	swim.updateMember(memberKey.NodeID(), 2, MemberStateAlive)

	member, _ = swim.members[memberKey.NodeID()]
	assert.Equal(t, uint64(2), member.Incarnation)

	// Update with lower incarnation (should be ignored)
	swim.updateMember(memberKey.NodeID(), 1, MemberStateSuspect)

	member, _ = swim.members[memberKey.NodeID()]
	assert.Equal(t, uint64(2), member.Incarnation)
	assert.Equal(t, MemberStateAlive, member.State)
}

func TestMemberStateString(t *testing.T) {
	assert.Equal(t, "alive", MemberStateAlive.String())
	assert.Equal(t, "suspect", MemberStateSuspect.String())
	assert.Equal(t, "failed", MemberStateFailed.String())
}
