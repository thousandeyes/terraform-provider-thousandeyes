package thousandeyes

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"maps"
	"net/http"
	"strconv"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/require"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/client"
)

func newStreamingConnectorTestClient(transport http.RoundTripper) *client.APIClient {
	return client.NewAPIClient(&client.Configuration{
		ServerURL:  "https://api.example.test/v7",
		HTTPClient: &http.Client{Transport: transport},
		Context:    context.WithValue(context.Background(), accountGroupIdKey, "test-aid"),
	})
}

func TestTelemetryCreateDoesNotRetry(t *testing.T) {
	const target = "https://collector.example.test"
	for _, tc := range []struct {
		path     string
		resource *schema.Resource
		config   map[string]interface{}
	}{
		{
			path: "/v7/connectors/splunk-hec", resource: resourceConnector(),
			config: map[string]interface{}{
				"name": "splunk", "type": connectorTypeSplunkHEC, "target": target,
				"authentication": []interface{}{map[string]interface{}{"type": splunkHECTokenAuth, "token": "fixture"}},
			},
		},
		{
			path: "/v7/connectors/opentelemetry", resource: resourceConnector(),
			config: map[string]interface{}{
				"name": "collector", "type": connectorTypeOpenTelemetry, "target": target, "transport": "http",
			},
		},
		{
			path: "/v7/operations/opentelemetry", resource: resourceOpenTelemetryOperation(),
			config: map[string]interface{}{
				"name": "operation", "enabled": true, "signal": "metric", "sources": []interface{}{"web-rtc"},
			},
		},
	} {
		for _, failure := range []string{"service unavailable", "connection interrupted"} {
			t.Run(tc.path+"/"+failure, func(t *testing.T) {
				attempts := 0
				apiClient := newStreamingConnectorTestClient(roundTripFunc(func(req *http.Request) (*http.Response, error) {
					attempts++
					require.Equal(t, http.MethodPost, req.Method)
					require.Equal(t, tc.path, req.URL.Path)
					require.Equal(t, "test-aid", req.URL.Query().Get("aid"))
					if attempts > 1 {
						return telemetryHTTPError(http.StatusConflict), nil
					}
					if failure == "connection interrupted" {
						return nil, io.ErrUnexpectedEOF
					}
					resp := telemetryHTTPError(http.StatusServiceUnavailable)
					resp.Header.Set("Retry-After", "0")
					return resp, nil
				}))
				data := schema.TestResourceDataRaw(t, tc.resource.Schema, tc.config)
				require.Error(t, tc.resource.Create(data, apiClient))
				require.Equal(t, 1, attempts)
				require.Empty(t, data.Id())
				require.Nil(t, apiClient.GetConfig().Retry, "create must leave the shared client's retry policy intact")
			})
		}
	}
}

func TestStreamingConnectorCRUD(t *testing.T) {
	for _, tc := range []struct {
		connectorType string
		authType      string
		extraConfig   map[string]interface{}
		extraJSON     string
		bodyChecks    func(t *testing.T, body map[string]interface{})
	}{
		{
			connectorType: connectorTypeSplunkHEC,
			authType:      splunkHECTokenAuth,
			extraConfig:   map[string]interface{}{"source": "events", "source_type": "telemetry", "index": "network"},
			extraJSON:     `,"source":"events","sourceType":"telemetry","index":"network"`,
			bodyChecks: func(t *testing.T, body map[string]interface{}) {
				require.Equal(t, "events", body["source"])
				require.Equal(t, "telemetry", body["sourceType"])
				require.Equal(t, "network", body["index"])
			},
		},
		{
			connectorType: connectorTypeOpenTelemetry,
			authType:      "bearer-token",
			extraConfig: map[string]interface{}{
				"transport": "http",
				"headers": []interface{}{
					map[string]interface{}{"name": "X-Custom-Header", "value": "upper-fixture"},
					map[string]interface{}{"name": "x-custom-header", "value": "lower-fixture"},
					map[string]interface{}{"name": "X-Custom-Header", "value": "repeat-fixture"},
				},
			},
			extraJSON: `,"transport":"http","headers":[
				{"name":"X-Custom-Header","value":"*****"},
				{"name":"x-custom-header","value":"*****"},
				{"name":"X-Custom-Header","value":"*****"}
			]`,
			bodyChecks: func(t *testing.T, body map[string]interface{}) {
				require.Equal(t, "http", body["transport"])
				require.Equal(t, []interface{}{
					map[string]interface{}{"name": "X-Custom-Header", "value": "upper-fixture"},
					map[string]interface{}{"name": "x-custom-header", "value": "lower-fixture"},
					map[string]interface{}{"name": "X-Custom-Header", "value": "repeat-fixture"},
				}, body["headers"])
			},
		},
	} {
		t.Run(tc.connectorType, func(t *testing.T) {
			const initialName, updatedName = "initial connector", "updated connector"
			const target, id = "https://receiver.example.test/ingest", "connector-id"
			const firstToken, nextToken = "test-input-token", "rotated-test-input-token"
			name := initialName
			steps := []string{http.MethodPost, http.MethodGet, http.MethodPut, http.MethodGet, http.MethodDelete}
			requestCount := 0
			transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
				require.Less(t, requestCount, len(steps))
				require.Equal(t, steps[requestCount], r.Method)
				requestCount++
				require.Equal(t, "test-aid", r.URL.Query().Get("aid"))
				path := "/v7/connectors/" + tc.connectorType
				if r.Method != http.MethodPost {
					path += "/" + id
				}
				require.Equal(t, path, r.URL.Path)
				if r.Method == http.MethodDelete {
					return jsonResponse(http.StatusNoContent, ""), nil
				}
				if r.Method == http.MethodPost || r.Method == http.MethodPut {
					defer r.Body.Close()
					var body map[string]interface{}
					require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
					require.Equal(t, tc.connectorType, body["type"])
					require.Equal(t, target, body["target"])
					token := firstToken
					if r.Method == http.MethodPut {
						name = updatedName
						token = nextToken
					}
					require.Equal(t, name, body["name"])
					require.Equal(t, map[string]interface{}{"type": tc.authType, "token": token}, body["authentication"])
					tc.bodyChecks(t, body)
				}
				status := http.StatusOK
				if r.Method == http.MethodPost {
					status = http.StatusCreated
				}
				return jsonResponse(status, `{"id":"`+id+`","name":"`+name+`","type":"`+tc.connectorType+
					`","target":"`+target+`","authentication":{"type":"`+tc.authType+`","token":"*****"}`+tc.extraJSON+`}`), nil
			})
			client := newStreamingConnectorTestClient(transport)
			authConfig := func(token string) []interface{} {
				return []interface{}{map[string]interface{}{"type": tc.authType, "token": token}}
			}
			data := map[string]interface{}{
				"name": initialName, "target": target, "type": tc.connectorType, "authentication": authConfig(firstToken),
			}
			for key, value := range tc.extraConfig {
				data[key] = value
			}
			resource := resourceConnector()
			d := schema.TestResourceDataRaw(t, resource.Schema, data)
			assertSavedConfig := func(name, token string) {
				t.Helper()
				require.Equal(t, id, d.Id())
				require.Equal(t, name, d.Get("name"))
				require.Equal(t, token, firstAuthMap(d.Get("authentication").([]interface{}))["token"])
				for key, value := range tc.extraConfig {
					require.Equal(t, value, d.Get(key))
				}
			}
			require.NoError(t, resourceConnectorCreate(d, client))
			assertSavedConfig(initialName, firstToken)
			require.NoError(t, resourceConnectorRead(d, client))
			assertSavedConfig(initialName, firstToken)

			require.NoError(t, d.Set("name", updatedName))
			require.NoError(t, d.Set("authentication", authConfig(nextToken)))
			require.NoError(t, resourceConnectorUpdate(d, client))
			assertSavedConfig(updatedName, nextToken)
			require.NoError(t, resourceConnectorRead(d, client))
			assertSavedConfig(updatedName, nextToken)
			require.NoError(t, resourceConnectorDelete(d, client))
			require.Empty(t, d.Id())
			require.Equal(t, len(steps), requestCount)
		})
	}
}

