package transport

import (
	"testing"
	"time"

	"github.com/iRavenIO/MESHX/tools/transport_bench/netsim"
)

// TestEndpoint_SendRecv verifies basic send/receive through NetSim.
func TestEndpoint_SendRecv(t *testing.T) {
	// Create NetSim
	ns := netsim.NewNetSim(123)
	defer ns.Stop()

	// Add link: client -> exit
	err := ns.AddLink(netsim.LinkConfig{
		From:        "client",
		To:          "exit",
		OneWayDelay: 10 * time.Millisecond,
		JitterPct:   0.0,
	})
	if err != nil {
		t.Fatalf("AddLink failed: %v", err)
	}

	// Create endpoints
	clientEP := NewEndpoint("client", ns)
	exitEP := NewEndpoint("exit", ns)

	// Start endpoints
	err = clientEP.Start([]string{})
	if err != nil {
		t.Fatalf("Start client failed: %v", err)
	}

	err = exitEP.Start([]string{"client"})
	if err != nil {
		t.Fatalf("Start exit failed: %v", err)
	}

	defer clientEP.Stop()
	defer exitEP.Stop()

	// Send message
	testData := []byte("test message")
	err = clientEP.Send("exit", testData, KindData)
	if err != nil {
		t.Fatalf("Send failed: %v", err)
	}

	// Receive message
	select {
	case envelope := <-exitEP.Recv():
		if string(envelope.Payload) != string(testData) {
			t.Errorf("Data mismatch: got %s, want %s", string(envelope.Payload), string(testData))
		}
		if envelope.FromNode != "client" {
			t.Errorf("FromNode mismatch: got %s, want client", envelope.FromNode)
		}
	case <-time.After(100 * time.Millisecond):
		t.Fatal("Receive timeout")
	}

	// Check stats
	clientStats := clientEP.GetStats()
	if clientStats.SentPkts != 1 {
		t.Errorf("Expected 1 sent packet, got %d", clientStats.SentPkts)
	}

	exitStats := exitEP.GetStats()
	if exitStats.ReceivedPkts != 1 {
		t.Errorf("Expected 1 received packet, got %d", exitStats.ReceivedPkts)
	}

	t.Logf("Endpoint send/recv successful: sent=%d, received=%d",
		clientStats.SentPkts, exitStats.ReceivedPkts)
}

// TestEndpoint_MultipleMessages verifies multiple message transmission.
func TestEndpoint_MultipleMessages(t *testing.T) {
	// Create NetSim
	ns := netsim.NewNetSim(456)
	defer ns.Stop()

	// Add link: client -> exit
	err := ns.AddLink(netsim.LinkConfig{
		From:        "client",
		To:          "exit",
		OneWayDelay: 5 * time.Millisecond,
		JitterPct:   0.0,
	})
	if err != nil {
		t.Fatalf("AddLink failed: %v", err)
	}

	// Create endpoints
	clientEP := NewEndpoint("client", ns)
	exitEP := NewEndpoint("exit", ns)

	err = clientEP.Start([]string{})
	if err != nil {
		t.Fatalf("Start client failed: %v", err)
	}

	err = exitEP.Start([]string{"client"})
	if err != nil {
		t.Fatalf("Start exit failed: %v", err)
	}

	defer clientEP.Stop()
	defer exitEP.Stop()

	// Send multiple messages
	numMessages := 10
	for i := 0; i < numMessages; i++ {
		err = clientEP.Send("exit", []byte("test"), KindData)
		if err != nil {
			t.Fatalf("Send %d failed: %v", i, err)
		}
	}

	// Receive all messages
	received := 0
	timeout := time.After(200 * time.Millisecond)

	for received < numMessages {
		select {
		case <-exitEP.Recv():
			received++
		case <-timeout:
			t.Fatalf("Timeout: received %d/%d messages", received, numMessages)
		}
	}

	if received != numMessages {
		t.Errorf("Expected %d messages, got %d", numMessages, received)
	}

	t.Logf("Multiple messages successful: %d/%d delivered", received, numMessages)
}

// TestEndpoint_WithLoss verifies endpoint behavior with packet loss.
func TestEndpoint_WithLoss(t *testing.T) {
	// Create NetSim
	ns := netsim.NewNetSim(789)
	defer ns.Stop()

	// Add link with 10% loss
	lossModel := netsim.NewRandomLoss(0.10)
	err := ns.AddLink(netsim.LinkConfig{
		From:        "client",
		To:          "exit",
		OneWayDelay: 5 * time.Millisecond,
		JitterPct:   0.0,
		LossModel:   lossModel,
	})
	if err != nil {
		t.Fatalf("AddLink failed: %v", err)
	}

	// Create endpoints
	clientEP := NewEndpoint("client", ns)
	exitEP := NewEndpoint("exit", ns)

	err = clientEP.Start([]string{})
	if err != nil {
		t.Fatalf("Start client failed: %v", err)
	}

	err = exitEP.Start([]string{"client"})
	if err != nil {
		t.Fatalf("Start exit failed: %v", err)
	}

	defer clientEP.Stop()
	defer exitEP.Stop()

	// Send many messages
	numMessages := 100
	for i := 0; i < numMessages; i++ {
		clientEP.Send("exit", []byte("test"), KindData)
	}

	// Receive with timeout
	received := 0
	timeout := time.After(200 * time.Millisecond)

receiveLoop:
	for {
		select {
		case <-exitEP.Recv():
			received++
		case <-timeout:
			break receiveLoop
		}
	}

	// Should have losses
	if received >= numMessages {
		t.Error("Expected some packet loss, but all packets delivered")
	}

	lossRate := float64(numMessages-received) / float64(numMessages)
	expectedLoss := 0.10
	tolerance := expectedLoss * 0.50 // Allow 50% variance

	if lossRate < expectedLoss-tolerance || lossRate > expectedLoss+tolerance {
		t.Errorf("Loss rate %.2f%% not within tolerance of expected %.2f%%",
			lossRate*100, expectedLoss*100)
	}

	t.Logf("Endpoint with loss: %d/%d delivered (%.2f%% loss)",
		received, numMessages, lossRate*100)
}

// TestEndpoint_Determinism verifies deterministic behavior with same seed.
func TestEndpoint_Determinism(t *testing.T) {
	seed := uint64(999)

	runTest := func() int {
		// Create NetSim
		ns := netsim.NewNetSim(seed)
		defer ns.Stop()

		// Add link with loss
		lossModel := netsim.NewRandomLoss(0.05)
		ns.AddLink(netsim.LinkConfig{
			From:        "client",
			To:          "exit",
			OneWayDelay: 5 * time.Millisecond,
			LossModel:   lossModel,
		})

		// Create endpoints
		clientEP := NewEndpoint("client", ns)
		exitEP := NewEndpoint("exit", ns)

		clientEP.Start([]string{})
		exitEP.Start([]string{"client"})

		defer clientEP.Stop()
		defer exitEP.Stop()

		// Send messages
		numMessages := 100
		for i := 0; i < numMessages; i++ {
			clientEP.Send("exit", []byte("test"), KindData)
		}

		// Count received
		received := 0
		timeout := time.After(200 * time.Millisecond)

	recvLoop:
		for {
			select {
			case <-exitEP.Recv():
				received++
			case <-timeout:
				break recvLoop
			}
		}

		return received
	}

	// Run twice with same seed
	received1 := runTest()
	received2 := runTest()

	if received1 != received2 {
		t.Errorf("Determinism violated: run1=%d, run2=%d", received1, received2)
	}

	t.Logf("Endpoint determinism verified: %d/%d delivered (consistent)", received1, 100)
}
