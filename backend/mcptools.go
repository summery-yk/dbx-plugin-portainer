package main

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/summery-yk/dbx-plugin-portainer/backend/mcp"
	dbxpluginsdk "github.com/t8y2/dbx/plugins/sdk/go/dbx-plugin-sdk"
)

// The tools below are the plugin's MCP surface. Every tool is read-only and
// reuses the same sidecar handlers as the workbench, so UI and agent behavior
// cannot drift. Results are bounded and include explicit counts so a model can
// tell the difference between an empty result and a truncated result.

const (
	defaultContainerLimit = 100
	maxContainerLimit     = 500
	defaultFindLimit      = 20
	maxFindLimit          = 100
	defaultLogLines       = 200
	maxLogLines           = 5000
	defaultLogContext     = 0
	maxLogContext         = 50
	minMCPLogBytes        = 256
	maxMCPLogBytes        = 256 << 10
	maxPortainerID        = 2147483647
)

func (p *plugin) registerMCPTools(registry *mcp.Registry) {
	registry.Add(mcp.ReadOnlyTool(
		"portainer_system_info",
		"Return safe Portainer server metadata: Portainer version, platform, agent counts and edition endpoints. Call this to verify the server identity without exposing credentials.",
		mcp.ObjectSchema(nil, nil),
		p.toolSystemInfo,
	))

	registry.Add(mcp.ReadOnlyTool(
		"portainer_list_environments",
		"List Portainer environments (endpoints) with safe metadata: id, name, type, platform, online status, URL and host. Use the returned id as environmentId in other tools.",
		mcp.ObjectSchema(map[string]any{
			"includeOffline": mcp.PropWithDefault("boolean", "Include environments that are currently offline", true),
			"limit":          mcp.PropInteger("Maximum environments to return (1-500)", 1, maxResourceLimit, defaultResourceLimit),
		}, nil),
		p.toolListEnvironments,
	))

	registry.Add(mcp.ReadOnlyTool(
		"portainer_inspect_environment",
		"Inspect one Portainer environment: routing type, platform, online state, safe endpoint metadata, agent version and a whitelisted snapshot summary. Secrets, TLS configuration, edge keys and access policies are never returned.",
		mcp.ObjectSchema(map[string]any{
			"environmentId": mcp.PropInteger("Portainer environment (endpoint) id, e.g. 11", 1, maxPortainerID),
		}, []string{"environmentId"}),
		p.toolInspectEnvironment,
	))

	registry.Add(mcp.ReadOnlyTool(
		"portainer_overview",
		"Summarise one Portainer environment: safe environment metadata plus counts of container groups, containers, running and unhealthy containers, database containers and engine types. Call this first to orient yourself.",
		mcp.ObjectSchema(map[string]any{
			"environmentId": mcp.PropInteger("Portainer environment (endpoint) id, e.g. 11", 1, maxPortainerID),
		}, []string{"environmentId"}),
		p.toolOverview,
	))

	registry.Add(mcp.ReadOnlyTool(
		"portainer_list_stacks",
		"List container groups in an environment. Docker containers are grouped by the com.docker.compose.project label; Kubernetes containers are grouped by namespace. Only groups that currently contain containers are returned.",
		mcp.ObjectSchema(map[string]any{
			"environmentId": mcp.PropInteger("Portainer environment id", 1, maxPortainerID),
			"nameContains":  mcp.PropStringRange("Case-insensitive substring match on the group name", 1, 256),
			"limit":         mcp.PropInteger("Maximum groups to return (1-500)", 1, maxResourceLimit, defaultResourceLimit),
		}, []string{"environmentId"}),
		p.toolListStacks,
	))

	registry.Add(mcp.ReadOnlyTool(
		"portainer_list_portainer_stacks",
		"List Portainer-managed stacks from the Portainer stacks API. Supports filtering by environment, name, stack type and lifecycle status. Compose content, environment values, webhooks, Git credentials and paths are never returned.",
		mcp.ObjectSchema(map[string]any{
			"environmentId": mcp.PropInteger("Optional Portainer environment id used to filter stacks", 1, maxPortainerID),
			"nameContains":  mcp.PropStringRange("Case-insensitive substring match on the stack name", 1, 256),
			"type":          mcp.PropEnumWithDefault("Only stacks of this type", "all", "all", "swarm", "compose", "kubernetes", "unknown"),
			"status":        mcp.PropEnumWithDefault("Only stacks with this status", "all", "all", "active", "inactive", "deploying", "error", "unknown"),
			"limit":         mcp.PropInteger("Maximum stacks to return (1-500)", 1, maxResourceLimit, defaultResourceLimit),
		}, nil),
		p.toolListPortainerStacks,
	))

	registry.Add(mcp.ReadOnlyTool(
		"portainer_inspect_portainer_stack",
		"Inspect one Portainer-managed stack by id: safe metadata, type/status, endpoint, namespace, environment key names and boolean security flags. Raw stack content and secret-bearing fields are never returned.",
		mcp.ObjectSchema(map[string]any{
			"stackId":       mcp.PropInteger("Portainer stack id", 1, maxPortainerID),
			"environmentId": mcp.PropInteger("Optional environment id to verify stack ownership", 1, maxPortainerID),
		}, []string{"stackId"}),
		p.toolInspectPortainerStack,
	))

	registry.Add(mcp.ReadOnlyTool(
		"portainer_list_containers",
		"List Docker containers or Kubernetes pod containers with state, health, image, stack or namespace, service, ports and database detection. Supports stack, state, name, image, service and database-only filters with bounded output.",
		mcp.ObjectSchema(map[string]any{
			"environmentId":   mcp.PropInteger("Portainer environment id", 1, maxPortainerID),
			"stack":           mcp.PropStringRange("Only containers of this Compose project or Kubernetes namespace", 1, 253),
			"state":           mcp.PropEnumWithDefault("Only containers in this state", "all", "all", "running", "stopped"),
			"onlyDatabases":   mcp.PropWithDefault("boolean", "Only database containers (MySQL, PostgreSQL, Redis, MongoDB, ...)", false),
			"nameContains":    mcp.PropStringRange("Case-insensitive substring match on the container name", 1, 256),
			"imageContains":   mcp.PropStringRange("Case-insensitive substring match on the image reference", 1, 512),
			"serviceContains": mcp.PropStringRange("Case-insensitive substring match on the Compose service name", 1, 256),
			"limit":           mcp.PropInteger("Maximum containers to return (1-500)", 1, maxContainerLimit, defaultContainerLimit),
		}, []string{"environmentId"}),
		p.toolListContainers,
	))

	registry.Add(mcp.ReadOnlyTool(
		"portainer_find_containers",
		"Find containers by case-insensitive name across an environment, optionally restricting by state. Returns all matching counts and bounded candidates with id, name, stack, service, state, health and image so the correct container can be inspected or queried for logs.",
		mcp.ObjectSchema(map[string]any{
			"environmentId": mcp.PropInteger("Portainer environment id", 1, maxPortainerID),
			"name":          mcp.PropStringRange("Container name or part of it, e.g. mysql", 1, 256),
			"state":         mcp.PropEnumWithDefault("Only containers in this state", "all", "all", "running", "stopped"),
			"limit":         mcp.PropInteger("Maximum matches to return (1-100)", 1, maxFindLimit, defaultFindLimit),
		}, []string{"environmentId", "name"}),
		p.toolFindContainers,
	))

	registry.Add(mcp.ReadOnlyTool(
		"portainer_inspect_container",
		"Return container details: image, state, restart policy, start and finish times, port bindings, mounts, networks and environment variable names. Environment variable values and raw secrets are never returned.",
		mcp.ObjectSchema(map[string]any{
			"environmentId": mcp.PropInteger("Portainer environment id", 1, maxPortainerID),
			"container":     mcp.PropStringRange("Container name, short id or full id", 1, 256),
		}, []string{"environmentId", "container"}),
		p.toolInspectContainer,
	))

	registry.Add(mcp.ReadOnlyTool(
		"portainer_container_logs",
		"Read Docker or Kubernetes container logs with configurable line count, time range, timestamps, previous instance, stdout/stderr selection, literal search or RE2 regular expression, ignore-case mode, context lines and a UTF-8-safe response byte cap. Reports total, matched, returned and truncation state explicitly.",
		mcp.ObjectSchema(map[string]any{
			"environmentId": mcp.PropInteger("Portainer environment id", 1, maxPortainerID),
			"container":     mcp.PropStringRange("Container name, short id or full id", 1, 256),
			"tail":          mcp.PropInteger("Number of trailing lines to fetch before filtering (1-5000)", 1, maxLogLines, defaultLogLines),
			"range":         mcp.PropEnumWithDefault("Time range to fetch; ignored when since is supplied", "all", "all", "1h", "24h", "7d"),
			"since":         mcp.PropStringRange("Docker since value or Kubernetes timestamp; overrides range", 1, 128),
			"timestamps":    mcp.PropWithDefault("boolean", "Prefix each line with its timestamp", true),
			"previous":      mcp.PropWithDefault("boolean", "Read the previous container instance when available", false),
			"stream":        mcp.PropEnumWithDefault("Docker stream selection; Kubernetes requires both", "both", "both", "stdout", "stderr"),
			"search":        mcp.PropStringRange("Only keep lines containing this literal text", 1, 512),
			"regex":         mcp.PropStringRange("Only keep lines matching this RE2 regular expression", 1, 1024),
			"ignoreCase":    mcp.PropWithDefault("boolean", "Apply ignore-case matching to search and regex", true),
			"contextLines":  mcp.PropInteger("Lines of context before and after every match (0-50)", 0, maxLogContext, defaultLogContext),
			"maxBytes":      mcp.PropInteger("Maximum UTF-8 response bytes for logs (256-262144)", minMCPLogBytes, maxMCPLogBytes, maxMCPLogBytes),
		}, []string{"environmentId", "container"}),
		p.toolContainerLogs,
	))

	registry.Add(mcp.ReadOnlyTool(
		"portainer_container_stats",
		"Sample one container once from Docker stats or the Kubernetes metrics API: CPU, memory usage and limit, network and block-device I/O, process count and sample timestamp.",
		mcp.ObjectSchema(map[string]any{
			"environmentId": mcp.PropInteger("Portainer environment id", 1, maxPortainerID),
			"container":     mcp.PropStringRange("Container name, short id or full id", 1, 256),
		}, []string{"environmentId", "container"}),
		p.toolContainerStats,
	))

	registry.Add(mcp.ReadOnlyTool(
		"portainer_find_databases",
		"Find database containers and derive DBX connection parameters (host, published port, engine and DBX type). Supports engine filtering, running-only filtering and bounded output.",
		mcp.ObjectSchema(map[string]any{
			"environmentId": mcp.PropInteger("Portainer environment id", 1, maxPortainerID),
			"engine":        mcp.PropStringRange("Only this engine, e.g. mysql, postgres, redis, mongodb, elasticsearch", 1, 64),
			"runningOnly":   mcp.PropWithDefault("boolean", "Exclude stopped database containers", true),
			"limit":         mcp.PropInteger("Maximum database containers to return (1-500)", 1, maxContainerLimit, defaultContainerLimit),
		}, []string{"environmentId"}),
		p.toolFindDatabases,
	))

	registry.Add(mcp.ReadOnlyTool(
		"portainer_docker_info",
		"Return a whitelisted Docker engine summary for one Docker environment: version, OS, architecture, kernel, storage and logging driver, container/image counts, CPUs, memory, swarm summary and registry count.",
		mcp.ObjectSchema(map[string]any{
			"environmentId": mcp.PropInteger("Docker environment id", 1, maxPortainerID),
		}, []string{"environmentId"}),
		p.toolDockerInfo,
	))

	registry.Add(mcp.ReadOnlyTool(
		"portainer_list_images",
		"List Docker images with tags, digests, dangling status, creation time, size, shared size and container count. Supports name, dangling-state and limit filters.",
		mcp.ObjectSchema(map[string]any{
			"environmentId": mcp.PropInteger("Docker environment id", 1, maxPortainerID),
			"nameContains":  mcp.PropStringRange("Case-insensitive substring match on tags, digests or image id", 1, 512),
			"dangling":      mcp.Prop("boolean", "Only dangling images when true, or only tagged images when false"),
			"limit":         mcp.PropInteger("Maximum images to return (1-500)", 1, maxResourceLimit, defaultResourceLimit),
		}, []string{"environmentId"}),
		p.toolListImages,
	))

	registry.Add(mcp.ReadOnlyTool(
		"portainer_list_volumes",
		"List Docker volumes with name, driver, scope, creation time, label keys and optional usage summary. Volume options and label values are never returned.",
		mcp.ObjectSchema(map[string]any{
			"environmentId": mcp.PropInteger("Docker environment id", 1, maxPortainerID),
			"nameContains":  mcp.PropStringRange("Case-insensitive substring match on the volume name", 1, 256),
			"driver":        mcp.PropStringRange("Exact volume driver name", 1, 128),
			"limit":         mcp.PropInteger("Maximum volumes to return (1-500)", 1, maxResourceLimit, defaultResourceLimit),
		}, []string{"environmentId"}),
		p.toolListVolumes,
	))

	registry.Add(mcp.ReadOnlyTool(
		"portainer_list_networks",
		"List Docker networks with id, name, driver, scope and IPv6/internal/attachable/ingress flags. Raw network options and labels are never returned.",
		mcp.ObjectSchema(map[string]any{
			"environmentId": mcp.PropInteger("Docker environment id", 1, maxPortainerID),
			"nameContains":  mcp.PropStringRange("Case-insensitive substring match on the network name", 1, 256),
			"driver":        mcp.PropStringRange("Exact network driver name", 1, 128),
			"limit":         mcp.PropInteger("Maximum networks to return (1-500)", 1, maxResourceLimit, defaultResourceLimit),
		}, []string{"environmentId"}),
		p.toolListNetworks,
	))

	registry.Add(mcp.ReadOnlyTool(
		"portainer_list_kubernetes_namespaces",
		"List Kubernetes namespaces with phase, creation time, label keys, finalizers and resource metadata. Supports substring and label-selector filters.",
		mcp.ObjectSchema(map[string]any{
			"environmentId": mcp.PropInteger("Kubernetes environment id", 1, maxPortainerID),
			"nameContains":  mcp.PropStringRange("Case-insensitive substring match on namespace name", 1, 253),
			"labelSelector": mcp.PropStringRange("Kubernetes label selector", 1, 512),
			"limit":         mcp.PropInteger("Maximum namespaces to return (1-500)", 1, maxResourceLimit, defaultResourceLimit),
		}, []string{"environmentId"}),
		p.toolListKubernetesNamespaces,
	))

	registry.Add(mcp.ReadOnlyTool(
		"portainer_list_kubernetes_nodes",
		"List Kubernetes nodes with readiness, roles, safe addresses, node information, capacity, allocatable resources, conditions and label keys. Supports ready-state, name and label-selector filters.",
		mcp.ObjectSchema(map[string]any{
			"environmentId": mcp.PropInteger("Kubernetes environment id", 1, maxPortainerID),
			"nameContains":  mcp.PropStringRange("Case-insensitive substring match on node name", 1, 253),
			"status":        mcp.PropEnumWithDefault("Only nodes in this readiness state", "all", "all", "ready", "not-ready"),
			"labelSelector": mcp.PropStringRange("Kubernetes label selector", 1, 512),
			"limit":         mcp.PropInteger("Maximum nodes to return (1-500)", 1, maxResourceLimit, defaultResourceLimit),
		}, []string{"environmentId"}),
		p.toolListKubernetesNodes,
	))

	registry.Add(mcp.ReadOnlyTool(
		"portainer_list_kubernetes_services",
		"List Kubernetes services with namespace, type, cluster/external/load-balancer IPs, selector, ports and metadata. Supports namespace, service-type, name and label-selector filters.",
		mcp.ObjectSchema(map[string]any{
			"environmentId": mcp.PropInteger("Kubernetes environment id", 1, maxPortainerID),
			"namespace":     mcp.PropStringRange("Optional Kubernetes namespace", 1, 63),
			"nameContains":  mcp.PropStringRange("Case-insensitive substring match on service name", 1, 253),
			"type":          mcp.PropEnumWithDefault("Only services of this type", "all", "all", "ClusterIP", "NodePort", "LoadBalancer", "ExternalName"),
			"labelSelector": mcp.PropStringRange("Kubernetes label selector", 1, 512),
			"limit":         mcp.PropInteger("Maximum services to return (1-500)", 1, maxResourceLimit, defaultResourceLimit),
		}, []string{"environmentId"}),
		p.toolListKubernetesServices,
	))

	registry.Add(mcp.ReadOnlyTool(
		"portainer_list_kubernetes_deployments",
		"List Kubernetes deployments with desired/current/ready/available replicas, image references, strategy, paused state, selector keys and metadata. Supports namespace, name, image, paused and label-selector filters.",
		mcp.ObjectSchema(map[string]any{
			"environmentId": mcp.PropInteger("Kubernetes environment id", 1, maxPortainerID),
			"namespace":     mcp.PropStringRange("Optional Kubernetes namespace", 1, 63),
			"nameContains":  mcp.PropStringRange("Case-insensitive substring match on deployment name", 1, 253),
			"imageContains": mcp.PropStringRange("Case-insensitive substring match on deployment container images", 1, 512),
			"paused":        mcp.Prop("boolean", "Only paused deployments when true, or only active deployments when false"),
			"labelSelector": mcp.PropStringRange("Kubernetes label selector", 1, 512),
			"limit":         mcp.PropInteger("Maximum deployments to return (1-500)", 1, maxResourceLimit, defaultResourceLimit),
		}, []string{"environmentId"}),
		p.toolListKubernetesDeployments,
	))

	registry.Add(mcp.ReadOnlyTool(
		"portainer_list_kubernetes_node_metrics",
		"Read Kubernetes node usage metrics from metrics.k8s.io/v1beta1 with CPU cores, memory bytes, raw quantities, timestamp and label keys. Supports name, label-selector and limit filters.",
		mcp.ObjectSchema(map[string]any{
			"environmentId": mcp.PropInteger("Kubernetes environment id", 1, maxPortainerID),
			"nameContains":  mcp.PropStringRange("Case-insensitive substring match on node name", 1, 253),
			"labelSelector": mcp.PropStringRange("Kubernetes label selector", 1, 512),
			"limit":         mcp.PropInteger("Maximum node metric samples to return (1-500)", 1, maxResourceLimit, defaultResourceLimit),
		}, []string{"environmentId"}),
		p.toolListKubernetesNodeMetrics,
	))

	registry.Add(mcp.ReadOnlyTool(
		"portainer_list_kubernetes_pod_metrics",
		"Read Kubernetes pod usage metrics from metrics.k8s.io/v1beta1 with aggregate and per-container CPU/memory usage, timestamps and label keys. Supports namespace, pod name, container, label-selector and limit filters.",
		mcp.ObjectSchema(map[string]any{
			"environmentId":     mcp.PropInteger("Kubernetes environment id", 1, maxPortainerID),
			"namespace":         mcp.PropStringRange("Optional Kubernetes namespace", 1, 63),
			"nameContains":      mcp.PropStringRange("Case-insensitive substring match on pod name", 1, 253),
			"containerContains": mcp.PropStringRange("Case-insensitive substring match on container name", 1, 253),
			"labelSelector":     mcp.PropStringRange("Kubernetes label selector", 1, 512),
			"limit":             mcp.PropInteger("Maximum pod metric samples to return (1-500)", 1, maxResourceLimit, defaultResourceLimit),
		}, []string{"environmentId"}),
		p.toolListKubernetesPodMetrics,
	))
}

