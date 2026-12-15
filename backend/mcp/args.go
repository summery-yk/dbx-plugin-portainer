package mcp

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ObjectSchema builds a JSON Schema object for a tool's arguments.
func ObjectSchema(properties map[string]any, required []string) map[string]any {
	if properties == nil {
		properties = map[string]any{}
	}
	schema := map[string]any{
		"type":                 "object",
		"properties":           properties,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

// Prop describes one argument.
func Prop(kind, description string) map[string]any {
	property := map[string]any{"type": kind, "description": description}
	return property
}

// PropWithDefault describes an argument with a default value, so the model can
// omit it.
func PropWithDefault(kind, description string, fallback any) map[string]any {
	property := Prop(kind, description)
	property["default"] = fallback
	return property
}

// PropInteger describes an integer argument with an inclusive range and an
// optional default value.
func PropInteger(description string, minimum, maximum int, defaultValue ...int) map[string]any {
	property := Prop("integer", description)
	property["minimum"] = minimum
	property["maximum"] = maximum
	if len(defaultValue) > 0 {
		property["default"] = defaultValue[0]
	}
	return property
}

// PropStringRange describes a string argument with optional length bounds.
func PropStringRange(description string, minimum, maximum int) map[string]any {
	property := Prop("string", description)
	if minimum > 0 {
		property["minLength"] = minimum
	}
	if maximum > 0 {
		property["maxLength"] = maximum
	}
	return property
}

// PropEnum describes an enumerated string argument.
func PropEnum(description string, values ...string) map[string]any {
	property := map[string]any{"type": "string", "description": description}
	if len(values) > 0 {
		property["enum"] = values
	}
	return property
}

// PropEnumWithDefault describes an enumerated string argument and declares
// its default value in JSON Schema.
func PropEnumWithDefault(description, fallback string, values ...string) map[string]any {
	property := PropEnum(description, values...)
	property["default"] = fallback
	return property
}

// MapArg returns a nested object argument, or nil when absent.
func MapArg(args map[string]any, key string) map[string]any {
	if args == nil {
		return nil
	}
	if nested, ok := args[key].(map[string]any); ok {
		return nested
	}
	return nil
}

// StringArg reads a string argument, returning fallback when absent or blank.
func StringArg(args map[string]any, key, fallback string) string {
	if args == nil {
		return fallback
	}
	value, ok := args[key]
	if !ok {
		return fallback
	}
	text, ok := value.(string)
	if !ok {
		return fallback
	}
	if trimmed := strings.TrimSpace(text); trimmed != "" {
		return trimmed
	}
	return fallback
}

// StringSliceArg reads a string array argument.
func StringSliceArg(args map[string]any, key string) []string {
	if args == nil {
		return nil
	}
	raw, ok := args[key]
	if !ok {
		return nil
	}
	switch typed := raw.(type) {
	case []string:
		return typed
	case []any:
		values := make([]string, 0, len(typed))
		for _, item := range typed {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				values = append(values, strings.TrimSpace(text))
			}
		}
		return values
	case string:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return nil
		}
		parts := strings.Split(trimmed, ",")
		values := make([]string, 0, len(parts))
		for _, part := range parts {
			if value := strings.TrimSpace(part); value != "" {
				values = append(values, value)
			}
		}
		return values
	}
	return nil
}

// IntArg reads an integer argument, accepting JSON numbers and numeric strings
// because models sometimes send "100" instead of 100.
func IntArg(args map[string]any, key string, fallback int) int {
	if args == nil {
		return fallback
	}
	raw, ok := args[key]
	if !ok {
		return fallback
	}
	switch typed := raw.(type) {
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) {
			return fallback
		}
		return int(typed)
	case int:
		return typed
	case json.Number:
		if parsed, err := typed.Int64(); err == nil {
			return int(parsed)
		}
	case string:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return fallback
		}
		var parsed int
		if _, err := fmt.Sscanf(trimmed, "%d", &parsed); err == nil {
			return parsed
		}
	}
	return fallback
}

// BoolArg reads a boolean argument.
func BoolArg(args map[string]any, key string, fallback bool) bool {
	if args == nil {
		return fallback
	}
	raw, ok := args[key]
	if !ok {
		return fallback
	}
	switch typed := raw.(type) {
	case bool:
		return typed
	case string:
		switch strings.ToLower(strings.TrimSpace(typed)) {
		case "true", "1", "yes", "on":
			return true
		case "false", "0", "no", "off":
			return false
		}
	case float64:
		return typed != 0
	}
	return fallback
}

// StringValue reads an optional string with strict type checking. A missing or
// blank string is reported as absent so callers can apply their own fallback.
func StringValue(args map[string]any, key string) (string, bool, error) {
	if args == nil {
		return "", false, nil
	}
	raw, ok := args[key]
	if !ok || raw == nil {
		return "", false, nil
	}
	value, ok := raw.(string)
	if !ok {
		return "", false, fmt.Errorf("argument %q must be a string", key)
	}
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", false, nil
	}
	return trimmed, true, nil
}

// OptionalString returns fallback when the argument is absent and an error
// when it has the wrong type.
func OptionalString(args map[string]any, key, fallback string) (string, error) {
	value, ok, err := StringValue(args, key)
	if err != nil {
		return "", err
	}
	if !ok {
		return fallback, nil
	}
	return value, nil
}

