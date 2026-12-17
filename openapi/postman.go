package openapi

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

// Build one collection per process from the same contracts served to Scalar.
// Only example bodies and variable names are exported. No session data enters it.
var Postman = sync.OnceValues(collection)

type server struct{ URL string }
type parameter struct {
	Name, In, Description string
	Required              bool
	Ref                   string `yaml:"$ref"`
}
type media struct {
	Example  any
	Examples map[string]struct{ Value any }
	Schema   struct {
		Properties map[string]struct{ Format string }
	}
}
type operation struct {
	Summary, Description string
	Tags                 []string
	Servers              []server
	Security             []map[string][]string
	Parameters           []parameter
	RequestBody          struct{ Content map[string]media } `yaml:"requestBody"`
	Responses            map[string]struct {
		Description string
		Content     map[string]media
	}
}
type route struct {
	Servers                       []server
	Parameters                    []parameter
	Get, Post, Put, Delete, Patch *operation
}
type spec struct {
	Servers    []server
	Security   []map[string][]string
	Paths      map[string]route
	Components struct{ Parameters map[string]parameter }
}
type object = map[string]any

var placeholder = regexp.MustCompile(`\{([^{}]+)\}`)

func collection() ([]byte, error) {
	folders := map[string][]object{}
	for _, src := range [][]byte{V1, Sites, V2} {
		var doc spec
		if err := yaml.Unmarshal(src, &doc); err != nil {
			return nil, err
		}
		for _, path := range sortedKeys(doc.Paths) {
			rt := doc.Paths[path]
			for _, entry := range []struct {
				method string
				op     *operation
			}{{"GET", rt.Get}, {"POST", rt.Post}, {"PUT", rt.Put}, {"PATCH", rt.Patch}, {"DELETE", rt.Delete}} {
				op := entry.op
				if op == nil {
					continue
				}
				if len(op.Tags) == 0 || len(doc.Servers) == 0 {
					return nil, fmt.Errorf("missing collection metadata for %s", path)
				}
				origin := doc.Servers[0].URL
				if len(rt.Servers) > 0 {
					origin = rt.Servers[0].URL
				}
				if len(op.Servers) > 0 {
					origin = op.Servers[0].URL
				}
				url := placeholder.ReplaceAllString(origin+path, "{{$1}}")
				var query, headers []object
				for _, p := range slices.Concat(rt.Parameters, op.Parameters) {
					if p.Ref != "" {
						p = doc.Components.Parameters[strings.TrimPrefix(p.Ref, "#/components/parameters/")]
					}
					row := object{"key": p.Name, "value": "{{" + p.Name + "}}", "description": p.Description, "disabled": !p.Required}
					switch p.In {
					case "header":
						headers = append(headers, row)
					case "query":
						query = append(query, row)
					}
				}
				host, routePath, _ := strings.Cut(strings.TrimPrefix(url, "https://"), "/")
				loc := object{"raw": url, "protocol": "https", "host": strings.Split(host, "."), "path": strings.Split(routePath, "/")}
				if len(query) > 0 {
					loc["query"] = query
				}
				req := object{"method": entry.method, "url": loc, "description": op.Description, "auth": object{"type": "noauth"}}
				if len(headers) > 0 {
					req["header"] = headers
				}
				sec := op.Security
				if sec == nil {
					sec = doc.Security
				}
				if len(sec) == 1 && sec[0]["bearerAuth"] != nil {
					req["auth"] = object{"type": "bearer", "bearer": []object{{"key": "token", "value": "{{openpakToken}}", "type": "string"}}}
				}
				content := op.RequestBody.Content
				if js, ok := content["application/json"]; ok {
					val := js.Example
					if val == nil {
						val = js.Examples["default"].Value
					}
					if val == nil {
						return nil, fmt.Errorf("no JSON example for %s", path)
					}
					raw, err := json.MarshalIndent(val, "", "  ")
					if err != nil {
						return nil, err
					}
					req["body"] = object{"mode": "raw", "raw": string(raw), "options": object{"raw": object{"language": "json"}}}
				} else if form, ok := content["multipart/form-data"]; ok {
					var rows []object
					for _, name := range sortedKeys(form.Schema.Properties) {
						if form.Schema.Properties[name].Format == "binary" {
							rows = append(rows, object{"key": name, "type": "file", "src": ""})
						}
					}
					req["body"] = object{"mode": "formdata", "formdata": rows}
				} else if len(content) > 0 {
					req["body"] = object{"mode": "file", "file": object{"src": ""}}
				}
				item := object{"name": op.Summary, "request": req}
				var examples []object
				for _, code := range sortedKeys(op.Responses) {
					response := op.Responses[code]
					val := response.Content["application/json"].Example
					if val == nil {
						continue
					}
					raw, err := json.MarshalIndent(val, "", "  ")
					if err != nil {
						return nil, err
					}
					examples = append(examples, object{"name": response.Description, "code": json.Number(code), "body": string(raw), "header": []object{{"key": "Content-Type", "value": "application/json"}}})
				}
				if len(examples) > 0 {
					item["response"] = examples
				}
				folders[op.Tags[0]] = append(folders[op.Tags[0]], item)
			}
		}
	}
	var groups []object
	for _, name := range sortedKeys(folders) {
		groups = append(groups, object{"name": name, "item": folders[name]})
	}
	return json.MarshalIndent(object{"info": object{"name": "OpenPak developer API", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json", "description": "Live endpoints. Send individual requests only. Use a test account and a private openpakToken variable for player operations. Special credentials, files and site sessions must be configured separately. All examples are synthetic."}, "item": groups}, "", "  ")
}
func sortedKeys[T any](m map[string]T) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