/* ------------------------------------------------------------------ helpers */

// mcpSession resolves the connection a tool call belongs to. DBX supplies the
// saved connection (including secrets) as the lifecycle payload, so a session
// is created on demand the first time an agent calls a tool for it.
func (p *plugin) mcpSession(ctx mcp.Context) (*session, error) {
	connectionID, err := mcp.ConnectionID(ctx)
	if err != nil {
		return nil, err
	}
	// DBX includes the current lifecycle payload on every MCP call. Rebuild
	// from it instead of pinning the first credential or tunnel endpoint so a
	// rotated token or replaced runtime route takes effect on the next call.
	if len(ctx.Lifecycle) > 0 {
		built, pluginError := buildSession(ctx.Lifecycle)
		if pluginError != nil {
			return nil, errors.New(pluginError.Message)
		}
		p.mutex.Lock()
		previous := p.sessions[connectionID]
		p.sessions[connectionID] = built
		p.mutex.Unlock()
		if previous != nil && previous != built {
			previous.client.CloseIdleConnections()
		}
		return built, nil
	}
	p.mutex.RLock()
	target, ok := p.sessions[connectionID]
	p.mutex.RUnlock()
	if ok {
		return target, nil
	}
	return nil, fmt.Errorf("Portainer connection %q is not established and no lifecycle payload was supplied", connectionID)
}

