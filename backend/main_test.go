package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/summery-yk/dbx-plugin-portainer/backend/mcp"
)

func TestBuildSessionUsesRuntimeEndpointAndConnectionConfiguration(t *testing.T) {
	values := map[string]any{
		"provider": map[string]any{"id": pluginID},
		"connection": map[string]any{
			"id":   "conn-1",
			"host": "saved.portainer.example",
			"port": float64(9000),
			"ssl":  false,
			"external_config": map[string]any{
				"protocol":   "https",
				"tls_verify": false,
			},
			"connection_secrets": map[string]any{"api_token": "test-token"},
		},
		"runtime": map[string]any{"host": "127.0.0.1", "port": float64(18443)},
	}
	target, pluginError := buildSession(values)
	if pluginError != nil {
		t.Fatalf("buildSession returned error: %+v", pluginError)
	}
	if target.baseURL != "https://127.0.0.1:18443" {
		t.Fatalf("baseURL = %q, want runtime endpoint", target.baseURL)
	}
	if target.token != "test-token" {
		t.Fatalf("token was not read from connection_secrets")
	}
	transport, ok := target.client.Transport.(*http.Transport)
	if !ok || transport.TLSClientConfig == nil || !transport.TLSClientConfig.InsecureSkipVerify {
		t.Fatal("tls_verify=false did not configure the HTTP transport")
	}
}

func TestBuildSessionConnectionEndpointAndLegacyFallback(t *testing.T) {
	values := map[string]any{
		"connection": map[string]any{
			"id":                 "conn-1",
			"host":               "portainer.internal",
			"port":               float64(9443),
			"db_type":            "portainer",
			"connection_secrets": map[string]any{"api_token": "token"},
			"external_config":    map[string]any{"protocol": "https"},
		},
	}
	target, pluginError := buildSession(values)
	if pluginError != nil {
		t.Fatalf("buildSession returned error: %+v", pluginError)
	}
	if target.baseURL != "https://portainer.internal:9443" {
		t.Fatalf("baseURL = %q", target.baseURL)
	}

	legacy := map[string]any{
		"config": map[string]any{
			"host": "legacy.internal", "port": float64(8000), "protocol": "http", "api_token": "legacy-token", "tls_verify": false,
		},
	}
	target, pluginError = buildSession(legacy)
	if pluginError != nil {
		t.Fatalf("legacy buildSession returned error: %+v", pluginError)
	}
	if target.baseURL != "http://legacy.internal:8000" || target.token != "legacy-token" {
		t.Fatalf("legacy session = %q token=%q", target.baseURL, target.token)
	}
}

func TestBuildSessionRejectsMalformedStructuredLifecycle(t *testing.T) {
	cases := []map[string]any{
		{"connection": "invalid", "runtime": map[string]any{"host": "127.0.0.1", "port": 8000}},
		{
			"connection": map[string]any{"host": "saved", "port": float64(8000), "connection_secrets": map[string]any{"api_token": "token"}},
			"runtime":    map[string]any{"host": "127.0.0.1", "port": 1.5},
		},
		{
			"connection": map[string]any{"host": "saved", "port": float64(8000), "connection_secrets": map[string]any{"api_token": "token"}},
			"runtime":    map[string]any{"host": "127.0.0.1", "port": float64(70000)},
		},
		{
			"connection": map[string]any{"host": "saved", "port": float64(8000), "external_config": map[string]any{"tls_verify": "not-a-bool"}, "connection_secrets": map[string]any{"api_token": "token"}},
			"runtime":    map[string]any{"host": "127.0.0.1", "port": float64(8000)},
		},
	}
	for index, values := range cases {
		if _, pluginError := buildSession(values); pluginError == nil {
			t.Fatalf("case %d unexpectedly succeeded", index)
		}
	}
}

func TestMCPSessionRefreshesLifecycleCredentialsAndRuntime(t *testing.T) {
	instance := &plugin{sessions: map[string]*session{}, tools: mcp.NewRegistry()}
	first, err := instance.mcpSession(mcp.Context{Lifecycle: testLifecycle("127.0.0.1", 18081, "token-one")})
	if err != nil {
		t.Fatal(err)
	}
	second, err := instance.mcpSession(mcp.Context{Lifecycle: testLifecycle("127.0.0.1", 18082, "token-two")})
	if err != nil {
		t.Fatal(err)
	}
	if first == second || second.baseURL != "http://127.0.0.1:18082" || second.token != "token-two" {
		t.Fatalf("session did not refresh from the latest lifecycle: %#v", second)
	}
	if stored := instance.sessions["conn-test"]; stored != second {
		t.Fatal("refreshed session was not stored for the bound connection")
	}
}

func testLifecycle(host string, port int, token string) map[string]any {
	return map[string]any{
		"connection": map[string]any{
			"id":                 "conn-test",
			"host":               "saved.example",
			"port":               float64(8000),
			"external_config":    map[string]any{"protocol": "http", "tls_verify": false},
			"connection_secrets": map[string]any{"api_token": token},
		},
		"runtime": map[string]any{"host": host, "port": float64(port)},
	}
}

