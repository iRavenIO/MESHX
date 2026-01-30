package provider

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// AWSProvider implements Provider for AWS EC2.
type AWSProvider struct {
	accessKey string
	secretKey string
	region    string
	client    *http.Client
}

// NewAWS creates a new AWS provider.
// If accessKey is empty, it tries to parse token as "accessKey:secretKey" format.
func NewAWS(accessKey, secretKey, region string) *AWSProvider {
	// Handle combined format "accessKey:secretKey"
	if secretKey == "" && strings.Contains(accessKey, ":") {
		parts := strings.SplitN(accessKey, ":", 2)
		if len(parts) == 2 {
			accessKey = parts[0]
			secretKey = parts[1]
		}
	}

	if region == "" {
		region = "us-east-1"
	}

	return &AWSProvider{
		accessKey: accessKey,
		secretKey: secretKey,
		region:    region,
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

func (p *AWSProvider) Name() string {
	return "aws"
}

// signRequest signs an AWS request using Signature Version 4.
func (p *AWSProvider) signRequest(req *http.Request, service string, payload []byte) {
	t := time.Now().UTC()
	amzDate := t.Format("20060102T150405Z")
	dateStamp := t.Format("20060102")

	// Set required headers
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("Host", req.Host)

	// Create canonical request
	canonicalURI := req.URL.Path
	if canonicalURI == "" {
		canonicalURI = "/"
	}

	canonicalQueryString := p.buildCanonicalQueryString(req.URL.Query())

	// Build signed headers
	signedHeaders := "host;x-amz-date"
	canonicalHeaders := fmt.Sprintf("host:%s\nx-amz-date:%s\n", req.Host, amzDate)

	payloadHash := sha256Hash(payload)

	canonicalRequest := fmt.Sprintf("%s\n%s\n%s\n%s\n%s\n%s",
		req.Method,
		canonicalURI,
		canonicalQueryString,
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	)

	// Create string to sign
	algorithm := "AWS4-HMAC-SHA256"
	credentialScope := fmt.Sprintf("%s/%s/%s/aws4_request", dateStamp, p.region, service)
	stringToSign := fmt.Sprintf("%s\n%s\n%s\n%s",
		algorithm,
		amzDate,
		credentialScope,
		sha256Hash([]byte(canonicalRequest)),
	)

	// Calculate signature
	signingKey := p.getSignatureKey(dateStamp, service)
	signature := hex.EncodeToString(hmacSHA256(signingKey, []byte(stringToSign)))

	// Add authorization header
	authorizationHeader := fmt.Sprintf("%s Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		algorithm,
		p.accessKey,
		credentialScope,
		signedHeaders,
		signature,
	)
	req.Header.Set("Authorization", authorizationHeader)
}

func (p *AWSProvider) buildCanonicalQueryString(params url.Values) string {
	if len(params) == 0 {
		return ""
	}

	var keys []string
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var pairs []string
	for _, k := range keys {
		for _, v := range params[k] {
			pairs = append(pairs, url.QueryEscape(k)+"="+url.QueryEscape(v))
		}
	}
	return strings.Join(pairs, "&")
}

func (p *AWSProvider) getSignatureKey(dateStamp, service string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+p.secretKey), []byte(dateStamp))
	kRegion := hmacSHA256(kDate, []byte(p.region))
	kService := hmacSHA256(kRegion, []byte(service))
	kSigning := hmacSHA256(kService, []byte("aws4_request"))
	return kSigning
}

func hmacSHA256(key, data []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write(data)
	return h.Sum(nil)
}

