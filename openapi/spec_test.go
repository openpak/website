package openapi

import (
	"encoding/json"
	"testing"

	"gopkg.in/yaml.v3"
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

func TestCollection(t *testing.T) {
	data, err := Postman()
	if err != nil {
		t.Fatal(err)
	}
	var collection struct {
		Item []struct {
			Item []struct {
				Request struct {
					Method string
					URL    struct{ Raw string }
					Auth   struct{ Type string }
				}
			}
		}
	}
	if err = json.Unmarshal(data, &collection); err != nil {
		t.Fatal(err)
	}
	entries := map[string]string{}
	for _, group := range collection.Item {
		for _, item := range group.Item {
			req := item.Request
			key := req.Method + " " + req.URL.Raw
			if _, exists := entries[key]; exists {
				t.Fatal("duplicate operation", key)
			}
			entries[key] = req.Auth.Type
		}
	}
	for k, v := range map[string]string{
		"GET https://openpak.org/api/v1/me":                         "bearer",
		"POST https://openpak.org/api/v1/token":                     "noauth",
		"GET https://splat.openpak.org/api/stages":                  "noauth",
		"GET https://splat.openpak.org/api/s2/schedules":            "noauth",
		"GET https://splat.openpak.org/api/s3/schedule":             "noauth",
		"GET https://verse.openpak.org/api/v1/communities":          "noauth",
		"GET https://crossing.openpak.org/api/v1/items":             "noauth",
		"GET https://openpak.org/api/v2/network/metadata/{{name}}":  "noauth",
	} {
		if entries[k] != v {
			t.Errorf("%s auth %q want %q", k, entries[k], v)
		}
	}
	expected := 0
	for _, data := range [][]byte{V1, V2, Sites} {
		var doc struct{ Paths map[string]map[string]any }
		if err := yaml.Unmarshal(data, &doc); err != nil {
			t.Fatal(err)
		}
		for _, ops := range doc.Paths {
			for _, method := range []string{"get", "put", "post", "delete", "patch"} {
				if ops[method] != nil {
					expected++
				}
			}
		}
	}
	if len(entries) != expected {
		t.Fatalf("%d operations exported, want %d", len(entries), expected)
	}
}
