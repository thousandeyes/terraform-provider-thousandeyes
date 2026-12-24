package thousandeyes

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/require"
)

func TestOpenTelemetryOperationNameLength(t *testing.T) {
	resource := resourceOpenTelemetryOperation()
	for _, tc := range []struct {
		name  string
		value string
		valid bool
	}{
		{"Unicode name at the limit after trimming", "\u3000" + strings.Repeat("界", 255) + "\u3000", true},
		{"Unicode name over the limit", strings.Repeat("界", 256), false},
		{"whitespace only", " \t\u3000", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := terraform.NewResourceConfigRaw(map[string]interface{}{
				"name": tc.value, "enabled": true, "signal": "metric", "sources": []interface{}{"test-result"},
			})
			diagnostics := resource.Validate(config)
			require.Equal(t, !tc.valid, diagnostics.HasError(), "%v", diagnostics)
		})
	}
}

func TestOpenTelemetryOperationCRUD(t *testing.T) {
	for _, tc := range []struct {
		signal           string
		version          string
		sources          []string
		selectors        string
		updatedSelectors string
		config           map[string]interface{}
		filter           string
	}{
		{
			signal: "metric", version: "v1", sources: []string{"test-result"},
			selectors:        `,"selectors":{"networkAppSyntheticsTests":{"testIds":["123"]},"endpointExperienceTests":{"testIds":["456"]}}`,
			updatedSelectors: `,"selectors":{"networkAppSyntheticsTests":{"testIds":["123"]}}`,
			config: map[string]interface{}{
				"network_app_synthetics_tests": []interface{}{map[string]interface{}{"test_ids": []interface{}{"123"}}},
				"endpoint_experience_tests":    []interface{}{map[string]interface{}{"test_ids": []interface{}{"456"}}},
				"test_types":                   []interface{}{"http-server"},
				"excluded_metrics":             []interface{}{"api.metrics.completion"},
				"excluded_attributes":          []interface{}{"agent.geo.country.iso_code"},
			},
			filter: `,"processors":{"filter":{"testTypes":{"include":["http-server"]},"metrics":{"exclude":["api.metrics.completion"]},"attributes":{"exclude":["agent.geo.country.iso_code"]}}}`,
		},
		{
			signal: "metric", version: "v2", sources: []string{"connected-device", "local-network", "test-result", "web-rtc"},
			selectors:        `,"selectors":{"networkAppSyntheticsTests":{"testIds":["123"],"tagIds":["synthetic-tag"]},"endpointExperienceTests":{"tagIds":["endpoint-tag"]},"endpointAgents":{"tagIds":["agent-tag"]}}`,
			updatedSelectors: `,"selectors":{"networkAppSyntheticsTests":{"testIds":["123"],"tagIds":["synthetic-tag"]}}`,
			config: map[string]interface{}{
				"network_app_synthetics_tests": []interface{}{map[string]interface{}{"test_ids": []interface{}{"123"}, "tag_ids": []interface{}{"synthetic-tag"}}},
				"endpoint_experience_tests":    []interface{}{map[string]interface{}{"tag_ids": []interface{}{"endpoint-tag"}}},
				"endpoint_agents":              []interface{}{map[string]interface{}{"tag_ids": []interface{}{"agent-tag"}}},
				"test_types":                   []interface{}{"api"},
				"excluded_metrics":             []interface{}{"api.completion"},
				"excluded_attributes":          []interface{}{"client.address"},
			},
			filter: `,"processors":{"filter":{"testTypes":{"include":["api"]},"metrics":{"exclude":["api.completion"]},"attributes":{"exclude":["client.address"]}}}`,
		},
		{
			signal: "log", version: "v2", sources: []string{"activity-log"},
			config: map[string]interface{}{"excluded_attributes": []interface{}{"thousandeyes.account.name"}},
			filter: `,"processors":{"filter":{"attributes":{"exclude":["thousandeyes.account.name"]}}}`,
		},
		{
			signal: "trace", version: "v2", sources: []string{"har", "netpath"},
			selectors: `,"selectors":{"networkAppSyntheticsTests":{"testIds":["123"]}}`,
			config: map[string]interface{}{
				"network_app_synthetics_tests": []interface{}{map[string]interface{}{"test_ids": []interface{}{"123"}}},
				"test_types":                   []interface{}{"page-load"},
				"excluded_attributes":          []interface{}{"cloud.availability_zone"},
			},
			filter: `,"processors":{"filter":{"testTypes":{"include":["page-load"]},"attributes":{"exclude":["cloud.availability_zone"]}}}`,
		},
	} {
		t.Run(tc.signal+"_"+tc.version, func(t *testing.T) {
			const id = "op-42"
			sourceConfig := make([]interface{}, len(tc.sources))
			for i, source := range tc.sources {
				sourceConfig[i] = source
			}
			config := map[string]interface{}{
				"name": "original", "enabled": false, "signal": tc.signal,
				"data_model_version": tc.version, "sources": sourceConfig,
			}
			for key, value := range tc.config {
				config[key] = value
			}
			steps := []string{http.MethodPost, http.MethodGet, http.MethodPut, http.MethodGet, http.MethodDelete}
			requestCount := 0
			name := "original"
			enabled := false
			selectors, filter := tc.selectors, tc.filter
			transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
				require.Less(t, requestCount, len(steps))
				require.Equal(t, steps[requestCount], req.Method)
				requestCount++
				path := "/v7/operations/opentelemetry"
				if req.Method != http.MethodPost {
					path += "/" + id
				}
				require.Equal(t, path, req.URL.Path)
				require.Equal(t, "test-aid", req.URL.Query().Get("aid"))
				if req.Method == http.MethodDelete {
					return jsonResponse(http.StatusNoContent, ""), nil
				}
				if req.Method == http.MethodPut {
					name, enabled = "updated", true
					selectors, filter = tc.updatedSelectors, ""
				}

				sources := append([]string(nil), tc.sources...)
				sourceJSON, err := json.Marshal(sources)
				require.NoError(t, err)
				settings := fmt.Sprintf(`"name":%q,"enabled":%t,"signal":%q,"dataModelVersion":%q`, name, enabled, tc.signal, tc.version)
				if req.Method == http.MethodPost || req.Method == http.MethodPut {
					defer req.Body.Close()
					var body map[string]json.RawMessage
					require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
					var input struct{ Sources []string }
					require.NoError(t, json.Unmarshal(body["input"], &input))
					sort.Strings(input.Sources)
					require.Equal(t, tc.sources, input.Sources)
					var inputJSON map[string]json.RawMessage
					require.NoError(t, json.Unmarshal(body["input"], &inputJSON))
					// Sets are unordered in Terraform. Normalize the sources before comparing the payload.
					inputJSON["sources"] = sourceJSON
					body["input"], err = json.Marshal(inputJSON)
					require.NoError(t, err)
					actual, err := json.Marshal(body)
					require.NoError(t, err)
					expected := fmt.Sprintf(`{%s,"input":{"sources":%s%s}%s}`, settings, sourceJSON, selectors, filter)
					require.JSONEq(t, expected, string(actual))
				}
				// Return the source set in reverse order on reads, like an API that
				// returns a different order from the provider's request.
				for i, j := 0, len(sources)-1; i < j; i, j = i+1, j-1 {
					sources[i], sources[j] = sources[j], sources[i]
				}
				sourceJSON, err = json.Marshal(sources)
				require.NoError(t, err)
				if req.Method == http.MethodGet && name == "updated" {
					if tc.updatedSelectors == "" {
						selectors = `,"selectors":{}`
					}
					switch tc.signal {
					case "metric":
						filter = `,"processors":{"filter":{"metrics":{"exclude":[]},"attributes":{"exclude":[]},"testTypes":{"include":[]}}}`
					case "trace":
						filter = `,"processors":{"filter":{"attributes":{"exclude":[]},"testTypes":null}}`
					default:
						filter = `,"processors":{"filter":null}`
					}
				}
				return jsonResponse(http.StatusOK, fmt.Sprintf(
					`{%s,"id":%q,"type":"opentelemetry","lastModifiedDate":1720000000000,"status":"pending","_links":{"self":{"href":"/v7/operations/opentelemetry/%s"}},"input":{"sources":%s%s}%s}`,
					settings, id, id, sourceJSON, selectors, filter)), nil
			})
			apiClient := newStreamingConnectorTestClient(transport)
			resource := resourceOpenTelemetryOperation()
			data := schema.TestResourceDataRaw(t, resource.Schema, config)
			require.NoError(t, resource.Create(data, apiClient))
			require.Equal(t, id, data.Id())
			require.False(t, data.Get("enabled").(bool))
			require.Equal(t, "pending", data.Get("status"))
			require.Equal(t, int(1720000000000), data.Get("last_modified_date"))
			require.Equal(t, "/v7/operations/opentelemetry/"+id, data.Get("link"))
			require.NoError(t, resource.Read(data, apiClient))
			diff, err := resource.Diff(context.Background(), data.State(), terraform.NewResourceConfigRaw(config), apiClient)
			require.NoError(t, err)
			require.True(t, diff.Empty(), "refresh produced a diff: %#v", diff)

			config = map[string]interface{}{
				"name": "updated", "enabled": true, "signal": tc.signal,
				"data_model_version": tc.version, "sources": sourceConfig,
			}
			if tc.updatedSelectors != "" {
				config["network_app_synthetics_tests"] = tc.config["network_app_synthetics_tests"]
			}
			data = schema.TestResourceDataRaw(t, resource.Schema, config)
			data.SetId(id)
			require.NoError(t, resource.Update(data, apiClient))
			require.NoError(t, resource.Read(data, apiClient))
			diff, err = resource.Diff(context.Background(), data.State(), terraform.NewResourceConfigRaw(config), apiClient)
			require.NoError(t, err)
			require.True(t, diff.Empty(), "refresh after clearing selectors and filters produced a diff: %#v", diff)
			require.NoError(t, resource.Delete(data, apiClient))
			require.Empty(t, data.Id())
			require.Equal(t, len(steps), requestCount)
		})
	}
}

