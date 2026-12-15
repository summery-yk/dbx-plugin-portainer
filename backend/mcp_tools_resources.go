package main

import (
	"strings"

	"github.com/summery-yk/dbx-plugin-portainer/backend/mcp"
)

func (p *plugin) toolSystemInfo(ctx mcp.Context) (any, error) {
	values, err := p.mcpValues(ctx)
	if err != nil {
		return nil, err
	}
	result, pluginError := p.handleSystemInfo(values)
	if pluginError != nil {
		return nil, asError(pluginError)
	}
	return result, nil
}

func (p *plugin) toolInspectEnvironment(ctx mcp.Context) (any, error) {
	values, err := p.mcpValues(ctx)
	if err != nil {
		return nil, err
	}
	endpointID, err := requirePositiveID(ctx.Arguments, "environmentId")
	if err != nil {
		return nil, err
	}
	values["endpointId"] = endpointID
	result, pluginError := p.handleEnvironmentInfo(values)
	if pluginError != nil {
		return nil, asError(pluginError)
	}
	return result, nil
}

func (p *plugin) toolListPortainerStacks(ctx mcp.Context) (any, error) {
	values, err := p.mcpValues(ctx)
	if err != nil {
		return nil, err
	}
	endpointID, hasEndpoint, err := optionalPositiveID(ctx.Arguments, "environmentId")
	if err != nil {
		return nil, err
	}
	if hasEndpoint {
		values["endpointId"] = endpointID
	}
	if err := setOptionalString(values, ctx.Arguments, "nameContains", 256); err != nil {
		return nil, err
	}
	stackType, err := mcp.EnumArg(ctx.Arguments, "type", "all", "all", "swarm", "compose", "kubernetes", "unknown")
	if err != nil {
		return nil, err
	}
	values["type"] = stackType
	status, err := mcp.EnumArg(ctx.Arguments, "status", "all", "all", "active", "inactive", "deploying", "error", "unknown")
	if err != nil {
		return nil, err
	}
	values["status"] = status
	limit, err := mcp.BoundedInt(ctx.Arguments, "limit", defaultResourceLimit, 1, maxResourceLimit)
	if err != nil {
		return nil, err
	}
	values["limit"] = limit
	result, pluginError := p.handlePortainerStacks(values)
	if pluginError != nil {
		return nil, asError(pluginError)
	}
	return result, nil
}

func (p *plugin) toolInspectPortainerStack(ctx mcp.Context) (any, error) {
	values, err := p.mcpValues(ctx)
	if err != nil {
		return nil, err
	}
	stackID, err := requirePositiveID(ctx.Arguments, "stackId")
	if err != nil {
		return nil, err
	}
	values["stackId"] = stackID
	endpointID, hasEndpoint, err := optionalPositiveID(ctx.Arguments, "environmentId")
	if err != nil {
		return nil, err
	}
	if hasEndpoint {
		values["endpointId"] = endpointID
	}
	result, pluginError := p.handlePortainerStack(values)
	if pluginError != nil {
		return nil, asError(pluginError)
	}
	return result, nil
}

func (p *plugin) toolDockerInfo(ctx mcp.Context) (any, error) {
	values, err := p.mcpValues(ctx)
	if err != nil {
		return nil, err
	}
	endpointID, err := requirePositiveID(ctx.Arguments, "environmentId")
	if err != nil {
		return nil, err
	}
	values["endpointId"] = endpointID
	result, pluginError := p.handleDockerInfo(values)
	if pluginError != nil {
		return nil, asError(pluginError)
	}
	return result, nil
}

func (p *plugin) toolListImages(ctx mcp.Context) (any, error) {
	values, err := p.mcpValues(ctx)
	if err != nil {
		return nil, err
	}
	endpointID, err := requirePositiveID(ctx.Arguments, "environmentId")
	if err != nil {
		return nil, err
	}
	values["endpointId"] = endpointID
	if err := setOptionalString(values, ctx.Arguments, "nameContains", 512); err != nil {
		return nil, err
	}
	if err := setOptionalBool(values, ctx.Arguments, "dangling"); err != nil {
		return nil, err
	}
	limit, err := mcp.BoundedInt(ctx.Arguments, "limit", defaultResourceLimit, 1, maxResourceLimit)
	if err != nil {
		return nil, err
	}
	values["limit"] = limit
	result, pluginError := p.handleDockerImages(values)
	if pluginError != nil {
		return nil, asError(pluginError)
	}
	return result, nil
}