func TestStreamingConnectorAssignmentLifecycle(t *testing.T) {
	for _, connectorType := range []string{connectorTypeGeneric, connectorTypeSplunkHEC, connectorTypeOpenTelemetry} {
		t.Run(connectorType, func(t *testing.T) {
			const connectorID = "connector-id"
			var assigned []string
			var writes int
			transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
				require.Equal(t, "/v7/connectors/"+connectorType+"/"+connectorID+"/operations", r.URL.Path)
				require.Equal(t, "test-aid", r.URL.Query().Get("aid"))
				if r.Method == http.MethodPut {
					defer r.Body.Close()
					require.NoError(t, json.NewDecoder(r.Body).Decode(&assigned))
					require.NotNil(t, assigned, "replace-all expects an array, including on delete")
					writes++
				} else {
					require.Equal(t, http.MethodGet, r.Method)
				}
				data := map[string]interface{}{"items": assigned}
				if connectorType != connectorTypeGeneric {
					operations := make([]map[string]string, 0, len(assigned))
					for _, id := range assigned {
						operations = append(operations, map[string]string{"id": id, "type": "opentelemetry"})
					}
					data = map[string]interface{}{"operations": operations}
				}
				result, err := json.Marshal(data)
				require.NoError(t, err)
				return jsonResponse(http.StatusOK, string(result)), nil
			})
			client := newStreamingConnectorTestClient(transport)
			initialOperations := []interface{}{"first"}
			if connectorType == connectorTypeGeneric {
				initialOperations = append(initialOperations, "another-webhook")
			}
			d := schema.TestResourceDataRaw(t, resourceConnectorAssignment().Schema, map[string]interface{}{
				"connector_id": connectorID, "connector_type": connectorType, "operation_ids": initialOperations,
			})
			require.NoError(t, resourceConnectorAssignmentCreate(d, client))
			require.ElementsMatch(t, initialOperations, assigned)
			require.NoError(t, resourceConnectorAssignmentRead(d, client))
			require.ElementsMatch(t, initialOperations, d.Get("operation_ids").(*schema.Set).List())
			require.NoError(t, d.Set("operation_ids", []string{"second"}))
			require.NoError(t, resourceConnectorAssignmentUpdate(d, client))
			require.Equal(t, []interface{}{"second"}, d.Get("operation_ids").(*schema.Set).List())
			if connectorType != connectorTypeGeneric {
				_, err := setConnectorOperations(client, connectorType, connectorID, []string{"one", "two"}, false)
				require.ErrorContains(t, err, "at most one operation")
			}
			require.NoError(t, resourceConnectorAssignmentDelete(d, client))
			require.Empty(t, assigned)
			require.Empty(t, d.Id())
			require.Equal(t, 3, writes)
		})
	}
}