func TestOpenTelemetryLogOperationUpdateExclusions(t *testing.T) {
	resource := resourceOpenTelemetryOperation()
	config := map[string]interface{}{
		"name": "logs", "enabled": false, "signal": "log", "data_model_version": "v2",
		"sources": []interface{}{"activity-log"}, "excluded_attributes": []interface{}{"thousandeyes.account.name"},
	}
	data := schema.TestResourceDataRaw(t, resource.Schema, config)
	data.SetId("operation-id")

	const processors = `{"filter":{"attributes":{"exclude":["thousandeyes.account.name"]}}}`
	const operation = `{"id":"operation-id","name":"logs","enabled":false,"signal":"log","dataModelVersion":"v2","input":{"sources":["activity-log"]},"processors":` + processors + `}`
	apiClient := newStreamingConnectorTestClient(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, http.MethodPut, req.Method)
		require.Equal(t, "/v7/operations/opentelemetry/operation-id", req.URL.Path)
		var body struct {
			Processors json.RawMessage `json:"processors"`
		}
		require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
		require.JSONEq(t, processors, string(body.Processors))
		return jsonResponse(http.StatusOK, operation), nil
	}))

	require.NoError(t, resource.Update(data, apiClient))
	require.Equal(t, []interface{}{"thousandeyes.account.name"}, data.Get("excluded_attributes").(*schema.Set).List())
}