// IntValue reads an optional integer with strict type checking. JSON numbers
// and numeric strings are accepted, but fractional values and other types are
// rejected instead of being silently defaulted.
func IntValue(args map[string]any, key string) (int, bool, error) {
	if args == nil {
		return 0, false, nil
	}
	raw, ok := args[key]
	if !ok || raw == nil {
		return 0, false, nil
	}
	var parsed int64
	switch typed := raw.(type) {
	case int:
		return typed, true, nil
	case int8:
		return int(typed), true, nil
	case int16:
		return int(typed), true, nil
	case int32:
		return int(typed), true, nil
	case int64:
		if int64(int(typed)) != typed {
			return 0, false, fmt.Errorf("argument %q is outside the supported integer range", key)
		}
		return int(typed), true, nil
	case uint:
		if uint64(typed) > uint64(^uint(0)>>1) {
			return 0, false, fmt.Errorf("argument %q is outside the supported integer range", key)
		}
		return int(typed), true, nil
	case uint64:
		if typed > uint64(^uint(0)>>1) {
			return 0, false, fmt.Errorf("argument %q is outside the supported integer range", key)
		}
		return int(typed), true, nil
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) || math.Trunc(typed) != typed {
			return 0, false, fmt.Errorf("argument %q must be an integer", key)
		}
		parsed = int64(typed)
	case json.Number:
		number, err := typed.Int64()
		if err != nil {
			return 0, false, fmt.Errorf("argument %q must be an integer", key)
		}
		parsed = number
	case string:
		number, err := strconv.ParseInt(strings.TrimSpace(typed), 10, 64)
		if err != nil {
			return 0, false, fmt.Errorf("argument %q must be an integer", key)
		}
		parsed = number
	default:
		return 0, false, fmt.Errorf("argument %q must be an integer", key)
	}
	if int64(int(parsed)) != parsed {
		return 0, false, fmt.Errorf("argument %q is outside the supported integer range", key)
	}
	return int(parsed), true, nil
}

// OptionalInt returns fallback when the argument is absent and rejects values
// with the wrong type or a fractional number.
func OptionalInt(args map[string]any, key string, fallback int) (int, error) {
	value, ok, err := IntValue(args, key)
	if err != nil {
		return 0, err
	}
	if !ok {
		return fallback, nil
	}
	return value, nil
}

// BoundedInt reads an optional integer and enforces an inclusive range.
func BoundedInt(args map[string]any, key string, fallback, low, high int) (int, error) {
	value, err := OptionalInt(args, key, fallback)
	if err != nil {
		return 0, err
	}
	if value < low || value > high {
		return 0, fmt.Errorf("argument %q must be between %d and %d", key, low, high)
	}
	return value, nil
}

// BoolValue reads an optional boolean with strict type checking. Boolean-like
// strings are accepted for model compatibility, while unrecognized strings are
// reported as errors.
func BoolValue(args map[string]any, key string) (bool, bool, error) {
	if args == nil {
		return false, false, nil
	}
	raw, ok := args[key]
	if !ok || raw == nil {
		return false, false, nil
	}
	switch typed := raw.(type) {
	case bool:
		return typed, true, nil
	case string:
		switch strings.ToLower(strings.TrimSpace(typed)) {
		case "true", "1", "yes", "on":
			return true, true, nil
		case "false", "0", "no", "off":
			return false, true, nil
		default:
			return false, false, fmt.Errorf("argument %q must be a boolean", key)
		}
	case float64:
		if typed == 0 {
			return false, true, nil
		}
		if typed == 1 {
			return true, true, nil
		}
	}
	return false, false, fmt.Errorf("argument %q must be a boolean", key)
}

// OptionalBool returns fallback when the argument is absent.
func OptionalBool(args map[string]any, key string, fallback bool) (bool, error) {
	value, ok, err := BoolValue(args, key)
	if err != nil {
		return false, err
	}
	if !ok {
		return fallback, nil
	}
	return value, nil
}

// EnumArg reads an optional enum value case-insensitively and returns the
// canonical spelling from allowed.
func EnumArg(args map[string]any, key, fallback string, allowed ...string) (string, error) {
	value, err := OptionalString(args, key, fallback)
	if err != nil {
		return "", err
	}
	for _, candidate := range allowed {
		if strings.EqualFold(value, candidate) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("argument %q must be one of: %s", key, strings.Join(allowed, ", "))
}

// Clamp constrains value to the inclusive range [low, high].
func Clamp(value, low, high int) int {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

// RequireString reads a mandatory string argument.
func RequireString(args map[string]any, key string) (string, error) {
	value, ok, err := StringValue(args, key)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", fmt.Errorf("argument %q is required", key)
	}
	return value, nil
}

// RequireInt reads a mandatory positive integer argument.
func RequireInt(args map[string]any, key string) (int, error) {
	value, ok, err := IntValue(args, key)
	if err != nil {
		return 0, err
	}
	if !ok || value <= 0 {
		return 0, fmt.Errorf("argument %q is required and must be a positive integer", key)
	}
	return value, nil
}
