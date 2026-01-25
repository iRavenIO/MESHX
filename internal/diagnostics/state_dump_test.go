package diagnostics

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/iRavenIO/MESHX/internal/crypto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mockStateProvider for testing
type mockStateProvider struct {
	state interface{}
	err   error
}

func (msp *mockStateProvider) DumpState(ctx context.Context) (interface{}, error) {
	if msp.err != nil {
		return nil, msp.err
	}
	return msp.state, nil
}

func TestStateDumper_RegisterProvider(t *testing.T) {
	nodeID := crypto.NodeID{1, 2, 3}
	dumper := NewStateDumper(nodeID)

	provider := &mockStateProvider{
		state: map[string]interface{}{"key": "value"},
	}

	dumper.RegisterProvider("test_component", provider)

	assert.Len(t, dumper.providers, 1)
}

func TestStateDumper_DumpComponent(t *testing.T) {
	nodeID := crypto.NodeID{1, 2, 3}
	dumper := NewStateDumper(nodeID)

	expectedState := map[string]interface{}{
		"status": "healthy",
		"count":  42,
	}

	provider := &mockStateProvider{state: expectedState}
	dumper.RegisterProvider("test_component", provider)

	state, err := dumper.DumpComponent(context.Background(), "test_component")
	require.NoError(t, err)

	stateMap, ok := state.(map[string]interface{})
	require.True(t, ok)
	assert.Equal(t, "healthy", stateMap["status"])
	assert.Equal(t, 42, stateMap["count"])
}

func TestStateDumper_DumpComponent_NotFound(t *testing.T) {
	nodeID := crypto.NodeID{1, 2, 3}
	dumper := NewStateDumper(nodeID)

	_, err := dumper.DumpComponent(context.Background(), "nonexistent")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "no provider")
}

func TestStateDumper_DumpAll(t *testing.T) {
	nodeID := crypto.NodeID{1, 2, 3}
	dumper := NewStateDumper(nodeID)

	// Register multiple providers
	dumper.RegisterProvider("comp1", &mockStateProvider{
		state: map[string]interface{}{"value": 1},
	})
	dumper.RegisterProvider("comp2", &mockStateProvider{
		state: map[string]interface{}{"value": 2},
	})

	dump, err := dumper.DumpAll(context.Background())
	require.NoError(t, err)

	assert.Equal(t, nodeID, dump.NodeID)
	assert.Len(t, dump.Components, 2)

	comp1 := dump.Components["comp1"].(map[string]interface{})
	assert.Equal(t, 1, comp1["value"])

	comp2 := dump.Components["comp2"].(map[string]interface{})
	assert.Equal(t, 2, comp2["value"])
}

func TestStateDumper_DumpJSON(t *testing.T) {
	nodeID := crypto.NodeID{1, 2, 3}
	dumper := NewStateDumper(nodeID)

	dumper.RegisterProvider("test", &mockStateProvider{
		state: map[string]interface{}{"key": "value"},
	})

	jsonStr, err := dumper.DumpJSON(context.Background(), false)
	require.NoError(t, err)

	// Should be valid JSON
	var result map[string]interface{}
	err = json.Unmarshal([]byte(jsonStr), &result)
	require.NoError(t, err)

	// Check structure
	components, ok := result["Components"].(map[string]interface{})
	require.True(t, ok)
	assert.Contains(t, components, "test")
}

func TestStateDumper_DumpJSON_Pretty(t *testing.T) {
	nodeID := crypto.NodeID{1, 2, 3}
	dumper := NewStateDumper(nodeID)

	dumper.RegisterProvider("test", &mockStateProvider{
		state: map[string]interface{}{"key": "value"},
	})

	jsonStr, err := dumper.DumpJSON(context.Background(), true)
	require.NoError(t, err)

	// Pretty-printed JSON should have newlines and indentation
	assert.Contains(t, jsonStr, "\n")
	assert.Contains(t, jsonStr, "  ")
}

func TestStateDumper_DumpText(t *testing.T) {
	nodeID := crypto.NodeID{1, 2, 3}
	dumper := NewStateDumper(nodeID)

	dumper.RegisterProvider("test_component", &mockStateProvider{
		state: map[string]interface{}{
			"status": "healthy",
			"count":  42,
		},
	})

	text, err := dumper.DumpText(context.Background())
	require.NoError(t, err)

	// Should contain header
	assert.Contains(t, text, "=== NODE STATE DUMP ===")

	// Should contain node ID
	assert.Contains(t, text, nodeID.String()[:16])

	// Should contain component name
	assert.Contains(t, text, "--- test_component ---")

	// Should contain state data
	assert.Contains(t, text, "healthy")
	assert.Contains(t, text, "42")
}

func TestStateDumper_ProviderError(t *testing.T) {
	nodeID := crypto.NodeID{1, 2, 3}
	dumper := NewStateDumper(nodeID)

	// Provider that returns error
	dumper.RegisterProvider("failing_component", &mockStateProvider{
		err: assert.AnError,
	})

	dump, err := dumper.DumpAll(context.Background())
	require.NoError(t, err) // DumpAll doesn't fail, but records error in component

	compState := dump.Components["failing_component"].(map[string]interface{})
	assert.Contains(t, compState["error"], "assert.AnError")
}

