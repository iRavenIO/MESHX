// Package ui provides embedded assets and HTML rendering for meshx-manager.
package ui

import (
	_ "embed"
	"encoding/base64"
)

// Embedded SVG assets - compiled into the binary.
// No external resources, no CDN, fully self-contained.

//go:embed assets/logo.svg
var LogoSVG string

//go:embed assets/worldmap.svg
var WorldMapSVG string

// LogoSVGDataURL returns the logo as a data URL for use in img src or favicon.
func LogoSVGDataURL() string {
	return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(LogoSVG))
}

// RegionCoordinates maps region codes to map coordinates (x%, y%).
// Coordinates are based on a 1000x500 viewBox world map.
// Used for plotting nodes on the world map.
var RegionCoordinates = map[string]struct{ X, Y float64 }{
	// North America - DigitalOcean regions
	"NYC1": {24.5, 29}, // New York
	"NYC2": {24.5, 30},
	"NYC3": {24.5, 31},
	"SFO1": {8.5, 32}, // San Francisco
	"SFO2": {8.5, 33},
	"SFO3": {8.5, 34},
	"TOR1": {22, 24}, // Toronto
	// Generic US regions
	"US":      {18, 30},
	"US-WEST": {10, 32},
	"US-EAST": {24, 30},
	"CA":      {18, 22},
	"MX":      {15, 44},
	// Europe - DigitalOcean regions
	"FRA1": {48.5, 20}, // Frankfurt
	"LON1": {42.5, 18}, // London
	"AMS2": {46.5, 17}, // Amsterdam
	"AMS3": {46.5, 18},
	// Generic Europe regions
	"EU":         {48, 20},
	"EU-WEST":    {44, 20},
	"EU-CENTRAL": {50, 20},
	"DE":         {48.5, 20},
	"NL":         {46.5, 17},
	"UK":         {42.5, 18},
	"FR":         {45, 22},
	// Asia - DigitalOcean regions
	"SGP1": {74, 54}, // Singapore
	"BLR1": {66.5, 47}, // Bangalore
	// Generic Asia regions
	"ASIA":       {72, 30},
	"ASIA-EAST":  {85, 32},
	"ASIA-SOUTH": {66, 46},
	"JP":         {88, 30},
	"SG":         {74, 54},
	"IN":         {66, 46},
	// South America
	"SA": {24, 70},
	"BR": {26, 66},
	// Africa
	"AF": {50, 56},
	"ZA": {52, 76},
	// Australia/Oceania - DigitalOcean regions
	"SYD1": {88.5, 83}, // Sydney
	// Generic AU region
	"AU": {86, 80},
	// Default/Unknown
	"UNKNOWN": {50, 95},
}

// GetRegionCoords returns the map coordinates for a region code.
// Returns UNKNOWN coordinates if region not found.
func GetRegionCoords(region string) (x, y float64) {
	if coords, ok := RegionCoordinates[region]; ok {
		return coords.X, coords.Y
	}
	// Try uppercase
	if coords, ok := RegionCoordinates[toUpper(region)]; ok {
		return coords.X, coords.Y
	}
	return RegionCoordinates["UNKNOWN"].X, RegionCoordinates["UNKNOWN"].Y
}

func toUpper(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - 32
		}
	}
	return string(b)
}

// NodeRoleColor returns the color code for a node role.
func NodeRoleColor(role string) string {
	switch role {
	case "client":
		return "#7dd3fc" // blue
	case "relay":
		return "#a78bfa" // purple
	case "exit":
		return "#4ade80" // green
	case "observer":
		return "#94a3b8" // gray
	default:
		return "#64748b" // slate
	}
}

// StatusRingStyle returns CSS for node status visualization.
func StatusRingStyle(status string) string {
	switch status {
	case "ACTIVATED", "activated":
		return "stroke-dasharray: none; opacity: 1;"
	case "STAGED", "staged", "INGESTED", "ingested", "DISTRIBUTED", "distributed":
		return "stroke-dasharray: 4 2; opacity: 0.8;"
	case "REVOKED", "revoked":
		return "stroke-dasharray: none; opacity: 1; stroke: #f87171;"
	case "NOT_ENROLLED", "not_enrolled":
		return "stroke-dasharray: 2 4; opacity: 0.5;"
	default:
		return "stroke-dasharray: 4 4; opacity: 0.6;"
	}
}
