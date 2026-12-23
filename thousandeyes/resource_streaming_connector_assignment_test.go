package thousandeyes

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/require"
)

func TestConnectorAssignmentImportRefresh(t *testing.T) {
	for _, tc := range []struct {
		name, importID, connectorType, body, stateID string
		want                                         []interface{}
	}{
		{"legacy import and response", "connector-id", connectorTypeGeneric, `{"items":["webhook-2","webhook-1"]}`, "connector-id", []interface{}{"webhook-1", "webhook-2"}},
		{"explicit generic import", "generic/connector-id", connectorTypeGeneric, `{"items":[]}`, "connector-id", nil},
		{"Splunk import", "splunk-hec/connector-id", connectorTypeSplunkHEC, `{"operations":[{"type":"opentelemetry","id":"operation"}],"items":["legacy"]}`, "connector-id", []interface{}{"operation"}},
		{"OpenTelemetry import without assignment", "opentelemetry/connector-id", connectorTypeOpenTelemetry, `{"operations":[],"items":["legacy"]}`, "connector-id", nil},
		{"Panorama import", "panorama/connector-id", connectorTypePanorama, `{"items":["operation"]}`, "panorama/connector-id", []interface{}{"operation"}},
		{"Conjur import", "conjur/connector-id", connectorTypeConjur, `{"items":[]}`, "conjur/connector-id", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resource := resourceConnectorAssignment()
			data := schema.TestResourceDataRaw(t, resource.Schema, nil)
			data.SetId(tc.importID)
			apiClient := newStreamingConnectorTestClient(roundTripFunc(func(req *http.Request) (*http.Response, error) {
				require.Equal(t, http.MethodGet, req.Method)
				require.Equal(t, "/v7/connectors/"+tc.connectorType+"/connector-id/operations", req.URL.Path)
				require.Equal(t, "test-aid", req.URL.Query().Get("aid"))
				return jsonResponse(http.StatusOK, tc.body), nil
			}))

			imported, err := resource.Importer.StateContext(context.Background(), data, apiClient)
			require.NoError(t, err)
			require.Len(t, imported, 1)
			data = imported[0]
			require.Equal(t, tc.stateID, data.Id())
			require.Equal(t, "connector-id", data.Get("connector_id"))
			require.Equal(t, tc.connectorType, data.Get("connector_type"))
			require.ElementsMatch(t, tc.want, data.Get("operation_ids").(*schema.Set).List())

			config := map[string]interface{}{"connector_id": "connector-id", "operation_ids": tc.want}
			if len(tc.want) == 0 {
				config["operation_ids"] = []interface{}{}
			}
			if tc.connectorType != connectorTypeGeneric {
				config["connector_type"] = tc.connectorType
			}
			diff, err := resource.Diff(context.Background(), data.State(), terraform.NewResourceConfigRaw(config), apiClient)
			require.NoError(t, err)
			require.True(t, diff.Empty(), "import and refresh caused a subsequent diff: %#v", diff)
		})
	}
}

func TestGenericConnectorAssignmentApplyAndImportStateMatch(t *testing.T) {
	ctx := context.Background()
	resource := resourceConnectorAssignment()
	config := terraform.NewResourceConfigRaw(map[string]interface{}{
		"connector_id": "connector-id", "operation_ids": []interface{}{"operation-id"},
	})
	apiClient := newStreamingConnectorTestClient(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		require.Contains(t, []string{http.MethodPut, http.MethodGet}, req.Method)
		require.Equal(t, "/v7/connectors/generic/connector-id/operations", req.URL.Path)
		return jsonResponse(http.StatusOK, `{"items":["operation-id"]}`), nil
	}))

	diff, err := resource.Diff(ctx, nil, config, apiClient)
	require.NoError(t, err)
	created, diagnostics := resource.Apply(ctx, nil, diff, apiClient)
	require.False(t, diagnostics.HasError(), "%v", diagnostics)

	importData := schema.TestResourceDataRaw(t, resource.Schema, nil)
	importData.SetId("connector-id")
	imported, err := resource.Importer.StateContext(ctx, importData, apiClient)
	require.NoError(t, err)
	require.Len(t, imported, 1)
	require.Equal(t, imported[0].State().Attributes, created.Attributes)
	require.Equal(t, connectorTypeGeneric, created.Attributes["connector_type"])
}