func TestOpenTelemetryOperationNotFound(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		t.Run(method, func(t *testing.T) {
			apiClient := newStreamingConnectorTestClient(roundTripFunc(func(req *http.Request) (*http.Response, error) {
				require.Equal(t, method, req.Method)
				require.Equal(t, "/v7/operations/opentelemetry/removed", req.URL.Path)
				return jsonResponse(http.StatusNotFound, `{"message":"Operation not found"}`), nil
			}))
			resource := resourceOpenTelemetryOperation()
			data := schema.TestResourceDataRaw(t, resource.Schema, nil)
			data.SetId("removed")
			if method == http.MethodGet {
				require.NoError(t, resource.Read(data, apiClient))
			} else {
				require.NoError(t, resource.Delete(data, apiClient))
			}
			require.Empty(t, data.Id())
		})
	}
}

func TestOpenTelemetryOperationRejectsUnsupportedSettings(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config map[string]interface{}
		want   string
	}{
		{"invalid version", map[string]interface{}{"signal": "trace", "data_model_version": "v1"}, "unsupported OpenTelemetry signal"},
		{"no sources", map[string]interface{}{"sources": []interface{}{}}, "at least one OpenTelemetry source"},
		{"invalid source", map[string]interface{}{"sources": []interface{}{"netpath"}}, "sources value"},
		{"unknown enum", map[string]interface{}{"sources": []interface{}{"unknown"}}, "sources value"},
		{"test-result without a selector", nil, "test-result source requires a test ID or tag ID selector"},
		{"blank tag ID", map[string]interface{}{"network_app_synthetics_tests": []interface{}{map[string]interface{}{"tag_ids": []interface{}{" "}}}}, "must not contain empty test or tag IDs"},
		{"invalid selector", map[string]interface{}{"endpoint_agents": []interface{}{map[string]interface{}{"tag_ids": []interface{}{"agent-tag"}}}}, "endpoint_agents requires"},
		{"endpoint agents on metric v1", map[string]interface{}{"data_model_version": "v1", "endpoint_agents": []interface{}{map[string]interface{}{"tag_ids": []interface{}{"agent-tag"}}}}, "only supported for OpenTelemetry metric v2"},
		{"endpoint experience on trace", map[string]interface{}{"signal": "trace", "sources": []interface{}{"netpath"}, "endpoint_experience_tests": []interface{}{map[string]interface{}{"tag_ids": []interface{}{"endpoint-tag"}}}}, "only supported for OpenTelemetry metric"},
		{"selector on logs", map[string]interface{}{"signal": "log", "sources": []interface{}{"activity-log"}, "network_app_synthetics_tests": []interface{}{map[string]interface{}{"test_ids": []interface{}{"123"}}}}, "not supported for OpenTelemetry log"},
		{"invalid test type", map[string]interface{}{"test_types": []interface{}{"invalid"}}, "test_types value"},
		{"invalid exclusion catalog", map[string]interface{}{"excluded_metrics": []interface{}{"api.metrics.completion"}}, "excluded_metrics value"},
		{"test types on logs", map[string]interface{}{"signal": "log", "sources": []interface{}{"activity-log"}, "test_types": []interface{}{"api"}}, "test_types value"},
		{"invalid attribute", map[string]interface{}{"excluded_attributes": []interface{}{"invalid.attribute"}}, "excluded_attributes value"},
		{"synthetics selector without a selected test source", map[string]interface{}{"sources": []interface{}{"web-rtc"}, "network_app_synthetics_tests": []interface{}{map[string]interface{}{"test_ids": []interface{}{"123"}}}}, "network_app_synthetics_tests requires"},
		{"endpoint test selector without test-result", map[string]interface{}{"sources": []interface{}{"web-rtc"}, "endpoint_experience_tests": []interface{}{map[string]interface{}{"test_ids": []interface{}{"456"}}}}, "endpoint_experience_tests requires"},
		{"metrics on logs", map[string]interface{}{"signal": "log", "sources": []interface{}{"activity-log"}, "excluded_metrics": []interface{}{"api.completion"}}, "excluded_metrics value"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := map[string]interface{}{
				"name": "stream", "signal": "metric", "enabled": true,
				"data_model_version": "v2", "sources": []interface{}{"test-result"},
			}
			for key, value := range tc.config {
				config[key] = value
			}
			resource := resourceOpenTelemetryOperation()
			data := schema.TestResourceDataRaw(t, resource.Schema, config)
			apiClient := newStreamingConnectorTestClient(roundTripFunc(func(req *http.Request) (*http.Response, error) {
				t.Fatalf("invalid operation made an HTTP request: %s %s", req.Method, req.URL)
				return nil, nil
			}))
			_, err := resource.Diff(context.Background(), nil, terraform.NewResourceConfigRaw(config), apiClient)
			require.ErrorContains(t, err, tc.want)
			require.ErrorContains(t, resource.Create(data, apiClient), tc.want)
			require.Empty(t, data.Id())
			data.SetId("existing")
			require.ErrorContains(t, resource.Update(data, apiClient), tc.want)
			require.Equal(t, "existing", data.Id())
		})
	}
}

