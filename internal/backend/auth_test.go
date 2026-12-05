package backend

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/zakaria-jaddad/agentv/internal/agentv"
)

func TestAuthenticateMatchesBackendContract(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/agents/auth" {
			t.Errorf("authentication request = %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		want := map[string]any{
			"token":        "test-token",
			"hostname":     "host",
			"platform":     "linux",
			"architecture": "amd64",
			"pid":          float64(os.Getpid()),
		}
		if ip := hostIP(); ip != "" {
			want["ip"] = ip
		}
		if !maps.Equal(payload, want) {
			t.Errorf("authentication payload = %v, want %v", payload, want)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(map[string]any{
			"success": true, "statusCode": http.StatusCreated,
			"data": map[string]any{"agentId": "00000000-0000-4000-8000-000000000007", "socketUrl": "http://backend/agents"},
		})
	}))
	defer server.Close()
	c := NewClient(server.URL, "test-token")
	response, err := c.Authenticate(&agentv.Agentv{Name: "agent", Hostname: "host", OS: "linux", Architecture: "amd64"}, context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if response.Data.AgentId != "00000000-0000-4000-8000-000000000007" || response.Data.SocketURL != "http://backend/agents" {
		t.Fatalf("unexpected authentication response: %+v", response.Data)
	}
}
