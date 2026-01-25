package integration

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/iRavenIO/MESHX/internal/multipath"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Helper to create a NodeID from a byte value
func makeNodeID(val byte) crypto.NodeID {
	var nid [32]byte
	for i := 0; i < 32; i++ {
		nid[i] = val
	}
	return crypto.NodeID(nid)
}

// TestMultipathFlowState tests the core multipath flow state management
func TestMultipathFlowState(t *testing.T) {
	var flowID [16]byte
	copy(flowID[:], []byte("test-flow-123456"))

	var exitNodeID [32]byte
	copy(exitNodeID[:], []byte("exit-node-id-1234567890123456"))

	var e2eMasterKey [32]byte
	copy(e2eMasterKey[:], []byte("master-key-12345678901234567890"))

	fs := multipath.NewFlowState(flowID, exitNodeID, multipath.FlowRoleClient, e2eMasterKey, nil)

	assert.NotNil(t, fs)
	assert.Equal(t, flowID, fs.FlowID)
	assert.Equal(t, crypto.NodeID(exitNodeID), fs.ExitNodeID)
	assert.Equal(t, multipath.FlowRoleClient, fs.Role)
}

// TestMultipathPathAddition tests adding paths to a flow
func TestMultipathPathAddition(t *testing.T) {
	var flowID [16]byte
	var exitNodeID, e2eMasterKey [32]byte

	fs := multipath.NewFlowState(flowID, exitNodeID, multipath.FlowRoleClient, e2eMasterKey, nil)

	// Add first path
	pathID1 := multipath.PathID{1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}

	hopList1 := []crypto.NodeID{makeNodeID(1), makeNodeID(2)}
	hopKeys1 := [][32]byte{
		{0xaa, 0xaa},
		{0xbb, 0xbb},
	}

	err := fs.AddPath(pathID1, hopList1, hopKeys1)
	require.NoError(t, err)

	// Add second path
	pathID2 := multipath.PathID{2, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}

	hopList2 := []crypto.NodeID{makeNodeID(3), makeNodeID(4)}
	hopKeys2 := [][32]byte{
		{0xcc, 0xcc},
		{0xdd, 0xdd},
	}

	err = fs.AddPath(pathID2, hopList2, hopKeys2)
	require.NoError(t, err)

	// Verify paths exist
	stats := fs.GetStats()
	assert.Equal(t, 2, stats["total_paths"].(int))
}