func TestOpenTelemetryOperationPlanValidatesKnownFieldsIndependently(t *testing.T) {
	resource := resourceOpenTelemetryOperation()
	shape := resource.CoreConfigSchema()
	for _, tc := range []struct{ name, signal, version, source, attribute, want string }{
		{"invalid version", "log", "v1", "activity-log", "", "unsupported OpenTelemetry signal"},
		{"selector on logs", "log", "v2", "activity-log", "", "not supported for OpenTelemetry log"},
		{"invalid source", "metric", "v2", "har", "", "sources value"},
		{"invalid attribute", "metric", "v2", "test-result", "unrecognized.attribute", "excluded_attributes value"},
		{"test-result with a tag ID unknown until apply", "metric", "v2", "test-result", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			values := emptyTerraformConfig(shape.ImpliedType())
			values["name"] = cty.StringVal("operation")
			values["enabled"] = cty.BoolVal(true)
			values["signal"] = cty.StringVal(tc.signal)
			values["data_model_version"] = cty.StringVal(tc.version)
			values["sources"] = cty.SetVal([]cty.Value{cty.StringVal(tc.source)})
			if tc.attribute != "" {
				values["excluded_attributes"] = cty.SetVal([]cty.Value{cty.StringVal(tc.attribute)})
			}
			key := "network_app_synthetics_tests"
			selector := emptyTerraformConfig(values[key].Type().ElementType())
			selector["tag_ids"] = cty.SetVal([]cty.Value{cty.UnknownVal(cty.String)})
			values[key] = cty.ListVal([]cty.Value{cty.ObjectVal(selector)})
			_, err := diffTerraformConfigWithUnknowns(resource, values)
			if tc.want == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, tc.want)
			}
		})
	}
}

