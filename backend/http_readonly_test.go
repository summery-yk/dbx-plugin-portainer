package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/summery-yk/dbx-plugin-portainer/backend/mcp"
)

func TestSessionReadUsesGetAndExpectedCredentialHeader(t *testing.T) {
	var calls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		if got := r.Header.Get("X-API-Key"); got != "api-key-value" {
			t.Errorf("X-API-Key = %q", got)
		}
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("unexpected Authorization header %q", got)
		}
		_, _ = w.Write([]byte(`{"Version":"2.45.0"}`))
	}))
	defer server.Close()

	target := &session{baseURL: server.URL, token: "api-key-value", client: server.Client()}
	if _, pluginError := target.get("/api/system/status", nil); pluginError != nil {
		t.Fatalf("get returned error: %+v", pluginError)
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
}

func TestSessionReadUsesBearerOnlyForJWT(t *testing.T) {
	const jwt = "eyJfake.payload.signature"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer "+jwt {
			t.Errorf("Authorization = %q", got)
		}
		if got := r.Header.Get("X-API-Key"); got != "" {
			t.Errorf("unexpected X-API-Key header %q", got)
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	target := &session{baseURL: server.URL, token: jwt, client: server.Client()}
	if _, pluginError := target.get("/api/system/status", nil); pluginError != nil {
		t.Fatalf("get returned error: %+v", pluginError)
	}
}