// mcpValues builds the request shape the existing handlers expect.
func (p *plugin) mcpValues(ctx mcp.Context) (map[string]any, error) {
	connectionID, err := mcp.ConnectionID(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := p.mcpSession(ctx); err != nil {
		return nil, err
	}
	return map[string]any{"connectionId": connectionID}, nil
}

func asError(pluginError *dbxpluginsdk.PluginError) error {
	if pluginError == nil {
		return nil
	}
	return errors.New(pluginError.Message)
}

func optionalStringArg(args map[string]any, key string, maxLength int) (string, bool, error) {
	value, ok, err := mcp.StringValue(args, key)
	if err != nil {
		return "", false, err
	}
	if ok && maxLength > 0 && len(value) > maxLength {
		return "", false, fmt.Errorf("argument %q is too long (maximum %d bytes)", key, maxLength)
	}
	return value, ok, nil
}

func requiredStringArg(args map[string]any, key string, maxLength int) (string, error) {
	value, ok, err := optionalStringArg(args, key, maxLength)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("argument %q is required", key)
	}
	return value, nil
}

func setOptionalString(values, args map[string]any, key string, maxLength int) error {
	value, ok, err := optionalStringArg(args, key, maxLength)
	if err != nil {
		return err
	}
	if ok {
		values[key] = value
	}
	return nil
}

