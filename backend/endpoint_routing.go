package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	dbxpluginsdk "github.com/t8y2/dbx/plugins/sdk/go/dbx-plugin-sdk"
)

// endpointInfo is the safe, shared view of a Portainer environment used for
// routing and MCP responses. Raw maps are kept only in memory so fields such
// as EdgeKey, TLS settings, access policies and snapshots never leak by
// accident.
type endpointInfo struct {
	ID              int
	Name            string
	Type            int
	TypeLabel       string
	Platform        string
	Status          int
	Online          bool
	URL             string
	PublicURL       string
	Host            string
	ContainerEngine string
}

func endpointPlatform(endpointType int) string {
	switch endpointType {
	case endpointTypeDocker, endpointTypeAgentDocker, endpointTypeEdgeDocker:
		return "docker"
	case endpointTypeKubernetes, endpointTypeAgentKubernetes, endpointTypeEdgeKubernetes:
		return "kubernetes"
	case endpointTypeAzure:
		return "azure"
	default:
		return "unknown"
	}
}

func endpointTypeLabel(endpointType int) string {
	switch endpointType {
	case endpointTypeDocker:
		return "Docker"
	case endpointTypeAgentDocker:
		return "Agent on Docker"
	case endpointTypeAzure:
		return "Azure"
	case endpointTypeEdgeDocker:
		return "Edge Agent on Docker"
	case endpointTypeKubernetes:
		return "Kubernetes (local)"
	case endpointTypeAgentKubernetes:
		return "Agent on Kubernetes"
	case endpointTypeEdgeKubernetes:
		return "Edge Agent on Kubernetes"
	default:
		return "Unknown"
	}
}

func decodeEndpointInfo(raw map[string]any) endpointInfo {
	endpointType := toInt(raw["Type"])
	status := toInt(raw["Status"])
	return endpointInfo{
		ID:              toInt(raw["Id"]),
		Name:            toStr(raw["Name"]),
		Type:            endpointType,
		TypeLabel:       endpointTypeLabel(endpointType),
		Platform:        endpointPlatform(endpointType),
		Status:          status,
		Online:          status == 1,
		URL:             sanitizeEndpointURL(toStr(raw["URL"])),
		PublicURL:       sanitizeEndpointURL(toStr(raw["PublicURL"])),
		Host:            endpointHost(raw),
		ContainerEngine: toStr(raw["ContainerEngine"]),
	}
}

// sanitizeEndpointURL removes user-info, query strings and fragments that can
// contain credentials while preserving the operator-facing host address.
func sanitizeEndpointURL(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return trimmed
	}
	hasScheme := strings.Contains(trimmed, "://")
	parseValue := trimmed
	if !hasScheme {
		parseValue = "http://" + parseValue
	}
	parsed, err := url.Parse(parseValue)
	if err != nil {
		return ""
	}
	parsed.User = nil
	parsed.RawQuery = ""
	parsed.ForceQuery = false
	parsed.Fragment = ""
	result := parsed.String()
	if !hasScheme {
		result = strings.TrimPrefix(result, "http://")
	}
	return result
}

func (info endpointInfo) summary() map[string]any {
	result := map[string]any{
		"id":        info.ID,
		"name":      info.Name,
		"type":      info.Type,
		"typeLabel": info.TypeLabel,
		"platform":  info.Platform,
		"status":    info.Status,
		"online":    info.Online,
		"url":       info.URL,
		"publicUrl": info.PublicURL,
		"host":      info.Host,
	}
	if info.ContainerEngine != "" {
		result["containerEngine"] = info.ContainerEngine
	}
	return result
}

// endpointDetails reads one endpoint and reduces it to endpointInfo. Snapshot
// data is explicitly excluded unless a caller needs the safe summary.
func endpointDetails(target *session, endpointID int, includeSnapshot bool) (map[string]any, endpointInfo, *dbxpluginsdk.PluginError) {
	query := url.Values{}
	query.Set("excludeSnapshot", "true")
	if includeSnapshot {
		query.Set("excludeSnapshot", "false")
	}
	body, pluginError := target.get(fmt.Sprintf("/api/endpoints/%d", endpointID), query)
	if pluginError != nil {
		return nil, endpointInfo{}, pluginError
	}
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil || raw == nil {
		return nil, endpointInfo{}, dbxpluginsdk.NewError(-32000, "Unexpected response from the Portainer endpoint API")
	}
	info := decodeEndpointInfo(raw)
	if info.ID == 0 {
		info.ID = endpointID
	}
	return raw, info, nil
}

