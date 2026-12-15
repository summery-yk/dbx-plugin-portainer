package mcp

import (
	"fmt"
	"strings"
)

const connectionIDArgument = "connectionId"

// ReadOnlyAnnotations returns the MCP tool annotations for an idempotent,
// non-destructive tool that reads data from an external system.
func ReadOnlyAnnotations() map[string]any {
	return map[string]any{
		"readOnlyHint":    true,
		"destructiveHint": false,
		"idempotentHint":  true,
		"openWorldHint":   true,
	}
}

// ReadOnlyTool builds a connection-bound read-only MCP tool. It applies the
// shared annotations and host-managed connectionId schema in one place so
// plugins do not need to repeat the protocol details for every tool.
func ReadOnlyTool(name, description string, schema map[string]any, handler Handler) Tool {
	return Tool{
		Name:        name,
		Description: description,
		Schema:      WithConnectionIDSchema(schema),
		Annotations: ReadOnlyAnnotations(),
		Handler:     handler,
	}
}

// WithConnectionIDSchema returns a copy of an object schema with the
// host-managed connectionId property added. DBX uses the presence of this
// property to bind a saved connection and strip the selector from the schema
// shown to the model.
func WithConnectionIDSchema(schema map[string]any) map[string]any {
	if schema == nil {
		schema = ObjectSchema(nil, nil)
	}
	cloned := cloneMap(schema)
	cloned["type"] = "object"
	properties := map[string]any{}
	if existing, ok := cloned["properties"].(map[string]any); ok {
		properties = cloneMap(existing)
	}
	if _, exists := properties[connectionIDArgument]; !exists {
		properties[connectionIDArgument] = Prop(
			"string",
			"Host-managed DBX connection id; normally supplied by DBX and not selected by the model.",
		)
	}
	cloned["properties"] = properties
	return cloned
}

// ConnectionID resolves the connection bound to one MCP call. DBX may inject
// connectionId into arguments and also supplies the saved connection under
// lifecycle.connection.id; when both are present they must agree.
func ConnectionID(ctx Context) (string, error) {
	rawArgument, argumentKeyPresent := ctx.Arguments[connectionIDArgument]
	argumentID, argumentPresent, err := StringValue(ctx.Arguments, connectionIDArgument)
	if err != nil {
		return "", err
	}
	if argumentKeyPresent && rawArgument != nil && !argumentPresent {
		return "", fmt.Errorf("arguments.%s must be a non-empty string when supplied", connectionIDArgument)
	}
	lifecycleID, lifecyclePresent, err := LifecycleConnectionID(ctx.Lifecycle)
	if err != nil {
		return "", err
	}
	if argumentPresent && lifecyclePresent && argumentID != lifecycleID {
		return "", fmt.Errorf(
			"arguments.connectionId %q does not match lifecycle.connection.id %q; refusing to cross connection boundaries",
			argumentID,
			lifecycleID,
		)
	}
	if argumentPresent {
		return argumentID, nil
	}
	if lifecyclePresent {
		return lifecycleID, nil
	}
	return "", fmt.Errorf("this tool requires a DBX-bound connection, but no connectionId or lifecycle.connection.id was supplied")
}

// LifecycleConnectionID reads lifecycle.connection.id without interpreting
// nested credential fields. A missing object is reported as absent.
func LifecycleConnectionID(lifecycle map[string]any) (string, bool, error) {
	if lifecycle == nil {
		return "", false, nil
	}
	rawConnection, exists := lifecycle["connection"]
	if !exists || rawConnection == nil {
		return "", false, nil
	}
	connection, ok := rawConnection.(map[string]any)
	if !ok {
		return "", false, fmt.Errorf("lifecycle.connection must be an object")
	}
	rawID, exists := connection["id"]
	if !exists || rawID == nil {
		return "", false, nil
	}
	id, ok := rawID.(string)
	if !ok {
		return "", false, fmt.Errorf("lifecycle.connection.id must be a string")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return "", false, fmt.Errorf("lifecycle.connection.id must be a non-empty string when supplied")
	}
	return id, true, nil
}