func setOptionalBool(values, args map[string]any, key string) error {
	value, ok, err := mcp.BoolValue(args, key)
	if err != nil {
		return err
	}
	if ok {
		values[key] = value
	}
	return nil
}

func optionalPositiveID(args map[string]any, key string) (int, bool, error) {
	value, ok, err := mcp.IntValue(args, key)
	if err != nil {
		return 0, false, err
	}
	if ok && (value <= 0 || value > maxPortainerID) {
		return 0, false, fmt.Errorf("argument %q must be a positive Portainer id", key)
	}
	return value, ok, nil
}

func requirePositiveID(args map[string]any, key string) (int, error) {
	value, ok, err := optionalPositiveID(args, key)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, fmt.Errorf("argument %q is required and must be a positive Portainer id", key)
	}
	return value, nil
}

// resolveContainerID accepts a container id (full or short) or a container
// name, so a model can address containers the way it saw them.
func resolveContainerID(target *session, endpointID int, reference string) (string, error) {
	trimmed := strings.TrimSpace(reference)
	if trimmed == "" {
		return "", errors.New("container name or id must not be empty")
	}
	if strings.HasPrefix(trimmed, k8sContainerIDPrefix) {
		if _, _, _, ok := decodeK8sContainerID(trimmed); ok {
			return trimmed, nil
		}
	}
	if len(trimmed) >= 12 && isHexString(trimmed) {
		return trimmed, nil
	}
	kubernetes, pluginError := isKubernetesEndpoint(target, endpointID)
	if pluginError != nil {
		return "", asError(pluginError)
	}
	if kubernetes {
		if _, _, _, ok := decodeK8sContainerID(trimmed); ok {
			return trimmed, nil
		}
	}
	containers, _, pluginError := listContainers(target, endpointID, map[string]any{"all": true})
	if pluginError != nil {
		return "", asError(pluginError)
	}
	for _, container := range containers {
		if strings.EqualFold(container.displayName(), trimmed) {
			return container.ID, nil
		}
	}
	matches := make([]string, 0, 4)
	for _, container := range containers {
		if strings.Contains(strings.ToLower(container.displayName()), strings.ToLower(trimmed)) {
			matches = append(matches, container.displayName())
		}
	}
	if len(matches) == 1 {
		for _, container := range containers {
			if container.displayName() == matches[0] {
				return container.ID, nil
			}
		}
	}
	if len(matches) > 1 {
		return "", fmt.Errorf("container name %q is ambiguous; matches: %s", reference, strings.Join(matches, ", "))
	}
	return "", fmt.Errorf("no container matches %q in environment %d", reference, endpointID)
}

func isHexString(value string) bool {
	for _, character := range value {
		if (character < '0' || character > '9') && (character < 'a' || character > 'f') && (character < 'A' || character > 'F') {
			return false
		}
	}
	return true
}

func matchesState(state, filter string) bool {
	switch strings.ToLower(filter) {
	case "", "all":
		return true
	case "running":
		return state == "running" || state == "paused" || state == "restarting"
	case "stopped":
		return state == "exited" || state == "dead" || state == "created"
	}
	return false
}