func TestStreamingConnectorImportIDs(t *testing.T) {
	resource := resourceConnector()
	for _, tc := range []struct{ id, connectorType string }{
		{"connector-id", connectorTypeGeneric},
		{"splunk-hec/connector-id", connectorTypeSplunkHEC},
		{"opentelemetry/connector-id", connectorTypeOpenTelemetry},
	} {
		d := schema.TestResourceDataRaw(t, resource.Schema, nil)
		d.SetId(tc.id)
		imported, err := resource.Importer.StateContext(context.Background(), d, nil)
		require.NoError(t, err)
		require.Len(t, imported, 1)
		require.Equal(t, tc.connectorType, imported[0].Get("type"), tc.id)
		require.Equal(t, "connector-id", imported[0].Id(), tc.id)
	}
}

func TestStreamingConnectorOAuthScope(t *testing.T) {
	config := map[string]interface{}{
		"type":      connectorTypeOpenTelemetry,
		"name":      "OAuth collector",
		"target":    "https://collector.example.test/v1/metrics",
		"transport": "http",
		"authentication": []interface{}{map[string]interface{}{
			"type": "oauth-client-credentials", "oauth_client_id": "test-client",
			"oauth_client_secret": "test-secret", "oauth_token_url": "https://auth.example.test/token",
			"oauth_scope": "read write",
		}},
	}
	requestCount := 0
	transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		requestCount++
		require.Equal(t, "test-aid", req.URL.Query().Get("aid"))
		if req.Method == http.MethodPost {
			require.Equal(t, "/v7/connectors/opentelemetry", req.URL.Path)
			defer req.Body.Close()
			var body struct {
				Authentication map[string]interface{}
			}
			require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
			require.Equal(t, "read write", body.Authentication["scope"])
		} else {
			require.Equal(t, http.MethodGet, req.Method)
			require.Equal(t, "/v7/connectors/opentelemetry/otel-1", req.URL.Path)
		}
		return jsonResponse(http.StatusOK, `{
			"id":"otel-1","name":"OAuth collector","type":"opentelemetry","target":"https://collector.example.test/v1/metrics","transport":"http",
			"authentication":{"type":"oauth-client-credentials","oauthClientId":"test-client","oauthClientSecret":"*****","oauthTokenUrl":"https://auth.example.test/token","scope":"read write"}
		}`), nil
	})
	resource := resourceConnector()
	data := schema.TestResourceDataRaw(t, resource.Schema, config)
	apiClient := newStreamingConnectorTestClient(transport)
	require.NoError(t, resource.Create(data, apiClient))
	require.NoError(t, resource.Read(data, apiClient))
	require.Equal(t, 2, requestCount)
	auth := firstAuthMap(data.Get("authentication").([]interface{}))
	require.Equal(t, "read write", auth["oauth_scope"])
	require.Equal(t, "test-secret", auth["oauth_client_secret"])
}

