package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	dbxpluginsdk "github.com/t8y2/dbx/plugins/sdk/go/dbx-plugin-sdk"
)

const (
	defaultResourceLimit = 100
	maxResourceLimit     = 500
)

var kubernetesNamespacePattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)

func (s *session) getJSON(path string, query url.Values, destination any, apiName string) *dbxpluginsdk.PluginError {
	body, pluginError := s.get(path, query)
	if pluginError != nil {
		return pluginError
	}
	if err := json.Unmarshal(body, destination); err != nil {
		return dbxpluginsdk.NewError(-32000, "Unexpected response from the "+apiName+" API")
	}
	return nil
}

func resourceLimit(values map[string]any) int {
	limit := toInt(values["limit"])
	if limit <= 0 {
		return defaultResourceLimit
	}
	if limit > maxResourceLimit {
		return maxResourceLimit
	}
	return limit
}

func pageResourceItems(items []map[string]any, limit int) ([]map[string]any, int, bool) {
	total := len(items)
	if limit > 0 && len(items) > limit {
		return items[:limit], total, true
	}
	return items, total, false
}

func resourceListResponse(items []map[string]any, key string, limit int) map[string]any {
	returned, total, truncated := pageResourceItems(items, limit)
	response := map[string]any{
		"total":     total,
		"returned":  len(returned),
		"truncated": truncated,
		key:         returned,
	}
	if truncated {
		response["note"] = fmt.Sprintf("结果已截断到 %d 条，可用过滤条件或更小的 limit 缩小范围", limit)
	}
	return response
}

func nestedArray(value any) []any {
	items, _ := value.([]any)
	return items
}

func stringList(value any) []string {
	switch typed := value.(type) {
	case []string:
		return typed
	case []any:
		items := make([]string, 0, len(typed))
		for _, item := range typed {
			if text := toStr(item); text != "" {
				items = append(items, text)
			}
		}
		return items
	}
	return []string{}
}

func stringMap(value any) map[string]string {
	raw := nestedMap(value)
	if len(raw) == 0 {
		return map[string]string{}
	}
	result := make(map[string]string, len(raw))
	for key, item := range raw {
		result[key] = toStr(item)
	}
	return result
}