func containsFold(haystack, needle string) bool {
	if needle == "" {
		return true
	}
	return strings.Contains(strings.ToLower(haystack), strings.ToLower(needle))
}

/* -------------------------------------------------------------- core tools */

func (p *plugin) toolListEnvironments(ctx mcp.Context) (any, error) {
	values, err := p.mcpValues(ctx)
	if err != nil {
		return nil, err
	}
	includeOffline, err := mcp.OptionalBool(ctx.Arguments, "includeOffline", true)
	if err != nil {
		return nil, err
	}
	limit, err := mcp.BoundedInt(ctx.Arguments, "limit", defaultResourceLimit, 1, maxResourceLimit)
	if err != nil {
		return nil, err
	}
	result, pluginError := p.handleEndpoints(values)
	if pluginError != nil {
		return nil, asError(pluginError)
	}
	payload, _ := result.(map[string]any)
	items, _ := payload["items"].([]map[string]any)
	environments := make([]map[string]any, 0, len(items))
	for _, item := range items {
		status := toInt(item["status"])
		if !includeOffline && status != 1 {
			continue
		}
		endpointTypeValue := toInt(item["type"])
		raw := map[string]any{"URL": toStr(item["url"]), "PublicURL": toStr(item["publicUrl"])}
		environments = append(environments, map[string]any{
			"id":        toInt(item["id"]),
			"name":      toStr(item["name"]),
			"type":      endpointTypeValue,
			"typeLabel": endpointTypeLabel(endpointTypeValue),
			"platform":  endpointPlatform(endpointTypeValue),
			"status":    status,
			"online":    status == 1,
			"url":       sanitizeEndpointURL(toStr(item["url"])),
			"publicUrl": sanitizeEndpointURL(toStr(item["publicUrl"])),
			"host":      endpointHost(raw),
		})
	}
	sort.Slice(environments, func(left, right int) bool {
		return toInt(environments[left]["id"]) < toInt(environments[right]["id"])
	})
	page, total, truncated := pageResourceItems(environments, limit)
	response := map[string]any{
		"total":        total,
		"returned":     len(page),
		"count":        len(page),
		"truncated":    truncated,
		"environments": page,
	}
	if truncated {
		response["note"] = fmt.Sprintf("Result was limited to %d environments; increase limit or filter by includeOffline", limit)
	}
	return response, nil
}

func (p *plugin) toolListStacks(ctx mcp.Context) (any, error) {
	values, err := p.mcpValues(ctx)
	if err != nil {
		return nil, err
	}
	endpointID, err := requirePositiveID(ctx.Arguments, "environmentId")
	if err != nil {
		return nil, err
	}
	nameContains, _, err := optionalStringArg(ctx.Arguments, "nameContains", 256)
	if err != nil {
		return nil, err
	}
	limit, err := mcp.BoundedInt(ctx.Arguments, "limit", defaultResourceLimit, 1, maxResourceLimit)
	if err != nil {
		return nil, err
	}
	values["endpointId"] = endpointID
	result, pluginError := p.handleStacks(values)
	if pluginError != nil {
		return nil, asError(pluginError)
	}
	payload, _ := result.(map[string]any)
	items, _ := payload["items"].([]map[string]any)
	stacks := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if nameContains != "" && !containsFold(toStr(item["name"]), nameContains) {
			continue
		}
		stacks = append(stacks, map[string]any{
			"name":       toStr(item["name"]),
			"containers": toInt(item["containers"]),
			"running":    toInt(item["running"]),
			"services":   toInt(item["services"]),
			"health":     toStr(item["health"]),
		})
	}
	page, total, truncated := pageResourceItems(stacks, limit)
	response := map[string]any{
		"environmentId": endpointID,
		"total":         total,
		"returned":      len(page),
		"count":         len(page),
		"truncated":     truncated,
		"stacks":        page,
	}
	if truncated {
		response["note"] = fmt.Sprintf("Result was limited to %d groups; add nameContains or reduce the environment scope", limit)
	}
	return response, nil
}

type containerQueryOptions struct {
	state           string
	onlyDatabases   bool
	nameContains    string
	imageContains   string
	serviceContains string
	limit           int
}

func parseContainerQueryOptions(args map[string]any) (containerQueryOptions, error) {
	options := containerQueryOptions{}
	var err error
	options.state, err = mcp.EnumArg(args, "state", "all", "all", "running", "stopped")
	if err != nil {
		return options, err
	}
	options.onlyDatabases, err = mcp.OptionalBool(args, "onlyDatabases", false)
	if err != nil {
		return options, err
	}
	options.nameContains, _, err = optionalStringArg(args, "nameContains", 256)
	if err != nil {
		return options, err
	}
	options.imageContains, _, err = optionalStringArg(args, "imageContains", 512)
	if err != nil {
		return options, err
	}
	options.serviceContains, _, err = optionalStringArg(args, "serviceContains", 256)
	if err != nil {
		return options, err
	}
	options.limit, err = mcp.BoundedInt(args, "limit", defaultContainerLimit, 1, maxContainerLimit)
	return options, err
}

func (p *plugin) toolListContainers(ctx mcp.Context) (any, error) {
	values, err := p.mcpValues(ctx)
	if err != nil {
		return nil, err
	}
	endpointID, err := requirePositiveID(ctx.Arguments, "environmentId")
	if err != nil {
		return nil, err
	}
	stack, hasStack, err := optionalStringArg(ctx.Arguments, "stack", 253)
	if err != nil {
		return nil, err
	}
	options, err := parseContainerQueryOptions(ctx.Arguments)
	if err != nil {
		return nil, err
	}
	values["endpointId"] = endpointID
	if hasStack {
		values["stack"] = stack
		result, pluginError := p.handleStackContainers(values)
		if pluginError != nil {
			return nil, asError(pluginError)
		}
		payload, _ := result.(map[string]any)
		items, _ := payload["items"].([]map[string]any)
		return shapeContainers(endpointID, items, stack, options), nil
	}
	values["all"] = true
	result, pluginError := p.handleContainers(values)
	if pluginError != nil {
		return nil, asError(pluginError)
	}
	payload, _ := result.(map[string]any)
	items, _ := payload["items"].([]map[string]any)
	return shapeContainers(endpointID, items, "", options), nil
}