func (p *plugin) toolListVolumes(ctx mcp.Context) (any, error) {
	values, err := p.mcpValues(ctx)
	if err != nil {
		return nil, err
	}
	endpointID, err := requirePositiveID(ctx.Arguments, "environmentId")
	if err != nil {
		return nil, err
	}
	values["endpointId"] = endpointID
	if err := setOptionalString(values, ctx.Arguments, "nameContains", 256); err != nil {
		return nil, err
	}
	if err := setOptionalString(values, ctx.Arguments, "driver", 128); err != nil {
		return nil, err
	}
	limit, err := mcp.BoundedInt(ctx.Arguments, "limit", defaultResourceLimit, 1, maxResourceLimit)
	if err != nil {
		return nil, err
	}
	values["limit"] = limit
	result, pluginError := p.handleDockerVolumes(values)
	if pluginError != nil {
		return nil, asError(pluginError)
	}
	return result, nil
}

func (p *plugin) toolListNetworks(ctx mcp.Context) (any, error) {
	values, err := p.mcpValues(ctx)
	if err != nil {
		return nil, err
	}
	endpointID, err := requirePositiveID(ctx.Arguments, "environmentId")
	if err != nil {
		return nil, err
	}
	values["endpointId"] = endpointID
	if err := setOptionalString(values, ctx.Arguments, "nameContains", 256); err != nil {
		return nil, err
	}
	if err := setOptionalString(values, ctx.Arguments, "driver", 128); err != nil {
		return nil, err
	}
	limit, err := mcp.BoundedInt(ctx.Arguments, "limit", defaultResourceLimit, 1, maxResourceLimit)
	if err != nil {
		return nil, err
	}
	values["limit"] = limit
	result, pluginError := p.handleDockerNetworks(values)
	if pluginError != nil {
		return nil, asError(pluginError)
	}
	return result, nil
}

func (p *plugin) toolListKubernetesNamespaces(ctx mcp.Context) (any, error) {
	values, err := p.mcpValues(ctx)
	if err != nil {
		return nil, err
	}
	endpointID, err := requirePositiveID(ctx.Arguments, "environmentId")
	if err != nil {
		return nil, err
	}
	values["endpointId"] = endpointID
	if err := setOptionalString(values, ctx.Arguments, "nameContains", 253); err != nil {
		return nil, err
	}
	if err := setOptionalString(values, ctx.Arguments, "labelSelector", 512); err != nil {
		return nil, err
	}
	limit, err := mcp.BoundedInt(ctx.Arguments, "limit", defaultResourceLimit, 1, maxResourceLimit)
	if err != nil {
		return nil, err
	}
	values["limit"] = limit
	result, pluginError := p.handleKubernetesNamespaces(values)
	if pluginError != nil {
		return nil, asError(pluginError)
	}
	return result, nil
}

func (p *plugin) toolListKubernetesNodes(ctx mcp.Context) (any, error) {
	values, err := p.mcpValues(ctx)
	if err != nil {
		return nil, err
	}
	endpointID, err := requirePositiveID(ctx.Arguments, "environmentId")
	if err != nil {
		return nil, err
	}
	values["endpointId"] = endpointID
	if err := setOptionalString(values, ctx.Arguments, "nameContains", 253); err != nil {
		return nil, err
	}
	if err := setOptionalString(values, ctx.Arguments, "labelSelector", 512); err != nil {
		return nil, err
	}
	status, err := mcp.EnumArg(ctx.Arguments, "status", "all", "all", "ready", "not-ready")
	if err != nil {
		return nil, err
	}
	values["status"] = status
	limit, err := mcp.BoundedInt(ctx.Arguments, "limit", defaultResourceLimit, 1, maxResourceLimit)
	if err != nil {
		return nil, err
	}
	values["limit"] = limit
	result, pluginError := p.handleKubernetesNodes(values)
	if pluginError != nil {
		return nil, asError(pluginError)
	}
	return result, nil
}

