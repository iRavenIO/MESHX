package netsim

import (
	"testing"
	"time"
)

// TestRNG_Determinism verifies that the RNG produces identical sequences with the same seed.
func TestRNG_Determinism(t *testing.T) {
	seed := uint64(12345)

	rng1 := NewRNG(seed)
	rng2 := NewRNG(seed)

	// Generate 100 values from each RNG
	for i := 0; i < 100; i++ {
		v1 := rng1.Uint32()
		v2 := rng2.Uint32()

		if v1 != v2 {
			t.Errorf("RNGs diverged at iteration %d: %d != %d", i, v1, v2)
		}
	}
}

// TestRNG_DifferentSeeds verifies that different seeds produce different sequences.
func TestRNG_DifferentSeeds(t *testing.T) {
	rng1 := NewRNG(1)
	rng2 := NewRNG(2)

	// Generate values and check they differ
	same := 0
	for i := 0; i < 100; i++ {
		v1 := rng1.Uint32()
		v2 := rng2.Uint32()
		if v1 == v2 {
			same++
		}
	}

	// We expect very few collisions by chance
	if same > 5 {
		t.Errorf("Too many identical values (%d/100) for different seeds", same)
	}
}

// TestLink_Delay verifies that links introduce the correct delay.
func TestLink_Delay(t *testing.T) {
	rng := NewRNG(123)
	delay := 50 * time.Millisecond
	link := NewLink("test-link", delay, 0.0, 100, rng)
	link.Start()
	defer link.Stop()

	// Send a packet
	testData := []byte("test packet")
	sendTime := time.Now()
	err := link.Send(testData)
	if err != nil {
		t.Fatalf("Send failed: %v", err)
	}

	// Receive the packet
	select {
	case received := <-link.Recv():
		recvTime := time.Now()
		elapsed := recvTime.Sub(sendTime)

		// Check data integrity
		if string(received) != string(testData) {
			t.Errorf("Data corrupted: got %s, want %s", string(received), string(testData))
		}

		// Check delay (allow some tolerance for timing jitter)
		minDelay := delay - 10*time.Millisecond
		maxDelay := delay + 20*time.Millisecond

		if elapsed < minDelay || elapsed > maxDelay {
			t.Errorf("Delay out of range: got %v, want %v ± tolerance", elapsed, delay)
		}

	case <-time.After(200 * time.Millisecond):
		t.Fatal("Packet not received within timeout")
	}
}

// TestLink_QueueDrop verifies that links drop packets when queue is full.
func TestLink_QueueDrop(t *testing.T) {
	rng := NewRNG(456)
	delay := 100 * time.Millisecond
	maxQueue := 5
	link := NewLink("test-link", delay, 0.0, maxQueue, rng)
	link.Start()
	defer link.Stop()

	// Send more packets than the queue can hold
	for i := 0; i < maxQueue+10; i++ {
		link.Send([]byte("packet"))
	}

	// Wait for delivery
	time.Sleep(200 * time.Millisecond)

	// Check stats
	// sent = successfully queued packets (up to maxQueue)
	// dropped = packets rejected due to full queue
	sent, dropped := link.Stats()
	if dropped == 0 {
		t.Error("Expected some packets to be dropped, but none were")
	}

	// sent should be approximately maxQueue (may be less if some delivered already)
	// dropped should be approximately 10
	if sent > uint64(maxQueue) {
		t.Errorf("Sent count too high: got %d, max should be %d", sent, maxQueue)
	}

	if dropped < 5 {
		t.Errorf("Expected more drops: got %d", dropped)
	}

	t.Logf("Sent: %d, Dropped: %d", sent, dropped)
}

