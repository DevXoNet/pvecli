package cmd

// Validation of mock requests against a subset of the official Proxmox VE API
// schema (testdata/pve-api-9.3.1-subset.json, generated from
// https://pve.proxmox.com/pve-docs/api-viewer/apidoc.js). Expectations in the
// command tests therefore rest on the published schema, not on pvecli's own
// implementation. A request passes when its path matches a schema path, the
// method exists there, every parameter is known, required parameters are
// present and enum/boolean/integer values are valid.

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
)

type schemaParam struct {
	Type     string   `json:"type"`
	Required bool     `json:"required"`
	Enum     []string `json:"enum"`
}

type schemaMethod struct {
	Params       map[string]schemaParam            `json:"params"`
	Variants     map[string]map[string]schemaParam `json:"variants"`
	TypeProperty string                            `json:"type_property"`
	Returns      string                            `json:"returns"`
}

type apiSchema struct {
	Source     string                             `json:"source"`
	PVEVersion string                             `json:"pve_version"`
	Endpoints  map[string]map[string]schemaMethod `json:"endpoints"`
}

func loadAPISchema(path string) (*apiSchema, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var schema apiSchema
	if err := json.Unmarshal(data, &schema); err != nil {
		return nil, err
	}
	if len(schema.Endpoints) == 0 {
		return nil, fmt.Errorf("%s has no endpoints", path)
	}
	return &schema, nil
}

// match finds the schema path for a concrete path. Literal segments win over
// placeholders, so /nodes/n1/tasks matches /nodes/{node}/tasks and not
// /nodes/{node}/{something}. It returns the template and the path parameters.
func (s *apiSchema) match(path string) (string, map[string]string) {
	segments := strings.Split(strings.Trim(path, "/"), "/")
	best, bestLiterals := "", -1
	var bestParams map[string]string
	// Sorted, so that a tie between templates is decided the same way on
	// every run (the first one in lexical order wins).
	templates := make([]string, 0, len(s.Endpoints))
	for template := range s.Endpoints {
		templates = append(templates, template)
	}
	sort.Strings(templates)
	for _, template := range templates {
		parts := strings.Split(strings.Trim(template, "/"), "/")
		if len(parts) != len(segments) {
			continue
		}
		literals, params, ok := 0, map[string]string{}, true
		for i, part := range parts {
			value, err := url.PathUnescape(segments[i])
			if err != nil {
				value = segments[i]
			}
			if strings.HasPrefix(part, "{") {
				params[strings.Trim(part, "{}")] = value
				continue
			}
			if part != value {
				ok = false
				break
			}
			literals++
		}
		if ok && literals > bestLiterals {
			best, bestLiterals, bestParams = template, literals, params
		}
	}
	return best, bestParams
}

// responseData is the "data" value of a schema-shaped answer: a UPID for
// task-starting calls (returns string), null, an empty object or array.
func (s *apiSchema) responseData(method, path string) string {
	template, _ := s.match(path)
	switch s.Endpoints[template][method].Returns {
	case "string":
		return `"UPID:n1:00000001:00000001:00000001:mock:1:root@pam:"`
	case "object":
		return `{}`
	case "array":
		return `[]`
	case "integer":
		return `0`
	case "boolean":
		return `0`
	default:
		return `null`
	}
}