func TestEndpointRoutingAndSanitization(t *testing.T) {
	dockerPath, pluginError := dockerProxyPathForType(11, endpointTypeEdgeDocker, "/containers/json")
	if pluginError != nil || dockerPath != "/api/endpoints/11/docker/containers/json" {
		t.Fatalf("edge Docker path = (%q, %+v)", dockerPath, pluginError)
	}
	if _, pluginError := dockerProxyPathForType(11, endpointTypeAzure, "/containers/json"); pluginError == nil {
		t.Fatal("Azure endpoint unexpectedly accepted a Docker proxy path")
	}
	k8sPath, pluginError := kubernetesProxyPathForType(12, endpointTypeKubernetes, "/api/v1/pods")
	if pluginError != nil || k8sPath != "/api/endpoints/12/kubernetes/api/v1/pods" {
		t.Fatalf("local Kubernetes path = (%q, %+v)", k8sPath, pluginError)
	}
	agentPath, pluginError := kubernetesProxyPathForType(13, endpointTypeEdgeKubernetes, "/api/v1/pods")
	if pluginError != nil || agentPath != "/api/endpoints/13/agent/kubernetes/api/v1/pods" {
		t.Fatalf("edge Kubernetes path = (%q, %+v)", agentPath, pluginError)
	}

	raw := map[string]any{
		"Id":        float64(11),
		"Name":      "prod",
		"Type":      float64(endpointTypeDocker),
		"Status":    float64(1),
		"URL":       "https://user:password@docker.internal:2376/path?token=secret#fragment",
		"PublicURL": "https://public.internal",
		"EdgeKey":   "must-not-leak",
		"TLSConfig": map[string]any{"key": "must-not-leak"},
	}
	info := decodeEndpointInfo(raw)
	if strings.Contains(info.URL, "user") || strings.Contains(info.URL, "password") || strings.Contains(info.URL, "token") || strings.Contains(info.URL, "fragment") {
		t.Fatalf("sanitized URL still contains sensitive components: %q", info.URL)
	}
	if info.Host != "public.internal" {
		t.Fatalf("endpoint host = %q, want public.internal", info.Host)
	}
	summary := info.summary()
	if _, leaked := summary["EdgeKey"]; leaked {
		t.Fatal("safe summary exposed EdgeKey")
	}
}

func TestPickSessionDoesNotCrossExplicitConnectionIDs(t *testing.T) {
	onlySession := &session{baseURL: "http://connection-b.invalid"}
	instance := &plugin{sessions: map[string]*session{"conn-b": onlySession}}

	if target, pluginError := instance.pickSession(map[string]any{"connectionId": "conn-a"}); pluginError == nil || target != nil {
		t.Fatalf("stale explicit connection id resolved to (%#v, %+v), want an error", target, pluginError)
	}
	if target, pluginError := instance.pickSession(nil); pluginError != nil || target != onlySession {
		t.Fatalf("legacy request without connection id resolved to (%#v, %+v), want the sole session", target, pluginError)
	}

	secondSession := &session{baseURL: "http://connection-a.invalid"}
	instance.sessions["conn-a"] = secondSession
	if target, pluginError := instance.pickSession(map[string]any{"connectionId": "conn-a"}); pluginError != nil || target != secondSession {
		t.Fatalf("explicit connection id resolved to (%#v, %+v), want its own session", target, pluginError)
	}
	if target, pluginError := instance.pickSession(nil); pluginError == nil || target != nil {
		t.Fatalf("ambiguous legacy request resolved to (%#v, %+v), want an error", target, pluginError)
	}
}

func TestLogFilteringContextAndUTF8Truncation(t *testing.T) {
	logs := "INFO start\nERROR first\nINFO middle\nERROR second\nINFO end"
	options := logQueryOptions{search: "error", ignoreCase: true, contextLines: 0, maxBytes: 4096}
	response, err := shapeLogResult(logs, len(logs), false, false, options)
	if err != nil {
		t.Fatal(err)
	}
	if toInt(response["matchedLines"]) != 2 || toStr(response["logs"]) != "ERROR first\nERROR second" {
		t.Fatalf("filtered logs = %#v", response)
	}
	options.contextLines = 1
	response, err = shapeLogResult(logs, len(logs), false, false, options)
	if err != nil {
		t.Fatal(err)
	}
	if toInt(response["returnedLines"]) != 5 || toStr(response["logs"]) != logs {
		t.Fatalf("context logs = %#v", response)
	}
	options = logQueryOptions{regex: "error (first|second)", ignoreCase: true, maxBytes: 4096}
	response, err = shapeLogResult(logs, len(logs), false, false, options)
	if err != nil || toInt(response["matchedLines"]) != 2 {
		t.Fatalf("regex result = (%#v, %v)", response, err)
	}
	if _, err := shapeLogResult(logs, len(logs), false, false, logQueryOptions{regex: "[", maxBytes: 4096}); err == nil {
		t.Fatal("invalid regular expression was accepted")
	}

	logs = "alpha\nbeta\ngamma"
	response, err = shapeLogResult(logs, len(logs), false, false, logQueryOptions{maxBytes: 10})
	if err != nil {
		t.Fatal(err)
	}
	if toStr(response["logs"]) != "beta\ngamma" || response["outputTruncated"] != true {
		t.Fatalf("output truncation = %#v", response)
	}
	response, err = shapeLogResult("alpha\nbeta\n界界界", 999, false, false, logQueryOptions{maxBytes: 8})
	if err != nil || response["partialFirstLine"] != true || len(toStr(response["logs"])) > 8 {
		t.Fatalf("partial latest line = (%#v, %v)", response, err)
	}
	if got := truncateUTF8Tail("你好世界", 8); got != "世界" {
		t.Fatalf("truncateUTF8Tail = %q, want 世界", got)
	}
}