func TestStreamingConnectorRejectsInvalidConfiguration(t *testing.T) {
	for _, tc := range []struct {
		name, connectorType, target, transport string
		auth                                   map[string]interface{}
		headers                                []interface{}
		want                                   string
		createOnly                             bool
	}{
		{name: "empty OpenTelemetry header value", connectorType: connectorTypeOpenTelemetry, transport: "http",
			headers: []interface{}{map[string]interface{}{"name": "X-Empty", "value": ""}}, want: "headers[0].value must not be empty"},
		{name: "missing OpenTelemetry transport", connectorType: connectorTypeOpenTelemetry, want: "require transport"},
		{name: "invalid OpenTelemetry transport", connectorType: connectorTypeOpenTelemetry, transport: "udp", want: "require transport"},
		{name: "gRPC with a path", connectorType: connectorTypeOpenTelemetry, transport: "grpc", target: "https://collector.example.test/v1/metrics", want: "gRPC connector target"},
		{name: "non HTTPS target", connectorType: connectorTypeOpenTelemetry, transport: "http", target: "http://collector.example.test", want: "HTTPS URL"},
		{name: "target without a host", connectorType: connectorTypeOpenTelemetry, transport: "http", target: "https://", want: "HTTPS URL"},
		{name: "gRPC with a query", connectorType: connectorTypeOpenTelemetry, transport: "grpc", target: "https://collector.example.test?query=1", want: "gRPC connector target"},
		{name: "target with a fragment", connectorType: connectorTypeOpenTelemetry, transport: "http", target: "https://collector.example.test#fragment", want: "HTTPS URL"},
		{name: "target with credentials", connectorType: connectorTypeOpenTelemetry, transport: "http", target: "https://user@collector.example.test", want: "HTTPS URL"},
		{name: "missing Splunk authentication", connectorType: connectorTypeSplunkHEC, want: "require splunk-hec-token"},
		{name: "wrong Splunk authentication", connectorType: connectorTypeSplunkHEC, auth: map[string]interface{}{"type": "bearer-token", "token": "fixture"}, want: "require splunk-hec-token"},
		{name: "empty Splunk token", connectorType: connectorTypeSplunkHEC, auth: map[string]interface{}{"type": splunkHECTokenAuth}, want: "with a token"},
		{name: "masked Splunk token on create", connectorType: connectorTypeSplunkHEC, auth: map[string]interface{}{"type": splunkHECTokenAuth, "token": "*****"}, want: "unmasked token", createOnly: true},
		{name: "Splunk custom headers", connectorType: connectorTypeSplunkHEC, headers: []interface{}{map[string]interface{}{"name": "X-Test", "value": "value"}}, want: "do not accept transport or headers"},
		{name: "Splunk transport", connectorType: connectorTypeSplunkHEC, transport: "http", want: "do not accept transport or headers"},
		{name: "OpenTelemetry other token", connectorType: connectorTypeOpenTelemetry, transport: "http", auth: map[string]interface{}{"type": "other-token", "token": "fixture"}, want: "must use basic, bearer-token, or oauth-client-credentials"},
		{name: "OpenTelemetry OAuth auth code", connectorType: connectorTypeOpenTelemetry, transport: "http", auth: map[string]interface{}{"type": "oauth-auth-code"}, want: "must use basic, bearer-token, or oauth-client-credentials"},
		{name: "OpenTelemetry Splunk token", connectorType: connectorTypeOpenTelemetry, transport: "http", auth: map[string]interface{}{"type": splunkHECTokenAuth, "token": "fixture"}, want: "must use basic, bearer-token, or oauth-client-credentials"},
		{name: "OpenTelemetry basic without username", connectorType: connectorTypeOpenTelemetry, transport: "http", auth: map[string]interface{}{"type": "basic", "password": "fixture"}, want: "requires username"},
		{name: "OpenTelemetry basic without password", connectorType: connectorTypeOpenTelemetry, transport: "http", auth: map[string]interface{}{"type": "basic", "username": "user"}, want: "requires password"},
		{name: "OpenTelemetry bearer without token", connectorType: connectorTypeOpenTelemetry, transport: "http", auth: map[string]interface{}{"type": "bearer-token"}, want: "requires token"},
		{name: "OpenTelemetry OAuth without client ID", connectorType: connectorTypeOpenTelemetry, transport: "http", auth: map[string]interface{}{"type": "oauth-client-credentials"}, want: "requires oauth_client_id"},
		{name: "OpenTelemetry OAuth without client secret", connectorType: connectorTypeOpenTelemetry, transport: "http", auth: map[string]interface{}{"type": "oauth-client-credentials", "oauth_client_id": "client"}, want: "requires oauth_client_secret"},
		{name: "OpenTelemetry OAuth without token URL", connectorType: connectorTypeOpenTelemetry, transport: "http", auth: map[string]interface{}{"type": "oauth-client-credentials", "oauth_client_id": "client", "oauth_client_secret": "fixture"}, want: "requires oauth_token_url"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := tc.target
			if target == "" {
				target = "https://collector.example.test"
			}
			config := map[string]interface{}{"name": "connector", "type": tc.connectorType, "target": target}
			if tc.transport != "" {
				config["transport"] = tc.transport
			}
			if tc.auth != nil {
				config["authentication"] = []interface{}{tc.auth}
			}
			if tc.headers != nil {
				config["headers"] = tc.headers
			}
			resource := resourceConnector()
			data := schema.TestResourceDataRaw(t, resource.Schema, config)
			apiClient := newStreamingConnectorTestClient(roundTripFunc(func(req *http.Request) (*http.Response, error) {
				t.Fatalf("invalid connector made an HTTP request: %s %s", req.Method, req.URL)
				return nil, nil
			}))
			_, err := resource.Diff(context.Background(), nil, terraform.NewResourceConfigRaw(config), apiClient)
			require.ErrorContains(t, err, tc.want)
			require.ErrorContains(t, resource.Create(data, apiClient), tc.want)
			require.Empty(t, data.Id())
			if !tc.createOnly {
				data.SetId("existing")
				require.ErrorContains(t, resource.Update(data, apiClient), tc.want)
				require.Equal(t, "existing", data.Id())
			}
		})
	}
}

func TestOpenTelemetryConnectorBasicAuthAndRemoval(t *testing.T) {
	const id = "grpc-connector"
	const target = "https://collector.example.test:4317"
	const password = "fixture-password"

	resource := resourceConnector()
	config := map[string]interface{}{
		"name": "collector", "type": connectorTypeOpenTelemetry, "target": target, "transport": "grpc",
		"authentication": []interface{}{map[string]interface{}{"type": "basic", "username": "collector", "password": password}},
	}
	data := schema.TestResourceDataRaw(t, resource.Schema, config)
	requests := []string{http.MethodPost, http.MethodPut, http.MethodGet}
	requestCount := 0
	authentication := `,"authentication":{"type":"basic","username":"collector","password":"*****"}`
	apiClient := newStreamingConnectorTestClient(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		require.Less(t, requestCount, len(requests))
		require.Equal(t, requests[requestCount], req.Method)
		requestCount++
		path := "/v7/connectors/opentelemetry"
		if req.Method != http.MethodPost {
			path += "/" + id
		}
		require.Equal(t, path, req.URL.Path)
		if req.Method == http.MethodPost || req.Method == http.MethodPut {
			defer req.Body.Close()
			var body map[string]interface{}
			require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
			require.Equal(t, "grpc", body["transport"])
			require.Equal(t, target, body["target"])
			if req.Method == http.MethodPost {
				require.Equal(t, map[string]interface{}{"type": "basic", "username": "collector", "password": password}, body["authentication"])
			} else {
				require.NotContains(t, body, "authentication")
				authentication = ""
			}
		}
		return jsonResponse(http.StatusOK, `{"id":"`+id+`","name":"collector","type":"opentelemetry","target":"`+target+`","transport":"grpc"`+authentication+`}`), nil
	}))

	require.NoError(t, resource.Create(data, apiClient))
	require.Equal(t, password, firstAuthMap(data.Get("authentication").([]interface{}))["password"])
	require.NoError(t, data.Set("authentication", nil))
	require.NoError(t, resource.Update(data, apiClient))
	require.NoError(t, resource.Read(data, apiClient))
	require.Equal(t, id, data.Id())
	require.Empty(t, data.Get("authentication"))
	require.Equal(t, len(requests), requestCount)

	delete(config, "authentication")
	diff, err := resource.Diff(context.Background(), data.State(), terraform.NewResourceConfigRaw(config), apiClient)
	require.NoError(t, err)
	require.True(t, diff.Empty(), "auth removal caused a subsequent diff: %#v", diff)
}