func TestMCPToolUsesLifecycleRuntimeAndReturnsWhitelistedSystemData(t *testing.T) {
	var methods []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		methods = append(methods, r.Method)
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		if got := r.Header.Get("X-API-Key"); got != "test-api-token" {
			t.Errorf("X-API-Key = %q", got)
		}
		switch r.URL.Path {
		case "/api/system/status":
			_, _ = w.Write([]byte(`{"Version":"2.45.0","Secret":"must-not-leak-status"}`))
		case "/api/system/info":
			_, _ = w.Write([]byte(`{"platform":"linux","agents":2,"edgeAgents":1,"Database":"must-not-leak-db"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	instance := &plugin{sessions: map[string]*session{}, tools: mcp.NewRegistry()}
	result, err := instance.toolSystemInfo(mcp.Context{Lifecycle: lifecycleForServer(t, server.URL, "conn-system")})
	if err != nil {
		t.Fatalf("toolSystemInfo returned error: %v", err)
	}
	encoded, _ := json.Marshal(result)
	text := string(encoded)
	for _, forbidden := range []string{"test-api-token", "must-not-leak", "Database"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("MCP response leaked %q: %s", forbidden, text)
		}
	}
	if !strings.Contains(text, `"version":"2.45.0"`) || !strings.Contains(text, `"agents":2`) {
		t.Fatalf("unexpected system info response: %s", text)
	}
	if len(methods) != 2 || methods[0] != http.MethodGet || methods[1] != http.MethodGet {
		t.Fatalf("requests = %#v, want two GET requests", methods)
	}
}

func TestMCPStackToolDoesNotReturnStackSecrets(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		if r.URL.Path != "/api/stacks" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`[{
			"Id":7,
			"Name":"payments",
			"EndpointId":11,
			"Type":2,
			"Status":1,
			"EntryPoint":"compose.yaml",
			"Env":[{"name":"DB_PASSWORD","value":"must-not-leak-env"}],
			"AutoUpdate":{"Webhook":"must-not-leak-webhook"},
			"GitConfig":{"Password":"must-not-leak-git"},
			"ProjectPath":"/srv/private/must-not-leak-path",
			"StackFileContent":"must-not-leak-compose"
		}]`))
	}))
	defer server.Close()

	instance := &plugin{sessions: map[string]*session{}, tools: mcp.NewRegistry()}
	result, err := instance.toolListPortainerStacks(mcp.Context{
		Lifecycle: lifecycleForServer(t, server.URL, "conn-stacks"),
		Arguments: map[string]any{"environmentId": float64(11), "type": "compose", "status": "active"},
	})
	if err != nil {
		t.Fatalf("toolListPortainerStacks returned error: %v", err)
	}
	encoded, _ := json.Marshal(result)
	text := string(encoded)
	for _, forbidden := range []string{"must-not-leak", "ProjectPath", "StackFileContent"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("stack response leaked %q: %s", forbidden, text)
		}
	}
	if !strings.Contains(text, `"id":7`) || !strings.Contains(text, `"envKeys":["DB_PASSWORD"]`) {
		t.Fatalf("unexpected safe stack response: %s", text)
	}
}

func TestFetchContainerLogsBuildsReadOnlyFilteredRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		switch r.URL.Path {
		case "/api/endpoints/11":
			_, _ = w.Write([]byte(`{"Id":11,"Type":1,"Status":1,"Name":"prod"}`))
		case "/api/endpoints/11/docker/containers/abc123/logs":
			query := r.URL.Query()
			if query.Get("stdout") != "1" || query.Has("stderr") || query.Get("tail") != "50" || query.Get("since") != "3600" || query.Get("timestamps") != "1" || query.Get("previous") != "1" {
				t.Errorf("unexpected log query: %s", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte("first line\n第二行\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	instance := &plugin{sessions: map[string]*session{}, tools: mcp.NewRegistry()}
	target := &session{baseURL: server.URL, token: "test-token", client: server.Client()}
	instance.sessions["conn-logs"] = target
	result, pluginError := instance.fetchContainerLogText(map[string]any{
		"connectionId": "conn-logs",
		"endpointId":   float64(11),
		"containerId":  "abc123",
		"tail":         float64(50),
		"since":        "3600",
		"stream":       "stdout",
		"timestamps":   true,
		"previous":     true,
	}, mcpFetchLogBytes)
	if pluginError != nil {
		t.Fatalf("fetchContainerLogText returned error: %+v", pluginError)
	}
	payload := result.(map[string]any)
	if text, _ := payload["text"].(string); text != "first line\n第二行\n" {
		t.Fatalf("log text = %q", text)
	}
}

func TestRegisteredMCPToolsAreAllConnectionBoundAndReadOnly(t *testing.T) {
	instance := &plugin{sessions: map[string]*session{}, tools: mcp.NewRegistry()}
	instance.registerMCPTools(instance.tools)
	names := instance.tools.Names()
	if len(names) != 23 {
		t.Fatalf("registered tool count = %d, want 23", len(names))
	}
	listed := instance.tools.List()["tools"].([]map[string]any)
	for _, tool := range listed {
		name := toStr(tool["name"])
		schema := tool["inputSchema"].(map[string]any)
		properties := schema["properties"].(map[string]any)
		if _, exists := properties["connectionId"]; !exists {
			t.Errorf("tool %s does not declare connectionId", name)
		}
		annotations := tool["annotations"].(map[string]any)
		if annotations["readOnlyHint"] != true || annotations["destructiveHint"] != false {
			t.Errorf("tool %s has non-read-only annotations: %#v", name, annotations)
		}
	}
	encoded, _ := json.Marshal(instance.tools.List())
	if strings.Contains(string(encoded), "connection_secrets") {
		t.Fatal("MCP tool schemas exposed lifecycle secrets")
	}
}

func lifecycleForServer(t *testing.T, rawURL, connectionID string) map[string]any {
	t.Helper()
	parsed, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	host, portText, err := net.SplitHostPort(parsed.Host)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]any{
		"provider": map[string]any{"id": pluginID},
		"connection": map[string]any{
			"id":                 connectionID,
			"host":               "saved.portainer.invalid",
			"port":               float64(9443),
			"external_config":    map[string]any{"protocol": parsed.Scheme, "tls_verify": false},
			"connection_secrets": map[string]any{"api_token": "test-api-token"},
		},
		"runtime": map[string]any{"host": host, "port": port},
	}
}

func TestSafeKubernetesSnapshotExcludesArbitraryMetadata(t *testing.T) {
	raw := map[string]any{
		"metadata": map[string]any{
			"name": "pod-a", "namespace": "prod", "uid": "uid-1", "resourceVersion": "12",
			"labels":      map[string]any{"app": "must-not-leak-label-value"},
			"annotations": map[string]any{"password": "must-not-leak-annotation"},
		},
		"spec": map[string]any{"containers": []any{map[string]any{"env": []any{map[string]any{"value": "must-not-leak-env"}}}}},
	}
	item := safeKubernetesMeta(raw)
	encoded, _ := json.Marshal(item)
	text := string(encoded)
	for _, forbidden := range []string{"must-not-leak", "password"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("safe Kubernetes metadata leaked %q: %s", forbidden, fmt.Sprint(text))
		}
	}
}