func TestOpenTelemetryOperationImportAndReplacement(t *testing.T) {
	const id = "imported-operation"
	resource := resourceOpenTelemetryOperation()
	data := schema.TestResourceDataRaw(t, resource.Schema, nil)
	data.SetId(id)
	apiClient := newStreamingConnectorTestClient(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, http.MethodGet, req.Method)
		require.Equal(t, "/v7/operations/opentelemetry/"+id, req.URL.Path)
		require.Equal(t, "test-aid", req.URL.Query().Get("aid"))
		return jsonResponse(http.StatusOK, `{"id":"imported-operation","name":"operation","enabled":true,"signal":"metric","dataModelVersion":"v2","input":{"sources":["test-result"],"selectors":{"networkAppSyntheticsTests":{"testIds":["123"]}}}}`), nil
	}))

	imported, err := resource.Importer.StateContext(context.Background(), data, apiClient)
	require.NoError(t, err)
	require.Len(t, imported, 1)
	require.NoError(t, resource.Read(imported[0], apiClient))
	require.Equal(t, id, imported[0].Id())
	require.Empty(t, imported[0].Get("status"))
	require.Empty(t, imported[0].Get("link"))
	require.Zero(t, imported[0].Get("last_modified_date"))
	state := imported[0].State()

	for _, tc := range []struct {
		name, signal, source, version string
		replace, empty                bool
	}{
		{"default v2 yields an empty plan", "metric", "test-result", "", false, true},
		{"changing sources updates the operation", "metric", "web-rtc", "v2", false, false},
		{"changing version replaces the operation", "metric", "test-result", "v1", true, false},
		{"changing signal replaces the operation", "log", "activity-log", "v2", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := map[string]interface{}{
				"name": "operation", "signal": tc.signal, "enabled": true, "sources": []interface{}{tc.source},
			}
			if tc.version != "" {
				config["data_model_version"] = tc.version
			}
			if tc.source == "test-result" {
				config["network_app_synthetics_tests"] = []interface{}{map[string]interface{}{"test_ids": []interface{}{"123"}}}
			}
			diff, err := resource.Diff(context.Background(), state, terraform.NewResourceConfigRaw(config), apiClient)
			require.NoError(t, err)
			require.Equal(t, tc.empty, diff.Empty())
			require.Equal(t, tc.replace, diff.RequiresNew())
		})
	}
}