func TestStreamingConnectorRemoteErrors(t *testing.T) {
	for _, connectorType := range []string{connectorTypeSplunkHEC, connectorTypeOpenTelemetry} {
		for _, tc := range []struct {
			name, method string
			status       int
			missing      bool
		}{
			{"create forbidden", http.MethodPost, http.StatusForbidden, false},
			{"refresh forbidden", http.MethodGet, http.StatusForbidden, false},
			{"update missing", http.MethodPut, http.StatusNotFound, false},
			{"delete forbidden", http.MethodDelete, http.StatusForbidden, false},
			{"refresh missing", http.MethodGet, http.StatusNotFound, true},
			{"delete missing", http.MethodDelete, http.StatusNotFound, true},
		} {
			t.Run(connectorType+"/"+tc.name, func(t *testing.T) {
				const id = "connector-id"
				resource := resourceConnector()
				config := map[string]interface{}{"name": "connector", "type": connectorType, "target": "https://collector.example.test"}
				if connectorType == connectorTypeSplunkHEC {
					config["authentication"] = []interface{}{map[string]interface{}{"type": splunkHECTokenAuth, "token": "fixture"}}
				} else {
					config["transport"] = "http"
				}
				data := schema.TestResourceDataRaw(t, resource.Schema, config)
				path := "/v7/connectors/" + connectorType
				if tc.method != http.MethodPost {
					data.SetId(id)
					path += "/" + id
				}
				before := data.Id()
				calls := 0
				apiClient := newStreamingConnectorTestClient(roundTripFunc(func(req *http.Request) (*http.Response, error) {
					calls++
					require.Equal(t, tc.method, req.Method)
					require.Equal(t, path, req.URL.Path)
					return telemetryHTTPError(tc.status), nil
				}))
				action := map[string]func(*schema.ResourceData, interface{}) error{
					http.MethodPost: resource.Create, http.MethodGet: resource.Read,
					http.MethodPut: resource.Update, http.MethodDelete: resource.Delete,
				}[tc.method]

				err := action(data, apiClient)
				require.Equal(t, 1, calls)
				if tc.missing {
					require.NoError(t, err)
					require.Empty(t, data.Id())
				} else {
					require.ErrorContains(t, err, http.StatusText(tc.status))
					require.Equal(t, before, data.Id())
				}
			})
		}
	}
}

func telemetryHTTPError(status int) *http.Response {
	statusText := http.StatusText(status)
	response := jsonResponse(status, `{"message":`+strconv.Quote(statusText)+`}`)
	response.Status = strconv.Itoa(status) + " " + statusText
	return response
}

func TestStreamingConnectorCreateRejectsInvalidResponse(t *testing.T) {
	for _, connectorType := range []string{connectorTypeSplunkHEC, connectorTypeOpenTelemetry} {
		for _, tc := range []struct{ name, body, want string }{
			{"missing ID", "", "create connector response missing ID"},
			{"null", `null`, "create connector response missing ID"},
			{"invalid JSON", `{`, "invalid API response"},
		} {
			t.Run(connectorType+"/"+tc.name, func(t *testing.T) {
				resource := resourceConnector()
				config := map[string]interface{}{"name": "connector", "type": connectorType, "target": "https://collector.example.test"}
				body := tc.body
				if connectorType == connectorTypeSplunkHEC {
					config["authentication"] = []interface{}{map[string]interface{}{"type": splunkHECTokenAuth, "token": "fixture"}}
					if body == "" {
						body = `{"type":"splunk-hec","name":"connector","target":"https://collector.example.test","authentication":{"type":"splunk-hec-token","token":"*****"}}`
					}
				} else {
					config["transport"] = "http"
					if body == "" {
						body = `{"type":"opentelemetry","name":"connector","target":"https://collector.example.test","transport":"http"}`
					}
				}
				data := schema.TestResourceDataRaw(t, resource.Schema, config)
				calls := 0
				apiClient := newStreamingConnectorTestClient(roundTripFunc(func(req *http.Request) (*http.Response, error) {
					calls++
					require.Equal(t, http.MethodPost, req.Method)
					require.Equal(t, "/v7/connectors/"+connectorType, req.URL.Path)
					return jsonResponse(http.StatusCreated, body), nil
				}))
				require.ErrorContains(t, resource.Create(data, apiClient), tc.want)
				require.Empty(t, data.Id())
				require.Equal(t, 1, calls)
			})
		}
	}
}

