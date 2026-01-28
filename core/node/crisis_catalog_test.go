package node

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTestCatalog_ExitProbeTests validates exit probe test descriptors
func TestTestCatalog_ExitProbeTests(t *testing.T) {
	catalog := NewTestCatalog()

	// Test HTTP probe descriptor
	httpProbe, err := catalog.GetTest(TestExitProbeHTTP)
	require.NoError(t, err)
	assert.Equal(t, "HTTP Exit Probe", httpProbe.Name)
	assert.Equal(t, 30, httpProbe.Bounds.MaxDurationSeconds)
	assert.Equal(t, 100, httpProbe.Bounds.MaxBandwidthKBps)
	assert.Equal(t, 3, httpProbe.Bounds.MaxAttempts)
	assert.Contains(t, httpProbe.Bounds.AllowedDestinations, "probe.operator.example")
	assert.Equal(t, NodeRoleClient, httpProbe.RequiresRole)

	// Test HTTPS probe descriptor
	httpsProbe, err := catalog.GetTest(TestExitProbeHTTPS)
	require.NoError(t, err)
	assert.Equal(t, "HTTPS Exit Probe", httpsProbe.Name)
	assert.Len(t, httpsProbe.Parameters, 2) // timeout_ms, verify_cert
}

// TestTestCatalog_CensorshipDetectionTests validates censorship detection tests
func TestTestCatalog_CensorshipDetectionTests(t *testing.T) {
	catalog := NewTestCatalog()

	// Test curtain detection
	curtainTest, err := catalog.GetTest(TestCurtainDetect)
	require.NoError(t, err)
	assert.Equal(t, "Curtain Detection", curtainTest.Name)
	assert.Equal(t, 60, curtainTest.Bounds.MaxDurationSeconds)
	assert.Equal(t, 200, curtainTest.Bounds.MaxBandwidthKBps)
	assert.Equal(t, 5, curtainTest.Bounds.MaxAttempts)

	// Test SNI RST detection
	rstTest, err := catalog.GetTest(TestSNIRSTDetect)
	require.NoError(t, err)
	assert.Equal(t, "SNI RST Detection", rstTest.Name)
	assert.Equal(t, 10, rstTest.Bounds.MaxAttempts)
}

// TestTestCatalog_NetworkHealthTests validates network health tests
func TestTestCatalog_NetworkHealthTests(t *testing.T) {
	catalog := NewTestCatalog()

	// Test path health
	pathHealthTest, err := catalog.GetTest(TestPathHealth)
	require.NoError(t, err)
	assert.Equal(t, "Path Health", pathHealthTest.Name)
	assert.Equal(t, 30, pathHealthTest.Bounds.MaxDurationSeconds)
	assert.Equal(t, 50, pathHealthTest.Bounds.MaxBandwidthKBps)

	// Test mode stability
	modeTest, err := catalog.GetTest(TestModeStability)
	require.NoError(t, err)
	assert.Equal(t, "Mode Stability", modeTest.Name)
	assert.Equal(t, 120, modeTest.Bounds.MaxDurationSeconds)

	// Test throughput ramp
	rampTest, err := catalog.GetTest(TestThroughputRamp)
	require.NoError(t, err)
	assert.Equal(t, "Throughput Ramp", rampTest.Name)

	// Test DTN delivery
	dtnTest, err := catalog.GetTest(TestDTNDelivery)
	require.NoError(t, err)
	assert.Equal(t, "DTN Delivery", dtnTest.Name)
	assert.Equal(t, 300, dtnTest.Bounds.MaxDurationSeconds) // 5 minutes

	// Test region preference
	regionTest, err := catalog.GetTest(TestRegionPreference)
	require.NoError(t, err)
	assert.Equal(t, "Region Preference", regionTest.Name)
}