func TestSimpleProvider(t *testing.T) {
	called := false
	provider := NewSimpleProvider(func(ctx context.Context) (interface{}, error) {
		called = true
		return map[string]interface{}{"test": "data"}, nil
	})

	state, err := provider.DumpState(context.Background())
	require.NoError(t, err)
	assert.True(t, called)

	stateMap := state.(map[string]interface{})
	assert.Equal(t, "data", stateMap["test"])
}

func TestStateDumper_MultipleProviders(t *testing.T) {
	nodeID := crypto.NodeID{1, 2, 3}
	dumper := NewStateDumper(nodeID)

	// Register providers for different components
	dumper.RegisterProvider("degradation", &mockStateProvider{
		state: DegradationState{
			CurrentLayer: 1,
			Reason:       "high_rtt",
		},
	})

	dumper.RegisterProvider("paths", &mockStateProvider{
		state: PathState{
			ActivePaths: []PathInfo{
				{PathID: "path-1", Role: "primary"},
				{PathID: "path-2", Role: "secondary"},
			},
			TotalProbed: 10,
		},
	})

	dumper.RegisterProvider("flows", &mockStateProvider{
		state: FlowState{
			ActiveFlows:  5,
			BlockedFlows: 0,
		},
	})

	text, err := dumper.DumpText(context.Background())
	require.NoError(t, err)

	// Should contain all components
	assert.Contains(t, text, "--- degradation ---")
	assert.Contains(t, text, "--- paths ---")
	assert.Contains(t, text, "--- flows ---")

	// Should contain data from each component
	assert.Contains(t, text, "high_rtt")
	assert.Contains(t, text, "path-1")
	assert.Contains(t, text, "path-2")
}

func TestEventType_String(t *testing.T) {
	assert.Equal(t, "DEGRADATION", EventTypeDegradation.String())
	assert.Equal(t, "PATH_CHANGE", EventTypePathChange.String())
	assert.Equal(t, "FLOW_SETUP", EventTypeFlowSetup.String())
	assert.Equal(t, "CONTROL_PLANE", EventTypeControlPlane.String())
	assert.Equal(t, "MEMBERSHIP", EventTypeMembership.String())
	assert.Equal(t, "INVARIANT_VIOLATION", EventTypeInvariantViolation.String())
	assert.Equal(t, "RECOVERY", EventTypeRecovery.String())

	// Unknown type
	unknown := EventType(999)
	assert.Contains(t, unknown.String(), "UNKNOWN")
}

func TestStateDump_Integration(t *testing.T) {
	// Integration test simulating real usage
	nodeID := crypto.NodeID{1, 2, 3, 4, 5}
	dumper := NewStateDumper(nodeID)

	// Simulate degradation component
	dumper.RegisterProvider("degradation", NewSimpleProvider(func(ctx context.Context) (interface{}, error) {
		return &DegradationState{
			CurrentLayer: 1,
			Reason:       "Primary path RTT >200ms",
			Metrics: DegradationMetrics{
				AvgRTT:    250 * 1000000, // 250ms in nanoseconds
				LossRate:  0.02,
				PathCount: 2,
			},
		}, nil
	}))

	// Simulate paths component
	dumper.RegisterProvider("paths", NewSimpleProvider(func(ctx context.Context) (interface{}, error) {
		return &PathState{
			ActivePaths: []PathInfo{
				{
					PathID:   "path-abc123",
					ExitNode: "exit-xyz",
					Hops:     []string{"relay-1", "relay-2"},
					RTT:      180 * 1000000, // 180ms
					Loss:     0.003,
					Score:    0.92,
					Role:     "primary",
					State:    "healthy",
				},
			},
			TotalProbed: 5,
		}, nil
	}))

	// Dump as text
	text, err := dumper.DumpText(context.Background())
	require.NoError(t, err)

	assert.Contains(t, text, "NODE STATE DUMP")
	// JSON encoding escapes > as \u003e
	assert.True(t, strings.Contains(text, "Primary path RTT >200ms") || strings.Contains(text, "Primary path RTT \\u003e200ms"))
	assert.Contains(t, text, "path-abc123")

	// Dump as JSON
	jsonStr, err := dumper.DumpJSON(context.Background(), true)
	require.NoError(t, err)

	assert.True(t, json.Valid([]byte(jsonStr)))
}

func TestStateDumper_Concurrent(t *testing.T) {
	nodeID := crypto.NodeID{1, 2, 3}
	dumper := NewStateDumper(nodeID)

	// Register provider
	dumper.RegisterProvider("test", &mockStateProvider{
		state: map[string]interface{}{"value": 1},
	})

	// Concurrent dumps
	done := make(chan bool)
	for i := 0; i < 10; i++ {
		go func() {
			_, err := dumper.DumpAll(context.Background())
			assert.NoError(t, err)
			done <- true
		}()
	}

	// Wait for all
	for i := 0; i < 10; i++ {
		<-done
	}
}