func TestOpenTelemetryConnectorRefreshMatchesMaskedHeadersByExactNameAndOccurrence(t *testing.T) {
	resource := resourceConnector()
	first := map[string]interface{}{"name": "X-Collector-Key", "value": "first-fixture"}
	second := map[string]interface{}{"name": "x-collector-key", "value": "lowercase-fixture"}
	third := map[string]interface{}{"name": "X-Collector-Key", "value": "second-fixture"}
	headers := []interface{}{
		first, second, third,
	}
	config := map[string]interface{}{
		"name": "collector", "type": connectorTypeOpenTelemetry, "transport": "http",
		"target": "https://collector.example.test/v1/metrics", "headers": headers,
	}
	data := schema.TestResourceDataRaw(t, resource.Schema, config)
	data.SetId("collector-id")
	remoteHeaders := `[
		{"name":"X-Collector-Key","value":"*****"},
		{"name":"x-collector-key","value":"*****"},
		{"name":"X-Collector-Key","value":"*****"}
	]`
	apiClient := newStreamingConnectorTestClient(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, http.MethodGet, req.Method)
		require.Equal(t, "/v7/connectors/opentelemetry/collector-id", req.URL.Path)
		return jsonResponse(http.StatusOK, `{
			"id":"collector-id","type":"opentelemetry","name":"collector","transport":"http",
			"target":"https://collector.example.test/v1/metrics",
			"headers":`+remoteHeaders+`
		}`), nil
	}))

	require.NoError(t, resource.Read(data, apiClient))
	require.Equal(t, headers, data.Get("headers"))
	diff, err := resource.Diff(context.Background(), data.State(), terraform.NewResourceConfigRaw(config), apiClient)
	require.NoError(t, err)
	require.True(t, diff.Empty(), "repeated masked headers produced a diff: %#v", diff)

	// An external update can change the saved order without changing the entries.
	remoteHeaders = `[
		{"name":"x-collector-key","value":"*****"},
		{"name":"X-Collector-Key","value":"*****"},
		{"name":"X-Collector-Key","value":"*****"}
	]`
	require.NoError(t, resource.Read(data, apiClient))
	require.Equal(t, []interface{}{second, first, third}, data.Get("headers"))

	remoteHeaders = `[
		{"name":"x-collector-key","value":"*****"},
		{"name":"X-COLLECTOR-KEY","value":"*****"},
		{"name":"X-Collector-Key","value":"*****"}
	]`
	require.NoError(t, resource.Read(data, apiClient))
	require.Equal(t, []interface{}{
		second,
		map[string]interface{}{"name": "X-COLLECTOR-KEY", "value": "*****"},
		map[string]interface{}{"name": "X-Collector-Key", "value": "*****"},
	}, data.Get("headers"))
}

func TestOpenTelemetryConnectorRefreshDetectsEmptyHeaderValue(t *testing.T) {
	const configuredValue = "configured-header-fixture"
	resource := resourceConnector()
	config := map[string]interface{}{
		"name": "collector", "type": connectorTypeOpenTelemetry, "transport": "http",
		"target":  "https://collector.example.test/v1/metrics",
		"headers": []interface{}{map[string]interface{}{"name": "X-Collector-Key", "value": configuredValue}},
	}
	data := schema.TestResourceDataRaw(t, resource.Schema, config)
	data.SetId("collector-id")
	apiClient := newStreamingConnectorTestClient(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, http.MethodGet, req.Method)
		require.Equal(t, "/v7/connectors/opentelemetry/collector-id", req.URL.Path)
		return jsonResponse(http.StatusOK, `{
			"id":"collector-id","type":"opentelemetry","name":"collector","transport":"http",
			"target":"https://collector.example.test/v1/metrics",
			"headers":[{"name":"X-Collector-Key","value":""}]
		}`), nil
	}))

	refreshed, diagnostics := resource.RefreshWithoutUpgrade(context.Background(), data.State(), apiClient)
	require.False(t, diagnostics.HasError(), "%v", diagnostics)
	require.Equal(t, "X-Collector-Key", refreshed.Attributes["headers.0.name"])
	require.Empty(t, refreshed.Attributes["headers.0.value"])

	diff, err := resource.Diff(context.Background(), refreshed, terraform.NewResourceConfigRaw(config), apiClient)
	require.NoError(t, err)
	require.Contains(t, diff.Attributes, "headers.0.value")
	require.Equal(t, configuredValue, diff.Attributes["headers.0.value"].New)
}

func TestOpenTelemetryConnectorDoesNotLogHeaderValues(t *testing.T) {
	const fixture = "secret-header-regression-fixture"
	var output bytes.Buffer
	logger := log.Default()
	originalOutput := logger.Writer()
	logger.SetOutput(&output)
	t.Cleanup(func() { logger.SetOutput(originalOutput) })

	resource := resourceConnector()
	data := schema.TestResourceDataRaw(t, resource.Schema, map[string]interface{}{
		"name": "collector", "type": connectorTypeOpenTelemetry, "transport": "http",
		"target":  "https://collector.example.test/v1/metrics",
		"headers": []interface{}{map[string]interface{}{"name": "X-Collector-Key", "value": fixture}},
	})
	var methods []string
	apiClient := newStreamingConnectorTestClient(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		methods = append(methods, req.Method)
		if req.Method == http.MethodPost || req.Method == http.MethodPut {
			defer req.Body.Close()
			var body struct {
				Headers []map[string]string
			}
			require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
			require.Equal(t, []map[string]string{{"name": "X-Collector-Key", "value": fixture}}, body.Headers)
		}
		if req.Method == http.MethodDelete {
			return jsonResponse(http.StatusNoContent, ""), nil
		}
		return jsonResponse(http.StatusOK, `{
			"id":"collector-id","type":"opentelemetry","name":"collector","transport":"http",
			"target":"https://collector.example.test/v1/metrics",
			"headers":[{"name":"X-Collector-Key","value":`+strconv.Quote(fixture)+`}]
		}`), nil
	}))
	apiClient.GetConfig().Debug = true

	require.NoError(t, resource.Create(data, apiClient))
	require.NoError(t, resource.Update(data, apiClient))
	require.NoError(t, resource.Read(data, apiClient))
	require.NoError(t, resource.Delete(data, apiClient))
	require.Equal(t, []string{http.MethodPost, http.MethodPut, http.MethodGet, http.MethodDelete}, methods)
	require.NotContains(t, output.String(), fixture)
	require.True(t, apiClient.GetConfig().Debug, "connector requests must not change the shared SDK client")
}