// TestTestCatalog_MultipathTests validates multipath tests
func TestTestCatalog_MultipathTests(t *testing.T) {
	catalog := NewTestCatalog()

	// Test multipath balance
	balanceTest, err := catalog.GetTest(TestMultipathBalance)
	require.NoError(t, err)
	assert.Equal(t, "Multipath Balance", balanceTest.Name)
	assert.Equal(t, 120, balanceTest.Bounds.MaxDurationSeconds)
	assert.Equal(t, 4, balanceTest.Bounds.MaxConcurrency)

	// Test path failover
	failoverTest, err := catalog.GetTest(TestPathFailover)
	require.NoError(t, err)
	assert.Equal(t, "Path Failover", failoverTest.Name)
	assert.Equal(t, 60, failoverTest.Bounds.MaxDurationSeconds)
}

// TestTestCatalog_ListTests validates test listing
func TestTestCatalog_ListTests(t *testing.T) {
	catalog := NewTestCatalog()
	tests := catalog.ListTests()

	// Should have all 11 pre-shipped tests
	assert.Len(t, tests, 11)

	// Should contain all expected test IDs
	expectedTests := []TestID{
		TestExitProbeHTTP,
		TestExitProbeHTTPS,
		TestCurtainDetect,
		TestSNIRSTDetect,
		TestPathHealth,
		TestModeStability,
		TestThroughputRamp,
		TestDTNDelivery,
		TestRegionPreference,
		TestMultipathBalance,
		TestPathFailover,
	}

	for _, expectedID := range expectedTests {
		assert.Contains(t, tests, expectedID)
	}
}

// TestTestCatalog_GetTestNotFound validates error on unknown test
func TestTestCatalog_GetTestNotFound(t *testing.T) {
	catalog := NewTestCatalog()
	_, err := catalog.GetTest("TEST_NONEXISTENT")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "test not found")
}

// TestTestCatalog_ValidateParameters validates parameter validation
func TestTestCatalog_ValidateParameters(t *testing.T) {
	catalog := NewTestCatalog()

	// Test 1: Valid parameters
	validParams := map[string]interface{}{
		"timeout_ms": 5000,
	}
	err := catalog.ValidateParameters(TestExitProbeHTTP, validParams)
	assert.NoError(t, err)

	// Test 2: Parameter below minimum
	belowMinParams := map[string]interface{}{
		"timeout_ms": 500, // Min is 1000
	}
	err = catalog.ValidateParameters(TestExitProbeHTTP, belowMinParams)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "below minimum")

	// Test 3: Parameter above maximum
	aboveMaxParams := map[string]interface{}{
		"timeout_ms": 15000, // Max is 10000
	}
	err = catalog.ValidateParameters(TestExitProbeHTTP, aboveMaxParams)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "exceeds maximum")

	// Test 4: Wrong type
	wrongTypeParams := map[string]interface{}{
		"timeout_ms": "not_an_int",
	}
	err = catalog.ValidateParameters(TestExitProbeHTTP, wrongTypeParams)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "must be int")

	// Test 5: Missing parameter (should use default, no error)
	emptyParams := map[string]interface{}{}
	err = catalog.ValidateParameters(TestExitProbeHTTP, emptyParams)
	assert.NoError(t, err)
}

// TestTestExecution_Bounds validates test execution bounds
func TestTestExecution_Bounds(t *testing.T) {
	catalog := NewTestCatalog()
	test, err := catalog.GetTest(TestPathHealth)
	require.NoError(t, err)

	// Create execution context
	params := map[string]interface{}{
		"probe_interval_ms": 1000,
	}
	exec := NewTestExecution(test, params)

	// Should not be expired immediately
	assert.False(t, exec.IsExpired())

	// Should have reasonable remaining time
	remaining := exec.RemainingTime()
	assert.Greater(t, remaining, 25*time.Second)
	assert.LessOrEqual(t, remaining, 30*time.Second)

	// Bandwidth should be converted to bytes/sec
	assert.Equal(t, 50*1024, exec.MaxBandwidth)
}

