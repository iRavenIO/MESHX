package node

import (
	"fmt"
)

// ProfileID uniquely identifies a pre-shipped behavior profile
// Profiles define realistic traffic patterns for testing
type ProfileID string

// Pre-shipped behavior profiles (Phase 7)
// These profiles generate realistic traffic within bounded limits
const (
	// Web browsing profiles
	ProfileWebObjectHTTPS ProfileID = "PROFILE_WEB_OBJECT_HTTPS" // Fetch single HTTPS object
	ProfileWebPageLoad    ProfileID = "PROFILE_WEB_PAGE_LOAD"    // Multi-object page load

	// Streaming profiles
	ProfileVideoStream ProfileID = "PROFILE_VIDEO_STREAM" // Simulated video streaming
	ProfileAudioStream ProfileID = "PROFILE_AUDIO_STREAM" // Simulated audio streaming

	// Messaging profiles
	ProfileTextMessaging ProfileID = "PROFILE_TEXT_MESSAGING" // Small message bursts
	ProfileVoIP          ProfileID = "PROFILE_VOIP"           // Low-latency voice

	// File transfer profiles
	ProfileFileDownload ProfileID = "PROFILE_FILE_DOWNLOAD" // Large object download
	ProfileFileUpload   ProfileID = "PROFILE_FILE_UPLOAD"   // Large object upload

	// Mixed profiles
	ProfileMixedBrowsing ProfileID = "PROFILE_MIXED_BROWSING" // Realistic browsing pattern
)

// TrafficPattern defines the expected traffic characteristics
type TrafficPattern struct {
	// Size characteristics
	MinObjectSizeBytes int
	MaxObjectSizeBytes int
	AvgObjectSizeBytes int

	// Timing characteristics
	MinInterRequestDelayMs int
	MaxInterRequestDelayMs int
	AvgInterRequestDelayMs int

	// Concurrency
	MaxConcurrentRequests int

	// Duration
	TotalDurationSeconds int
}

// ProfileDescriptor describes a pre-shipped behavior profile
type ProfileDescriptor struct {
	ID          ProfileID
	Name        string
	Description string
	Pattern     TrafficPattern
	Parameters  []TestParameter
}

// ProfileCatalog is the registry of all pre-shipped profiles
type ProfileCatalog struct {
	profiles map[ProfileID]*ProfileDescriptor
}

// NewProfileCatalog creates the canonical profile catalog
func NewProfileCatalog() *ProfileCatalog {
	pc := &ProfileCatalog{
		profiles: make(map[ProfileID]*ProfileDescriptor),
	}

	// Register all pre-shipped profiles
	pc.registerWebProfiles()
	pc.registerStreamingProfiles()
	pc.registerMessagingProfiles()
	pc.registerFileTransferProfiles()
	pc.registerMixedProfiles()

	return pc
}

// GetProfile retrieves a profile descriptor by ID
func (pc *ProfileCatalog) GetProfile(id ProfileID) (*ProfileDescriptor, error) {
	profile, exists := pc.profiles[id]
	if !exists {
		return nil, fmt.Errorf("profile not found: %s", id)
	}
	return profile, nil
}

// ListProfiles returns all available profile IDs
func (pc *ProfileCatalog) ListProfiles() []ProfileID {
	ids := make([]ProfileID, 0, len(pc.profiles))
	for id := range pc.profiles {
		ids = append(ids, id)
	}
	return ids
}

// ValidateParameters checks if provided parameters are within bounds
func (pc *ProfileCatalog) ValidateParameters(profileID ProfileID, params map[string]interface{}) error {
	profile, err := pc.GetProfile(profileID)
	if err != nil {
		return err
	}

	for _, paramDef := range profile.Parameters {
		value, provided := params[paramDef.Name]
		if !provided {
			continue // Use default
		}

		// Type check
		if paramDef.Type == "int" {
			intVal, ok := value.(int)
			if !ok {
				return fmt.Errorf("parameter %s must be int", paramDef.Name)
			}
			// Range check
			if paramDef.MinValue != nil && intVal < paramDef.MinValue.(int) {
				return fmt.Errorf("parameter %s below minimum %d", paramDef.Name, paramDef.MinValue)
			}
			if paramDef.MaxValue != nil && intVal > paramDef.MaxValue.(int) {
				return fmt.Errorf("parameter %s exceeds maximum %d", paramDef.Name, paramDef.MaxValue)
			}
		}
	}

	return nil
}