func sha256Hash(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// doEC2Request makes a signed EC2 API request.
func (p *AWSProvider) doEC2Request(ctx context.Context, action string, params map[string]string) ([]byte, error) {
	endpoint := fmt.Sprintf("https://ec2.%s.amazonaws.com/", p.region)

	// Build query parameters
	q := url.Values{}
	q.Set("Action", action)
	q.Set("Version", "2016-11-15")
	for k, v := range params {
		q.Set(k, v)
	}

	reqURL := endpoint + "?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, "GET", reqURL, nil)
	if err != nil {
		return nil, err
	}

	p.signRequest(req, "ec2", nil)

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != 200 {
		return nil, NewProviderError("aws", "api_error", fmt.Sprintf("status: %d, body: %s", resp.StatusCode, string(body)), nil)
	}

	return body, nil
}

func (p *AWSProvider) Validate(ctx context.Context) error {
	_, err := p.doEC2Request(ctx, "DescribeRegions", nil)
	if err != nil {
		return NewProviderError("aws", "validation_failed", "failed to validate credentials", err)
	}
	return nil
}

func (p *AWSProvider) ListRegions(ctx context.Context) ([]Region, error) {
	body, err := p.doEC2Request(ctx, "DescribeRegions", nil)
	if err != nil {
		return nil, err
	}

	var result struct {
		RegionInfo []struct {
			RegionName     string `xml:"regionName"`
			RegionEndpoint string `xml:"regionEndpoint"`
		} `xml:"regionInfo>item"`
	}

	if err := xml.Unmarshal(body, &result); err != nil {
		return nil, NewProviderError("aws", "decode_error", "failed to decode response", err)
	}

	// Map region names to friendly names
	regionNames := map[string]string{
		"us-east-1":      "US East (N. Virginia)",
		"us-east-2":      "US East (Ohio)",
		"us-west-1":      "US West (N. California)",
		"us-west-2":      "US West (Oregon)",
		"eu-west-1":      "Europe (Ireland)",
		"eu-west-2":      "Europe (London)",
		"eu-west-3":      "Europe (Paris)",
		"eu-central-1":   "Europe (Frankfurt)",
		"eu-north-1":     "Europe (Stockholm)",
		"ap-northeast-1": "Asia Pacific (Tokyo)",
		"ap-northeast-2": "Asia Pacific (Seoul)",
		"ap-southeast-1": "Asia Pacific (Singapore)",
		"ap-southeast-2": "Asia Pacific (Sydney)",
		"ap-south-1":     "Asia Pacific (Mumbai)",
		"sa-east-1":      "South America (São Paulo)",
		"ca-central-1":   "Canada (Central)",
	}

	regions := make([]Region, len(result.RegionInfo))
	for i, r := range result.RegionInfo {
		name := regionNames[r.RegionName]
		if name == "" {
			name = r.RegionName
		}
		regions[i] = Region{
			Slug:      r.RegionName,
			Name:      name,
			Available: true,
		}
	}

	return regions, nil
}

func (p *AWSProvider) ListSizes(ctx context.Context, region string) ([]Size, error) {
	// AWS doesn't have an easy API to list instance types with pricing
	// Return commonly used instance types
	sizes := []Size{
		{Slug: "t2.micro", Name: "T2 Micro (1 vCPU, 1 GB)", CPUs: 1, MemoryMB: 1024, DiskGB: 0, PriceHourly: 0.0116, Available: true},
		{Slug: "t2.small", Name: "T2 Small (1 vCPU, 2 GB)", CPUs: 1, MemoryMB: 2048, DiskGB: 0, PriceHourly: 0.023, Available: true},
		{Slug: "t2.medium", Name: "T2 Medium (2 vCPU, 4 GB)", CPUs: 2, MemoryMB: 4096, DiskGB: 0, PriceHourly: 0.0464, Available: true},
		{Slug: "t2.large", Name: "T2 Large (2 vCPU, 8 GB)", CPUs: 2, MemoryMB: 8192, DiskGB: 0, PriceHourly: 0.0928, Available: true},
		{Slug: "t3.micro", Name: "T3 Micro (2 vCPU, 1 GB)", CPUs: 2, MemoryMB: 1024, DiskGB: 0, PriceHourly: 0.0104, Available: true},
		{Slug: "t3.small", Name: "T3 Small (2 vCPU, 2 GB)", CPUs: 2, MemoryMB: 2048, DiskGB: 0, PriceHourly: 0.0208, Available: true},
		{Slug: "t3.medium", Name: "T3 Medium (2 vCPU, 4 GB)", CPUs: 2, MemoryMB: 4096, DiskGB: 0, PriceHourly: 0.0416, Available: true},
		{Slug: "t3.large", Name: "T3 Large (2 vCPU, 8 GB)", CPUs: 2, MemoryMB: 8192, DiskGB: 0, PriceHourly: 0.0832, Available: true},
		{Slug: "m5.large", Name: "M5 Large (2 vCPU, 8 GB)", CPUs: 2, MemoryMB: 8192, DiskGB: 0, PriceHourly: 0.096, Available: true},
		{Slug: "m5.xlarge", Name: "M5 XLarge (4 vCPU, 16 GB)", CPUs: 4, MemoryMB: 16384, DiskGB: 0, PriceHourly: 0.192, Available: true},
		{Slug: "c5.large", Name: "C5 Large (2 vCPU, 4 GB)", CPUs: 2, MemoryMB: 4096, DiskGB: 0, PriceHourly: 0.085, Available: true},
		{Slug: "c5.xlarge", Name: "C5 XLarge (4 vCPU, 8 GB)", CPUs: 4, MemoryMB: 8192, DiskGB: 0, PriceHourly: 0.17, Available: true},
	}

	// Calculate monthly prices
	for i := range sizes {
		sizes[i].PriceMonthly = sizes[i].PriceHourly * 730 // ~730 hours per month
	}

	return sizes, nil
}

func (p *AWSProvider) ListImages(ctx context.Context) ([]Image, error) {
	params := map[string]string{
		"Filter.1.Name":    "owner-alias",
		"Filter.1.Value.1": "amazon",
		"Filter.2.Name":    "architecture",
		"Filter.2.Value.1": "x86_64",
		"Filter.3.Name":    "state",
		"Filter.3.Value.1": "available",
		"Filter.4.Name":    "name",
		"Filter.4.Value.1": "*ubuntu*22.04*",
	}

	body, err := p.doEC2Request(ctx, "DescribeImages", params)
	if err != nil {
		// Return default images if API fails
		return p.defaultImages(), nil
	}

	var result struct {
		ImagesSet []struct {
			ImageID      string `xml:"imageId"`
			Name         string `xml:"name"`
			Description  string `xml:"description"`
			Architecture string `xml:"architecture"`
			CreationDate string `xml:"creationDate"`
		} `xml:"imagesSet>item"`
	}

	if err := xml.Unmarshal(body, &result); err != nil {
		return p.defaultImages(), nil
	}

	var images []Image
	for _, img := range result.ImagesSet {
		if len(images) >= 20 {
			break // Limit results
		}
		createdAt, _ := time.Parse(time.RFC3339, img.CreationDate)
		images = append(images, Image{
			Slug:         img.ImageID,
			Name:         img.Name,
			Distribution: "Ubuntu",
			Type:         "ami",
			CreatedAt:    createdAt,
		})
	}

	if len(images) == 0 {
		return p.defaultImages(), nil
	}

	return images, nil
}

func (p *AWSProvider) defaultImages() []Image {
	// Return commonly used AMIs for the current region
	amiMap := map[string]map[string]string{
		"us-east-1": {
			"ubuntu-22.04": "ami-0c7217cdde317cfec",
			"ubuntu-20.04": "ami-06aa3f7caf3a30282",
			"debian-12":    "ami-06db4d78cb1d3bbf9",
		},
		"us-west-2": {
			"ubuntu-22.04": "ami-008fe2fc65df48dac",
			"ubuntu-20.04": "ami-0efcece6bed30fd98",
			"debian-12":    "ami-0b6edd8449255b799",
		},
		"eu-west-1": {
			"ubuntu-22.04": "ami-0694d931cee176e7d",
			"ubuntu-20.04": "ami-0d940f23d527c3ab1",
			"debian-12":    "ami-0905a3c97561e0b69",
		},
	}

	regionAmis := amiMap[p.region]
	if regionAmis == nil {
		regionAmis = amiMap["us-east-1"]
	}

	return []Image{
		{Slug: regionAmis["ubuntu-22.04"], Name: "Ubuntu 22.04 LTS", Distribution: "Ubuntu", Version: "22.04", Type: "ami"},
		{Slug: regionAmis["ubuntu-20.04"], Name: "Ubuntu 20.04 LTS", Distribution: "Ubuntu", Version: "20.04", Type: "ami"},
		{Slug: regionAmis["debian-12"], Name: "Debian 12", Distribution: "Debian", Version: "12", Type: "ami"},
	}
}

func (p *AWSProvider) ListSSHKeys(ctx context.Context) ([]SSHKey, error) {
	body, err := p.doEC2Request(ctx, "DescribeKeyPairs", nil)
	if err != nil {
		return nil, err
	}

	var result struct {
		KeySet []struct {
			KeyPairID       string `xml:"keyPairId"`
			KeyName         string `xml:"keyName"`
			KeyFingerprint  string `xml:"keyFingerprint"`
			KeyType         string `xml:"keyType"`
			PublicKey       string `xml:"publicKey"`
			CreateTime      string `xml:"createTime"`
		} `xml:"keySet>item"`
	}

	if err := xml.Unmarshal(body, &result); err != nil {
		return nil, NewProviderError("aws", "decode_error", "failed to decode response", err)
	}

	keys := make([]SSHKey, len(result.KeySet))
	for i, k := range result.KeySet {
		keys[i] = SSHKey{
			ID:          k.KeyPairID,
			Name:        k.KeyName,
			Fingerprint: k.KeyFingerprint,
			PublicKey:   k.PublicKey,
		}
	}

	return keys, nil
}

// CreateSSHKey imports a new SSH key pair on AWS.
func (p *AWSProvider) CreateSSHKey(ctx context.Context, name, publicKey string) (*SSHKey, error) {
	params := map[string]string{
		"KeyName":           name,
		"PublicKeyMaterial": base64.StdEncoding.EncodeToString([]byte(publicKey)),
	}

	body, err := p.doEC2Request(ctx, "ImportKeyPair", params)
	if err != nil {
		return nil, NewProviderError("aws", "request_failed", "failed to import SSH key", err)
	}

	var result struct {
		KeyPairId      string `xml:"keyPairId"`
		KeyName        string `xml:"keyName"`
		KeyFingerprint string `xml:"keyFingerprint"`
	}

	if err := xml.Unmarshal(body, &result); err != nil {
		return nil, NewProviderError("aws", "decode_error", "failed to decode response", err)
	}

	return &SSHKey{
		ID:          result.KeyPairId,
		Name:        result.KeyName,
		Fingerprint: result.KeyFingerprint,
		PublicKey:   publicKey,
	}, nil
}

func (p *AWSProvider) CreateServer(ctx context.Context, spec ServerSpec) (*Server, error) {
	params := map[string]string{
		"ImageId":      spec.Image,
		"InstanceType": spec.Size,
		"MinCount":     "1",
		"MaxCount":     "1",
	}

	// Add SSH key
	if len(spec.SSHKeyIDs) > 0 {
		params["KeyName"] = spec.SSHKeyIDs[0]
	}

	// Add user data
	if spec.UserData != "" {
		params["UserData"] = spec.UserData
	}

	// Add tags for name
	params["TagSpecification.1.ResourceType"] = "instance"
	params["TagSpecification.1.Tag.1.Key"] = "Name"
	params["TagSpecification.1.Tag.1.Value"] = spec.Name

	body, err := p.doEC2Request(ctx, "RunInstances", params)
	if err != nil {
		return nil, err
	}

	var result struct {
		InstancesSet []awsInstance `xml:"instancesSet>item"`
	}

	if err := xml.Unmarshal(body, &result); err != nil {
		return nil, NewProviderError("aws", "decode_error", "failed to decode response", err)
	}

	if len(result.InstancesSet) == 0 {
		return nil, NewProviderError("aws", "create_failed", "no instance created", nil)
	}

	return p.instanceToServer(&result.InstancesSet[0], spec.Name), nil
}

func (p *AWSProvider) GetServer(ctx context.Context, id string) (*Server, error) {
	params := map[string]string{
		"InstanceId.1": id,
	}

	body, err := p.doEC2Request(ctx, "DescribeInstances", params)
	if err != nil {
		return nil, err
	}

	var result struct {
		ReservationSet []struct {
			InstancesSet []awsInstance `xml:"instancesSet>item"`
		} `xml:"reservationSet>item"`
	}

	if err := xml.Unmarshal(body, &result); err != nil {
		return nil, NewProviderError("aws", "decode_error", "failed to decode response", err)
	}

	if len(result.ReservationSet) == 0 || len(result.ReservationSet[0].InstancesSet) == 0 {
		return nil, nil
	}

	inst := &result.ReservationSet[0].InstancesSet[0]
	return p.instanceToServer(inst, ""), nil
}

func (p *AWSProvider) ListServers(ctx context.Context) ([]Server, error) {
	body, err := p.doEC2Request(ctx, "DescribeInstances", nil)
	if err != nil {
		return nil, err
	}

	var result struct {
		ReservationSet []struct {
			InstancesSet []awsInstance `xml:"instancesSet>item"`
		} `xml:"reservationSet>item"`
	}

	if err := xml.Unmarshal(body, &result); err != nil {
		return nil, NewProviderError("aws", "decode_error", "failed to decode response", err)
	}

	var servers []Server
	for _, res := range result.ReservationSet {
		for _, inst := range res.InstancesSet {
			servers = append(servers, *p.instanceToServer(&inst, ""))
		}
	}

	return servers, nil
}

func (p *AWSProvider) DeleteServer(ctx context.Context, id string) error {
	params := map[string]string{
		"InstanceId.1": id,
	}

	_, err := p.doEC2Request(ctx, "TerminateInstances", params)
	return err
}

func (p *AWSProvider) PowerOn(ctx context.Context, id string) error {
	params := map[string]string{
		"InstanceId.1": id,
	}
	_, err := p.doEC2Request(ctx, "StartInstances", params)
	return err
}

func (p *AWSProvider) PowerOff(ctx context.Context, id string) error {
	params := map[string]string{
		"InstanceId.1": id,
	}
	_, err := p.doEC2Request(ctx, "StopInstances", params)
	return err
}

func (p *AWSProvider) Reboot(ctx context.Context, id string) error {
	params := map[string]string{
		"InstanceId.1": id,
	}
	_, err := p.doEC2Request(ctx, "RebootInstances", params)
	return err
}

// WaitForActive waits for an instance to be running and have a public IP address.
func (p *AWSProvider) WaitForActive(ctx context.Context, id string, timeout time.Duration) (*Server, error) {
	deadline := time.Now().Add(timeout)
	pollInterval := 5 * time.Second // AWS instances take longer

	for {
		if time.Now().After(deadline) {
			return nil, NewProviderError("aws", "timeout", "timed out waiting for instance to become active", nil)
		}

		server, err := p.GetServer(ctx, id)
		if err != nil {
			return nil, err
		}
		if server == nil {
			return nil, NewProviderError("aws", "not_found", "instance not found", nil)
		}

		// Check if running and has public IP
		if server.Status == ServerStatusActive && server.IPv4 != "" {
			return server, nil
		}

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(pollInterval):
			// Continue polling
		}
	}
}