// TestTestExecution_Expiration validates expiration detection
func TestTestExecution_Expiration(t *testing.T) {
	catalog := NewTestCatalog()
	test, err := catalog.GetTest(TestPathHealth)
	require.NoError(t, err)

	// Create execution with past deadline
	exec := NewTestExecution(test, nil)
	exec.DeadlineAt = time.Now().Add(-1 * time.Second)

	// Should be expired
	assert.True(t, exec.IsExpired())

	// Remaining time should be zero
	assert.Equal(t, time.Duration(0), exec.RemainingTime())
}

// TestProfileCatalog_WebProfiles validates web profile descriptors
func TestProfileCatalog_WebProfiles(t *testing.T) {
	catalog := NewProfileCatalog()

	// Test web object HTTPS profile
	webObject, err := catalog.GetProfile(ProfileWebObjectHTTPS)
	require.NoError(t, err)
	assert.Equal(t, "Web Object HTTPS", webObject.Name)
	assert.Equal(t, 1024, webObject.Pattern.MinObjectSizeBytes)
	assert.Equal(t, 512*1024, webObject.Pattern.MaxObjectSizeBytes)
	assert.Equal(t, 50*1024, webObject.Pattern.AvgObjectSizeBytes)
	assert.Equal(t, 1, webObject.Pattern.MaxConcurrentRequests)

	// Test web page load profile
	pageLoad, err := catalog.GetProfile(ProfileWebPageLoad)
	require.NoError(t, err)
	assert.Equal(t, "Web Page Load", pageLoad.Name)
	assert.Equal(t, 6, pageLoad.Pattern.MaxConcurrentRequests)
	assert.Equal(t, 30, pageLoad.Pattern.TotalDurationSeconds)
}

// TestProfileCatalog_StreamingProfiles validates streaming profiles
func TestProfileCatalog_StreamingProfiles(t *testing.T) {
	catalog := NewProfileCatalog()

	// Test video stream profile
	videoStream, err := catalog.GetProfile(ProfileVideoStream)
	require.NoError(t, err)
	assert.Equal(t, "Video Stream", videoStream.Name)
	assert.Equal(t, 64*1024, videoStream.Pattern.MinObjectSizeBytes)
	assert.Equal(t, 256*1024, videoStream.Pattern.MaxObjectSizeBytes)
	assert.Equal(t, 1000, videoStream.Pattern.AvgInterRequestDelayMs)

	// Test audio stream profile
	audioStream, err := catalog.GetProfile(ProfileAudioStream)
	require.NoError(t, err)
	assert.Equal(t, "Audio Stream", audioStream.Name)
	assert.Equal(t, 8*1024, audioStream.Pattern.MinObjectSizeBytes)
	assert.Equal(t, 32*1024, audioStream.Pattern.MaxObjectSizeBytes)
}

// TestProfileCatalog_MessagingProfiles validates messaging profiles
func TestProfileCatalog_MessagingProfiles(t *testing.T) {
	catalog := NewProfileCatalog()

	// Test text messaging profile
	textMsg, err := catalog.GetProfile(ProfileTextMessaging)
	require.NoError(t, err)
	assert.Equal(t, "Text Messaging", textMsg.Name)
	assert.Equal(t, 100, textMsg.Pattern.MinObjectSizeBytes)
	assert.Equal(t, 10240, textMsg.Pattern.MaxObjectSizeBytes)

	// Test VoIP profile
	voip, err := catalog.GetProfile(ProfileVoIP)
	require.NoError(t, err)
	assert.Equal(t, "VoIP", voip.Name)
	assert.Equal(t, 160, voip.Pattern.MinObjectSizeBytes)
	assert.Equal(t, 20, voip.Pattern.AvgInterRequestDelayMs)
}

// TestProfileCatalog_FileTransferProfiles validates file transfer profiles
func TestProfileCatalog_FileTransferProfiles(t *testing.T) {
	catalog := NewProfileCatalog()

	// Test file download profile
	download, err := catalog.GetProfile(ProfileFileDownload)
	require.NoError(t, err)
	assert.Equal(t, "File Download", download.Name)
	assert.Equal(t, 1024*1024, download.Pattern.MinObjectSizeBytes)
	assert.Equal(t, 10*1024*1024, download.Pattern.MaxObjectSizeBytes)

	// Test file upload profile
	upload, err := catalog.GetProfile(ProfileFileUpload)
	require.NoError(t, err)
	assert.Equal(t, "File Upload", upload.Name)
	assert.Equal(t, 1024*1024, upload.Pattern.MinObjectSizeBytes)
	assert.Equal(t, 5*1024*1024, upload.Pattern.MaxObjectSizeBytes)
}