func shapeContainers(endpointID int, items []map[string]any, stack string, options containerQueryOptions) map[string]any {
	containers := make([]map[string]any, 0, len(items))
	for _, item := range items {
		name := toStr(item["name"])
		image := toStr(item["image"])
		service := toStr(item["service"])
		if options.onlyDatabases && toStr(item["dbxType"]) == "" {
			continue
		}
		if !matchesState(toStr(item["state"]), options.state) {
			continue
		}
		if !containsFold(name, options.nameContains) || !containsFold(image, options.imageContains) || !containsFold(service, options.serviceContains) {
			continue
		}
		entry := map[string]any{
			"id":      toStr(item["id"]),
			"name":    name,
			"state":   toStr(item["state"]),
			"health":  toStr(item["health"]),
			"image":   image,
			"stack":   toStr(item["stack"]),
			"service": service,
			"ports":   item["ports"],
		}
		if engine := toStr(item["engine"]); engine != "" {
			entry["engine"] = engine
			entry["dbxType"] = toStr(item["dbxType"])
		}
		containers = append(containers, entry)
	}
	sort.Slice(containers, func(left, right int) bool {
		return toStr(containers[left]["name"]) < toStr(containers[right]["name"])
	})
	page, total, truncated := pageResourceItems(containers, options.limit)
	response := map[string]any{
		"environmentId": endpointID,
		"total":         total,
		"returned":      len(page),
		"count":         len(page),
		"truncated":     truncated,
		"containers":    page,
	}
	if stack != "" {
		response["stack"] = stack
	}
	if truncated {
		response["note"] = fmt.Sprintf("Result was limited to %d containers; narrow it with nameContains, stack or state", options.limit)
	}
	return response
}

func (p *plugin) toolFindContainers(ctx mcp.Context) (any, error) {
	values, err := p.mcpValues(ctx)
	if err != nil {
		return nil, err
	}
	endpointID, err := requirePositiveID(ctx.Arguments, "environmentId")
	if err != nil {
		return nil, err
	}
	name, err := requiredStringArg(ctx.Arguments, "name", 256)
	if err != nil {
		return nil, err
	}
	state, err := mcp.EnumArg(ctx.Arguments, "state", "all", "all", "running", "stopped")
	if err != nil {
		return nil, err
	}
	limit, err := mcp.BoundedInt(ctx.Arguments, "limit", defaultFindLimit, 1, maxFindLimit)
	if err != nil {
		return nil, err
	}
	values["endpointId"] = endpointID
	values["all"] = true
	result, pluginError := p.handleContainers(values)
	if pluginError != nil {
		return nil, asError(pluginError)
	}
	payload, _ := result.(map[string]any)
	items, _ := payload["items"].([]map[string]any)
	matches := make([]map[string]any, 0, limit)
	for _, item := range items {
		if !containsFold(toStr(item["name"]), name) || !matchesState(toStr(item["state"]), state) {
			continue
		}
		matches = append(matches, map[string]any{
			"id":      toStr(item["id"]),
			"name":    toStr(item["name"]),
			"stack":   toStr(item["stack"]),
			"service": toStr(item["service"]),
			"state":   toStr(item["state"]),
			"health":  toStr(item["health"]),
			"image":   toStr(item["image"]),
		})
	}
	sort.Slice(matches, func(left, right int) bool {
		return toStr(matches[left]["name"]) < toStr(matches[right]["name"])
	})
	page, total, truncated := pageResourceItems(matches, limit)
	response := map[string]any{
		"environmentId": endpointID,
		"query":         name,
		"state":         state,
		"total":         total,
		"returned":      len(page),
		"count":         len(page),
		"truncated":     truncated,
		"matches":       page,
	}
	if truncated {
		response["note"] = fmt.Sprintf("Matches were limited to %d results; use a more specific name or state", limit)
	}
	return response, nil
}

func (p *plugin) toolFindDatabases(ctx mcp.Context) (any, error) {
	values, err := p.mcpValues(ctx)
	if err != nil {
		return nil, err
	}
	endpointID, err := requirePositiveID(ctx.Arguments, "environmentId")
	if err != nil {
		return nil, err
	}
	engineFilter, _, err := optionalStringArg(ctx.Arguments, "engine", 64)
	if err != nil {
		return nil, err
	}
	engineFilter = strings.ToLower(engineFilter)
	runningOnly, err := mcp.OptionalBool(ctx.Arguments, "runningOnly", true)
	if err != nil {
		return nil, err
	}
	limit, err := mcp.BoundedInt(ctx.Arguments, "limit", defaultContainerLimit, 1, maxContainerLimit)
	if err != nil {
		return nil, err
	}
	values["endpointId"] = endpointID
	result, pluginError := p.handleDatabases(values)
	if pluginError != nil {
		return nil, asError(pluginError)
	}
	payload, _ := result.(map[string]any)
	items, _ := payload["items"].([]map[string]any)
	databases := make([]map[string]any, 0, len(items))
	for _, item := range items {
		engine := strings.ToLower(toStr(item["engine"]))
		if engineFilter != "" && engine != engineFilter {
			continue
		}
		if runningOnly && toStr(item["state"]) != "running" {
			continue
		}
		databases = append(databases, map[string]any{
			"containerName": toStr(item["containerName"]),
			"containerId":   toStr(item["containerId"]),
			"engine":        engine,
			"dbxType":       toStr(item["dbxType"]),
			"host":          toStr(item["host"]),
			"port":          toInt(item["port"]),
			"containerPort": toInt(item["privatePort"]),
			"state":         toStr(item["state"]),
			"image":         toStr(item["image"]),
		})
	}
	sort.Slice(databases, func(left, right int) bool {
		return toStr(databases[left]["containerName"]) < toStr(databases[right]["containerName"])
	})
	page, total, truncated := pageResourceItems(databases, limit)
	response := map[string]any{
		"environmentId": endpointID,
		"total":         total,
		"returned":      len(page),
		"count":         len(page),
		"truncated":     truncated,
		"databases":     page,
	}
	if engineFilter != "" {
		response["engine"] = engineFilter
	}
	response["runningOnly"] = runningOnly
	if truncated {
		response["note"] = fmt.Sprintf("Result was limited to %d database containers; add an engine filter or increase limit", limit)
	}
	return response, nil
}

