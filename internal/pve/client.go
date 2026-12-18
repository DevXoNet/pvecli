// Copyright 2025 DevXo part of vByte Ltd
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package pve

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"pvecli/config"
)

// Client represents a Proxmox VE API client
type Client struct {
	BaseURL  string
	TokenID  string
	Secret   string
	Insecure bool
	Debug    bool
	client   *http.Client
	initErr  error
}

// NewClient creates a new Proxmox API client
func NewClient(cfg *config.Config) *Client {
	cluster, err := config.GetCurrentCluster()
	if err != nil {
		if cfg.APIURL != "" && cfg.TokenID != "" && cfg.TokenSecret != "" {
			cluster = &config.ClusterConfig{
				APIURL:             cfg.APIURL,
				TokenID:            cfg.TokenID,
				TokenSecret:        cfg.TokenSecret,
				InsecureSkipVerify: cfg.InsecureSkipVerify,
			}
		} else {
			return &Client{initErr: fmt.Errorf("failed to get cluster config: %w", err)}
		}
	}

	tlsConfig := &tls.Config{InsecureSkipVerify: cluster.InsecureSkipVerify}
	if cluster.CACert != "" && !cluster.InsecureSkipVerify {
		pool, err := loadCAPool(config.ExpandHome(cluster.CACert))
		if err != nil {
			return &Client{initErr: err}
		}
		tlsConfig.RootCAs = pool
	}
	if cluster.InsecureSkipVerify {
		warnInsecureOnce.Do(func() {
			_, _ = fmt.Fprintf(warnWriter, "Warning: TLS certificate verification is disabled for environment %q (insecure_skip_verify: true). "+
				"Set ca_cert to a copy of the cluster CA (/etc/pve/pve-root-ca.pem) instead.\n", config.GetCurrentEnvironment())
		})
	}
	warnTransportRisks(cluster.APIURL, cluster.InsecureSkipVerify)
	// Proxy settings (HTTPS_PROXY, NO_PROXY) are honoured like other Go tools.
	tr := &http.Transport{
		Proxy:           http.ProxyFromEnvironment,
		TLSClientConfig: tlsConfig,
	}
	return &Client{
		BaseURL:  cluster.APIURL,
		TokenID:  cluster.TokenID,
		Secret:   cluster.TokenSecret,
		Insecure: cluster.InsecureSkipVerify,
		Debug:    config.Debug(),
		client:   &http.Client{Timeout: 20 * time.Second, Transport: tr},
	}
}

var (
	warnWriter       io.Writer = os.Stderr
	warnInsecureOnce sync.Once
)

var (
	warnTransportOnce sync.Once
	// proxyForURL is the proxy the transport uses (Go reads the environment
	// once per process; tests replace this function).
	proxyForURL = func(u *url.URL) (*url.URL, error) {
		return http.ProxyFromEnvironment(&http.Request{URL: u})
	}
)

// warnTransportRisks warns when the API token would be readable by others:
// a plain http:// API URL sends it unencrypted (except to the local host),
// and without certificate checks a TLS-inspecting proxy from HTTPS_PROXY
// can read it.
func warnTransportRisks(apiURL string, insecure bool) {
	parsed, err := url.Parse(apiURL)
	if err != nil {
		return
	}
	warnTransportOnce.Do(func() {
		host := parsed.Hostname()
		ip := net.ParseIP(host)
		local := host == "localhost" || (ip != nil && ip.IsLoopback())
		if parsed.Scheme == "http" && !local {
			_, _ = fmt.Fprintf(warnWriter, "Warning: api_url uses http://; the API token is sent unencrypted to %s. Use https://.\n", host)
		}
		if !insecure && parsed.Scheme != "http" {
			return
		}
		// Without certificate checks (or without TLS at all) a proxy taken
		// from the environment can read the token.
		proxy, err := proxyForURL(parsed)
		if err == nil && proxy != nil {
			_, _ = fmt.Fprintf(warnWriter, "Warning: requests go through the proxy %s without certificate checks; the proxy can read the API token. Set NO_PROXY=%s, or use https:// with ca_cert.\n", proxy.Redacted(), host)
		}
	})
}

