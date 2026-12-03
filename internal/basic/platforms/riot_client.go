package platforms

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/tidwall/gjson"
)

// RiotLockfile is the Riot Client / League Client lockfile:
// "<name>:<pid>:<port>:<password>:<protocol>".
type RiotLockfile struct {
	Port     int
	Password string
	Protocol string
}

func ParseRiotLockfile(data string) (RiotLockfile, error) {
	parts := strings.Split(strings.TrimSpace(data), ":")
	if len(parts) < 5 {
		return RiotLockfile{}, fmt.Errorf("riot lockfile: expected 5 fields, got %d", len(parts))
	}
	port, err := strconv.Atoi(strings.TrimSpace(parts[2]))
	if err != nil || port <= 0 || port > 65535 {
		return RiotLockfile{}, fmt.Errorf("riot lockfile: invalid port")
	}
	password := strings.TrimSpace(parts[3])
	if password == "" {
		return RiotLockfile{}, fmt.Errorf("riot lockfile: empty password")
	}
	protocol := strings.ToLower(strings.TrimSpace(parts[4]))
	if protocol != "https" && protocol != "http" {
		return RiotLockfile{}, fmt.Errorf("riot lockfile: unsupported protocol %q", protocol)
	}
	return RiotLockfile{Port: port, Password: password, Protocol: protocol}, nil
}

// RiotClientAPIValue reads a string from the running Riot Client's local API.
//
// lockfilePath is the client's Config\lockfile, endpoint a path such as
// "/chat/v1/me", and jsonPath a gjson path into the response. When expectPUUID
// is non-empty the response's "puuid" must match it: the live client may be
// signed in as a different account than the one the value is being read for.
//
// The local API serves a Riot-signed certificate for "127.0.0.1"; it is only
// reachable on loopback and gated by the lockfile password, so the TLS chain is
// not verified.
func RiotClientAPIValue(ctx context.Context, lockfilePath, endpoint, jsonPath, expectPUUID string) (string, error) {
	raw, err := os.ReadFile(lockfilePath)
	if err != nil {
		return "", fmt.Errorf("riot client not running: %w", err)
	}
	lock, err := ParseRiotLockfile(string(raw))
	clear(raw)
	if err != nil {
		return "", err
	}
	endpoint = "/" + strings.TrimLeft(strings.TrimSpace(endpoint), "/")
	url := lock.Protocol + "://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(lock.Port)) + endpoint

	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.SetBasicAuth("riot", lock.Password)
	req.Header.Set("Accept", "application/json")

	client := &http.Client{
		Transport: &http.Transport{
			Proxy:           nil,
			TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, //nolint:gosec // loopback-only, lockfile-authenticated
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("riot client api %s: %w", endpoint, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("riot client api %s: HTTP %d", endpoint, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("riot client api %s: %w", endpoint, err)
	}
	if !gjson.ValidBytes(body) {
		return "", fmt.Errorf("riot client api %s: invalid JSON", endpoint)
	}
	if expect := strings.TrimSpace(expectPUUID); expect != "" {
		if got := strings.TrimSpace(gjson.GetBytes(body, "puuid").String()); !strings.EqualFold(got, expect) {
			return "", fmt.Errorf("riot client api %s: signed in as a different account", endpoint)
		}
	}
	res := gjson.GetBytes(body, jsonPath)
	if !res.Exists() || res.Type == gjson.Null || res.IsObject() || res.IsArray() {
		return "", fmt.Errorf("riot client api %s: %q missing", endpoint, jsonPath)
	}
	value := strings.TrimSpace(res.String())
	if value == "" {
		return "", fmt.Errorf("riot client api %s: %q empty", endpoint, jsonPath)
	}
	return value, nil
}
