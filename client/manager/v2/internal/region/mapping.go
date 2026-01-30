// Package region provides mapping between cloud provider regions and ISO country codes.
package region

// CountryInfo contains information about a country.
type CountryInfo struct {
	Code      string `json:"code"`       // ISO 3166-1 alpha-2 code
	Name      string `json:"name"`       // Country name
	Continent string `json:"continent"`  // Continent code (AF, AS, EU, NA, OC, SA)
}

// Coordinates represents geographical coordinates.
type Coordinates struct {
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
}

// RegionInfo contains information about a cloud provider region.
type RegionInfo struct {
	Slug        string      `json:"slug"`
	Name        string      `json:"name"`
	City        string      `json:"city,omitempty"`
	Country     CountryInfo `json:"country"`
	Coordinates Coordinates `json:"coordinates"`
}

// DigitalOcean region mappings
// Reference: https://docs.digitalocean.com/products/platform/availability-matrix/
var digitalOceanRegions = map[string]RegionInfo{
	"nyc1": {
		Slug: "nyc1", Name: "New York 1", City: "New York",
		Country: CountryInfo{Code: "US", Name: "United States", Continent: "NA"},
		Coordinates: Coordinates{40.7128, -74.0060},
	},
	"nyc2": {
		Slug: "nyc2", Name: "New York 2", City: "New York",
		Country: CountryInfo{Code: "US", Name: "United States", Continent: "NA"},
		Coordinates: Coordinates{40.7128, -74.0060},
	},
	"nyc3": {
		Slug: "nyc3", Name: "New York 3", City: "New York",
		Country: CountryInfo{Code: "US", Name: "United States", Continent: "NA"},
		Coordinates: Coordinates{40.7128, -74.0060},
	},
	"sfo1": {
		Slug: "sfo1", Name: "San Francisco 1", City: "San Francisco",
		Country: CountryInfo{Code: "US", Name: "United States", Continent: "NA"},
		Coordinates: Coordinates{37.7749, -122.4194},
	},
	"sfo2": {
		Slug: "sfo2", Name: "San Francisco 2", City: "San Francisco",
		Country: CountryInfo{Code: "US", Name: "United States", Continent: "NA"},
		Coordinates: Coordinates{37.7749, -122.4194},
	},
	"sfo3": {
		Slug: "sfo3", Name: "San Francisco 3", City: "San Francisco",
		Country: CountryInfo{Code: "US", Name: "United States", Continent: "NA"},
		Coordinates: Coordinates{37.7749, -122.4194},
	},
	"tor1": {
		Slug: "tor1", Name: "Toronto 1", City: "Toronto",
		Country: CountryInfo{Code: "CA", Name: "Canada", Continent: "NA"},
		Coordinates: Coordinates{43.6532, -79.3832},
	},
	"ams2": {
		Slug: "ams2", Name: "Amsterdam 2", City: "Amsterdam",
		Country: CountryInfo{Code: "NL", Name: "Netherlands", Continent: "EU"},
		Coordinates: Coordinates{52.3676, 4.9041},
	},
	"ams3": {
		Slug: "ams3", Name: "Amsterdam 3", City: "Amsterdam",
		Country: CountryInfo{Code: "NL", Name: "Netherlands", Continent: "EU"},
		Coordinates: Coordinates{52.3676, 4.9041},
	},
	"lon1": {
		Slug: "lon1", Name: "London 1", City: "London",
		Country: CountryInfo{Code: "GB", Name: "United Kingdom", Continent: "EU"},
		Coordinates: Coordinates{51.5074, -0.1278},
	},
	"fra1": {
		Slug: "fra1", Name: "Frankfurt 1", City: "Frankfurt",
		Country: CountryInfo{Code: "DE", Name: "Germany", Continent: "EU"},
		Coordinates: Coordinates{50.1109, 8.6821},
	},
	"sgp1": {
		Slug: "sgp1", Name: "Singapore 1", City: "Singapore",
		Country: CountryInfo{Code: "SG", Name: "Singapore", Continent: "AS"},
		Coordinates: Coordinates{1.3521, 103.8198},
	},
	"blr1": {
		Slug: "blr1", Name: "Bangalore 1", City: "Bangalore",
		Country: CountryInfo{Code: "IN", Name: "India", Continent: "AS"},
		Coordinates: Coordinates{12.9716, 77.5946},
	},
	"syd1": {
		Slug: "syd1", Name: "Sydney 1", City: "Sydney",
		Country: CountryInfo{Code: "AU", Name: "Australia", Continent: "OC"},
		Coordinates: Coordinates{-33.8688, 151.2093},
	},
}