// loadCAPool returns the system CAs plus the certificates in a PEM file.
func loadCAPool(path string) (*x509.CertPool, error) {
	pem, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read ca_cert: %w", err)
	}
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if !pool.AppendCertsFromPEM(pem) {
		return nil, fmt.Errorf("ca_cert %s contains no PEM certificate", path)
	}
	return pool, nil
}

// doRequest performs HTTP request
func (c *Client) doRequest(method, path string, target interface{}) error {
	if c.initErr != nil {
		return c.initErr
	}
	c.debugf("DEBUG: %s %s%s\n", method, c.BaseURL, redactPath(path))
	requestURL := fmt.Sprintf("%s%s", c.BaseURL, path)
	req, err := http.NewRequest(method, requestURL, nil)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Authorization", fmt.Sprintf("PVEAPIToken=%s=%s", c.TokenID, c.Secret))

	resp, err := c.client.Do(req)
	// A read that timed out is sent once more: GET changes nothing, and a
	// node that is briefly busy should not fail the whole command. Requests
	// that change state are never repeated.
	if err != nil && method == http.MethodGet && isTimeout(err) {
		c.debugf("DEBUG: retrying %s %s after timeout\n", method, redactPath(path))
		resp, err = c.client.Do(req)
	}
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
		body = scrubSecrets(body, queryValues(path))
		c.debugf("DEBUG: Response Status: %d\nDEBUG: Response Body: %s\n", resp.StatusCode, redactBody(string(body)))

		if friendly := friendlyStatusError(path, apiErrorMessage(body)); friendly != nil {
			return friendly
		}
		return apiError(resp.Status, method, path, body)
	}

	if target != nil {
		return decodeLimited(resp.Body, target)
	}
	return nil
}

// doRequestWithData performs HTTP request with form data
func (c *Client) doRequestWithData(method, path string, data map[string]string, target interface{}) error {
	if c.initErr != nil {
		return c.initErr
	}
	c.debugf("DEBUG: %s %s%s with data: %v\n", method, c.BaseURL, redactPath(path), RedactForm(data))

	requestURL := fmt.Sprintf("%s%s", c.BaseURL, path)

	formData := url.Values{}
	for k, v := range data {
		formData.Set(k, v)
	}

	req, err := http.NewRequest(method, requestURL, strings.NewReader(formData.Encode()))
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}

	req.Header.Set("Authorization", fmt.Sprintf("PVEAPIToken=%s=%s", c.TokenID, c.Secret))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBodyBytes))
		// Proxmox VE may quote a rejected value in its message; hide the
		// values of secret parameters this request sent.
		body = scrubSecrets(body, data)
		c.debugf("DEBUG: Response Status: %d\nDEBUG: Response Body: %s\n", resp.StatusCode, redactBody(string(body)))
		if friendly := friendlyStatusError(path, apiErrorMessage(body)); friendly != nil {
			return friendly
		}
		return apiError(resp.Status, method, path, body)
	}

	if target != nil {
		return decodeLimited(resp.Body, target)
	}
	return nil
}

// maxResponseBytes bounds how much of an API response is read. A response
// that large means the request was too broad (e.g. a whole node journal);
// reading it all would exhaust memory.
var maxResponseBytes int64 = 64 << 20

const maxErrorBodyBytes = 64 << 10

// decodeLimited decodes JSON from body, failing once maxResponseBytes is passed.
func decodeLimited(body io.Reader, target interface{}) error {
	limited := &io.LimitedReader{R: body, N: maxResponseBytes + 1}
	err := json.NewDecoder(limited).Decode(target)
	if limited.N <= 0 {
		return fmt.Errorf("API response is larger than %d MiB; narrow the request (for example with a limit or time range)", maxResponseBytes>>20)
	}
	return err
}

// debugWriter receives debug output. It is stderr so that debug lines never
// mix with JSON or YAML written to stdout.
var debugWriter io.Writer = os.Stderr

func (c *Client) debugf(format string, args ...interface{}) {
	if c.Debug {
		_, _ = fmt.Fprintf(debugWriter, format, args...)
	}
}

// sensitiveFormKeys are form fields whose values must never be printed.
var sensitiveFormKeys = []string{"pass", "secret", "token", "ticket", "authkey", "encryption-key", "keyring", "private-key", "keyfile", "input-data"}