// endpointHostFor resolves the sanitized operator-facing host used by the
// overview MCP tool without exposing the endpoint's raw configuration.
func (p *plugin) endpointHostFor(target *session, endpointID int) string {
	_, info, pluginError := endpointDetails(target, endpointID, false)
	if pluginError != nil {
		return ""
	}
	return info.Host
}

func endpointType(target *session, endpointID int) (int, *dbxpluginsdk.PluginError) {
	_, info, pluginError := endpointDetails(target, endpointID, false)
	if pluginError != nil {
		return 0, pluginError
	}
	return info.Type, nil
}

func isKubernetesEndpoint(target *session, endpointID int) (bool, *dbxpluginsdk.PluginError) {
	endpointTypeValue, pluginError := endpointType(target, endpointID)
	if pluginError != nil {
		return false, pluginError
	}
	return endpointPlatform(endpointTypeValue) == "kubernetes", nil
}

func requireEndpointPlatform(target *session, endpointID int, platform string) (endpointInfo, *dbxpluginsdk.PluginError) {
	_, info, pluginError := endpointDetails(target, endpointID, false)
	if pluginError != nil {
		return endpointInfo{}, pluginError
	}
	if info.Platform != platform {
		return endpointInfo{}, dbxpluginsdk.NewError(
			-32602,
			fmt.Sprintf("environment %d (%s) is %s, but this operation requires a %s environment", endpointID, info.Name, info.TypeLabel, platform),
		)
	}
	return info, nil
}

func normalizeProxySuffix(suffix string) string {
	if strings.HasPrefix(suffix, "/") {
		return suffix
	}
	return "/" + suffix
}

// dockerProxyPathForType returns the Portainer gateway path for a known Docker
// endpoint type. Portainer's endpoint proxy accepts /docker for direct,
// agent and edge Docker environments and chooses the upstream transport from
// the stored endpoint configuration.
func dockerProxyPathForType(endpointID, endpointTypeValue int, suffix string) (string, *dbxpluginsdk.PluginError) {
	switch endpointTypeValue {
	case endpointTypeDocker, endpointTypeAgentDocker, endpointTypeEdgeDocker:
		return fmt.Sprintf("/api/endpoints/%d/docker%s", endpointID, normalizeProxySuffix(suffix)), nil
	case endpointTypeAzure:
		return "", dbxpluginsdk.NewError(
			-32602,
			fmt.Sprintf("environment %d is %s; Docker proxy operations are not supported for Azure environments", endpointID, endpointTypeLabel(endpointTypeValue)),
		)
	default:
		return "", dbxpluginsdk.NewError(
			-32602,
			fmt.Sprintf("environment %d is %s, but this operation requires a Docker environment", endpointID, endpointTypeLabel(endpointTypeValue)),
		)
	}
}

// dockerProxyPath resolves the endpoint type, then returns the Docker proxy
// path for direct, agent and edge Docker environments.
func dockerProxyPath(target *session, endpointID int, suffix string) (string, *dbxpluginsdk.PluginError) {
	endpointTypeValue, pluginError := endpointType(target, endpointID)
	if pluginError != nil {
		return "", pluginError
	}
	return dockerProxyPathForType(endpointID, endpointTypeValue, suffix)
}

// kubernetesProxyPathForType applies the proxy prefix used by Portainer's
// endpoint proxy: local Kubernetes uses /kubernetes, while agent and edge
// Kubernetes environments use /agent/kubernetes.
func kubernetesProxyPathForType(endpointID, endpointTypeValue int, suffix string) (string, *dbxpluginsdk.PluginError) {
	prefix := ""
	switch endpointTypeValue {
	case endpointTypeKubernetes:
		prefix = "kubernetes"
	case endpointTypeAgentKubernetes, endpointTypeEdgeKubernetes:
		prefix = "agent/kubernetes"
	default:
		return "", dbxpluginsdk.NewError(
			-32602,
			fmt.Sprintf("environment %d is %s, but this operation requires a Kubernetes environment", endpointID, endpointTypeLabel(endpointTypeValue)),
		)
	}
	return fmt.Sprintf("/api/endpoints/%d/%s%s", endpointID, prefix, normalizeProxySuffix(suffix)), nil
}

// kubernetesProxyPath resolves the endpoint type, then returns the matching
// Kubernetes API proxy path.
func kubernetesProxyPath(target *session, endpointID int, suffix string) (string, *dbxpluginsdk.PluginError) {
	endpointTypeValue, pluginError := endpointType(target, endpointID)
	if pluginError != nil {
		return "", pluginError
	}
	return kubernetesProxyPathForType(endpointID, endpointTypeValue, suffix)
}