func TestStreamingConnectorAssignmentRemoteErrors(t *testing.T) {
	resource := resourceConnectorAssignment()
	for _, tc := range []struct {
		name, method string
		action       func(*schema.ResourceData, interface{}) error
		status       int
		body         string
		hasState     bool
		missing      bool
	}{
		{"create forbidden", http.MethodPut, resource.Create, http.StatusForbidden, "", false, false},
		{"refresh forbidden", http.MethodGet, resource.Read, http.StatusForbidden, "", true, false},
		{"update missing", http.MethodPut, resource.Update, http.StatusNotFound, "", true, false},
		{"delete forbidden", http.MethodPut, resource.Delete, http.StatusForbidden, "", true, false},
		{"refresh missing", http.MethodGet, resource.Read, http.StatusNotFound, "", true, true},
		{"delete missing", http.MethodPut, resource.Delete, http.StatusNotFound, "", true, true},
		{"refresh missing with malformed error", http.MethodGet, resource.Read, http.StatusNotFound, `{`, true, true},
		{"delete missing with malformed error", http.MethodPut, resource.Delete, http.StatusNotFound, `{`, true, true},
		{"refresh forbidden with not found detail", http.MethodGet, resource.Read, http.StatusForbidden, `{"detail":"credential not found"}`, true, false},
		{"delete forbidden with not found detail", http.MethodPut, resource.Delete, http.StatusForbidden, `{"detail":"credential not found"}`, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := schema.TestResourceDataRaw(t, resource.Schema, map[string]interface{}{
				"connector_id": "connector-id", "connector_type": connectorTypeOpenTelemetry, "operation_ids": []interface{}{"existing-operation"},
			})
			if tc.hasState {
				data.SetId("connector-id")
			}
			before := data.Id()
			count := 0
			apiClient := newStreamingConnectorTestClient(roundTripFunc(func(req *http.Request) (*http.Response, error) {
				count++
				require.Equal(t, tc.method, req.Method)
				require.Equal(t, "/v7/connectors/opentelemetry/connector-id/operations", req.URL.Path)
				if tc.body == "" {
					return telemetryHTTPError(tc.status), nil
				}
				response := jsonResponse(tc.status, tc.body)
				response.Status = fmt.Sprintf("%d %s", tc.status, http.StatusText(tc.status))
				return response, nil
			}))

			err := tc.action(data, apiClient)
			require.Equal(t, 1, count)
			if tc.missing {
				require.NoError(t, err)
				require.Empty(t, data.Id())
			} else {
				require.ErrorContains(t, err, http.StatusText(tc.status))
				require.Equal(t, before, data.Id())
				require.Equal(t, []interface{}{"existing-operation"}, data.Get("operation_ids").(*schema.Set).List())
			}
		})
	}
}

func TestConnectorAssignmentRejectsMalformedResponse(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"null response", `null`, "assignments response is nil"},
		{"empty operation ID", `{"operations":[{"type":"opentelemetry","id":""}]}`, "without an ID"},
		{"invalid JSON", `{"operations":`, "unexpected end of JSON input"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resource := resourceConnectorAssignment()
			data := schema.TestResourceDataRaw(t, resource.Schema, map[string]interface{}{
				"connector_type": connectorTypeSplunkHEC, "operation_ids": []interface{}{"prior-operation"},
			})
			data.SetId("connector-id")
			apiClient := newStreamingConnectorTestClient(roundTripFunc(func(req *http.Request) (*http.Response, error) {
				require.Equal(t, http.MethodGet, req.Method)
				require.Equal(t, "/v7/connectors/splunk-hec/connector-id/operations", req.URL.Path)
				return jsonResponse(http.StatusOK, tc.body), nil
			}))
			require.ErrorContains(t, resource.Read(data, apiClient), tc.want)
			require.Equal(t, "connector-id", data.Id())
			require.Equal(t, []interface{}{"prior-operation"}, data.Get("operation_ids").(*schema.Set).List())
		})
	}
}

func TestConnectorAndAssignmentRejectInvalidImportIDs(t *testing.T) {
	for _, id := range []string{"", "unknown/connector-id", "opentelemetry/", "splunk-hec/connector-id/extra"} {
		t.Run(id, func(t *testing.T) {
			for _, resource := range []*schema.Resource{resourceConnector(), resourceConnectorAssignment()} {
				data := schema.TestResourceDataRaw(t, resource.Schema, nil)
				data.SetId(id)
				result, err := resource.Importer.StateContext(context.Background(), data, nil)
				require.Error(t, err)
				require.Empty(t, result)
				require.Equal(t, id, data.Id())
			}
		})
	}
}

func TestConnectorAssignmentPlanLimitsKnownStreamingOperations(t *testing.T) {
	resource := resourceConnectorAssignment()
	for _, tc := range []struct {
		connectorType string
		ids           []interface{}
		valid         bool
	}{
		{connectorTypeGeneric, []interface{}{"first", "second"}, true},
		{connectorTypeOpenTelemetry, []interface{}{}, true},
		{connectorTypeOpenTelemetry, []interface{}{"first"}, true},
		{connectorTypeOpenTelemetry, []interface{}{"first", "second"}, false},
		{connectorTypeSplunkHEC, []interface{}{"first", "second"}, false},
	} {
		t.Run(fmt.Sprintf("%s/%d", tc.connectorType, len(tc.ids)), func(t *testing.T) {
			config := terraform.NewResourceConfigRaw(map[string]interface{}{
				"connector_id": "connector", "connector_type": tc.connectorType, "operation_ids": tc.ids,
			})
			_, err := resource.Diff(context.Background(), nil, config, nil)
			if tc.valid {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "supports at most one operation")
			}
		})
	}

	// Unknown set elements can resolve to the same operation ID at apply time.
	shape := resource.CoreConfigSchema()
	values := emptyTerraformConfig(shape.ImpliedType())
	values["connector_id"] = cty.StringVal("connector")
	values["connector_type"] = cty.StringVal(connectorTypeOpenTelemetry)
	values["operation_ids"] = cty.SetVal([]cty.Value{cty.StringVal("first"), cty.UnknownVal(cty.String)})
	_, err := diffTerraformConfigWithUnknowns(resource, values)
	require.NoError(t, err, "the plan must defer validation until the set elements are known")

	values["operation_ids"] = cty.SetVal([]cty.Value{cty.StringVal("first"), cty.StringVal("second"), cty.UnknownVal(cty.String)})
	_, err = diffTerraformConfigWithUnknowns(resource, values)
	require.ErrorContains(t, err, "supports at most one operation", "two distinct IDs are already known")
}
