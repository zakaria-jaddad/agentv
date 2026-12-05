package backend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/zakaria-jaddad/agentv/internal/agentv"
)

type data struct {
	AgentId   string `json:"agentId"`
	SocketURL string `json:"socketUrl"`
}

type AuthResponse struct {
	Success    bool   `json:"success"`
	StatusCode int    `json:"statusCode"`
	Timestamp  string `json:"timestamp"`
	Path       string `json:"path"`
	Message    string `json:"message"`
	Data       data   `json:"data"`
}

type NormalizedResponse struct {
	Data json.RawMessage `json:"data"`
}

// hostIP prefers a non-loopback IPv4 address, with IPv6 as a fallback.
func hostIP() string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return ""
	}
	var ipv6 string
	for _, addr := range addrs {
		network, ok := addr.(*net.IPNet)
		if !ok || !network.IP.IsGlobalUnicast() {
			continue
		}
		if ip := network.IP.To4(); ip != nil {
			return ip.String()
		}
		if ipv6 == "" {
			ipv6 = network.IP.String()
		}
	}
	return ipv6
}

func (c *Client) Authenticate(agentv *agentv.Agentv, ctx context.Context) (*AuthResponse, error) {

	payload := map[string]any{
		"hostname":     agentv.Hostname,
		"platform":     agentv.OS,
		"architecture": agentv.Architecture,
		"token":        c.installationToken,
		"pid":          os.Getpid(),
	}
	if ip := hostIP(); ip != "" {
		payload["ip"] = ip
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal authentication payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", c.baseURL+"/api/agents/auth", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create authentication request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")

	res, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("authenticate with backend: %w", err)
	}
	defer res.Body.Close()

	var authResponse AuthResponse

	if err := json.NewDecoder(res.Body).Decode(&authResponse); err != nil {
		return nil, fmt.Errorf("decode authentication response  %w", err)
	}

	if res.StatusCode != http.StatusCreated {
		return nil, &AuthError{StatusCode: res.StatusCode, Message: authResponse.Message}
	}

	return &authResponse, nil
}

const (
	initialRetryDelay = 2 * time.Second
	maxRetryDelay     = 60 * time.Second
)

func (c *Client) AuthenticateWithRetry(agentv *agentv.Agentv, ctx context.Context) (*AuthResponse, error) {

	delay := initialRetryDelay

	for {
		auth, err := c.Authenticate(agentv, ctx)
		// Authentication succeeded
		if err == nil {
			return auth, nil
		}

		// check if permanent authentication failure
		var authErr *AuthError

		if errors.As(err, &authErr) && authErr.Permanent() {
			return nil, err
		}

		// Tempporary backend/network failure
		log.Printf("backend authentication failed: %v; retrying in %s", err, delay)

		timer := time.NewTimer(delay)

		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()

		case <-timer.C:
		}

		delay *= 2

		if delay > maxRetryDelay {
			delay = maxRetryDelay
		}

	}

}