func mapKeys(value any) []string {
	raw := nestedMap(value)
	keys := make([]string, 0, len(raw))
	for key := range raw {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func optionalBoolValue(values map[string]any, key string) (bool, bool) {
	raw, exists := values[key]
	if !exists || raw == nil {
		return false, false
	}
	return toBool(raw), true
}

func int64From(value any) int64 {
	return int64(numberFrom(value))
}

/* ------------------------------------------------------------- system views */

func (p *plugin) handleSystemInfo(values map[string]any) (any, *dbxpluginsdk.PluginError) {
	target, pluginError := p.pickSession(values)
	if pluginError != nil {
		return nil, pluginError
	}
	var status map[string]any
	if pluginError := target.getJSON("/api/system/status", nil, &status, "Portainer status"); pluginError != nil {
		return nil, pluginError
	}
	var info map[string]any
	if pluginError := target.getJSON("/api/system/info", nil, &info, "Portainer system info"); pluginError != nil {
		return nil, pluginError
	}
	portainer := map[string]any{}
	if version := toStr(status["Version"]); version != "" {
		portainer["version"] = version
	}
	if platform := toStr(info["platform"]); platform != "" {
		portainer["platform"] = platform
	}
	if raw, exists := info["agents"]; exists {
		portainer["agents"] = toInt(raw)
	}
	if raw, exists := info["edgeAgents"]; exists {
		portainer["edgeAgents"] = toInt(raw)
	}
	return map[string]any{"portainer": portainer}, nil
}

func (p *plugin) handleEnvironmentInfo(values map[string]any) (any, *dbxpluginsdk.PluginError) {
	target, pluginError := p.pickSession(values)
	if pluginError != nil {
		return nil, pluginError
	}
	endpointID := toInt(values["endpointId"])
	if endpointID <= 0 {
		return nil, dbxpluginsdk.NewError(-32602, "Missing endpointId")
	}
	raw, info, pluginError := endpointDetails(target, endpointID, true)
	if pluginError != nil {
		return nil, pluginError
	}
	result := info.summary()
	if value, exists := raw["LastCheckInDate"]; exists {
		result["lastCheckInDate"] = int64From(value)
	}
	if value, exists := raw["Heartbeat"]; exists {
		result["heartbeat"] = toBool(value)
	}
	if agent := nestedMap(raw["Agent"]); agent != nil {
		if version := toStr(agent["Version"]); version != "" {
			result["agentVersion"] = version
		}
	}
	if snapshot := safeEndpointSnapshot(raw, info.Platform); len(snapshot) > 0 {
		result["snapshot"] = snapshot
	}
	return result, nil
}

func safeEndpointSnapshot(raw map[string]any, platform string) map[string]any {
	if platform == "kubernetes" {
		kubernetesData := nestedMap(raw["Kubernetes"])
		snapshot := latestSnapshot(nestedArray(kubernetesData["Snapshots"]))
		if snapshot == nil {
			return nil
		}
		result := map[string]any{"platform": "kubernetes"}
		copyWhenPresent(result, snapshot, "Time", "time")
		copyWhenPresent(result, snapshot, "KubernetesVersion", "kubernetesVersion")
		copyWhenPresent(result, snapshot, "ClusterType", "clusterType")
		copyWhenPresent(result, snapshot, "NodeCount", "nodeCount")
		copyWhenPresent(result, snapshot, "GPUNodeCount", "gpuNodeCount")
		copyWhenPresent(result, snapshot, "TotalCPU", "totalCpu")
		copyWhenPresent(result, snapshot, "TotalMemory", "totalMemoryBytes")
		if gpus := integerCounts(snapshot["TotalGPU"]); len(gpus) > 0 {
			result["totalGpu"] = gpus
		}
		return result
	}
	snapshot := latestSnapshot(nestedArray(raw["Snapshots"]))
	if snapshot == nil {
		return nil
	}
	result := map[string]any{"platform": platform}
	pairs := [][2]string{
		{"Time", "time"},
		{"DockerVersion", "dockerVersion"},
		{"Swarm", "swarm"},
		{"TotalCPU", "totalCpu"},
		{"TotalMemory", "totalMemoryBytes"},
		{"ContainerCount", "containerCount"},
		{"RunningContainerCount", "runningContainerCount"},
		{"StoppedContainerCount", "stoppedContainerCount"},
		{"HealthyContainerCount", "healthyContainerCount"},
		{"UnhealthyContainerCount", "unhealthyContainerCount"},
		{"VolumeCount", "volumeCount"},
		{"ImageCount", "imageCount"},
		{"ServiceCount", "serviceCount"},
		{"StackCount", "stackCount"},
		{"NodeCount", "nodeCount"},
		{"IsPodman", "isPodman"},
	}
	for _, pair := range pairs {
		copyWhenPresent(result, snapshot, pair[0], pair[1])
	}
	return result
}

func latestSnapshot(items []any) map[string]any {
	var selected map[string]any
	var selectedTime int64 = -1
	for _, item := range items {
		candidate := nestedMap(item)
		if len(candidate) == 0 {
			continue
		}
		when := int64From(candidate["Time"])
		if selected == nil || when >= selectedTime {
			selected = candidate
			selectedTime = when
		}
	}
	return selected
}

func copyWhenPresent(destination, source map[string]any, sourceKey, destinationKey string) {
	if value, exists := source[sourceKey]; exists {
		switch value.(type) {
		case string, bool, float64, int, int64, json.Number:
			destination[destinationKey] = value
		}
	}
}

func integerCounts(value any) map[string]int64 {
	raw := nestedMap(value)
	if len(raw) == 0 {
		return nil
	}
	counts := make(map[string]int64, len(raw))
	for key, item := range raw {
		if count, ok := exactInt64(item); ok {
			counts[key] = count
		}
	}
	if len(counts) == 0 {
		return nil
	}
	return counts
}

func exactInt64(value any) (int64, bool) {
	switch typed := value.(type) {
	case int:
		return int64(typed), true
	case int64:
		return typed, true
	case float64:
		parsed, err := strconv.ParseInt(strconv.FormatFloat(typed, 'f', -1, 64), 10, 64)
		return parsed, err == nil
	case json.Number:
		parsed, err := strconv.ParseInt(typed.String(), 10, 64)
		return parsed, err == nil
	default:
		return 0, false
	}
}

/* ------------------------------------------------------- Portainer stacks */

func stackTypeLabel(value int) string {
	switch value {
	case 1:
		return "swarm"
	case 2:
		return "compose"
	case 3:
		return "kubernetes"
	default:
		return "unknown"
	}
}

func stackStatusLabel(value int) string {
	switch value {
	case 1:
		return "active"
	case 2:
		return "inactive"
	case 3:
		return "deploying"
	case 4:
		return "error"
	default:
		return "unknown"
	}
}

func safePortainerStack(raw map[string]any) map[string]any {
	stackID := toInt(raw["Id"])
	stackType := toInt(raw["Type"])
	status := toInt(raw["Status"])
	envKeys := []string{}
	for _, item := range nestedArray(raw["Env"]) {
		pair := nestedMap(item)
		if name := toStr(pair["name"]); name != "" {
			envKeys = append(envKeys, name)
		}
	}
	sort.Strings(envKeys)
	hasWebhook := false
	if autoUpdate := nestedMap(raw["AutoUpdate"]); autoUpdate != nil {
		hasWebhook = toStr(autoUpdate["Webhook"]) != ""
	}
	hasGit := nestedMap(raw["GitConfig"]) != nil || toInt(raw["WorkflowID"]) > 0
	return map[string]any{
		"id":              stackID,
		"name":            toStr(raw["Name"]),
		"type":            stackType,
		"typeLabel":       stackTypeLabel(stackType),
		"endpointId":      toInt(raw["EndpointId"]),
		"status":          status,
		"statusLabel":     stackStatusLabel(status),
		"entryPoint":      toStr(raw["EntryPoint"]),
		"creationDate":    int64From(raw["CreationDate"]),
		"createdBy":       toStr(raw["CreatedBy"]),
		"updateDate":      int64From(raw["UpdateDate"]),
		"updatedBy":       toStr(raw["UpdatedBy"]),
		"namespace":       toStr(raw["Namespace"]),
		"fromAppTemplate": toBool(raw["FromAppTemplate"]),
		"envKeys":         envKeys,
		"hasWebhook":      hasWebhook,
		"hasGit":          hasGit,
	}
}

func (p *plugin) handlePortainerStacks(values map[string]any) (any, *dbxpluginsdk.PluginError) {
	target, pluginError := p.pickSession(values)
	if pluginError != nil {
		return nil, pluginError
	}
	var rawStacks []map[string]any
	if pluginError := target.getJSON("/api/stacks", nil, &rawStacks, "Portainer stacks"); pluginError != nil {
		return nil, pluginError
	}
	endpointID := toInt(values["endpointId"])
	nameContains := strings.ToLower(toStr(values["nameContains"]))
	typeFilter := strings.ToLower(toStr(values["type"]))
	statusFilter := strings.ToLower(toStr(values["status"]))
	stacks := make([]map[string]any, 0, len(rawStacks))
	for _, raw := range rawStacks {
		itemEndpointID := toInt(raw["EndpointId"])
		if endpointID > 0 && itemEndpointID != endpointID {
			continue
		}
		item := safePortainerStack(raw)
		if nameContains != "" && !strings.Contains(strings.ToLower(toStr(item["name"])), nameContains) {
			continue
		}
		if typeFilter != "" && typeFilter != "all" && toStr(item["typeLabel"]) != typeFilter {
			continue
		}
		if statusFilter != "" && statusFilter != "all" && toStr(item["statusLabel"]) != statusFilter {
			continue
		}
		stacks = append(stacks, item)
	}
	sort.Slice(stacks, func(left, right int) bool {
		leftName := toStr(stacks[left]["name"])
		rightName := toStr(stacks[right]["name"])
		if leftName == rightName {
			return toInt(stacks[left]["id"]) < toInt(stacks[right]["id"])
		}
		return leftName < rightName
	})
	response := resourceListResponse(stacks, "stacks", resourceLimit(values))
	if endpointID > 0 {
		response["environmentId"] = endpointID
	}
	return response, nil
}

func (p *plugin) handlePortainerStack(values map[string]any) (any, *dbxpluginsdk.PluginError) {
	target, pluginError := p.pickSession(values)
	if pluginError != nil {
		return nil, pluginError
	}
	stackID := toInt(values["stackId"])
	if stackID <= 0 {
		return nil, dbxpluginsdk.NewError(-32602, "Missing stackId")
	}
	var raw map[string]any
	path := fmt.Sprintf("/api/stacks/%d", stackID)
	if pluginError := target.getJSON(path, nil, &raw, "Portainer stack inspect"); pluginError != nil {
		return nil, pluginError
	}
	item := safePortainerStack(raw)
	if endpointID := toInt(values["endpointId"]); endpointID > 0 && toInt(item["endpointId"]) != endpointID {
		return nil, dbxpluginsdk.NewError(-32602, fmt.Sprintf("stack %d belongs to environment %d, not environment %d", stackID, toInt(item["endpointId"]), endpointID))
	}
	return item, nil
}

/* --------------------------------------------------------------- Docker API */

func (p *plugin) handleDockerInfo(values map[string]any) (any, *dbxpluginsdk.PluginError) {
	target, endpointID, path, pluginError := p.dockerResourceTarget(values, "info")
	if pluginError != nil {
		return nil, pluginError
	}
	var raw map[string]any
	if pluginError := target.getJSON(path, nil, &raw, "Docker info"); pluginError != nil {
		return nil, pluginError
	}
	item := map[string]any{"environmentId": endpointID}
	for sourceKey, destinationKey := range map[string]string{
		"Name":               "name",
		"ServerVersion":      "serverVersion",
		"OperatingSystem":    "operatingSystem",
		"OSType":             "osType",
		"Architecture":       "architecture",
		"KernelVersion":      "kernelVersion",
		"Driver":             "storageDriver",
		"LoggingDriver":      "loggingDriver",
		"CgroupDriver":       "cgroupDriver",
		"CgroupVersion":      "cgroupVersion",
		"Isolation":          "isolation",
		"ProductLicense":     "productLicense",
		"Containers":         "containers",
		"ContainersRunning":  "containersRunning",
		"ContainersPaused":   "containersPaused",
		"ContainersStopped":  "containersStopped",
		"Images":             "images",
		"NCPU":               "cpus",
		"MemTotal":           "memoryTotalBytes",
		"ExperimentalBuild":  "experimentalBuild",
		"LiveRestoreEnabled": "liveRestoreEnabled",
	} {
		copyWhenPresent(item, raw, sourceKey, destinationKey)
	}
	if swarm := nestedMap(raw["Swarm"]); swarm != nil {
		item["swarm"] = map[string]any{
			"localNodeState":   toStr(swarm["LocalNodeState"]),
			"controlAvailable": toBool(swarm["ControlAvailable"]),
			"nodes":            toInt(swarm["Nodes"]),
			"managers":         toInt(swarm["Managers"]),
		}
	}
	return item, nil
}

func (p *plugin) dockerResourceTarget(values map[string]any, suffix string) (*session, int, string, *dbxpluginsdk.PluginError) {
	target, pluginError := p.pickSession(values)
	if pluginError != nil {
		return nil, 0, "", pluginError
	}
	endpointID := toInt(values["endpointId"])
	if endpointID <= 0 {
		return nil, 0, "", dbxpluginsdk.NewError(-32602, "Missing endpointId")
	}
	path, pluginError := dockerProxyPath(target, endpointID, suffix)
	if pluginError != nil {
		return nil, 0, "", pluginError
	}
	return target, endpointID, path, nil
}

func (p *plugin) handleDockerImages(values map[string]any) (any, *dbxpluginsdk.PluginError) {
	target, endpointID, path, pluginError := p.dockerResourceTarget(values, "images/json")
	if pluginError != nil {
		return nil, pluginError
	}
	var rawImages []map[string]any
	if pluginError := target.getJSON(path, nil, &rawImages, "Docker images"); pluginError != nil {
		return nil, pluginError
	}
	nameContains := strings.ToLower(toStr(values["nameContains"]))
	danglingFilter, hasDanglingFilter := optionalBoolValue(values, "dangling")
	images := make([]map[string]any, 0, len(rawImages))
	for _, raw := range rawImages {
		id := toStr(raw["Id"])
		tags := stringList(raw["RepoTags"])
		dangling := len(tags) == 0
		haystack := strings.ToLower(strings.Join(tags, " ") + " " + id)
		if nameContains != "" && !strings.Contains(haystack, nameContains) {
			continue
		}
		if hasDanglingFilter && dangling != danglingFilter {
			continue
		}
		images = append(images, map[string]any{
			"id":         id,
			"shortId":    shortResourceID(id),
			"tags":       tags,
			"digests":    stringList(raw["RepoDigests"]),
			"dangling":   dangling,
			"created":    int64From(raw["Created"]),
			"sizeBytes":  int64From(raw["Size"]),
			"sharedSize": int64From(raw["SharedSize"]),
			"containers": int64From(raw["Containers"]),
		})
	}
	sort.Slice(images, func(left, right int) bool {
		return toStr(images[left]["id"]) < toStr(images[right]["id"])
	})
	response := resourceListResponse(images, "images", resourceLimit(values))
	response["environmentId"] = endpointID
	return response, nil
}

func shortResourceID(value string) string {
	trimmed := strings.TrimPrefix(value, "sha256:")
	if len(trimmed) > 12 {
		return trimmed[:12]
	}
	return trimmed
}

func (p *plugin) handleDockerVolumes(values map[string]any) (any, *dbxpluginsdk.PluginError) {
	target, endpointID, path, pluginError := p.dockerResourceTarget(values, "volumes")
	if pluginError != nil {
		return nil, pluginError
	}
	var raw map[string]any
	if pluginError := target.getJSON(path, nil, &raw, "Docker volumes"); pluginError != nil {
		return nil, pluginError
	}
	nameContains := strings.ToLower(toStr(values["nameContains"]))
	driverFilter := strings.ToLower(toStr(values["driver"]))
	volumes := make([]map[string]any, 0, len(nestedArray(raw["Volumes"])))
	for _, volume := range nestedArray(raw["Volumes"]) {
		item := nestedMap(volume)
		name := toStr(item["Name"])
		driver := toStr(item["Driver"])
		if nameContains != "" && !strings.Contains(strings.ToLower(name), nameContains) {
			continue
		}
		if driverFilter != "" && !strings.EqualFold(driver, driverFilter) {
			continue
		}
		entry := map[string]any{
			"name":      name,
			"driver":    driver,
			"scope":     toStr(item["Scope"]),
			"createdAt": toStr(item["CreatedAt"]),
			"labelKeys": mapKeys(item["Labels"]),
		}
		if usage := nestedMap(item["UsageData"]); usage != nil {
			entry["usage"] = map[string]any{
				"refCount": toInt(usage["RefCount"]),
				"size":     int64From(usage["Size"]),
			}
		}
		volumes = append(volumes, entry)
	}
	sort.Slice(volumes, func(left, right int) bool {
		return toStr(volumes[left]["name"]) < toStr(volumes[right]["name"])
	})
	response := resourceListResponse(volumes, "volumes", resourceLimit(values))
	response["environmentId"] = endpointID
	return response, nil
}

func (p *plugin) handleDockerNetworks(values map[string]any) (any, *dbxpluginsdk.PluginError) {
	target, endpointID, path, pluginError := p.dockerResourceTarget(values, "networks")
	if pluginError != nil {
		return nil, pluginError
	}
	var rawNetworks []map[string]any
	if pluginError := target.getJSON(path, nil, &rawNetworks, "Docker networks"); pluginError != nil {
		return nil, pluginError
	}
	nameContains := strings.ToLower(toStr(values["nameContains"]))
	driverFilter := strings.ToLower(toStr(values["driver"]))
	networks := make([]map[string]any, 0, len(rawNetworks))
	for _, raw := range rawNetworks {
		name := toStr(raw["Name"])
		driver := toStr(raw["Driver"])
		if nameContains != "" && !strings.Contains(strings.ToLower(name), nameContains) {
			continue
		}
		if driverFilter != "" && !strings.EqualFold(driver, driverFilter) {
			continue
		}
		networks = append(networks, map[string]any{
			"id":         toStr(raw["Id"]),
			"shortId":    shortResourceID(toStr(raw["Id"])),
			"name":       name,
			"driver":     driver,
			"scope":      toStr(raw["Scope"]),
			"enableIpv6": toBool(raw["EnableIPv6"]),
			"internal":   toBool(raw["Internal"]),
			"attachable": toBool(raw["Attachable"]),
			"ingress":    toBool(raw["Ingress"]),
		})
	}
	sort.Slice(networks, func(left, right int) bool {
		return toStr(networks[left]["name"]) < toStr(networks[right]["name"])
	})
	response := resourceListResponse(networks, "networks", resourceLimit(values))
	response["environmentId"] = endpointID
	return response, nil
}

// parseResourceNumber keeps the old helper name available for the metrics
// formatter without exposing raw Kubernetes resource objects.
func parseResourceNumber(value any) float64 {
	switch typed := value.(type) {
	case string:
		parsed, _ := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		return parsed
	default:
		return numberFrom(value)
	}
}

/* ---------------------------------------------------------- Kubernetes API */

func kubernetesCollection(target *session, endpointID int, suffix string, query url.Values) ([]map[string]any, *dbxpluginsdk.PluginError) {
	path, pluginError := kubernetesProxyPath(target, endpointID, suffix)
	if pluginError != nil {
		return nil, pluginError
	}
	var response struct {
		Items []map[string]any `json:"items"`
	}
	if pluginError := target.getJSON(path, query, &response, "Kubernetes"); pluginError != nil {
		return nil, pluginError
	}
	return response.Items, nil
}

func kubernetesNamespace(values map[string]any) (string, *dbxpluginsdk.PluginError) {
	namespace := toStr(values["namespace"])
	if namespace == "" {
		return "", nil
	}
	if len(namespace) > 63 || !kubernetesNamespacePattern.MatchString(namespace) {
		return "", dbxpluginsdk.NewError(-32602, "namespace must be a valid Kubernetes DNS label")
	}
	return namespace, nil
}

func kubernetesQuery(values map[string]any) (url.Values, *dbxpluginsdk.PluginError) {
	query := url.Values{}
	selector := toStr(values["labelSelector"])
	if len(selector) > 512 {
		return nil, dbxpluginsdk.NewError(-32602, "labelSelector is too long (maximum 512 characters)")
	}
	if selector != "" {
		query.Set("labelSelector", selector)
	}
	return query, nil
}

func scopedKubernetesPath(allPath, namespacedFormat, namespace string) string {
	if namespace == "" {
		return allPath
	}
	return fmt.Sprintf(namespacedFormat, url.PathEscape(namespace))
}

func safeKubernetesMeta(raw map[string]any) map[string]any {
	metadata := nestedMap(raw["metadata"])
	return map[string]any{
		"name":          toStr(metadata["name"]),
		"namespace":     toStr(metadata["namespace"]),
		"uid":           toStr(metadata["uid"]),
		"createdAt":     toStr(metadata["creationTimestamp"]),
		"labelKeys":     mapKeys(metadata["labels"]),
		"resourceVer":   toStr(metadata["resourceVersion"]),
		"generation":    int64From(metadata["generation"]),
		"finalizerKeys": stringList(metadata["finalizers"]),
	}
}

func (p *plugin) handleKubernetesNamespaces(values map[string]any) (any, *dbxpluginsdk.PluginError) {
	target, pluginError := p.pickSession(values)
	if pluginError != nil {
		return nil, pluginError
	}
	endpointID := toInt(values["endpointId"])
	if endpointID <= 0 {
		return nil, dbxpluginsdk.NewError(-32602, "Missing endpointId")
	}
	query, pluginError := kubernetesQuery(values)
	if pluginError != nil {
		return nil, pluginError
	}
	rawItems, pluginError := kubernetesCollection(target, endpointID, "/api/v1/namespaces", query)
	if pluginError != nil {
		return nil, pluginError
	}
	nameContains := strings.ToLower(toStr(values["nameContains"]))
	items := make([]map[string]any, 0, len(rawItems))
	for _, raw := range rawItems {
		item := safeKubernetesMeta(raw)
		item["phase"] = toStr(nestedMap(raw["status"])["phase"])
		if nameContains != "" && !strings.Contains(strings.ToLower(toStr(item["name"])), nameContains) {
			continue
		}
		items = append(items, item)
	}
	sort.Slice(items, func(left, right int) bool {
		return toStr(items[left]["name"]) < toStr(items[right]["name"])
	})
	response := resourceListResponse(items, "namespaces", resourceLimit(values))
	response["environmentId"] = endpointID
	return response, nil
}

func (p *plugin) handleKubernetesNodes(values map[string]any) (any, *dbxpluginsdk.PluginError) {
	target, pluginError := p.pickSession(values)
	if pluginError != nil {
		return nil, pluginError
	}
	endpointID := toInt(values["endpointId"])
	if endpointID <= 0 {
		return nil, dbxpluginsdk.NewError(-32602, "Missing endpointId")
	}
	query, pluginError := kubernetesQuery(values)
	if pluginError != nil {
		return nil, pluginError
	}
	rawItems, pluginError := kubernetesCollection(target, endpointID, "/api/v1/nodes", query)
	if pluginError != nil {
		return nil, pluginError
	}
	nameContains := strings.ToLower(toStr(values["nameContains"]))
	statusFilter := strings.ToLower(toStr(values["status"]))
	items := make([]map[string]any, 0, len(rawItems))
	for _, raw := range rawItems {
		item := safeKubernetesNode(raw)
		if nameContains != "" && !strings.Contains(strings.ToLower(toStr(item["name"])), nameContains) {
			continue
		}
		ready := toBool(item["ready"])
		if statusFilter == "ready" && !ready {
			continue
		}
		if statusFilter == "not-ready" && ready {
			continue
		}
		items = append(items, item)
	}
	sort.Slice(items, func(left, right int) bool {
		return toStr(items[left]["name"]) < toStr(items[right]["name"])
	})
	response := resourceListResponse(items, "nodes", resourceLimit(values))
	response["environmentId"] = endpointID
	return response, nil
}

func safeKubernetesNode(raw map[string]any) map[string]any {
	item := safeKubernetesMeta(raw)
	spec := nestedMap(raw["spec"])
	status := nestedMap(raw["status"])
	item["unschedulable"] = toBool(spec["unschedulable"])
	ready := false
	conditions := []map[string]any{}
	for _, rawCondition := range nestedArray(status["conditions"]) {
		condition := nestedMap(rawCondition)
		conditionType := toStr(condition["type"])
		conditionStatus := toStr(condition["status"])
		conditions = append(conditions, map[string]any{
			"type":    conditionType,
			"status":  conditionStatus,
			"reason":  toStr(condition["reason"]),
			"message": toStr(condition["message"]),
		})
		if conditionType == "Ready" && conditionStatus == "True" {
			ready = true
		}
	}
	item["ready"] = ready
	item["conditions"] = conditions
	addresses := map[string]string{}
	for _, rawAddress := range nestedArray(status["addresses"]) {
		address := nestedMap(rawAddress)
		addressType := toStr(address["type"])
		if _, exists := addresses[addressType]; !exists && addressType != "" {
			addresses[addressType] = toStr(address["address"])
		}
	}
	item["addresses"] = addresses
	roles := []string{}
	metadata := nestedMap(raw["metadata"])
	for key := range nestedMap(metadata["labels"]) {
		if strings.HasPrefix(key, "node-role.kubernetes.io/") {
			role := strings.TrimPrefix(key, "node-role.kubernetes.io/")
			if role != "" {
				roles = append(roles, role)
			}
		}
	}
	sort.Strings(roles)
	item["roles"] = roles
	nodeInfo := nestedMap(status["nodeInfo"])
	safeNodeInfo := map[string]any{}
	for sourceKey, destinationKey := range map[string]string{
		"architecture":            "architecture",
		"operatingSystem":         "operatingSystem",
		"kubeletVersion":          "kubeletVersion",
		"containerRuntimeVersion": "containerRuntimeVersion",
		"kernelVersion":           "kernelVersion",
		"osImage":                 "osImage",
	} {
		if value := toStr(nodeInfo[sourceKey]); value != "" {
			safeNodeInfo[destinationKey] = value
		}
	}
	item["nodeInfo"] = safeNodeInfo
	item["capacity"] = safeKubernetesQuantities(nestedMap(status["capacity"]))
	item["allocatable"] = safeKubernetesQuantities(nestedMap(status["allocatable"]))
	return item
}

func safeKubernetesQuantities(raw map[string]any) map[string]any {
	result := map[string]any{}
	for sourceKey, destinationKey := range map[string]string{
		"cpu":               "cpu",
		"memory":            "memory",
		"pods":              "pods",
		"ephemeral-storage": "ephemeralStorage",
	} {
		if value := toStr(raw[sourceKey]); value != "" {
			result[destinationKey] = value
		}
	}
	return result
}

func (p *plugin) handleKubernetesServices(values map[string]any) (any, *dbxpluginsdk.PluginError) {
	target, pluginError := p.pickSession(values)
	if pluginError != nil {
		return nil, pluginError
	}
	endpointID := toInt(values["endpointId"])
	if endpointID <= 0 {
		return nil, dbxpluginsdk.NewError(-32602, "Missing endpointId")
	}
	namespace, pluginError := kubernetesNamespace(values)
	if pluginError != nil {
		return nil, pluginError
	}
	query, pluginError := kubernetesQuery(values)
	if pluginError != nil {
		return nil, pluginError
	}
	suffix := scopedKubernetesPath(
		"/api/v1/services",
		"/api/v1/namespaces/%s/services",
		namespace,
	)
	rawItems, pluginError := kubernetesCollection(target, endpointID, suffix, query)
	if pluginError != nil {
		return nil, pluginError
	}
	nameContains := strings.ToLower(toStr(values["nameContains"]))
	typeFilter := strings.ToLower(toStr(values["type"]))
	items := make([]map[string]any, 0, len(rawItems))
	for _, raw := range rawItems {
		item := safeKubernetesService(raw)
		if namespace != "" && toStr(item["namespace"]) != namespace {
			continue
		}
		if nameContains != "" && !strings.Contains(strings.ToLower(toStr(item["name"])), nameContains) {
			continue
		}
		if typeFilter != "" && typeFilter != "all" && !strings.EqualFold(toStr(item["type"]), typeFilter) {
			continue
		}
		items = append(items, item)
	}
	sort.Slice(items, func(left, right int) bool {
		leftKey := toStr(items[left]["namespace"]) + "/" + toStr(items[left]["name"])
		rightKey := toStr(items[right]["namespace"]) + "/" + toStr(items[right]["name"])
		return leftKey < rightKey
	})
	response := resourceListResponse(items, "services", resourceLimit(values))
	response["environmentId"] = endpointID
	if namespace != "" {
		response["namespace"] = namespace
	}
	return response, nil
}

func safeKubernetesService(raw map[string]any) map[string]any {
	item := safeKubernetesMeta(raw)
	spec := nestedMap(raw["spec"])
	status := nestedMap(raw["status"])
	ports := []map[string]any{}
	for _, rawPort := range nestedArray(spec["ports"]) {
		port := nestedMap(rawPort)
		ports = append(ports, map[string]any{
			"name":       toStr(port["name"]),
			"protocol":   toStr(port["protocol"]),
			"port":       toInt(port["port"]),
			"targetPort": toStr(port["targetPort"]),
			"nodePort":   toInt(port["nodePort"]),
		})
	}
	loadBalancerIPs := []string{}
	if loadBalancer := nestedMap(status["loadBalancer"]); loadBalancer != nil {
		for _, rawIngress := range nestedArray(loadBalancer["ingress"]) {
			ingress := nestedMap(rawIngress)
			if value := toStr(ingress["ip"]); value != "" {
				loadBalancerIPs = append(loadBalancerIPs, value)
			} else if value := toStr(ingress["hostname"]); value != "" {
				loadBalancerIPs = append(loadBalancerIPs, value)
			}
		}
	}
	item["type"] = toStr(spec["type"])
	item["clusterIp"] = toStr(spec["clusterIP"])
	item["clusterIps"] = stringList(spec["clusterIPs"])
	item["externalIps"] = stringList(spec["externalIPs"])
	item["loadBalancerIps"] = loadBalancerIPs
	item["externalName"] = toStr(spec["externalName"])
	item["selector"] = stringMap(spec["selector"])
	item["ports"] = ports
	return item
}

func (p *plugin) handleKubernetesDeployments(values map[string]any) (any, *dbxpluginsdk.PluginError) {
	target, pluginError := p.pickSession(values)
	if pluginError != nil {
		return nil, pluginError
	}
	endpointID := toInt(values["endpointId"])
	if endpointID <= 0 {
		return nil, dbxpluginsdk.NewError(-32602, "Missing endpointId")
	}
	namespace, pluginError := kubernetesNamespace(values)
	if pluginError != nil {
		return nil, pluginError
	}
	query, pluginError := kubernetesQuery(values)
	if pluginError != nil {
		return nil, pluginError
	}
	suffix := scopedKubernetesPath(
		"/apis/apps/v1/deployments",
		"/apis/apps/v1/namespaces/%s/deployments",
		namespace,
	)
	rawItems, pluginError := kubernetesCollection(target, endpointID, suffix, query)
	if pluginError != nil {
		return nil, pluginError
	}
	nameContains := strings.ToLower(toStr(values["nameContains"]))
	imageContains := strings.ToLower(toStr(values["imageContains"]))
	pausedFilter, hasPausedFilter := optionalBoolValue(values, "paused")
	items := make([]map[string]any, 0, len(rawItems))
	for _, raw := range rawItems {
		item := safeKubernetesDeployment(raw)
		if namespace != "" && toStr(item["namespace"]) != namespace {
			continue
		}
		if nameContains != "" && !strings.Contains(strings.ToLower(toStr(item["name"])), nameContains) {
			continue
		}
		if hasPausedFilter && toBool(item["paused"]) != pausedFilter {
			continue
		}
		if imageContains != "" {
			matched := false
			for _, image := range stringList(item["images"]) {
				if strings.Contains(strings.ToLower(image), imageContains) {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		items = append(items, item)
	}
	sort.Slice(items, func(left, right int) bool {
		leftKey := toStr(items[left]["namespace"]) + "/" + toStr(items[left]["name"])
		rightKey := toStr(items[right]["namespace"]) + "/" + toStr(items[right]["name"])
		return leftKey < rightKey
	})
	response := resourceListResponse(items, "deployments", resourceLimit(values))
	response["environmentId"] = endpointID
	if namespace != "" {
		response["namespace"] = namespace
	}
	return response, nil
}

func safeKubernetesDeployment(raw map[string]any) map[string]any {
	item := safeKubernetesMeta(raw)
	spec := nestedMap(raw["spec"])
	status := nestedMap(raw["status"])
	images := []string{}
	podSpec := nestedMap(nestedMap(spec["template"])["spec"])
	for _, rawContainer := range nestedArray(podSpec["containers"]) {
		container := nestedMap(rawContainer)
		if image := toStr(container["image"]); image != "" {
			images = append(images, image)
		}
	}
	sort.Strings(images)
	item["desiredReplicas"] = toInt(spec["replicas"])
	item["currentReplicas"] = toInt(status["replicas"])
	item["readyReplicas"] = toInt(status["readyReplicas"])
	item["availableReplicas"] = toInt(status["availableReplicas"])
	item["unavailableReplicas"] = toInt(status["unavailableReplicas"])
	item["updatedReplicas"] = toInt(status["updatedReplicas"])
	item["paused"] = toBool(spec["paused"])
	item["images"] = images
	item["strategy"] = toStr(nestedMap(spec["strategy"])["type"])
	selector := nestedMap(nestedMap(spec["selector"])["matchLabels"])
	item["selector"] = stringMap(selector)
	return item
}

type kubernetesUsage struct {
	cpuCores    float64
	memoryBytes float64
	cpuRaw      string
	memoryRaw   string
}

func decodeKubernetesUsage(value any) kubernetesUsage {
	usage := nestedMap(value)
	cpuRaw := toStr(usage["cpu"])
	memoryRaw := toStr(usage["memory"])
	return kubernetesUsage{
		cpuCores:    parseK8sQuantity(cpuRaw),
		memoryBytes: parseK8sQuantity(memoryRaw),
		cpuRaw:      cpuRaw,
		memoryRaw:   memoryRaw,
	}
}

func usageMap(usage kubernetesUsage) map[string]any {
	return map[string]any{
		"cpuCores":    usage.cpuCores,
		"memoryBytes": usage.memoryBytes,
		"cpu":         usage.cpuRaw,
		"memory":      usage.memoryRaw,
	}
}

func (p *plugin) handleKubernetesNodeMetrics(values map[string]any) (any, *dbxpluginsdk.PluginError) {
	target, pluginError := p.pickSession(values)
	if pluginError != nil {
		return nil, pluginError
	}
	endpointID := toInt(values["endpointId"])
	if endpointID <= 0 {
		return nil, dbxpluginsdk.NewError(-32602, "Missing endpointId")
	}
	query, pluginError := kubernetesQuery(values)
	if pluginError != nil {
		return nil, pluginError
	}
	rawItems, pluginError := kubernetesCollection(target, endpointID, "/apis/metrics.k8s.io/v1beta1/nodes", query)
	if pluginError != nil {
		return nil, pluginError
	}
	nameContains := strings.ToLower(toStr(values["nameContains"]))
	items := make([]map[string]any, 0, len(rawItems))
	for _, raw := range rawItems {
		meta := safeKubernetesMeta(raw)
		name := toStr(meta["name"])
		if nameContains != "" && !strings.Contains(strings.ToLower(name), nameContains) {
			continue
		}
		items = append(items, map[string]any{
			"name":      name,
			"timestamp": toStr(raw["timestamp"]),
			"usage":     usageMap(decodeKubernetesUsage(raw["usage"])),
			"labelKeys": meta["labelKeys"],
		})
	}
	sort.Slice(items, func(left, right int) bool {
		return toStr(items[left]["name"]) < toStr(items[right]["name"])
	})
	response := resourceListResponse(items, "nodes", resourceLimit(values))
	response["environmentId"] = endpointID
	response["source"] = "metrics.k8s.io/v1beta1"
	return response, nil
}

func (p *plugin) handleKubernetesPodMetrics(values map[string]any) (any, *dbxpluginsdk.PluginError) {
	target, pluginError := p.pickSession(values)
	if pluginError != nil {
		return nil, pluginError
	}
	endpointID := toInt(values["endpointId"])
	if endpointID <= 0 {
		return nil, dbxpluginsdk.NewError(-32602, "Missing endpointId")
	}
	namespace, pluginError := kubernetesNamespace(values)
	if pluginError != nil {
		return nil, pluginError
	}
	query, pluginError := kubernetesQuery(values)
	if pluginError != nil {
		return nil, pluginError
	}
	suffix := scopedKubernetesPath(
		"/apis/metrics.k8s.io/v1beta1/pods",
		"/apis/metrics.k8s.io/v1beta1/namespaces/%s/pods",
		namespace,
	)
	rawItems, pluginError := kubernetesCollection(target, endpointID, suffix, query)
	if pluginError != nil {
		return nil, pluginError
	}
	nameContains := strings.ToLower(toStr(values["nameContains"]))
	containerContains := strings.ToLower(toStr(values["containerContains"]))
	items := make([]map[string]any, 0, len(rawItems))
	for _, raw := range rawItems {
		meta := safeKubernetesMeta(raw)
		name := toStr(meta["name"])
		itemNamespace := toStr(meta["namespace"])
		if namespace != "" && itemNamespace != namespace {
			continue
		}
		if nameContains != "" && !strings.Contains(strings.ToLower(name), nameContains) {
			continue
		}
		containers := []map[string]any{}
		total := kubernetesUsage{}
		matchedContainer := containerContains == ""
		for _, rawContainer := range nestedArray(raw["containers"]) {
			container := nestedMap(rawContainer)
			containerName := toStr(container["name"])
			if containerContains != "" && strings.Contains(strings.ToLower(containerName), containerContains) {
				matchedContainer = true
			}
			usage := decodeKubernetesUsage(container["usage"])
			total.cpuCores += usage.cpuCores
			total.memoryBytes += usage.memoryBytes
			containers = append(containers, map[string]any{
				"name":  containerName,
				"usage": usageMap(usage),
			})
		}
		if !matchedContainer {
			continue
		}
		sort.Slice(containers, func(left, right int) bool {
			return toStr(containers[left]["name"]) < toStr(containers[right]["name"])
		})
		items = append(items, map[string]any{
			"namespace":  itemNamespace,
			"name":       name,
			"timestamp":  toStr(raw["timestamp"]),
			"usage":      usageMap(total),
			"containers": containers,
			"labelKeys":  meta["labelKeys"],
		})
	}
	sort.Slice(items, func(left, right int) bool {
		leftKey := toStr(items[left]["namespace"]) + "/" + toStr(items[left]["name"])
		rightKey := toStr(items[right]["namespace"]) + "/" + toStr(items[right]["name"])
		return leftKey < rightKey
	})
	response := resourceListResponse(items, "pods", resourceLimit(values))
	response["environmentId"] = endpointID
	response["source"] = "metrics.k8s.io/v1beta1"
	if namespace != "" {
		response["namespace"] = namespace
	}
	return response, nil
}