func TestSplunkConnectorRemovingOverrideResetsDefaults(t *testing.T) {
	resource := resourceConnector()
	config := map[string]interface{}{
		"name": "splunk", "type": connectorTypeSplunkHEC, "target": "https://splunk.example.test/services/collector/event",
		"authentication": []interface{}{map[string]interface{}{"type": splunkHECTokenAuth, "token": "fixture"}},
	}
	initial := maps.Clone(config)
	initial["source"] = "custom-source"
	initial["source_type"] = "custom-source-type"
	initial["index"] = "custom-index"
	data := schema.TestResourceDataRaw(t, resource.Schema, initial)
	data.SetId("splunk-id")
	state := data.State()
	planned := terraform.NewResourceConfigRaw(config)
	diff, err := resource.Diff(context.Background(), state, planned, nil)
	require.NoError(t, err)
	require.False(t, diff.RequiresNew())
	for _, key := range []string{"index", "source", "source_type"} {
		require.Contains(t, diff.Attributes, key, "removing %s should plan a reset", key)
	}

	putCount := 0
	apiClient := newStreamingConnectorTestClient(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, "/v7/connectors/splunk-hec/splunk-id", req.URL.Path)
		if req.Method == http.MethodPut {
			putCount++
			defer req.Body.Close()
			var body map[string]json.RawMessage
			require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
			for _, field := range []string{"index", "source", "sourceType"} {
				require.NotContains(t, body, field, "PUT should omit the removed override %s", field)
			}
		} else {
			require.Equal(t, http.MethodGet, req.Method)
		}
		return jsonResponse(http.StatusOK, `{
			"id":"splunk-id","name":"splunk","type":"splunk-hec","target":"https://splunk.example.test/services/collector/event",
			"authentication":{"type":"splunk-hec-token","token":"*****"},
			"source":"ThousandEyesOTel","sourceType":"ThousandEyesOTel"
		}`), nil
	}))

	after, diagnostics := resource.Apply(context.Background(), state, diff, apiClient)
	require.False(t, diagnostics.HasError(), "%v", diagnostics)
	require.Equal(t, 1, putCount)
	require.Empty(t, after.Attributes["index"])
	require.Equal(t, "ThousandEyesOTel", after.Attributes["source"])
	require.Equal(t, "ThousandEyesOTel", after.Attributes["source_type"])
	refreshed, diagnostics := resource.RefreshWithoutUpgrade(context.Background(), after, apiClient)
	require.False(t, diagnostics.HasError(), "%v", diagnostics)
	diff, err = resource.Diff(context.Background(), refreshed, planned, apiClient)
	require.NoError(t, err)
	require.True(t, diff.Empty(), "Splunk defaults produced a diff: %#v", diff)
}

func TestConnectorCreateKeepsIDWithUnavailableRead(t *testing.T) {
	for _, connectorType := range []string{connectorTypeGeneric, connectorTypeSplunkHEC, connectorTypeOpenTelemetry} {
		t.Run(connectorType, func(t *testing.T) {
			const target = "https://collector.example.test"
			const id = "new-connector"
			config := map[string]interface{}{"type": connectorType, "name": "connector", "target": target}
			response := map[string]interface{}{"type": connectorType, "name": "connector", "target": target, "id": id}
			switch connectorType {
			case connectorTypeSplunkHEC:
				config["authentication"] = []interface{}{map[string]interface{}{"type": splunkHECTokenAuth, "token": "fixture"}}
				response["authentication"] = map[string]interface{}{"type": splunkHECTokenAuth, "token": "*****"}
			case connectorTypeOpenTelemetry:
				config["transport"], response["transport"] = "http", "http"
			}
			body, err := json.Marshal(response)
			require.NoError(t, err)
			calls := 0
			apiClient := newStreamingConnectorTestClient(roundTripFunc(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.Method == http.MethodGet {
					return telemetryHTTPError(http.StatusNotFound), nil
				}
				require.Equal(t, http.MethodPost, req.Method)
				require.Equal(t, "/v7/connectors/"+connectorType, req.URL.Path)
				return jsonResponse(http.StatusCreated, string(body)), nil
			}))

			resource := resourceConnector()
			data := schema.TestResourceDataRaw(t, resource.Schema, config)
			require.NoError(t, resource.Create(data, apiClient))
			require.Equal(t, id, data.Id())
			require.Equal(t, target, data.Get("target"))
			require.Equal(t, 1, calls)
		})
	}
}

func TestOpenTelemetryConnectorTokenURLValidation(t *testing.T) {
	resource := resourceConnector()
	apiClient := newStreamingConnectorTestClient(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		t.Fatalf("unsafe OAuth config made an HTTP request: %s", req.Method)
		return nil, nil
	}))
	for _, tc := range []struct{ name, url string }{
		{"plain HTTP", "http://auth.example.test/token"},
		{"relative URL", "/token"},
		{"missing host", "https:///token"},
		{"embedded credentials", "https://user:fixture@auth.example.test/token"},
		{"fragment", "https://auth.example.test/token#fragment"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := map[string]interface{}{
				"name": "collector", "type": connectorTypeOpenTelemetry, "transport": "http", "target": "https://collector.example.test",
				"authentication": []interface{}{map[string]interface{}{
					"type": "oauth-client-credentials", "oauth_client_id": "client",
					"oauth_client_secret": "fixture", "oauth_token_url": tc.url,
				}},
			}
			want := "oauth_token_url must be an HTTPS URL"
			_, err := resource.Diff(context.Background(), nil, terraform.NewResourceConfigRaw(config), apiClient)
			require.ErrorContains(t, err, want)
			data := schema.TestResourceDataRaw(t, resource.Schema, config)
			require.ErrorContains(t, resource.Create(data, apiClient), want)
			data.SetId("collector-id")
			require.ErrorContains(t, resource.Update(data, apiClient), want)
			require.Equal(t, "collector-id", data.Id())
		})
	}
}