func (p *plugin) toolInspectContainer(ctx mcp.Context) (any, error) {
	values, err := p.mcpValues(ctx)
	if err != nil {
		return nil, err
	}
	endpointID, err := requirePositiveID(ctx.Arguments, "environmentId")
	if err != nil {
		return nil, err
	}
	reference, err := requiredStringArg(ctx.Arguments, "container", 256)
	if err != nil {
		return nil, err
	}
	target, err := p.mcpSession(ctx)
	if err != nil {
		return nil, err
	}
	containerID, err := resolveContainerID(target, endpointID, reference)
	if err != nil {
		return nil, err
	}
	values["endpointId"] = endpointID
	values["containerId"] = containerID
	result, pluginError := p.handleInspect(values)
	if pluginError != nil {
		return nil, asError(pluginError)
	}
	payload, _ := result.(map[string]any)
	if payload == nil {
		payload = map[string]any{}
	}
	payload["environmentId"] = endpointID
	payload["resolvedContainer"] = reference
	return payload, nil
}

type logQueryOptions struct {
	tail         int
	rangeValue   string
	since        string
	timestamps   bool
	previous     bool
	stream       string
	search       string
	regex        string
	ignoreCase   bool
	contextLines int
	maxBytes     int
}

func parseLogQueryOptions(args map[string]any) (logQueryOptions, error) {
	options := logQueryOptions{}
	var err error
	options.tail, err = mcp.BoundedInt(args, "tail", defaultLogLines, 1, maxLogLines)
	if err != nil {
		return options, err
	}
	options.rangeValue, err = mcp.EnumArg(args, "range", "all", "all", "1h", "24h", "7d")
	if err != nil {
		return options, err
	}
	options.since, _, err = optionalStringArg(args, "since", 128)
	if err != nil {
		return options, err
	}
	options.timestamps, err = mcp.OptionalBool(args, "timestamps", true)
	if err != nil {
		return options, err
	}
	options.previous, err = mcp.OptionalBool(args, "previous", false)
	if err != nil {
		return options, err
	}
	options.stream, err = mcp.EnumArg(args, "stream", "both", "both", "stdout", "stderr")
	if err != nil {
		return options, err
	}
	options.search, _, err = optionalStringArg(args, "search", 512)
	if err != nil {
		return options, err
	}
	options.regex, _, err = optionalStringArg(args, "regex", 1024)
	if err != nil {
		return options, err
	}
	options.ignoreCase, err = mcp.OptionalBool(args, "ignoreCase", true)
	if err != nil {
		return options, err
	}
	options.contextLines, err = mcp.BoundedInt(args, "contextLines", defaultLogContext, 0, maxLogContext)
	if err != nil {
		return options, err
	}
	options.maxBytes, err = mcp.BoundedInt(args, "maxBytes", maxMCPLogBytes, minMCPLogBytes, maxMCPLogBytes)
	return options, err
}

func (p *plugin) toolContainerLogs(ctx mcp.Context) (any, error) {
	values, err := p.mcpValues(ctx)
	if err != nil {
		return nil, err
	}
	endpointID, err := requirePositiveID(ctx.Arguments, "environmentId")
	if err != nil {
		return nil, err
	}
	reference, err := requiredStringArg(ctx.Arguments, "container", 256)
	if err != nil {
		return nil, err
	}
	options, err := parseLogQueryOptions(ctx.Arguments)
	if err != nil {
		return nil, err
	}
	target, err := p.mcpSession(ctx)
	if err != nil {
		return nil, err
	}
	containerID, err := resolveContainerID(target, endpointID, reference)
	if err != nil {
		return nil, err
	}
	values["endpointId"] = endpointID
	values["containerId"] = containerID
	values["tail"] = options.tail
	values["timestamps"] = options.timestamps
	values["previous"] = options.previous
	values["stream"] = options.stream
	if options.since != "" {
		values["since"] = options.since
	} else {
		values["range"] = options.rangeValue
	}
	result, pluginError := p.fetchContainerLogText(values, mcpFetchLogBytes)
	if pluginError != nil {
		return nil, asError(pluginError)
	}
	payload, _ := result.(map[string]any)
	response, err := shapeLogResult(toStr(payload["text"]), toInt(payload["bytes"]), toBool(payload["truncated"]), toBool(payload["notice"]), options)
	if err != nil {
		return nil, err
	}
	response["environmentId"] = endpointID
	response["container"] = reference
	response["containerId"] = containerID
	response["stream"] = options.stream
	response["tail"] = options.tail
	response["timestamps"] = options.timestamps
	response["previous"] = options.previous
	if options.since != "" {
		response["since"] = options.since
	} else {
		response["range"] = options.rangeValue
	}
	return response, nil
}

func shapeLogResult(text string, sourceBytes int, sourceTruncated, sourceNotice bool, options logQueryOptions) (map[string]any, error) {
	var matcher *regexp.Regexp
	if options.regex != "" {
		pattern := options.regex
		if options.ignoreCase {
			pattern = "(?i:" + pattern + ")"
		}
		compiled, err := regexp.Compile(pattern)
		if err != nil {
			return nil, fmt.Errorf("argument \"regex\" is invalid: %w", err)
		}
		matcher = compiled
	}
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	normalized = strings.TrimSuffix(normalized, "\n")
	lines := []string{}
	if normalized != "" {
		lines = strings.Split(normalized, "\n")
	}
	hasFilter := options.search != "" || matcher != nil
	matched := make([]bool, len(lines))
	matchedIndices := make([]int, 0, len(lines))
	for index, line := range lines {
		matches := true
		if options.search != "" {
			if options.ignoreCase {
				matches = containsFold(line, options.search)
			} else {
				matches = strings.Contains(line, options.search)
			}
		}
		if matches && matcher != nil {
			matches = matcher.MatchString(line)
		}
		if !hasFilter || matches {
			matched[index] = true
			matchedIndices = append(matchedIndices, index)
		}
	}
	selectedSet := map[int]struct{}{}
	for _, index := range matchedIndices {
		start := index - options.contextLines
		if start < 0 {
			start = 0
		}
		end := index + options.contextLines
		if end >= len(lines) {
			end = len(lines) - 1
		}
		for candidate := start; candidate <= end; candidate++ {
			selectedSet[candidate] = struct{}{}
		}
	}
	selected := make([]int, 0, len(selectedSet))
	for index := range selectedSet {
		selected = append(selected, index)
	}
	sort.Ints(selected)
	logs, returnedLines, outputTruncated, partialFirstLine := selectLogSuffix(lines, selected, options.maxBytes)
	truncated := sourceTruncated || outputTruncated
	filters := map[string]any{
		"ignoreCase":   options.ignoreCase,
		"contextLines": options.contextLines,
	}
	if options.search != "" {
		filters["search"] = options.search
	}
	if options.regex != "" {
		filters["regex"] = options.regex
	}
	notes := []string{}
	if sourceTruncated {
		notes = append(notes, "The source logs exceeded the 4 MiB fetch window and were tail-truncated before filtering; match results may be incomplete")
	}
	if outputTruncated {
		notes = append(notes, "The response exceeded maxBytes; only the newest selected lines were kept, so matches or context may be incomplete")
	}
	response := map[string]any{
		"totalLines":      len(lines),
		"matchedLines":    len(matchedIndices),
		"returnedLines":   returnedLines,
		"truncated":       truncated,
		"sourceTruncated": sourceTruncated,
		"outputTruncated": outputTruncated,
		"sourceBytes":     sourceBytes,
		"maxBytes":        options.maxBytes,
		"filters":         filters,
		"logs":            logs,
	}
	if partialFirstLine {
		response["partialFirstLine"] = true
	}
	if sourceNotice {
		response["notice"] = true
	}
	if len(notes) > 0 {
		response["note"] = strings.Join(notes, "; ")
	}
	return response, nil
}