// validate returns the schema violations of one request.
func (s *apiSchema) validate(method, path string, values url.Values) []string {
	template, pathParams := s.match(path)
	if template == "" {
		return []string{fmt.Sprintf("%s %s: path not in the API schema", method, path)}
	}
	spec, ok := s.Endpoints[template][method]
	if !ok {
		return []string{fmt.Sprintf("%s %s: method not allowed on %s", method, path, template)}
	}

	allowed := map[string]schemaParam{}
	for name, param := range spec.Params {
		allowed[name] = param
	}
	if len(spec.Variants) > 0 {
		variant, chosen := spec.Variants[values.Get(spec.TypeProperty)]
		if !chosen && spec.TypeProperty != "" && values.Get(spec.TypeProperty) != "" {
			return []string{fmt.Sprintf("%s %s: %s=%q is not a schema variant", method, path, spec.TypeProperty, values.Get(spec.TypeProperty))}
		}
		if chosen {
			for name, param := range variant {
				allowed[name] = param
			}
		} else {
			// Variant not selectable from the request (e.g. derived from the
			// path): accept parameters of any variant, require none of them.
			for _, params := range spec.Variants {
				for name, param := range params {
					param.Required = false
					if _, seen := allowed[name]; !seen {
						allowed[name] = param
					}
				}
			}
		}
	}

	var problems []string
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		param, known := allowed[name]
		if !known {
			// Indexed parameters (net0, mp1, ...) are documented as net[n].
			if base := strings.TrimRight(name, "0123456789"); base != name && base != "" {
				param, known = allowed[base+"[n]"]
			}
		}
		if !known {
			problems = append(problems, fmt.Sprintf("%s %s: unknown parameter %q (schema %s)", method, path, name, template))
			continue
		}
		value := values.Get(name)
		switch param.Type {
		case "boolean":
			if value != "0" && value != "1" {
				problems = append(problems, fmt.Sprintf("%s %s: %s=%q is not a boolean (0/1)", method, path, name, value))
			}
		case "integer":
			if _, err := strconv.ParseInt(value, 10, 64); err != nil {
				problems = append(problems, fmt.Sprintf("%s %s: %s=%q is not an integer", method, path, name, value))
			}
		}
		if len(param.Enum) > 0 && !contains(param.Enum, value) {
			problems = append(problems, fmt.Sprintf("%s %s: %s=%q not in %v", method, path, name, value, param.Enum))
		}
	}
	for name, param := range allowed {
		if !param.Required {
			continue
		}
		if _, inPath := pathParams[name]; inPath {
			continue
		}
		if _, sent := values[name]; !sent {
			problems = append(problems, fmt.Sprintf("%s %s: required parameter %q missing (schema %s)", method, path, name, template))
		}
	}
	sort.Strings(problems)
	return problems
}

func contains(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

// The validator itself must reject what Proxmox VE would reject.
func TestAPISchemaValidator(t *testing.T) {
	if apiSpec == nil {
		t.Fatal("API schema fixture not loaded")
	}
	cases := []struct {
		method, path string
		values       url.Values
		wantProblem  string
	}{
		{"POST", "/cluster/ceph/restart-bulk", url.Values{"service-type": {"osd"}, "dry-run": {"1"}}, ""},
		{"POST", "/cluster/ceph/restart-bulk", url.Values{"service": {"osd"}}, `unknown parameter "service"`},
		{"POST", "/cluster/ceph/restart-bulk", url.Values{"dry-run": {"1"}}, `required parameter "service-type" missing`},
		{"POST", "/cluster/ceph/restart-bulk", url.Values{"service-type": {"rgw"}}, "not in"},
		{"POST", "/cluster/ceph/restart-bulk", url.Values{"service-type": {"osd"}, "dry-run": {"true"}}, "not a boolean"},
		{"PUT", "/pools", url.Values{"poolid": {"p1"}, "network": {"vnet/z1/v1"}}, ""},
		{"PUT", "/pools", url.Values{"network": {"vnet/z1/v1"}}, `required parameter "poolid" missing`},
		{"GET", "/no/such/path", nil, "path not in the API schema"},
		{"PATCH", "/pools", nil, "method not allowed"},
		{"POST", "/cluster/ha/rules", url.Values{"rule": {"r"}, "type": {"bogus"}}, "not a schema variant"},
	}
	for _, tc := range cases {
		problems := apiSpec.validate(tc.method, tc.path, tc.values)
		joined := strings.Join(problems, "\n")
		if tc.wantProblem == "" && len(problems) > 0 {
			t.Errorf("%s %s %v: unexpected problems:\n%s", tc.method, tc.path, tc.values, joined)
		}
		if tc.wantProblem != "" && !strings.Contains(joined, tc.wantProblem) {
			t.Errorf("%s %s %v: want problem %q, got %q", tc.method, tc.path, tc.values, tc.wantProblem, joined)
		}
	}
}
