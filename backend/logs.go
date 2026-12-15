package main

import (
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	dbxpluginsdk "github.com/t8y2/dbx/plugins/sdk/go/dbx-plugin-sdk"
)

// fetchContainerLogText reads one container log source and applies the workbench
// byte cap. MCP callers pass a larger cap, then filter the complete text before
// applying their own response limit.
func (p *plugin) fetchContainerLogText(values map[string]any, maxBytes int) (any, *dbxpluginsdk.PluginError) {
	target, pluginError := p.pickSession(values)
	if pluginError != nil {
		return nil, pluginError
	}
	endpointID := toInt(values["endpointId"])
	containerID := toStr(values["containerId"])
	if endpointID == 0 || containerID == "" {
		return nil, dbxpluginsdk.NewError(-32602, "Missing endpointId or containerId")
	}
	tail := toInt(values["tail"])
	if tail <= 0 {
		tail = defaultLogTail
	}
	if tail > maxLogTail {
		tail = maxLogTail
	}
	stream := strings.ToLower(toStr(values["stream"]))
	if stream == "" {
		stream = "both"
	}
	if stream != "both" && stream != "stdout" && stream != "stderr" {
		return nil, dbxpluginsdk.NewError(-32602, "stream must be one of: both, stdout, stderr")
	}
	_, endpoint, pluginError := endpointDetails(target, endpointID, false)
	if pluginError != nil {
		return nil, pluginError
	}
	if endpoint.Platform == "kubernetes" {
		if stream != "both" {
			return nil, dbxpluginsdk.NewError(-32602, "Kubernetes logs do not expose a stdout/stderr stream selector; use stream=both")
		}
		return fetchKubernetesLogText(target, endpointID, containerID, tail, values, maxBytes)
	}

	query := url.Values{}
	if stream == "both" || stream == "stdout" {
		query.Set("stdout", "1")
	}
	if stream == "both" || stream == "stderr" {
		query.Set("stderr", "1")
	}
	query.Set("tail", strconv.Itoa(tail))
	if toBool(values["timestamps"]) {
		query.Set("timestamps", "1")
	}
	if toBool(values["previous"]) {
		query.Set("previous", "1")
	}
	if since := resolveSince(values); since != "" {
		query.Set("since", since)
	}
	path, pluginError := dockerProxyPathForType(endpointID, endpoint.Type, fmt.Sprintf("containers/%s/logs", url.PathEscape(containerID)))
	if pluginError != nil {
		return nil, pluginError
	}
	body, pluginError := target.get(path, query)
	if pluginError != nil {
		if toBool(values["previous"]) && strings.Contains(pluginError.Message, "HTTP 400") {
			return previousLogsUnavailable(), nil
		}
		return nil, pluginError
	}
	return finishLogText(decodeDockerLogs(body), len(body), maxBytes), nil
}

func fetchKubernetesLogText(target *session, endpointID int, containerID string, tail int, values map[string]any, maxBytes int) (any, *dbxpluginsdk.PluginError) {
	namespace, podName, containerName, ok := decodeK8sContainerID(containerID)
	if !ok {
		return nil, dbxpluginsdk.NewError(-32602, "Container id is not a Kubernetes pod container")
	}
	query := url.Values{}
	query.Set("container", containerName)
	query.Set("tailLines", strconv.Itoa(tail))
	if toBool(values["previous"]) {
		query.Set("previous", "true")
	}
	if toBool(values["timestamps"]) {
		query.Set("timestamps", "true")
	}
	if since := toStr(values["since"]); since != "" {
		if seconds, err := strconv.ParseInt(since, 10, 64); err == nil && seconds > 0 {
			query.Set("sinceSeconds", strconv.FormatInt(seconds, 10))
		} else {
			query.Set("sinceTime", since)
		}
	} else {
		switch strings.ToLower(toStr(values["range"])) {
		case "1h":
			query.Set("sinceSeconds", "3600")
		case "24h":
			query.Set("sinceSeconds", "86400")
		case "7d":
			query.Set("sinceSeconds", "604800")
		}
	}
	path, pluginError := kubernetesPodLogPath(target, endpointID, namespace, podName)
	if pluginError != nil {
		return nil, pluginError
	}
	body, pluginError := target.get(path, query)
	if pluginError != nil {
		if toBool(values["previous"]) && strings.Contains(pluginError.Message, "HTTP 400") {
			return previousLogsUnavailable(), nil
		}
		return nil, pluginError
	}
	return finishLogText(string(body), len(body), maxBytes), nil
}

func previousLogsUnavailable() map[string]any {
	return map[string]any{
		"text":      "Previous container logs are not available for this container.",
		"bytes":     0,
		"truncated": false,
		"notice":    true,
	}
}

func finishLogText(text string, rawBytes, maxBytes int) map[string]any {
	truncated := false
	if maxBytes > 0 && len(text) > maxBytes {
		text = truncateUTF8Tail(text, maxBytes)
		truncated = true
	}
	return map[string]any{"text": text, "bytes": rawBytes, "truncated": truncated}
}

// truncateUTF8Tail keeps the newest suffix without splitting a UTF-8 rune.
func truncateUTF8Tail(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if len(value) <= limit {
		return value
	}
	start := len(value) - limit
	for start < len(value) && !utf8.RuneStart(value[start]) {
		start++
	}
	return value[start:]
}
