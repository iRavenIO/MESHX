package region

// asnCoordinates maps ASNs and region tags to approximate coordinates.
// Based on major ISPs and cloud providers.
var asnCoordinates = map[string]Coordinates{
	// Iran ISPs
	"AS44244": {35.6892, 51.3890},  // Irancell (Tehran)
	"AS58224": {35.6892, 51.3890},  // TCI - Telecommunication Company of Iran (Tehran)
	"AS49100": {32.6546, 51.6680},  // Shatel (Isfahan)
	"AS56402": {36.2972, 59.6067},  // Rightel (Mashhad)
	"AS12880": {35.6892, 51.3890},  // DCI - Data Communication Company (Tehran)
	"AS31549": {35.6892, 51.3890},  // Arastehi (Tehran)
	"AS43754": {32.6546, 51.6680},  // Asiatech (Isfahan)
	"AS25184": {35.6892, 51.3890},  // Afranet (Tehran)
	"AS16322": {35.6892, 51.3890},  // ParsOnline (Tehran)
	"AS50810": {29.5918, 52.5837},  // Mobinnet (Shiraz)
	"AS59587": {35.6892, 51.3890},  // Zitel (Tehran)
	"AS39074": {35.6892, 51.3890},  // ISDP (Tehran)
	"AS48147": {35.6892, 51.3890},  // Pishgaman (Tehran)
	"AS197207": {35.6892, 51.3890}, // MCI - Mobile Telecommunication Company (Tehran)

	// Common global ASNs
	"AS13335": {37.7749, -122.4194},  // Cloudflare (San Francisco)
	"AS15169": {37.4220, -122.0841},  // Google (Mountain View)
	"AS16509": {47.6062, -122.3321},  // Amazon AWS (Seattle)
	"AS14618": {47.6062, -122.3321},  // Amazon (Seattle)
	"AS8075":  {47.6400, -122.1297},  // Microsoft (Redmond)
	"AS32934": {37.4853, -122.1478},  // Facebook/Meta (Menlo Park)
	"AS20940": {37.7749, -122.4194},  // Akamai (San Francisco)
	"AS54113": {37.7749, -122.4194},  // Fastly (San Francisco)
	"AS6939":  {34.0522, -118.2437},  // Hurricane Electric (Los Angeles)
	"AS3356":  {33.7490, -84.3880},   // Lumen/Level3 (Atlanta)
	"AS174":   {38.9072, -77.0369},   // Cogent (Washington DC)
	"AS7922":  {39.7392, -104.9903},  // Comcast (Denver)
	"AS7018":  {32.7767, -96.7970},   // AT&T (Dallas)
	"AS209":   {38.6270, -90.1994},   // CenturyLink (St. Louis)

	// European ISPs
	"AS3320":  {52.5200, 13.4050},  // Deutsche Telekom (Berlin)
	"AS6830":  {51.5074, -0.1278},  // Liberty Global (London)
	"AS2856":  {51.5074, -0.1278},  // BT (London)
	"AS5089":  {51.5074, -0.1278},  // Virgin Media (London)
	"AS3215":  {48.8566, 2.3522},   // Orange France (Paris)
	"AS12322": {48.8566, 2.3522},   // Free/Iliad (Paris)
	"AS6805":  {52.3676, 4.9041},   // Telefonica (Amsterdam)
	"AS31334": {55.6761, 12.5683},  // Telenor (Copenhagen)
	"AS12389": {55.7558, 37.6173},  // Rostelecom (Moscow)
	"AS8402":  {55.7558, 37.6173},  // Corbina (Moscow)

	// Regional tags (coarse location)
	"ir-tehran":    {35.6892, 51.3890},
	"ir-isfahan":   {32.6546, 51.6680},
	"ir-mashhad":   {36.2972, 59.6067},
	"ir-shiraz":    {29.5918, 52.5837},
	"ir-tabriz":    {38.0800, 46.2919},
	"ir-karaj":     {35.8400, 50.9391},
	"ir-qom":       {34.6416, 50.8746},
	"ir-ahvaz":     {31.3183, 48.6706},
	"ir-kermanshah": {34.3142, 47.0650},
	"ir-rasht":     {37.2808, 49.5832},

	// US regions
	"us-west":       {37.7749, -122.4194},  // San Francisco
	"us-east":       {39.0438, -77.4874},   // Virginia
	"us-central":    {41.8781, -87.6298},   // Chicago
	"us-southwest":  {33.4484, -112.0740},  // Phoenix
	"us-southeast":  {33.7490, -84.3880},   // Atlanta
	"us-northwest":  {47.6062, -122.3321},  // Seattle
	"us-northeast":  {40.7128, -74.0060},   // New York

	// EU regions
	"eu-west":       {51.5074, -0.1278},    // London
	"eu-central":    {50.1109, 8.6821},     // Frankfurt
	"eu-north":      {59.3293, 18.0686},    // Stockholm
	"eu-south":      {41.9028, 12.4964},    // Rome

	// Asia regions
	"ap-south":      {19.0760, 72.8777},    // Mumbai
	"ap-southeast":  {1.3521, 103.8198},    // Singapore
	"ap-northeast":  {35.6762, 139.6503},   // Tokyo
	"ap-east":       {22.3193, 114.1694},   // Hong Kong

	// Middle East
	"me-south":      {25.2048, 55.2708},    // Dubai
	"me-west":       {31.7683, 35.2137},    // Tel Aviv

	// Africa
	"af-south":      {-33.9249, 18.4241},   // Cape Town
	"af-north":      {30.0444, 31.2357},    // Cairo

	// South America
	"sa-east":       {-23.5505, -46.6333},  // Sao Paulo
	"sa-west":       {-12.0464, -77.0428},  // Lima

	// Oceania
	"oc-east":       {-33.8688, 151.2093},  // Sydney
	"oc-west":       {-31.9505, 115.8605},  // Perth
}