// TestProfileCatalog_MixedProfiles validates mixed traffic profiles
func TestProfileCatalog_MixedProfiles(t *testing.T) {
	catalog := NewProfileCatalog()

	// Test mixed browsing profile
	mixed, err := catalog.GetProfile(ProfileMixedBrowsing)
	require.NoError(t, err)
	assert.Equal(t, "Mixed Browsing", mixed.Name)
	assert.Equal(t, 300, mixed.Pattern.TotalDurationSeconds) // 5 minutes
	assert.Equal(t, 6, mixed.Pattern.MaxConcurrentRequests)
	assert.Equal(t, 10000, mixed.Pattern.MaxInterRequestDelayMs) // Idle periods
}

// TestProfileCatalog_ListProfiles validates profile listing
func TestProfileCatalog_ListProfiles(t *testing.T) {
	catalog := NewProfileCatalog()
	profiles := catalog.ListProfiles()

	// Should have all 9 pre-shipped profiles
	assert.Len(t, profiles, 9)

	// Should contain all expected profile IDs
	expectedProfiles := []ProfileID{
		ProfileWebObjectHTTPS,
		ProfileWebPageLoad,
		ProfileVideoStream,
		ProfileAudioStream,
		ProfileTextMessaging,
		ProfileVoIP,
		ProfileFileDownload,
		ProfileFileUpload,
		ProfileMixedBrowsing,
	}

	for _, expectedID := range expectedProfiles {
		assert.Contains(t, profiles, expectedID)
	}
}

// TestProfileCatalog_GetProfileNotFound validates error on unknown profile
func TestProfileCatalog_GetProfileNotFound(t *testing.T) {
	catalog := NewProfileCatalog()
	_, err := catalog.GetProfile("PROFILE_NONEXISTENT")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "profile not found")
}

// TestProfileCatalog_ValidateParameters validates profile parameter validation
func TestProfileCatalog_ValidateParameters(t *testing.T) {
	catalog := NewProfileCatalog()

	// Test 1: Valid parameters
	validParams := map[string]interface{}{
		"object_size_kb": 100,
		"destination":    "probe.operator.example",
	}
	err := catalog.ValidateParameters(ProfileWebObjectHTTPS, validParams)
	assert.NoError(t, err)

	// Test 2: Parameter below minimum
	belowMinParams := map[string]interface{}{
		"object_size_kb": 0, // Min is 1
	}
	err = catalog.ValidateParameters(ProfileWebObjectHTTPS, belowMinParams)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "below minimum")

	// Test 3: Parameter above maximum
	aboveMaxParams := map[string]interface{}{
		"object_size_kb": 1000, // Max is 512
	}
	err = catalog.ValidateParameters(ProfileWebObjectHTTPS, aboveMaxParams)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "exceeds maximum")
}

// TestCatalogIntegration_TestAndProfile validates test + profile combination
func TestCatalogIntegration_TestAndProfile(t *testing.T) {
	testCatalog := NewTestCatalog()
	profileCatalog := NewProfileCatalog()

	// Get a test
	test, err := testCatalog.GetTest(TestExitProbeHTTPS)
	require.NoError(t, err)

	// Get a profile
	profile, err := profileCatalog.GetProfile(ProfileWebObjectHTTPS)
	require.NoError(t, err)

	// Both should be compatible (client role, HTTPS)
	assert.Equal(t, NodeRoleClient, test.RequiresRole)
	assert.Contains(t, profile.Name, "HTTPS")

	// Profile object size should be within reasonable bounds
	assert.LessOrEqual(t, profile.Pattern.MaxObjectSizeBytes, 512*1024)
}