type awsInstance struct {
	InstanceID       string `xml:"instanceId"`
	ImageID          string `xml:"imageId"`
	InstanceType     string `xml:"instanceType"`
	PrivateIPAddress string `xml:"privateIpAddress"`
	PublicIPAddress  string `xml:"ipAddress"`
	LaunchTime       string `xml:"launchTime"`
	Placement        struct {
		AvailabilityZone string `xml:"availabilityZone"`
	} `xml:"placement"`
	InstanceState struct {
		Name string `xml:"name"`
	} `xml:"instanceState"`
	TagSet []struct {
		Key   string `xml:"key"`
		Value string `xml:"value"`
	} `xml:"tagSet>item"`
}

func (p *AWSProvider) instanceToServer(inst *awsInstance, nameOverride string) *Server {
	name := nameOverride
	for _, tag := range inst.TagSet {
		if tag.Key == "Name" {
			name = tag.Value
			break
		}
	}
	if name == "" {
		name = inst.InstanceID
	}

	// Map AWS instance state to our status
	var status ServerStatus
	switch inst.InstanceState.Name {
	case "running":
		status = ServerStatusActive
	case "stopped":
		status = ServerStatusOff
	case "pending":
		status = ServerStatusNew
	case "terminated", "shutting-down":
		status = ServerStatusArchived
	default:
		status = ServerStatus(inst.InstanceState.Name)
	}

	launchTime, _ := time.Parse(time.RFC3339, inst.LaunchTime)

	// Extract region from availability zone (e.g., us-east-1a -> us-east-1)
	region := inst.Placement.AvailabilityZone
	if len(region) > 0 {
		region = region[:len(region)-1]
	}

	return &Server{
		ID:         inst.InstanceID,
		ProviderID: inst.InstanceID,
		Name:       name,
		Status:     status,
		Region:     region,
		Size:       inst.InstanceType,
		Image:      inst.ImageID,
		IPv4:       inst.PublicIPAddress,
		PrivateIP:  inst.PrivateIPAddress,
		CreatedAt:  launchTime,
	}
}

// MarshalJSON provides custom JSON serialization for the provider.
func (p *AWSProvider) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]string{
		"name":   "aws",
		"region": p.region,
	})
}