// TestNetSim_Topology verifies that NetSim correctly routes packets through a topology.
func TestNetSim_Topology(t *testing.T) {
	ns := NewNetSim(789)
	defer ns.Stop()

	// Create a chain: A -> B -> C
	err := ns.AddLink(LinkConfig{
		From:        "A",
		To:          "B",
		OneWayDelay: 10 * time.Millisecond,
		JitterPct:   0.0,
	})
	if err != nil {
		t.Fatalf("AddLink A->B failed: %v", err)
	}

	err = ns.AddLink(LinkConfig{
		From:        "B",
		To:          "C",
		OneWayDelay: 10 * time.Millisecond,
		JitterPct:   0.0,
	})
	if err != nil {
		t.Fatalf("AddLink B->C failed: %v", err)
	}

	// Send packet from A to B
	testData := []byte("hello")
	err = ns.Send("A", "B", testData)
	if err != nil {
		t.Fatalf("Send A->B failed: %v", err)
	}

	// Receive at B
	recvCh, err := ns.Recv("A", "B")
	if err != nil {
		t.Fatalf("Recv A->B failed: %v", err)
	}

	select {
	case received := <-recvCh:
		if string(received) != string(testData) {
			t.Errorf("Data mismatch: got %s, want %s", string(received), string(testData))
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("Packet not received at B")
	}

	// Forward from B to C
	err = ns.Send("B", "C", testData)
	if err != nil {
		t.Fatalf("Send B->C failed: %v", err)
	}

	recvCh, err = ns.Recv("B", "C")
	if err != nil {
		t.Fatalf("Recv B->C failed: %v", err)
	}

	select {
	case received := <-recvCh:
		if string(received) != string(testData) {
			t.Errorf("Data mismatch: got %s, want %s", string(received), string(testData))
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("Packet not received at C")
	}
}

// TestTopology_Chain verifies the chain topology helper.
func TestTopology_Chain(t *testing.T) {
	topo := NewTopology(999)
	defer topo.NetSim().Stop()

	nodes := []NodeID{"client", "relay", "exit"}
	err := topo.AddChain(nodes, 5*time.Millisecond)
	if err != nil {
		t.Fatalf("AddChain failed: %v", err)
	}

	// Test forward direction: client -> relay
	testData := []byte("test")
	err = topo.ns.Send("client", "relay", testData)
	if err != nil {
		t.Fatalf("Send client->relay failed: %v", err)
	}

	recvCh, err := topo.ns.Recv("client", "relay")
	if err != nil {
		t.Fatalf("Recv client->relay failed: %v", err)
	}

	select {
	case received := <-recvCh:
		if string(received) != string(testData) {
			t.Errorf("Data mismatch")
		}
	case <-time.After(50 * time.Millisecond):
		t.Fatal("Packet not received")
	}

	// Test reverse direction: relay -> client
	err = topo.ns.Send("relay", "client", testData)
	if err != nil {
		t.Fatalf("Send relay->client failed: %v", err)
	}

	recvCh, err = topo.ns.Recv("relay", "client")
	if err != nil {
		t.Fatalf("Recv relay->client failed: %v", err)
	}

	select {
	case received := <-recvCh:
		if string(received) != string(testData) {
			t.Errorf("Data mismatch")
		}
	case <-time.After(50 * time.Millisecond):
		t.Fatal("Packet not received")
	}
}

// TestTopology_ParallelPaths verifies the parallel paths topology helper.
func TestTopology_ParallelPaths(t *testing.T) {
	topo := NewTopology(1234)
	defer topo.NetSim().Stop()

	paths := []PathConfig{
		{
			Nodes:       []NodeID{"client", "relay1", "exit"},
			OneWayDelay: 5 * time.Millisecond,
			JitterPct:   0.0,
		},
		{
			Nodes:       []NodeID{"client", "relay2", "exit"},
			OneWayDelay: 20 * time.Millisecond,
			JitterPct:   0.0,
		},
	}

	err := topo.AddParallelPaths(paths)
	if err != nil {
		t.Fatalf("AddParallelPaths failed: %v", err)
	}

	// Test that both paths exist
	testData := []byte("test")

	// Path 1: client -> relay1
	err = topo.ns.Send("client", "relay1", testData)
	if err != nil {
		t.Errorf("Path 1 send failed: %v", err)
	}

	// Path 2: client -> relay2
	err = topo.ns.Send("client", "relay2", testData)
	if err != nil {
		t.Errorf("Path 2 send failed: %v", err)
	}

	// Verify reception on both paths
	recvCh1, _ := topo.ns.Recv("client", "relay1")
	recvCh2, _ := topo.ns.Recv("client", "relay2")

	timeout := time.After(100 * time.Millisecond)
	received1 := false
	received2 := false

	for !received1 || !received2 {
		select {
		case <-recvCh1:
			received1 = true
		case <-recvCh2:
			received2 = true
		case <-timeout:
			t.Fatal("Not all paths received packets")
		}
	}
}