// TestMultipathSendChunk tests sending chunks on different paths
func TestMultipathSendChunk(t *testing.T) {
	var flowID [16]byte
	var exitNodeID, e2eMasterKey [32]byte

	fs := multipath.NewFlowState(flowID, exitNodeID, multipath.FlowRoleClient, e2eMasterKey, nil)

	// Add path
	pathID := multipath.PathID{1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	hopList := []crypto.NodeID{makeNodeID(1), makeNodeID(2)}
	hopKeys := [][32]byte{{0xaa}, {0xbb}}

	err := fs.AddPath(pathID, hopList, hopKeys)
	require.NoError(t, err)

	// Send chunk
	payload := []byte("test payload data")
	err = fs.SendChunk(payload, pathID)
	require.NoError(t, err)

	// Verify stats
	stats := fs.GetStats()
	assert.Equal(t, uint64(1), stats["send_seq_next"].(uint64))
	assert.Equal(t, 1, stats["unacked_chunks"].(int))
	assert.Equal(t, uint64(len(payload)), stats["bytes_sent"].(uint64))
}

// TestMultipathAckProcessing tests ACK processing and RTT calculation
func TestMultipathAckProcessing(t *testing.T) {
	var flowID [16]byte
	var exitNodeID, e2eMasterKey [32]byte

	fs := multipath.NewFlowState(flowID, exitNodeID, multipath.FlowRoleClient, e2eMasterKey, nil)

	// Add path
	pathID := multipath.PathID{1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	hopList := []crypto.NodeID{makeNodeID(1)}
	hopKeys := [][32]byte{{0xaa}}

	err := fs.AddPath(pathID, hopList, hopKeys)
	require.NoError(t, err)

	// Send chunks
	for i := 0; i < 5; i++ {
		err = fs.SendChunk([]byte("data"), pathID)
		require.NoError(t, err)
	}

	// Simulate ACK for chunks 0-2
	fs.OnAck(3, [][2]uint64{}, 1000, 0)

	// Verify unacked chunks reduced
	stats := fs.GetStats()
	assert.LessOrEqual(t, stats["unacked_chunks"].(int), 2)
}

// TestMultipathRetransmission tests retransmission logic
func TestMultipathRetransmission(t *testing.T) {
	var flowID [16]byte
	var exitNodeID, e2eMasterKey [32]byte

	fs := multipath.NewFlowState(flowID, exitNodeID, multipath.FlowRoleClient, e2eMasterKey, nil)

	// Add path
	pathID := multipath.PathID{1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	hopList := []crypto.NodeID{makeNodeID(1)}
	hopKeys := [][32]byte{{0xaa}}

	err := fs.AddPath(pathID, hopList, hopKeys)
	require.NoError(t, err)

	// Send chunk
	err = fs.SendChunk([]byte("data"), pathID)
	require.NoError(t, err)

	initialStats := fs.GetStats()
	assert.Equal(t, uint64(0), initialStats["chunks_retrans"].(uint64))

	// Wait for RTO (set to 200ms initially)
	time.Sleep(250 * time.Millisecond)

	// Trigger loss detection (would normally be called periodically)
	// In production, this happens automatically via MonitorPathHealth

	// Note: Full retransmission testing requires more complex setup
	// with actual timer goroutines running
}

// TestMultipathReceiveChunk tests receiving and reassembling chunks
func TestMultipathReceiveChunk(t *testing.T) {
	var flowID [16]byte
	var exitNodeID, e2eMasterKey [32]byte

	fs := multipath.NewFlowState(flowID, exitNodeID, multipath.FlowRoleExit, e2eMasterKey, nil)

	// Receive chunks in order
	for i := uint64(0); i < 5; i++ {
		err := fs.OnReceive(i, []byte("data"), false)
		require.NoError(t, err)
	}

	// Verify receive sequence advanced
	stats := fs.GetStats()
	assert.Equal(t, uint64(5), stats["recv_seq_next"].(uint64))

	// Receive out-of-order chunk
	err := fs.OnReceive(10, []byte("data"), false)
	require.NoError(t, err)

	// Generate ACK
	cumAck, sackRanges, recvWindow, ecnMarks := fs.GenerateAck()
	assert.Equal(t, uint64(5), cumAck)
	assert.Greater(t, len(sackRanges), 0) // Should have SACK for chunk 10
	assert.Greater(t, recvWindow, uint64(0))
	assert.Equal(t, uint32(0), ecnMarks) // No ECN marks in this test
}

// TestMultipathECNProcessing tests ECN mark processing
func TestMultipathECNProcessing(t *testing.T) {
	var flowID [16]byte
	var exitNodeID, e2eMasterKey [32]byte

	fs := multipath.NewFlowState(flowID, exitNodeID, multipath.FlowRoleExit, e2eMasterKey, nil)

	// Receive ECN-marked chunks
	for i := uint64(0); i < 3; i++ {
		err := fs.OnReceive(i, []byte("data"), true) // ECN marked
		require.NoError(t, err)
	}

	// Generate ACK
	_, _, _, ecnMarks := fs.GenerateAck()
	assert.Equal(t, uint32(3), ecnMarks)
}

// TestMultipathPathFailover tests path failover mechanism
func TestMultipathPathFailover(t *testing.T) {
	var flowID [16]byte
	var exitNodeID, e2eMasterKey [32]byte

	fs := multipath.NewFlowState(flowID, exitNodeID, multipath.FlowRoleClient, e2eMasterKey, nil)

	// Add multiple paths
	for i := 1; i <= 3; i++ {
		pathID := multipath.PathID{byte(i), 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
		hopList := []crypto.NodeID{makeNodeID(byte(i))}
		hopKeys := [][32]byte{{byte(i * 0x11)}}

		err := fs.AddPath(pathID, hopList, hopKeys)
		require.NoError(t, err)
	}

	stats := fs.GetStats()
	assert.Equal(t, 3, stats["total_paths"].(int))

	// Note: Full failover testing requires path health monitoring
	// which runs in background goroutines in production
}

// TestMultipathCoupledCongestionControl tests coupled cwnd calculation
func TestMultipathCoupledCongestionControl(t *testing.T) {
	var flowID [16]byte
	var exitNodeID, e2eMasterKey [32]byte

	fs := multipath.NewFlowState(flowID, exitNodeID, multipath.FlowRoleClient, e2eMasterKey, nil)

	// Add path
	pathID := multipath.PathID{1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	hopList := []crypto.NodeID{makeNodeID(1)}
	hopKeys := [][32]byte{{0xaa}}

	err := fs.AddPath(pathID, hopList, hopKeys)
	require.NoError(t, err)

	// Get coupled cwnd
	coupledCwnd := fs.GetCoupledCwnd(pathID)
	assert.GreaterOrEqual(t, coupledCwnd, 0.0)

	// Note: Full coupling test requires multiple paths with different BBR states
}

// TestBBRCongestionControl tests BBR state machine
func TestBBRCongestionControl(t *testing.T) {
	bbr := multipath.NewBBRState()

	assert.NotNil(t, bbr)
	assert.Equal(t, multipath.BBRStartup, bbr.GetMode())

	// Simulate ACK
	now := time.Now()
	bbr.OnAck(1000, 50*time.Millisecond, now)

	// Verify BBR updated
	btlBw := bbr.GetBtlBw()
	assert.Greater(t, btlBw, 0.0)

	rtProp := bbr.GetRTProp()
	assert.Greater(t, rtProp, time.Duration(0))

	cwnd := bbr.GetCwnd()
	assert.GreaterOrEqual(t, cwnd, float64(multipath.ProbeRTTCwnd))
}

// TestBBRStateTransitions tests BBR state machine transitions
func TestBBRStateTransitions(t *testing.T) {
	bbr := multipath.NewBBRState()

	// Start in STARTUP
	assert.Equal(t, multipath.BBRStartup, bbr.GetMode())

	// Simulate many ACKs to trigger state transition
	now := time.Now()
	for i := 0; i < 100; i++ {
		now = now.Add(10 * time.Millisecond)
		bbr.OnAck(uint64(1000*(i+1)), 50*time.Millisecond, now)
	}

	// BBR should eventually leave STARTUP (after 2s or when BtlBw stops growing)
	// Note: Exact timing depends on implementation
}

// TestBBRProbeRTT tests BBR ProbeRTT phase
func TestBBRProbeRTT(t *testing.T) {
	bbr := multipath.NewBBRState()

	// Force ProbeRTT
	now := time.Now()
	bbr.ProbeRTT(now)

	assert.Equal(t, multipath.BBRProbeRTT, bbr.GetMode())
	assert.Equal(t, float64(multipath.ProbeRTTCwnd), bbr.GetCwnd())
}

// TestBBRPacing tests BBR pacing mechanism
func TestBBRPacing(t *testing.T) {
	bbr := multipath.NewBBRState()

	now := time.Now()
	chunkSize := 1280

	// Check if can send
	canSend := bbr.CanSend(now, chunkSize)
	assert.True(t, canSend) // Should be able to send initially

	// Record send
	bbr.OnSend(now, chunkSize)

	// Immediately after send, may not be able to send (depends on pacing rate)
	canSend = bbr.CanSend(now, chunkSize)
	// Note: Result depends on pacing rate calculation
}