// isSensitiveKey reports whether a form, query or JSON key holds a secret.
func isSensitiveKey(key string) bool {
	lower := strings.ToLower(key)
	if lower == "otp" || lower == "totp" { // exact: "hotplug" contains "otp"
		return true
	}
	for _, sensitive := range sensitiveFormKeys {
		if strings.Contains(lower, sensitive) {
			return true
		}
	}
	return false
}

// redactPath hides the values of sensitive query parameters in a request path.
func redactPath(path string) string {
	base, rawQuery, found := strings.Cut(path, "?")
	if !found {
		return path
	}
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		return base + "?<redacted>"
	}
	for key := range values {
		if isSensitiveKey(key) {
			values.Set(key, "<redacted>")
		}
	}
	return base + "?" + values.Encode()
}

var jsonStringField = regexp.MustCompile(`"([^"\\]+)"\s*:\s*"(?:[^"\\]|\\.)*"`)

// scrubSecrets replaces the values of sensitive form fields in body. Values
// shorter than 4 bytes are left alone: they would match unrelated text and
// are no real secret anyway.
func scrubSecrets(body []byte, form map[string]string) []byte {
	out := string(body)
	for key, value := range form {
		if len(value) < 4 || !isSensitiveKey(key) {
			continue
		}
		out = strings.ReplaceAll(out, value, "<redacted>")
		// JSON-escaped form, as it appears inside the message string.
		if quoted, err := json.Marshal(value); err == nil {
			escaped := strings.Trim(string(quoted), `"`)
			out = strings.ReplaceAll(out, escaped, "<redacted>")
		}
	}
	return []byte(out)
}

// queryValues returns the query parameters of a request path, so that their
// secret values can be scrubbed from an error answer.
func queryValues(path string) map[string]string {
	_, rawQuery, ok := strings.Cut(path, "?")
	if !ok {
		return nil
	}
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		return nil
	}
	form := make(map[string]string, len(values))
	for key, list := range values {
		if len(list) > 0 {
			form[key] = list[0]
		}
	}
	return form
}

// redactBody hides sensitive JSON string fields in a response body.
func redactBody(body string) string {
	return jsonStringField.ReplaceAllStringFunc(body, func(field string) string {
		key := jsonStringField.FindStringSubmatch(field)[1]
		if isSensitiveKey(key) {
			return `"` + key + `":"<redacted>"`
		}
		return field
	})
}

// RedactForm returns a copy of a form with secret values replaced.
func RedactForm(data map[string]string) map[string]string {
	if data == nil {
		return nil
	}
	redacted := make(map[string]string, len(data))
	for key, value := range data {
		lower := strings.ToLower(key)
		for _, sensitive := range sensitiveFormKeys {
			if strings.Contains(lower, sensitive) {
				value = "<redacted>"
				break
			}
		}
		redacted[key] = value
	}
	return redacted
}

func apiErrorMessage(body []byte) string {
	var errResp struct {
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &errResp); err != nil {
		return ""
	}
	return errResp.Message
}

// isTimeout reports whether err is a network timeout.
func isTimeout(err error) bool {
	var netErr net.Error
	return errors.As(err, &netErr) && netErr.Timeout()
}