func TestOpenTelemetryOperationRemoteErrors(t *testing.T) {
	resource := resourceOpenTelemetryOperation()
	for _, tc := range []struct {
		name, method string
		action       func(*schema.ResourceData, interface{}) error
		status       int
		body, want   string
	}{
		{"create forbidden", http.MethodPost, resource.Create, http.StatusForbidden, "", "Forbidden"},
		{"refresh forbidden", http.MethodGet, resource.Read, http.StatusForbidden, "", "Forbidden"},
		{"update missing", http.MethodPut, resource.Update, http.StatusNotFound, "", "Not Found"},
		{"delete forbidden", http.MethodDelete, resource.Delete, http.StatusForbidden, "", "Forbidden"},
		{"create missing ID", http.MethodPost, resource.Create, http.StatusOK, `{"name":"operation","enabled":true,"signal":"metric","dataModelVersion":"v2","input":{"sources":["test-result"]}}`, "did not contain an ID"},
		{"refresh missing operation", http.MethodGet, resource.Read, http.StatusOK, `{}`, "did not contain an operation"},
		{"refresh invalid JSON", http.MethodGet, resource.Read, http.StatusOK, `{"invalid":`, "unexpected end of JSON input"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := "/v7/operations/opentelemetry"
			data := schema.TestResourceDataRaw(t, resource.Schema, map[string]interface{}{
				"name": "operation", "signal": "metric", "enabled": true, "sources": []interface{}{"web-rtc"},
			})
			if tc.method != http.MethodPost {
				data.SetId("operation-id")
				path += "/operation-id"
			}
			before := data.Id()
			count := 0
			apiClient := newStreamingConnectorTestClient(roundTripFunc(func(req *http.Request) (*http.Response, error) {
				count++
				require.Equal(t, tc.method, req.Method)
				require.Equal(t, path, req.URL.Path)
				require.Equal(t, "test-aid", req.URL.Query().Get("aid"))
				if tc.status != http.StatusOK {
					return telemetryHTTPError(tc.status), nil
				}
				return jsonResponse(tc.status, tc.body), nil
			}))

			require.ErrorContains(t, tc.action(data, apiClient), tc.want)
			require.Equal(t, 1, count)
			require.Equal(t, before, data.Id())
		})
	}
}

func TestOpenTelemetryOperationValidationErrorsKeepReasonAndRedactToken(t *testing.T) {
	const token = "operation-fixture+private/token"
	var output bytes.Buffer
	logger := log.Default()
	originalOutput := logger.Writer()
	logger.SetOutput(&output)
	t.Cleanup(func() { logger.SetOutput(originalOutput) })

	resource := resourceOpenTelemetryOperation()
	for _, tc := range []struct {
		name, method, body, want string
	}{
		{"string errors on create", http.MethodPost,
			`{"errors":["Invalid input: Unknown tag ID: deleted-tag","Echo: ` + token + `"],"token":"` + token + `"}`,
			"Unknown tag ID: deleted-tag"},
		{"structured errors on update", http.MethodPut,
			`{"errors":[{"field":"name","message":"is already used by another operation; token=` + url.QueryEscape(token) + `"}]}`,
			"name is already used by another operation"},
		{"malformed error response", http.MethodPost, `{"errors":"` + token, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output.Reset()
			apiClient := newStreamingConnectorTestClient(roundTripFunc(func(req *http.Request) (*http.Response, error) {
				require.Equal(t, tc.method, req.Method)
				require.Equal(t, "Bearer "+token, req.Header.Get("Authorization"))
				return jsonResponse(http.StatusBadRequest, tc.body), nil
			}))
			apiClient.GetConfig().AuthToken = token
			apiClient.GetConfig().Debug = true
			data := schema.TestResourceDataRaw(t, resource.Schema, map[string]interface{}{
				"name": "streaming operation", "enabled": false,
				"signal": "log", "sources": []interface{}{"activity-log"},
			})
			var action func(*schema.ResourceData, interface{}) error = resource.Create
			if tc.method == http.MethodPut {
				data.SetId("existing-operation")
				action = resource.Update
			}
			id := data.Id()
			err := action(data, apiClient)
			require.ErrorContains(t, err, "HTTP 400 Bad Request")
			if tc.want != "" {
				require.ErrorContains(t, err, tc.want)
				require.ErrorContains(t, err, "[REDACTED]")
			}
			require.NotContains(t, err.Error(), token)
			require.NotContains(t, err.Error(), url.QueryEscape(token))
			require.NotContains(t, output.String(), token)
			require.NotContains(t, output.String(), url.QueryEscape(token))
			require.Equal(t, id, data.Id())
			require.True(t, apiClient.GetConfig().Debug)
		})
	}
}