// selectLogSuffix keeps complete newest lines when possible. If the newest
// selected line alone exceeds the byte cap, it keeps a valid UTF-8 suffix and
// flags the partial line explicitly.
func selectLogSuffix(lines []string, selected []int, maxBytes int) (string, int, bool, bool) {
	if len(selected) == 0 {
		return "", 0, false, false
	}
	reversed := make([]string, 0, len(selected))
	used := 0
	for index := len(selected) - 1; index >= 0; index-- {
		line := lines[selected[index]]
		cost := len(line)
		if len(reversed) > 0 {
			cost++
		}
		if used+cost <= maxBytes {
			reversed = append(reversed, line)
			used += cost
			continue
		}
		if len(reversed) == 0 {
			part := truncateUTF8Tail(line, maxBytes)
			if part == "" {
				return "", 0, true, true
			}
			return part, 1, true, true
		}
		break
	}
	for left, right := 0, len(reversed)-1; left < right; left, right = left+1, right-1 {
		reversed[left], reversed[right] = reversed[right], reversed[left]
	}
	return strings.Join(reversed, "\n"), len(reversed), len(reversed) < len(selected), false
}

func (p *plugin) toolContainerStats(ctx mcp.Context) (any, error) {
	values, err := p.mcpValues(ctx)
	if err != nil {
		return nil, err
	}
	endpointID, err := requirePositiveID(ctx.Arguments, "environmentId")
	if err != nil {
		return nil, err
	}
	reference, err := requiredStringArg(ctx.Arguments, "container", 256)
	if err != nil {
		return nil, err
	}
	target, err := p.mcpSession(ctx)
	if err != nil {
		return nil, err
	}
	containerID, err := resolveContainerID(target, endpointID, reference)
	if err != nil {
		return nil, err
	}
	values["endpointId"] = endpointID
	values["containerId"] = containerID
	result, pluginError := p.handleStats(values)
	if pluginError != nil {
		return nil, asError(pluginError)
	}
	payload, _ := result.(map[string]any)
	return map[string]any{
		"environmentId": endpointID,
		"container":     reference,
		"containerId":   containerID,
		"cpuPercent":    fmt.Sprintf("%.2f%%", numberFrom(payload["cpuPercent"])),
		"memoryUsage":   formatBytes(numberFrom(payload["memoryUsage"])),
		"memoryLimit":   formatBytes(numberFrom(payload["memoryLimit"])),
		"memoryPercent": fmt.Sprintf("%.1f%%", numberFrom(payload["memoryPercent"])),
		"networkRx":     formatBytes(numberFrom(payload["networkRx"])),
		"networkTx":     formatBytes(numberFrom(payload["networkTx"])),
		"blockRead":     formatBytes(numberFrom(payload["blockRead"])),
		"blockWrite":    formatBytes(numberFrom(payload["blockWrite"])),
		"pids":          toInt(payload["pids"]),
		"sampledAt":     toStr(payload["read"]),
	}, nil
}

func (p *plugin) toolOverview(ctx mcp.Context) (any, error) {
	values, err := p.mcpValues(ctx)
	if err != nil {
		return nil, err
	}
	endpointID, err := requirePositiveID(ctx.Arguments, "environmentId")
	if err != nil {
		return nil, err
	}
	target, err := p.mcpSession(ctx)
	if err != nil {
		return nil, err
	}
	values["endpointId"] = endpointID
	values["all"] = true

	environmentResult, pluginError := p.handleEnvironmentInfo(values)
	if pluginError != nil {
		return nil, asError(pluginError)
	}
	environment, _ := environmentResult.(map[string]any)

	containersResult, pluginError := p.handleContainers(values)
	if pluginError != nil {
		return nil, asError(pluginError)
	}
	containersPayload, _ := containersResult.(map[string]any)
	containers, _ := containersPayload["items"].([]map[string]any)

	stacksResult, pluginError := p.handleStacks(values)
	if pluginError != nil {
		return nil, asError(pluginError)
	}
	stacksPayload, _ := stacksResult.(map[string]any)
	stacks, _ := stacksPayload["items"].([]map[string]any)

	databasesResult, pluginError := p.handleDatabases(values)
	if pluginError != nil {
		return nil, asError(pluginError)
	}
	databasesPayload, _ := databasesResult.(map[string]any)
	databases, _ := databasesPayload["items"].([]map[string]any)

	running := 0
	unhealthy := 0
	for _, container := range containers {
		if toStr(container["state"]) == "running" {
			running++
		}
		if toStr(container["health"]) == "unhealthy" {
			unhealthy++
		}
	}
	engines := map[string]int{}
	for _, database := range databases {
		engines[toStr(database["engine"])]++
	}
	return map[string]any{
		"environmentId":    endpointID,
		"host":             p.endpointHostFor(target, endpointID),
		"environment":      environment,
		"containers":       len(containers),
		"running":          running,
		"unhealthy":        unhealthy,
		"stacks":           len(stacks),
		"databaseCount":    len(databases),
		"databaseEngines":  engines,
		"databaseHostPort": toStr(databasesPayload["host"]),
	}, nil
}

func formatBytes(value float64) string {
	const unit = 1024
	if value < unit {
		return fmt.Sprintf("%.0f B", value)
	}
	units := []string{"KiB", "MiB", "GiB", "TiB"}
	size := value
	index := -1
	for size >= unit && index < len(units)-1 {
		size /= unit
		index++
	}
	return fmt.Sprintf("%.1f %s", size, units[index])
}