// registerWebProfiles adds web browsing profiles
func (pc *ProfileCatalog) registerWebProfiles() {
	// PROFILE_WEB_OBJECT_HTTPS: Single HTTPS object fetch
	pc.profiles[ProfileWebObjectHTTPS] = &ProfileDescriptor{
		ID:          ProfileWebObjectHTTPS,
		Name:        "Web Object HTTPS",
		Description: "Fetch a single HTTPS object (simulates image/script load)",
		Pattern: TrafficPattern{
			MinObjectSizeBytes:     1024,       // 1 KB
			MaxObjectSizeBytes:     512 * 1024, // 512 KB
			AvgObjectSizeBytes:     50 * 1024,  // 50 KB
			MinInterRequestDelayMs: 0,
			MaxInterRequestDelayMs: 0,
			AvgInterRequestDelayMs: 0,
			MaxConcurrentRequests:  1,
			TotalDurationSeconds:   10,
		},
		Parameters: []TestParameter{
			{
				Name:         "object_size_kb",
				Type:         "int",
				DefaultValue: 50,
				MinValue:     1,
				MaxValue:     512,
			},
			{
				Name:         "destination",
				Type:         "string",
				DefaultValue: "probe.operator.example",
				AllowedValues: []interface{}{"probe.operator.example"}, // Operator-owned only
			},
		},
	}

	// PROFILE_WEB_PAGE_LOAD: Multi-object page load
	pc.profiles[ProfileWebPageLoad] = &ProfileDescriptor{
		ID:          ProfileWebPageLoad,
		Name:        "Web Page Load",
		Description: "Load multiple objects simulating a web page (HTML + resources)",
		Pattern: TrafficPattern{
			MinObjectSizeBytes:     1024,       // 1 KB
			MaxObjectSizeBytes:     512 * 1024, // 512 KB
			AvgObjectSizeBytes:     30 * 1024,  // 30 KB average
			MinInterRequestDelayMs: 50,
			MaxInterRequestDelayMs: 500,
			AvgInterRequestDelayMs: 200,
			MaxConcurrentRequests:  6, // Typical browser concurrency
			TotalDurationSeconds:   30,
		},
		Parameters: []TestParameter{
			{
				Name:         "num_objects",
				Type:         "int",
				DefaultValue: 15,
				MinValue:     5,
				MaxValue:     30,
			},
			{
				Name:         "concurrency",
				Type:         "int",
				DefaultValue: 6,
				MinValue:     1,
				MaxValue:     6,
			},
		},
	}
}

// registerStreamingProfiles adds streaming profiles
func (pc *ProfileCatalog) registerStreamingProfiles() {
	// PROFILE_VIDEO_STREAM: Simulated video streaming
	pc.profiles[ProfileVideoStream] = &ProfileDescriptor{
		ID:          ProfileVideoStream,
		Name:        "Video Stream",
		Description: "Simulated video streaming (constant bitrate chunks)",
		Pattern: TrafficPattern{
			MinObjectSizeBytes:     64 * 1024,  // 64 KB chunks
			MaxObjectSizeBytes:     256 * 1024, // 256 KB chunks
			AvgObjectSizeBytes:     128 * 1024, // 128 KB average
			MinInterRequestDelayMs: 500,
			MaxInterRequestDelayMs: 2000,
			AvgInterRequestDelayMs: 1000, // ~1 chunk per second
			MaxConcurrentRequests:  1,
			TotalDurationSeconds:   60,
		},
		Parameters: []TestParameter{
			{
				Name:         "bitrate_kbps",
				Type:         "int",
				DefaultValue: 500,
				MinValue:     100,
				MaxValue:     1000,
			},
			{
				Name:         "duration_sec",
				Type:         "int",
				DefaultValue: 60,
				MinValue:     10,
				MaxValue:     120,
			},
		},
	}

	// PROFILE_AUDIO_STREAM: Simulated audio streaming
	pc.profiles[ProfileAudioStream] = &ProfileDescriptor{
		ID:          ProfileAudioStream,
		Name:        "Audio Stream",
		Description: "Simulated audio streaming (lower bitrate, constant)",
		Pattern: TrafficPattern{
			MinObjectSizeBytes:     8 * 1024,  // 8 KB chunks
			MaxObjectSizeBytes:     32 * 1024, // 32 KB chunks
			AvgObjectSizeBytes:     16 * 1024, // 16 KB average
			MinInterRequestDelayMs: 500,
			MaxInterRequestDelayMs: 2000,
			AvgInterRequestDelayMs: 1000,
			MaxConcurrentRequests:  1,
			TotalDurationSeconds:   120,
		},
		Parameters: []TestParameter{
			{
				Name:         "bitrate_kbps",
				Type:         "int",
				DefaultValue: 128,
				MinValue:     64,
				MaxValue:     256,
			},
		},
	}
}

