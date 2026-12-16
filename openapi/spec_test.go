package openapi

import (
	"gopkg.in/yaml.v3"
	"testing"
)

// Decode the entire document. Duplicate component keys can prevent the browser
// client from loading even when a route-only check passes.
func TestContracts(t *testing.T) {
	for name, data := range map[string][]byte{"v1": V1, "v2": V2, "sites": Sites} {
		var doc map[string]any
		if err := yaml.Unmarshal(data, &doc); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if doc["openapi"] != "3.1.0" || doc["paths"] == nil {
			t.Errorf("%s: missing contract", name)
		}
	}
}