func TestOpenTelemetryConnectorPlanValidatesKnownFieldsIndependently(t *testing.T) {
	resource := resourceConnector()
	for _, tc := range []struct{ transport, target, tokenURL, want string }{
		{"http", "https://collector.example.test", "http://auth.example.test/token", "oauth_token_url must be an HTTPS URL"},
		{"", "https://collector.example.test", "https://auth.example.test/token", "require transport"},
		{"http", "http://collector.example.test", "https://auth.example.test/token", "target must be an HTTPS URL"},
		{"http", "https://collector.example.test", "https://auth.example.test/token?audience=collector", ""},
	} {
		values := emptyTerraformConfig(resource.CoreConfigSchema().ImpliedType())
		values["name"] = cty.StringVal("collector")
		values["type"] = cty.StringVal(connectorTypeOpenTelemetry)
		values["target"] = cty.StringVal(tc.target)
		if tc.transport != "" {
			values["transport"] = cty.StringVal(tc.transport)
		}
		auth := emptyTerraformConfig(values["authentication"].Type().ElementType())
		auth["type"] = cty.StringVal("oauth-client-credentials")
		auth["oauth_client_id"] = cty.StringVal("client")
		auth["oauth_client_secret"] = cty.UnknownVal(cty.String)
		auth["oauth_token_url"] = cty.StringVal(tc.tokenURL)
		values["authentication"] = cty.ListVal([]cty.Value{cty.ObjectVal(auth)})
		_, err := diffTerraformConfigWithUnknowns(resource, values)
		if tc.want == "" {
			require.NoError(t, err)
		} else {
			require.ErrorContains(t, err, tc.want)
		}
	}
}

func TestOpenTelemetryConnectorPlanValidatesKnownHeaderValues(t *testing.T) {
	resource := resourceConnector()
	for _, tc := range []struct {
		name, firstValue string
		wantError        bool
	}{
		{"known empty value", "", true},
		{"unknown value can resolve at apply", "first-header-value", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			values := emptyTerraformConfig(resource.CoreConfigSchema().ImpliedType())
			values["name"] = cty.StringVal("collector")
			values["type"] = cty.StringVal(connectorTypeOpenTelemetry)
			values["transport"] = cty.StringVal("http")
			values["target"] = cty.StringVal("https://collector.example.test")
			values["headers"] = cty.ListVal([]cty.Value{
				cty.ObjectVal(map[string]cty.Value{"name": cty.StringVal("X-Known"), "value": cty.StringVal(tc.firstValue)}),
				cty.ObjectVal(map[string]cty.Value{"name": cty.StringVal("X-Unknown"), "value": cty.UnknownVal(cty.String)}),
			})
			_, err := diffTerraformConfigWithUnknowns(resource, values)
			if tc.wantError {
				require.ErrorContains(t, err, "headers[0].value must not be empty")
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestConnectorApplyDoesNotExposeEchoedCredentials(t *testing.T) {
	const fixture = "echoed-header-regression-fixture"
	for _, mode := range []string{"create", "update"} {
		t.Run(mode, func(t *testing.T) {
			resource := resourceConnector()
			config := map[string]interface{}{
				"name": "collector", "type": connectorTypeOpenTelemetry, "transport": "http",
				"target": "https://collector.example.test", "headers": []interface{}{map[string]interface{}{"name": "X-Collector-Key", "value": fixture}},
			}
			var state *terraform.InstanceState
			method := http.MethodPost
			if mode == "update" {
				previous := maps.Clone(config)
				previous["name"] = "old-name"
				data := schema.TestResourceDataRaw(t, resource.Schema, previous)
				data.SetId("collector-id")
				state = data.State()
				method = http.MethodPut
			}
			apiClient := newStreamingConnectorTestClient(roundTripFunc(func(req *http.Request) (*http.Response, error) {
				require.Equal(t, method, req.Method)
				defer req.Body.Close()
				var payload struct{ Headers []map[string]string }
				require.NoError(t, json.NewDecoder(req.Body).Decode(&payload))
				require.Equal(t, fixture, payload.Headers[0]["value"])
				response := jsonResponse(http.StatusBadRequest, `{"title":"Invalid header","detail":`+strconv.Quote(fixture)+`}`)
				response.Status = "400 Bad Request"
				return response, nil
			}))
			require.False(t, apiClient.GetConfig().Debug)
			diff, err := resource.Diff(context.Background(), state, terraform.NewResourceConfigRaw(config), apiClient)
			require.NoError(t, err)
			after, diags := resource.Apply(context.Background(), state, diff, apiClient)
			require.True(t, diags.HasError())
			require.Len(t, diags, 1)
			require.Contains(t, diags[0].Summary, "could not "+mode+" connector: API returned HTTP 400 Bad Request")
			require.NotContains(t, diags[0].Summary+diags[0].Detail, fixture)
			if mode == "update" {
				require.Equal(t, "collector-id", after.ID)
			}
		})
	}
}

func emptyTerraformConfig(objectType cty.Type) map[string]cty.Value {
	fields := make(map[string]cty.Value)
	for key, valueType := range objectType.AttributeTypes() {
		fields[key] = cty.NullVal(valueType)
	}
	return fields
}

func diffTerraformConfigWithUnknowns(resource *schema.Resource, values map[string]cty.Value) (*terraform.InstanceDiff, error) {
	raw := cty.ObjectVal(values)
	config := terraform.NewResourceConfigShimmed(raw, resource.CoreConfigSchema())
	// The SDK protocol server carries RawConfig on the instance state, including on creation.
	return resource.Diff(context.Background(), &terraform.InstanceState{RawConfig: raw}, config, nil)
}
