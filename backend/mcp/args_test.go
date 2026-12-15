package mcp

import (
	"encoding/json"
	"math"
	"testing"
)

func TestIntValueAcceptsIntegerFormsAndRejectsInvalidValues(t *testing.T) {
	valid := map[string]any{
		"int":    42,
		"float":  float64(42),
		"string": " 42 ",
		"number": json.Number("42"),
	}
	for name, value := range valid {
		t.Run("valid_"+name, func(t *testing.T) {
			got, ok, err := IntValue(map[string]any{"value": value}, "value")
			if err != nil || !ok || got != 42 {
				t.Fatalf("IntValue(%#v) = (%d, %v, %v), want (42, true, nil)", value, got, ok, err)
			}
		})
	}

	invalid := map[string]any{
		"fraction":      1.5,
		"numericString": "1.5",
		"bool":          true,
		"object":        map[string]any{},
		"overflow":      "999999999999999999999999999999",
		"nan":           math.NaN(),
		"infinity":      math.Inf(1),
	}
	for name, value := range invalid {
		t.Run("invalid_"+name, func(t *testing.T) {
			if _, _, err := IntValue(map[string]any{"value": value}, "value"); err == nil {
				t.Fatalf("IntValue(%#v) unexpectedly succeeded", value)
			}
		})
	}
}

func TestBoundedIntAndStrictScalarHelpers(t *testing.T) {
	if got, err := BoundedInt(map[string]any{"limit": "25"}, "limit", 10, 1, 50); err != nil || got != 25 {
		t.Fatalf("BoundedInt = (%d, %v), want (25, nil)", got, err)
	}
	if _, err := BoundedInt(map[string]any{"limit": 51}, "limit", 10, 1, 50); err == nil {
		t.Fatal("BoundedInt accepted an out-of-range value")
	}
	if _, _, err := StringValue(map[string]any{"name": 12}, "name"); err == nil {
		t.Fatal("StringValue accepted a number")
	}
	if _, _, err := BoolValue(map[string]any{"flag": "perhaps"}, "flag"); err == nil {
		t.Fatal("BoolValue accepted an invalid string")
	}
	if got, err := EnumArg(map[string]any{"mode": "HTTPS"}, "mode", "http", "http", "https"); err != nil || got != "https" {
		t.Fatalf("EnumArg = (%q, %v), want (https, nil)", got, err)
	}
	if _, err := EnumArg(map[string]any{"mode": "ftp"}, "mode", "http", "http", "https"); err == nil {
		t.Fatal("EnumArg accepted an unknown value")
	}
	if got, err := OptionalInt(map[string]any{}, "missing", 17); err != nil || got != 17 {
		t.Fatalf("OptionalInt fallback = (%d, %v), want (17, nil)", got, err)
	}
}