// apiError builds a readable error from a failed API response: the Proxmox
// message plus any per-parameter errors, or the HTTP status when the body has
// no message (e.g. "596 Connection timed out" from pveproxy).
func apiError(status, method, path string, body []byte) error {
	var resp struct {
		Message string            `json:"message"`
		Errors  map[string]string `json:"errors"`
	}
	_ = json.Unmarshal(body, &resp)
	message := strings.TrimSpace(resp.Message)
	if len(resp.Errors) > 0 {
		keys := make([]string, 0, len(resp.Errors))
		for key := range resp.Errors {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		details := make([]string, 0, len(keys))
		for _, key := range keys {
			details = append(details, key+": "+strings.TrimSpace(resp.Errors[key]))
		}
		message = strings.TrimSuffix(message, ".")
		if message == "" {
			message = "invalid parameters"
		}
		message += " (" + strings.Join(details, "; ") + ")"
	}
	if message == "" {
		return fmt.Errorf("%s %s failed: HTTP %s", method, path, status)
	}
	return errors.New(message)
}

// statusActionPath matches guest power-action endpoints, the only place where
// "already running" or "not running" describes the guest itself.
var statusActionPath = regexp.MustCompile(`^/nodes/[^/]+/(?:qemu|lxc)/(\d+)/status/[a-z]+$`)

// friendlyStatusError turns a power-action conflict into a FriendlyError.
// Any other message, for example "QEMU guest agent is not running", stays a
// normal error.
func friendlyStatusError(path, message string) error {
	if message == "" {
		return nil
	}
	path, _, _ = strings.Cut(path, "?")
	match := statusActionPath.FindStringSubmatch(path)
	if match == nil {
		return nil
	}
	switch {
	case strings.Contains(message, "already running"):
		return &FriendlyError{Msg: fmt.Sprintf("instance %s is already running", match[1])}
	case strings.Contains(message, "not running"):
		return &FriendlyError{Msg: fmt.Sprintf("instance %s is not running", match[1])}
	}
	return nil
}

// FriendlyError is an error that should be displayed without the 'Error:' prefix
type FriendlyError struct {
	Msg string
}

func (e *FriendlyError) Error() string {
	return e.Msg
}

// Node represents a Proxmox node
type Node struct {
	Node   string  `json:"node"`
	IP     string  `json:"ip"`
	Status string  `json:"status"`
	CPU    float64 `json:"cpu"`
	Mem    uint64  `json:"mem"`
	MaxMem uint64  `json:"maxmem"`
	Uptime int64   `json:"uptime"`
}

// Instance represents a VM or container
type Instance struct {
	VMID       int    `json:"vmid"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	MaxMem     int64  `json:"maxmem"`
	MaxDisk    int64  `json:"maxdisk"`
	CPUs       int    `json:"cpus"`
	Type       string `json:"-"`
	Template   bool   `json:"-"`
	CloudInit  bool   `json:"-"`
	GuestAgent bool   `json:"-"`
}

// UnmarshalJSON implements custom unmarshaling to handle vmid as both string and int
func (i *Instance) UnmarshalJSON(data []byte) error {
	type Alias Instance
	aux := &struct {
		VMID interface{} `json:"vmid"`
		*Alias
	}{
		Alias: (*Alias)(i),
	}

	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}

	switch v := aux.VMID.(type) {
	case string:
		vmid, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("invalid vmid string: %v", v)
		}
		i.VMID = vmid
	case float64:
		i.VMID = int(v)
	case int:
		i.VMID = v
	default:
		return fmt.Errorf("vmid has unexpected type: %T", v)
	}

	return nil
}

// VMStatus represents VM status information
type VMStatus struct {
	Name    string
	Status  string
	RawData map[string]interface{}
}

// CloneParams represents parameters for cloning a VM
type CloneParams struct {
	NewID       int
	Name        string
	Description string
	Target      string
	Pool        string
	Storage     string
	Full        bool
}

// GuestAgentIPAddress represents an IP address from guest agent
type GuestAgentIPAddress struct {
	IPAddress     string `json:"ip-address"`
	IPAddressType string `json:"ip-address-type"`
	Prefix        int    `json:"prefix"`
}

// GuestAgentNetworkInterface represents a network interface from guest agent
type GuestAgentNetworkInterface struct {
	Name            string                `json:"name"`
	HardwareAddress string                `json:"hardware-address"`
	IPAddresses     []GuestAgentIPAddress `json:"ip-addresses"`
}

// GuestAgentOSInfo represents OS information from guest agent
type GuestAgentOSInfo struct {
	Name          string `json:"name"`
	PrettyName    string `json:"pretty-name"`
	Version       string `json:"version"`
	VersionID     string `json:"version-id"`
	KernelRelease string `json:"kernel-release"`
	KernelVersion string `json:"kernel-version"`
	Machine       string `json:"machine"`
}

// GuestAgentExecResult represents result of command execution
type GuestAgentExecResult struct {
	PID      int    `json:"pid"`
	OutData  string `json:"out-data"`
	ErrData  string `json:"err-data"`
	Exited   bool   `json:"exited"`
	ExitCode int    `json:"exitcode"`
	Signal   int    `json:"signal,omitempty"`
}

// GuestAgentFSInfo represents filesystem information from guest agent
type GuestAgentFSInfo struct {
	Name       string `json:"name"`
	Mountpoint string `json:"mountpoint"`
	Type       string `json:"type"`
	TotalBytes int64  `json:"total-bytes"`
	UsedBytes  int64  `json:"used-bytes"`
}
