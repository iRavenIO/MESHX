package exit

import (
	"testing"
)

func TestNewRegistry(t *testing.T) {
	r := NewRegistry()

	if r == nil {
		t.Fatal("NewRegistry returned nil")
	}

	if r.Size() != 0 {
		t.Errorf("Expected empty registry, got size %d", r.Size())
	}
}

func TestAddAndGetCandidate(t *testing.T) {
	r := NewRegistry()

	nodeID := []byte("test-node-id-12345678901234567890")

	candidate := &Candidate{
		NodeID:      nodeID,
		Endpoints:   []string{"192.168.1.1:4433"},
		Country:     "DE",
		Region:      "EU",
		ASN:         "AS1234",
		LatencyMs:   50,
		Reliability: 0.95,
		Load:        0.3,
	}

	r.AddCandidate(candidate)

	if r.Size() != 1 {
		t.Errorf("Expected size 1, got %d", r.Size())
	}

	// Retrieve
	retrieved, err := r.GetCandidate(nodeID)
	if err != nil {
		t.Fatalf("GetCandidate failed: %v", err)
	}

	if retrieved.Country != "DE" {
		t.Errorf("Expected country DE, got %s", retrieved.Country)
	}

	// Score should be calculated
	if retrieved.Score <= 0 {
		t.Errorf("Expected positive score, got %f", retrieved.Score)
	}
}

func TestRemoveCandidate(t *testing.T) {
	r := NewRegistry()

	nodeID := []byte("test-node-id-12345678901234567890")
	r.AddCandidate(&Candidate{NodeID: nodeID})

	r.RemoveCandidate(nodeID)

	if r.Size() != 0 {
		t.Errorf("Expected empty registry after remove, got size %d", r.Size())
	}

	_, err := r.GetCandidate(nodeID)
	if err != ErrExitNotFound {
		t.Errorf("Expected ErrExitNotFound, got %v", err)
	}
}

func TestGetAllCandidates(t *testing.T) {
	r := NewRegistry()

	r.AddCandidate(&Candidate{NodeID: []byte("node1-12345678901234567890123456")})
	r.AddCandidate(&Candidate{NodeID: []byte("node2-12345678901234567890123456")})
	r.AddCandidate(&Candidate{NodeID: []byte("node3-12345678901234567890123456")})

	all := r.GetAllCandidates()

	if len(all) != 3 {
		t.Errorf("Expected 3 candidates, got %d", len(all))
	}
}

func TestNewSelector(t *testing.T) {
	r := NewRegistry()
	s := NewSelector(r)

	if s == nil {
		t.Fatal("NewSelector returned nil")
	}

	prefs := s.GetPreferences()
	if prefs.Mode != ModeAuto {
		t.Errorf("Expected default mode Auto, got %s", prefs.Mode)
	}
}

func TestSelectAuto(t *testing.T) {
	r := NewRegistry()

	// Add candidates with different scores
	r.AddCandidate(&Candidate{
		NodeID:      []byte("node1-12345678901234567890123456"),
		Country:     "DE",
		LatencyMs:   100,
		Reliability: 0.9,
		Load:        0.3,
	})
	r.AddCandidate(&Candidate{
		NodeID:      []byte("node2-12345678901234567890123456"),
		Country:     "NL",
		LatencyMs:   50,  // Lower latency = better
		Reliability: 0.95,
		Load:        0.2,
	})

	s := NewSelector(r)

	selected, err := s.Select()
	if err != nil {
		t.Fatalf("Select failed: %v", err)
	}

	// Should select the one with better score (lower latency, higher reliability)
	if selected.Country != "NL" {
		t.Errorf("Expected NL (better score), got %s", selected.Country)
	}
}

func TestSelectByCountry(t *testing.T) {
	r := NewRegistry()

	r.AddCandidate(&Candidate{
		NodeID:  []byte("node1-12345678901234567890123456"),
		Country: "DE",
	})
	r.AddCandidate(&Candidate{
		NodeID:  []byte("node2-12345678901234567890123456"),
		Country: "NL",
	})
	r.AddCandidate(&Candidate{
		NodeID:  []byte("node3-12345678901234567890123456"),
		Country: "DE",
	})

	s := NewSelector(r)

	err := s.SetPreferences(Preferences{
		Mode:             ModeCountry,
		PreferredCountry: "DE",
	})
	if err != nil {
		t.Fatalf("SetPreferences failed: %v", err)
	}

	selected, err := s.Select()
	if err != nil {
		t.Fatalf("Select failed: %v", err)
	}

	if selected.Country != "DE" {
		t.Errorf("Expected DE, got %s", selected.Country)
	}
}

func TestSelectWithAvoided(t *testing.T) {
	r := NewRegistry()

	r.AddCandidate(&Candidate{
		NodeID:      []byte("node1-12345678901234567890123456"),
		Country:     "DE",
		LatencyMs:   50, // Best latency but avoided
		Reliability: 0.95,
	})
	r.AddCandidate(&Candidate{
		NodeID:      []byte("node2-12345678901234567890123456"),
		Country:     "NL",
		LatencyMs:   100,
		Reliability: 0.9,
	})

	s := NewSelector(r)

	err := s.SetPreferences(Preferences{
		Mode:             ModeAuto,
		AvoidedCountries: []string{"DE"},
	})
	if err != nil {
		t.Fatalf("SetPreferences failed: %v", err)
	}

	selected, err := s.Select()
	if err != nil {
		t.Fatalf("Select failed: %v", err)
	}

	if selected.Country == "DE" {
		t.Error("Should not have selected avoided country DE")
	}
}

func TestSelectNoExits(t *testing.T) {
	r := NewRegistry()
	s := NewSelector(r)

	_, err := s.Select()
	if err != ErrNoExitsAvailable {
		t.Errorf("Expected ErrNoExitsAvailable, got %v", err)
	}
}

func TestListByCountry(t *testing.T) {
	r := NewRegistry()

	r.AddCandidate(&Candidate{NodeID: []byte("node1-12345678901234567890123456"), Country: "DE"})
	r.AddCandidate(&Candidate{NodeID: []byte("node2-12345678901234567890123456"), Country: "DE"})
	r.AddCandidate(&Candidate{NodeID: []byte("node3-12345678901234567890123456"), Country: "NL"})

	s := NewSelector(r)

	byCountry := s.ListByCountry()

	if len(byCountry["DE"]) != 2 {
		t.Errorf("Expected 2 DE exits, got %d", len(byCountry["DE"]))
	}
	if len(byCountry["NL"]) != 1 {
		t.Errorf("Expected 1 NL exit, got %d", len(byCountry["NL"]))
	}
}

func TestInvalidPreferences(t *testing.T) {
	r := NewRegistry()
	s := NewSelector(r)

	// ModeCountry without country
	err := s.SetPreferences(Preferences{Mode: ModeCountry})
	if err != ErrInvalidPreference {
		t.Errorf("Expected ErrInvalidPreference, got %v", err)
	}

	// ModeSpecific without node ID
	err = s.SetPreferences(Preferences{Mode: ModeSpecific})
	if err != ErrInvalidPreference {
		t.Errorf("Expected ErrInvalidPreference, got %v", err)
	}
}
