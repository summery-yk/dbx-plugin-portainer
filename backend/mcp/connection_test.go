package mcp

import "testing"

func TestReadOnlyToolAndRegistryListExposeAnnotationsAndConnectionIDSchema(t *testing.T) {
	schema := ObjectSchema(map[string]any{"environmentId": PropInteger("environment", 1, 10)}, []string{"environmentId"})
	registry := NewRegistry()
	registry.Add(ReadOnlyTool("portainer_example", "example", schema, func(Context) (any, error) {
		return map[string]any{"ok": true}, nil
	}))

	if _, leaked := schema["properties"].(map[string]any)[connectionIDArgument]; leaked {
		t.Fatal("WithConnectionIDSchema mutated the caller's schema")
	}
	listed := registry.List()
	tools, ok := listed["tools"].([]map[string]any)
	if !ok || len(tools) != 1 {
		t.Fatalf("unexpected tools list: %#v", listed["tools"])
	}
	tool := tools[0]
	annotations, ok := tool["annotations"].(map[string]any)
	if !ok || annotations["readOnlyHint"] != true || annotations["destructiveHint"] != false {
		t.Fatalf("unexpected annotations: %#v", tool["annotations"])
	}
	inputSchema := tool["inputSchema"].(map[string]any)
	properties := inputSchema["properties"].(map[string]any)
	if _, exists := properties[connectionIDArgument]; !exists {
		t.Fatal("read-only tool schema does not declare connectionId")
	}
	if inputSchema["additionalProperties"] != false {
		t.Fatalf("additionalProperties = %#v, want false", inputSchema["additionalProperties"])
	}
}

func TestConnectionIDRequiresAgreementBetweenArgumentAndLifecycle(t *testing.T) {
	lifecycle := map[string]any{"connection": map[string]any{"id": "conn-1"}}
	if got, err := ConnectionID(Context{Arguments: map[string]any{"connectionId": "conn-1"}, Lifecycle: lifecycle}); err != nil || got != "conn-1" {
		t.Fatalf("ConnectionID = (%q, %v), want (conn-1, nil)", got, err)
	}
	if got, err := ConnectionID(Context{Lifecycle: lifecycle}); err != nil || got != "conn-1" {
		t.Fatalf("ConnectionID lifecycle-only = (%q, %v), want (conn-1, nil)", got, err)
	}
	if _, err := ConnectionID(Context{Arguments: map[string]any{"connectionId": "conn-2"}, Lifecycle: lifecycle}); err == nil {
		t.Fatal("ConnectionID allowed a cross-connection mismatch")
	}
	if _, err := ConnectionID(Context{Arguments: map[string]any{"connectionId": "  "}, Lifecycle: lifecycle}); err == nil {
		t.Fatal("ConnectionID accepted an explicitly blank connectionId")
	}
	if _, err := ConnectionID(Context{Arguments: map[string]any{"connectionId": ""}}); err == nil {
		t.Fatal("ConnectionID accepted an explicitly empty connectionId without lifecycle")
	}
	if _, err := ConnectionID(Context{}); err == nil {
		t.Fatal("ConnectionID succeeded without a bound connection")
	}
	if _, _, err := LifecycleConnectionID(map[string]any{"connection": "invalid"}); err == nil {
		t.Fatal("LifecycleConnectionID accepted a non-object connection")
	}
	if _, _, err := LifecycleConnectionID(map[string]any{"connection": map[string]any{"id": "  "}}); err == nil {
		t.Fatal("LifecycleConnectionID accepted an explicitly blank connection id")
	}
}