func (p *plugin) toolListKubernetesServices(ctx mcp.Context) (any, error) {
	values, err := p.mcpValues(ctx)
	if err != nil {
		return nil, err
	}
	endpointID, err := requirePositiveID(ctx.Arguments, "environmentId")
	if err != nil {
		return nil, err
	}
	values["endpointId"] = endpointID
	if err := setOptionalString(values, ctx.Arguments, "namespace", 63); err != nil {
		return nil, err
	}
	if err := setOptionalString(values, ctx.Arguments, "nameContains", 253); err != nil {
		return nil, err
	}
	if err := setOptionalString(values, ctx.Arguments, "labelSelector", 512); err != nil {
		return nil, err
	}
	serviceType, err := mcp.EnumArg(ctx.Arguments, "type", "all", "all", "ClusterIP", "NodePort", "LoadBalancer", "ExternalName")
	if err != nil {
		return nil, err
	}
	values["type"] = strings.ToLower(serviceType)
	limit, err := mcp.BoundedInt(ctx.Arguments, "limit", defaultResourceLimit, 1, maxResourceLimit)
	if err != nil {
		return nil, err
	}
	values["limit"] = limit
	result, pluginError := p.handleKubernetesServices(values)
	if pluginError != nil {
		return nil, asError(pluginError)
	}
	return result, nil
}

func (p *plugin) toolListKubernetesDeployments(ctx mcp.Context) (any, error) {
	values, err := p.mcpValues(ctx)
	if err != nil {
		return nil, err
	}
	endpointID, err := requirePositiveID(ctx.Arguments, "environmentId")
	if err != nil {
		return nil, err
	}
	values["endpointId"] = endpointID
	if err := setOptionalString(values, ctx.Arguments, "namespace", 63); err != nil {
		return nil, err
	}
	if err := setOptionalString(values, ctx.Arguments, "nameContains", 253); err != nil {
		return nil, err
	}
	if err := setOptionalString(values, ctx.Arguments, "imageContains", 512); err != nil {
		return nil, err
	}
	if err := setOptionalString(values, ctx.Arguments, "labelSelector", 512); err != nil {
		return nil, err
	}
	if err := setOptionalBool(values, ctx.Arguments, "paused"); err != nil {
		return nil, err
	}
	limit, err := mcp.BoundedInt(ctx.Arguments, "limit", defaultResourceLimit, 1, maxResourceLimit)
	if err != nil {
		return nil, err
	}
	values["limit"] = limit
	result, pluginError := p.handleKubernetesDeployments(values)
	if pluginError != nil {
		return nil, asError(pluginError)
	}
	return result, nil
}

func (p *plugin) toolListKubernetesNodeMetrics(ctx mcp.Context) (any, error) {
	values, err := p.mcpValues(ctx)
	if err != nil {
		return nil, err
	}
	endpointID, err := requirePositiveID(ctx.Arguments, "environmentId")
	if err != nil {
		return nil, err
	}
	values["endpointId"] = endpointID
	if err := setOptionalString(values, ctx.Arguments, "nameContains", 253); err != nil {
		return nil, err
	}
	if err := setOptionalString(values, ctx.Arguments, "labelSelector", 512); err != nil {
		return nil, err
	}
	limit, err := mcp.BoundedInt(ctx.Arguments, "limit", defaultResourceLimit, 1, maxResourceLimit)
	if err != nil {
		return nil, err
	}
	values["limit"] = limit
	result, pluginError := p.handleKubernetesNodeMetrics(values)
	if pluginError != nil {
		return nil, asError(pluginError)
	}
	return result, nil
}

func (p *plugin) toolListKubernetesPodMetrics(ctx mcp.Context) (any, error) {
	values, err := p.mcpValues(ctx)
	if err != nil {
		return nil, err
	}
	endpointID, err := requirePositiveID(ctx.Arguments, "environmentId")
	if err != nil {
		return nil, err
	}
	values["endpointId"] = endpointID
	if err := setOptionalString(values, ctx.Arguments, "namespace", 63); err != nil {
		return nil, err
	}
	if err := setOptionalString(values, ctx.Arguments, "nameContains", 253); err != nil {
		return nil, err
	}
	if err := setOptionalString(values, ctx.Arguments, "containerContains", 253); err != nil {
		return nil, err
	}
	if err := setOptionalString(values, ctx.Arguments, "labelSelector", 512); err != nil {
		return nil, err
	}
	limit, err := mcp.BoundedInt(ctx.Arguments, "limit", defaultResourceLimit, 1, maxResourceLimit)
	if err != nil {
		return nil, err
	}
	values["limit"] = limit
	result, pluginError := p.handleKubernetesPodMetrics(values)
	if pluginError != nil {
		return nil, asError(pluginError)
	}
	return result, nil
}