// GetASNCoordinates returns coordinates for an ASN or region tag.
// Returns (lat, lng, found) where found indicates if the mapping exists.
func GetASNCoordinates(asnOrRegion string) (lat, lng float64, found bool) {
	if coords, ok := asnCoordinates[asnOrRegion]; ok {
		return coords.Lat, coords.Lng, true
	}
	return 0, 0, false
}

// GetASNCountry returns a best-guess country for an ASN.
// Returns ISO 3166-1 alpha-2 code.
func GetASNCountry(asn string) string {
	// Iran ASNs
	iranASNs := []string{
		"AS44244", "AS58224", "AS49100", "AS56402", "AS12880",
		"AS31549", "AS43754", "AS25184", "AS16322", "AS50810",
		"AS59587", "AS39074", "AS48147", "AS197207",
	}
	for _, a := range iranASNs {
		if asn == a {
			return "IR"
		}
	}

	// US ASNs
	usASNs := []string{
		"AS13335", "AS15169", "AS16509", "AS14618", "AS8075",
		"AS32934", "AS20940", "AS54113", "AS6939", "AS3356",
		"AS174", "AS7922", "AS7018", "AS209",
	}
	for _, a := range usASNs {
		if asn == a {
			return "US"
		}
	}

	// UK ASNs
	ukASNs := []string{"AS2856", "AS5089", "AS6830"}
	for _, a := range ukASNs {
		if asn == a {
			return "GB"
		}
	}

	// Germany ASNs
	if asn == "AS3320" {
		return "DE"
	}

	// France ASNs
	frASNs := []string{"AS3215", "AS12322"}
	for _, a := range frASNs {
		if asn == a {
			return "FR"
		}
	}

	// Russia ASNs
	ruASNs := []string{"AS12389", "AS8402"}
	for _, a := range ruASNs {
		if asn == a {
			return "RU"
		}
	}

	return "XX" // Unknown
}

// Mapper provides region mapping capabilities.
type Mapper struct{}

// NewMapper creates a new region mapper.
func NewMapper() *Mapper {
	return &Mapper{}
}

// GetNodeCoordinates returns coordinates for a node based on its provider and region.
func (m *Mapper) GetNodeCoordinates(provider, regionSlug string) (lat, lng float64) {
	return GetCoordinates(provider, regionSlug)
}

// GetClientCoordinates returns coordinates for a client based on ASN or region tag.
func (m *Mapper) GetClientCoordinates(asnOrRegion string) (lat, lng float64, found bool) {
	return GetASNCoordinates(asnOrRegion)
}