// registerMessagingProfiles adds messaging profiles
func (pc *ProfileCatalog) registerMessagingProfiles() {
	// PROFILE_TEXT_MESSAGING: Small message bursts
	pc.profiles[ProfileTextMessaging] = &ProfileDescriptor{
		ID:          ProfileTextMessaging,
		Name:        "Text Messaging",
		Description: "Small message bursts (simulates chat/messaging apps)",
		Pattern: TrafficPattern{
			MinObjectSizeBytes:     100,   // 100 bytes
			MaxObjectSizeBytes:     10240, // 10 KB
			AvgObjectSizeBytes:     1024,  // 1 KB average
			MinInterRequestDelayMs: 1000,
			MaxInterRequestDelayMs: 30000,
			AvgInterRequestDelayMs: 10000, // ~10 second intervals
			MaxConcurrentRequests:  1,
			TotalDurationSeconds:   60,
		},
		Parameters: []TestParameter{
			{
				Name:         "message_size_bytes",
				Type:         "int",
				DefaultValue: 1024,
				MinValue:     100,
				MaxValue:     10240,
			},
			{
				Name:         "num_messages",
				Type:         "int",
				DefaultValue: 10,
				MinValue:     5,
				MaxValue:     20,
			},
		},
	}

	// PROFILE_VOIP: Low-latency voice
	pc.profiles[ProfileVoIP] = &ProfileDescriptor{
		ID:          ProfileVoIP,
		Name:        "VoIP",
		Description: "Low-latency voice packets (constant small payloads)",
		Pattern: TrafficPattern{
			MinObjectSizeBytes:     160,  // 160 bytes (20ms of G.711)
			MaxObjectSizeBytes:     320,  // 320 bytes
			AvgObjectSizeBytes:     200,  // 200 bytes average
			MinInterRequestDelayMs: 20,   // 20ms packets
			MaxInterRequestDelayMs: 20,   // Constant rate
			AvgInterRequestDelayMs: 20,   // 50 packets/sec
			MaxConcurrentRequests:  1,
			TotalDurationSeconds:   60,
		},
		Parameters: []TestParameter{
			{
				Name:         "codec",
				Type:         "string",
				DefaultValue: "G.711",
				AllowedValues: []interface{}{"G.711", "Opus"},
			},
		},
	}
}

// registerFileTransferProfiles adds file transfer profiles
func (pc *ProfileCatalog) registerFileTransferProfiles() {
	// PROFILE_FILE_DOWNLOAD: Large object download
	pc.profiles[ProfileFileDownload] = &ProfileDescriptor{
		ID:          ProfileFileDownload,
		Name:        "File Download",
		Description: "Large file download (sustained throughput)",
		Pattern: TrafficPattern{
			MinObjectSizeBytes:     1024 * 1024, // 1 MB
			MaxObjectSizeBytes:     10 * 1024 * 1024, // 10 MB
			AvgObjectSizeBytes:     5 * 1024 * 1024,  // 5 MB average
			MinInterRequestDelayMs: 0,
			MaxInterRequestDelayMs: 0,
			AvgInterRequestDelayMs: 0,
			MaxConcurrentRequests:  1,
			TotalDurationSeconds:   120,
		},
		Parameters: []TestParameter{
			{
				Name:         "file_size_mb",
				Type:         "int",
				DefaultValue: 5,
				MinValue:     1,
				MaxValue:     10,
			},
		},
	}

	// PROFILE_FILE_UPLOAD: Large object upload
	pc.profiles[ProfileFileUpload] = &ProfileDescriptor{
		ID:          ProfileFileUpload,
		Name:        "File Upload",
		Description: "Large file upload (sustained throughput, upstream)",
		Pattern: TrafficPattern{
			MinObjectSizeBytes:     1024 * 1024,      // 1 MB
			MaxObjectSizeBytes:     5 * 1024 * 1024,  // 5 MB
			AvgObjectSizeBytes:     2 * 1024 * 1024,  // 2 MB average
			MinInterRequestDelayMs: 0,
			MaxInterRequestDelayMs: 0,
			AvgInterRequestDelayMs: 0,
			MaxConcurrentRequests:  1,
			TotalDurationSeconds:   120,
		},
		Parameters: []TestParameter{
			{
				Name:         "file_size_mb",
				Type:         "int",
				DefaultValue: 2,
				MinValue:     1,
				MaxValue:     5,
			},
		},
	}
}

// registerMixedProfiles adds mixed traffic profiles
func (pc *ProfileCatalog) registerMixedProfiles() {
	// PROFILE_MIXED_BROWSING: Realistic browsing pattern
	pc.profiles[ProfileMixedBrowsing] = &ProfileDescriptor{
		ID:          ProfileMixedBrowsing,
		Name:        "Mixed Browsing",
		Description: "Realistic web browsing (page loads + idle periods)",
		Pattern: TrafficPattern{
			MinObjectSizeBytes:     1024,       // 1 KB
			MaxObjectSizeBytes:     512 * 1024, // 512 KB
			AvgObjectSizeBytes:     40 * 1024,  // 40 KB average
			MinInterRequestDelayMs: 50,
			MaxInterRequestDelayMs: 10000, // Idle periods
			AvgInterRequestDelayMs: 2000,  // ~2 second average
			MaxConcurrentRequests:  6,
			TotalDurationSeconds:   300, // 5 minutes
		},
		Parameters: []TestParameter{
			{
				Name:         "num_page_loads",
				Type:         "int",
				DefaultValue: 5,
				MinValue:     2,
				MaxValue:     10,
			},
			{
				Name:         "avg_idle_time_sec",
				Type:         "int",
				DefaultValue: 10,
				MinValue:     5,
				MaxValue:     30,
			},
		},
	}
}

// ProfileExecution context for profile execution
type ProfileExecution struct {
	ProfileID   ProfileID
	Parameters  map[string]interface{}
	TotalBytesSent uint64
	TotalBytesRecv uint64
	RequestsCompleted int
	StartTime   int64 // Unix timestamp
}
