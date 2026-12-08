package api

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// TestContract checks that every operation hl calls exists in
// openapi/openapi.json with the method, path, success status and
// parameters the client relies on. If this fails the spec changed:
// regenerate (go generate ./...) and update the client.
func TestContract(t *testing.T) {
	raw, err := os.ReadFile("../../../openapi/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		OpenAPI string `json:"openapi"`
		Paths   map[string]map[string]struct {
			OperationID string `json:"operationId"`
			Parameters  []struct {
				Name string `json:"name"`
				In   string `json:"in"`
			} `json:"parameters"`
			Responses map[string]json.RawMessage `json:"responses"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(spec.OpenAPI, "3.1") {
		t.Errorf("openapi version %q", spec.OpenAPI)
	}

	type op struct {
		method, path string
		statuses     []string
		query        []string
	}
	want := map[string]op{
		"getMe":           {"get", "/api/v1/me", []string{"200"}, nil},
		"listServices":    {"get", "/api/v1/services", []string{"200"}, nil},
		"getService":      {"get", "/api/v1/services/{owner}/{repo}", []string{"200"}, nil},
		"redeployService": {"post", "/api/v1/services/{owner}/{repo}/redeploy", []string{"201"}, nil},
		"rollbackService": {"post", "/api/v1/services/{owner}/{repo}/rollback", []string{"201"}, nil},
		"getDeploy":       {"get", "/api/v1/deploys/{id}", []string{"200"}, nil},
		"getDeployLogs":   {"get", "/api/v1/deploys/{id}/logs", []string{"200"}, []string{"after"}},
		"listDevices":     {"get", "/api/v1/devices", []string{"200"}, nil},
		"createDevice":    {"post", "/api/v1/devices", []string{"201"}, nil},
		"deleteDevice":    {"delete", "/api/v1/devices/{id}", []string{"204"}, nil},
		"agentHeartbeat":  {"post", "/api/v1/agent/heartbeat", []string{"200"}, nil},
		"agentClaimJob":   {"post", "/api/v1/agent/jobs/claim", []string{"200", "204"}, nil},
		"agentAppendLogs": {"post", "/api/v1/agent/jobs/{id}/logs", []string{"200"}, nil},
		"agentUpdateJob":  {"patch", "/api/v1/agent/jobs/{id}", []string{"200"}, nil},
	}
	found := map[string]bool{}
	for path, methods := range spec.Paths {
		for method, o := range methods {
			w, ok := want[o.OperationID]
			if !ok {
				continue
			}
			found[o.OperationID] = true
			if method != w.method || path != w.path {
				t.Errorf("%s: spec has %s %s, client uses %s %s", o.OperationID, strings.ToUpper(method), path, strings.ToUpper(w.method), w.path)
			}
			for _, s := range w.statuses {
				if _, ok := o.Responses[s]; !ok {
					t.Errorf("%s: spec has no %s response", o.OperationID, s)
				}
			}
			for _, q := range w.query {
				if !slices.ContainsFunc(o.Parameters, func(p struct {
					Name string `json:"name"`
					In   string `json:"in"`
				}) bool {
					return p.Name == q && p.In == "query"
				}) {
					t.Errorf("%s: spec has no query parameter %q", o.OperationID, q)
				}
			}
		}
	}
	for id := range want {
		if !found[id] {
			t.Errorf("operation %s is missing from the spec", id)
		}
	}
}
