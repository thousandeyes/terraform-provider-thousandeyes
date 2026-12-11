package thousandeyes

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
)

func TestEndpointSelectorUpdatesInPlace(t *testing.T) {
	resources := []struct {
		name     string
		resource *schema.Resource
		base     map[string]interface{}
	}{
		{"scheduled-agent", resourceEndpointAgentToServer(), map[string]interface{}{"test_name": "example", "server": "example.com"}},
		{"scheduled-http", resourceEndpointHTTPServer(), map[string]interface{}{"test_name": "example", "url": "https://example.com"}},
		{"dynamic-agent", resourceEndpointAgentToServerDynamic(), map[string]interface{}{"test_name": "example", "application": "webex"}},
	}
	transitions := []struct {
		name, from, to     string
		oldField, newField string
	}{
		{"all-to-specific", "all-agents", "specific-agents", "", "agents"},
		{"specific-to-tags", "specific-agents", "agent-tags", "agents", "tag_ids"},
		{"tags-to-all", "agent-tags", "all-agents", "tag_ids", ""},
		{"specific-members", "specific-agents", "specific-agents", "agents", "agents"},
		{"max-only", "all-agents", "all-agents", "", ""},
	}
	for _, r := range resources {
		for _, tc := range transitions {
			t.Run(r.name+"/"+tc.name, func(t *testing.T) {
				prior := map[string]interface{}{}
				desired := map[string]interface{}{}
				for k, v := range r.base {
					prior[k] = v
					desired[k] = v
				}
				prior["agent_selector_type"] = tc.from
				desired["agent_selector_type"] = tc.to
				prior["max_machines"] = 25
				desired["max_machines"] = 12
				if tc.oldField != "" {
					prior[tc.oldField] = []interface{}{"old-id"}
				}
				if tc.newField != "" {
					desired[tc.newField] = []interface{}{"new-id"}
				}
				d := schema.TestResourceDataRaw(t, r.resource.Schema, prior)
				d.SetId("test-123")
				diff, err := r.resource.Diff(context.Background(), d.State(), terraform.NewResourceConfigRaw(desired), nil)
				if err != nil {
					t.Fatal(err)
				}
				if diff.RequiresNew() {
					t.Fatal("selector change requires replacement")
				}
				patches := 0
				client := newEndpointAgentTestClient(endpointAgentRoundTripFunc(func(req *http.Request) (*http.Response, error) {
					if req.Method == http.MethodPatch {
						patches++
						var payload map[string]interface{}
						if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
							t.Fatal(err)
						}
						if (tc.name != "max-only" && payload["agentSelectorType"] != tc.to) || (tc.name == "max-only" && payload["agentSelectorType"] != nil) || payload["maxMachines"] != float64(12) {
							t.Errorf("unexpected selector patch: %#v", payload)
						}
						for _, field := range []struct{ config, json string }{{"agents", "agents"}, {"tag_ids", "tagIds"}} {
							value, present := payload[field.json]
							if field.config == tc.newField {
								if fmt.Sprint(value) != "[new-id]" {
									t.Errorf("%s=%v", field.json, value)
								}
							} else if present {
								t.Errorf("unexpected %s in patch: %#v", field.json, payload)
							}
						}
					}
					selector := map[string]interface{}{"agentSelectorType": tc.to, "maxMachines": 12}
					if tc.newField == "agents" {
						selector["agents"] = []string{"new-id"}
					}
					if tc.newField == "tag_ids" {
						selector["tagIds"] = []string{"new-id"}
					}
					response := map[string]interface{}{"testId": "test-123", "type": "agent-to-server", "testName": "example", "server": "example.com", "url": "https://example.com", "application": "webex", "agentSelectorConfig": selector}
					body, _ := json.Marshal(response)
					return endpointAgentJSONResponse(http.StatusOK, string(body)), nil
				}), "")
				updated, diags := r.resource.Apply(context.Background(), d.State(), diff, client)
				if diags.HasError() {
					t.Fatalf("apply: %v", diags)
				}
				if patches != 1 {
					t.Errorf("patches=%d", patches)
				}
				if updated.ID != "test-123" {
					t.Errorf("ID changed: %s", updated.ID)
				}
			})
		}
	}
}