// Hetzner region mappings
// Reference: https://docs.hetzner.com/cloud/general/locations/
var hetznerRegions = map[string]RegionInfo{
	"fsn1": {
		Slug: "fsn1", Name: "Falkenstein 1", City: "Falkenstein",
		Country: CountryInfo{Code: "DE", Name: "Germany", Continent: "EU"},
		Coordinates: Coordinates{50.4775, 12.3708},
	},
	"nbg1": {
		Slug: "nbg1", Name: "Nuremberg 1", City: "Nuremberg",
		Country: CountryInfo{Code: "DE", Name: "Germany", Continent: "EU"},
		Coordinates: Coordinates{49.4521, 11.0767},
	},
	"hel1": {
		Slug: "hel1", Name: "Helsinki 1", City: "Helsinki",
		Country: CountryInfo{Code: "FI", Name: "Finland", Continent: "EU"},
		Coordinates: Coordinates{60.1699, 24.9384},
	},
	"ash": {
		Slug: "ash", Name: "Ashburn", City: "Ashburn",
		Country: CountryInfo{Code: "US", Name: "United States", Continent: "NA"},
		Coordinates: Coordinates{39.0438, -77.4874},
	},
	"hil": {
		Slug: "hil", Name: "Hillsboro", City: "Hillsboro",
		Country: CountryInfo{Code: "US", Name: "United States", Continent: "NA"},
		Coordinates: Coordinates{45.5231, -122.9898},
	},
	"sin": {
		Slug: "sin", Name: "Singapore", City: "Singapore",
		Country: CountryInfo{Code: "SG", Name: "Singapore", Continent: "AS"},
		Coordinates: Coordinates{1.3521, 103.8198},
	},
}

// AWS region mappings (partial - common regions)
// Reference: https://docs.aws.amazon.com/AWSEC2/latest/UserGuide/using-regions-availability-zones.html
var awsRegions = map[string]RegionInfo{
	"us-east-1": {
		Slug: "us-east-1", Name: "US East (N. Virginia)", City: "Ashburn",
		Country: CountryInfo{Code: "US", Name: "United States", Continent: "NA"},
		Coordinates: Coordinates{39.0438, -77.4874},
	},
	"us-east-2": {
		Slug: "us-east-2", Name: "US East (Ohio)", City: "Columbus",
		Country: CountryInfo{Code: "US", Name: "United States", Continent: "NA"},
		Coordinates: Coordinates{39.9612, -82.9988},
	},
	"us-west-1": {
		Slug: "us-west-1", Name: "US West (N. California)", City: "San Jose",
		Country: CountryInfo{Code: "US", Name: "United States", Continent: "NA"},
		Coordinates: Coordinates{37.3382, -121.8863},
	},
	"us-west-2": {
		Slug: "us-west-2", Name: "US West (Oregon)", City: "Portland",
		Country: CountryInfo{Code: "US", Name: "United States", Continent: "NA"},
		Coordinates: Coordinates{45.5152, -122.6784},
	},
	"eu-west-1": {
		Slug: "eu-west-1", Name: "EU (Ireland)", City: "Dublin",
		Country: CountryInfo{Code: "IE", Name: "Ireland", Continent: "EU"},
		Coordinates: Coordinates{53.3498, -6.2603},
	},
	"eu-west-2": {
		Slug: "eu-west-2", Name: "EU (London)", City: "London",
		Country: CountryInfo{Code: "GB", Name: "United Kingdom", Continent: "EU"},
		Coordinates: Coordinates{51.5074, -0.1278},
	},
	"eu-west-3": {
		Slug: "eu-west-3", Name: "EU (Paris)", City: "Paris",
		Country: CountryInfo{Code: "FR", Name: "France", Continent: "EU"},
		Coordinates: Coordinates{48.8566, 2.3522},
	},
	"eu-central-1": {
		Slug: "eu-central-1", Name: "EU (Frankfurt)", City: "Frankfurt",
		Country: CountryInfo{Code: "DE", Name: "Germany", Continent: "EU"},
		Coordinates: Coordinates{50.1109, 8.6821},
	},
	"eu-north-1": {
		Slug: "eu-north-1", Name: "EU (Stockholm)", City: "Stockholm",
		Country: CountryInfo{Code: "SE", Name: "Sweden", Continent: "EU"},
		Coordinates: Coordinates{59.3293, 18.0686},
	},
	"ap-southeast-1": {
		Slug: "ap-southeast-1", Name: "Asia Pacific (Singapore)", City: "Singapore",
		Country: CountryInfo{Code: "SG", Name: "Singapore", Continent: "AS"},
		Coordinates: Coordinates{1.3521, 103.8198},
	},
	"ap-southeast-2": {
		Slug: "ap-southeast-2", Name: "Asia Pacific (Sydney)", City: "Sydney",
		Country: CountryInfo{Code: "AU", Name: "Australia", Continent: "OC"},
		Coordinates: Coordinates{-33.8688, 151.2093},
	},
	"ap-northeast-1": {
		Slug: "ap-northeast-1", Name: "Asia Pacific (Tokyo)", City: "Tokyo",
		Country: CountryInfo{Code: "JP", Name: "Japan", Continent: "AS"},
		Coordinates: Coordinates{35.6762, 139.6503},
	},
	"ap-northeast-2": {
		Slug: "ap-northeast-2", Name: "Asia Pacific (Seoul)", City: "Seoul",
		Country: CountryInfo{Code: "KR", Name: "South Korea", Continent: "AS"},
		Coordinates: Coordinates{37.5665, 126.9780},
	},
	"ap-south-1": {
		Slug: "ap-south-1", Name: "Asia Pacific (Mumbai)", City: "Mumbai",
		Country: CountryInfo{Code: "IN", Name: "India", Continent: "AS"},
		Coordinates: Coordinates{19.0760, 72.8777},
	},
	"sa-east-1": {
		Slug: "sa-east-1", Name: "South America (Sao Paulo)", City: "Sao Paulo",
		Country: CountryInfo{Code: "BR", Name: "Brazil", Continent: "SA"},
		Coordinates: Coordinates{-23.5505, -46.6333},
	},
	"ca-central-1": {
		Slug: "ca-central-1", Name: "Canada (Central)", City: "Montreal",
		Country: CountryInfo{Code: "CA", Name: "Canada", Continent: "NA"},
		Coordinates: Coordinates{45.5017, -73.5673},
	},
}

