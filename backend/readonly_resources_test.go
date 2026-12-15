package main

import (
	"reflect"
	"testing"
)

func TestSafeEndpointSnapshotKeepsOnlyWhitelistedGPUCounts(t *testing.T) {
	raw := map[string]any{
		"Kubernetes": map[string]any{
			"Snapshots": []any{
				map[string]any{
					"Time":              float64(100),
					"KubernetesVersion": "v1.31.2",
					"NodeCount":         float64(3),
					"TotalGPU": map[string]any{
						"nvidia":      float64(2),
						"intel":       3,
						"fractional":  1.5,
						"stringValue": "4",
						"nested":      map[string]any{"secret": "must-not-leak"},
					},
				},
				map[string]any{
					"Time":              float64(90),
					"KubernetesVersion": "v1.30.0",
				},
			},
		},
	}

	got := safeEndpointSnapshot(raw, "kubernetes")
	if got == nil {
		t.Fatal("safeEndpointSnapshot() returned nil")
	}
	wantGPU := map[string]int64{"nvidia": 2, "intel": 3}
	if !reflect.DeepEqual(got["totalGpu"], wantGPU) {
		t.Fatalf("totalGpu = %#v, want %#v", got["totalGpu"], wantGPU)
	}
	if got["kubernetesVersion"] != "v1.31.2" {
		t.Fatalf("kubernetesVersion = %#v, want latest snapshot version", got["kubernetesVersion"])
	}
}

func TestCopyWhenPresentRejectsStructuredValues(t *testing.T) {
	destination := map[string]any{}
	source := map[string]any{
		"name":    "docker",
		"count":   float64(4),
		"enabled": true,
		"nested":  map[string]any{"secret": "must-not-leak"},
	}

	copyWhenPresent(destination, source, "name", "name")
	copyWhenPresent(destination, source, "count", "count")
	copyWhenPresent(destination, source, "enabled", "enabled")
	copyWhenPresent(destination, source, "nested", "nested")

	want := map[string]any{"name": "docker", "count": float64(4), "enabled": true}
	if !reflect.DeepEqual(destination, want) {
		t.Fatalf("destination = %#v, want %#v", destination, want)
	}
}