// GetRegionInfo returns region info for a given provider and region slug.
func GetRegionInfo(provider, regionSlug string) *RegionInfo {
	var regions map[string]RegionInfo

	switch provider {
	case "digitalocean", "do":
		regions = digitalOceanRegions
	case "hetzner":
		regions = hetznerRegions
	case "aws":
		regions = awsRegions
	default:
		return nil
	}

	if info, ok := regions[regionSlug]; ok {
		return &info
	}
	return nil
}

// GetCountryCode returns the ISO country code for a provider region.
func GetCountryCode(provider, regionSlug string) string {
	info := GetRegionInfo(provider, regionSlug)
	if info == nil {
		return "XX" // Unknown
	}
	return info.Country.Code
}

// GetCountryName returns the country name for a provider region.
func GetCountryName(provider, regionSlug string) string {
	info := GetRegionInfo(provider, regionSlug)
	if info == nil {
		return "Unknown"
	}
	return info.Country.Name
}

// GetCoordinates returns lat/lng for a provider region.
func GetCoordinates(provider, regionSlug string) (lat, lng float64) {
	info := GetRegionInfo(provider, regionSlug)
	if info == nil {
		return 0, 0
	}
	return info.Coordinates.Lat, info.Coordinates.Lng
}

// ListProviderRegions returns all known regions for a provider.
func ListProviderRegions(provider string) []RegionInfo {
	var regions map[string]RegionInfo

	switch provider {
	case "digitalocean", "do":
		regions = digitalOceanRegions
	case "hetzner":
		regions = hetznerRegions
	case "aws":
		regions = awsRegions
	default:
		return nil
	}

	result := make([]RegionInfo, 0, len(regions))
	for _, info := range regions {
		result = append(result, info)
	}
	return result
}

// ListCountries returns all unique countries across all providers.
func ListCountries() []CountryInfo {
	seen := make(map[string]CountryInfo)

	for _, regions := range []map[string]RegionInfo{digitalOceanRegions, hetznerRegions, awsRegions} {
		for _, region := range regions {
			if _, ok := seen[region.Country.Code]; !ok {
				seen[region.Country.Code] = region.Country
			}
		}
	}

	result := make([]CountryInfo, 0, len(seen))
	for _, country := range seen {
		result = append(result, country)
	}
	return result
}

// EnrichWithCountry adds country information to a node based on provider and region.
func EnrichWithCountry(provider, regionSlug string) (countryCode, countryName string) {
	info := GetRegionInfo(provider, regionSlug)
	if info == nil {
		return "XX", "Unknown"
	}
	return info.Country.Code, info.Country.Name
}
