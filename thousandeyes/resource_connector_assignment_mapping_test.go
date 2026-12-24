package thousandeyes

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/thousandeyes/terraform-provider-thousandeyes/thousandeyes/schemas"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/client"
)

func TestSetConnectorOperationsRequestMapping(t *testing.T) {
	tests := []struct {
		name                   string
		connectorType          string
		path                   string
		operationIDs           []string
		confirmDisabledObjects bool
		wantConfirmation       string
	}{
		{
			name:          "Panorama assignment",
			connectorType: "panorama",
			path:          "/connectors/panorama/connector-id/operations",
			operationIDs:  []string{"operation-1", "operation-2"},
		},
		{
			name:                   "Conjur unassignment",
			connectorType:          "conjur",
			path:                   "/connectors/conjur/connector-id/operations",
			operationIDs:           []string{},
			confirmDisabledObjects: true,
			wantConfirmation:       "true",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPut || r.URL.Path != tt.path {
					t.Errorf("request = %s %s, want PUT %s", r.Method, r.URL.Path, tt.path)
				}
				if got := r.URL.Query().Get("aid"); got != "1234" {
					t.Errorf("aid = %q, want %q", got, "1234")
				}
				if got := r.URL.Query().Get("confirmDisabledObjects"); got != tt.wantConfirmation {
					t.Errorf("confirmDisabledObjects = %q, want %q", got, tt.wantConfirmation)
				}
				var body []string
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("decode request body: %v", err)
				}
				if !reflect.DeepEqual(body, tt.operationIDs) {
					t.Errorf("request body = %#v, want %#v", body, tt.operationIDs)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"items":[]}`))
			}))
			defer server.Close()

			apiClient := assignmentTestClient(server)
			if _, err := setConnectorOperations(apiClient, tt.connectorType, "connector-id", tt.operationIDs, tt.confirmDisabledObjects); err != nil {
				t.Fatalf("set connector operations: %v", err)
			}
		})
	}
}

func TestSetOperationConnectorsRequestMapping(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/operations/credential-vault/operation-id/connectors" {
			t.Errorf("request = %s %s, want PUT /operations/credential-vault/operation-id/connectors", r.Method, r.URL.Path)
		}
		if got := r.URL.Query().Get("aid"); got != "1234" {
			t.Errorf("aid = %q, want %q", got, "1234")
		}
		if got := r.URL.Query().Get("confirmDisabledObjects"); got != "true" {
			t.Errorf("confirmDisabledObjects = %q, want true", got)
		}
		var body []string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		if !reflect.DeepEqual(body, []string{"conjur-connector-id"}) {
			t.Errorf("request body = %#v, want one Conjur connector ID", body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"items":["conjur-connector-id"]}`))
	}))
	defer server.Close()

	apiClient := assignmentTestClient(server)
	if _, _, err := setOperationConnectors(apiClient, "credential-vault", "operation-id", []string{"conjur-connector-id"}, true); err != nil {
		t.Fatalf("set operation connectors: %v", err)
	}
}

func TestOperationConnectorAssignmentReadMapping(t *testing.T) {
	for _, tc := range []struct {
		name, body string
		want       []string
	}{
		{"legacy items", `{"items":["connector-1"]}`, []string{"connector-1"}},
		{"typed connectors", `{"connectors":[{"id":"connector-1","type":"conjur"}]}`, []string{"connector-1"}},
		{"empty typed connectors", `{"connectors":[],"items":["stale-id"]}`, []string{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resource := resourceOperationConnectorAssignment()
			data := schema.TestResourceDataRaw(t, resource.Schema, map[string]interface{}{
				"operation_type": "credential-vault",
				"operation_id":   "operation-id",
				"connector_ids":  []interface{}{"old-connector"},
			})
			data.SetId("credential-vault/operation-id")
			client := newStreamingConnectorTestClient(roundTripFunc(func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodGet || req.URL.Path != "/v7/operations/credential-vault/operation-id/connectors" {
					t.Fatalf("unexpected request %s %s", req.Method, req.URL.Path)
				}
				return jsonResponse(http.StatusOK, tc.body), nil
			}))
			if err := resource.Read(data, client); err != nil {
				t.Fatalf("read operation connector assignment: %v", err)
			}
			if got := expandConnectorIDs(data); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("connector IDs = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPanoramaConnectorAssignmentLifecycleMapping(t *testing.T) {
	requests := []struct {
		method       string
		operationIDs []string
		response     string
	}{
		{method: http.MethodPut, operationIDs: []string{"operation-1"}, response: `{"items":["operation-1"]}`},
		{method: http.MethodGet, response: `{"items":["operation-1"]}`},
		{method: http.MethodPut, operationIDs: []string{"operation-2"}, response: `{"items":["operation-2"]}`},
		{method: http.MethodGet, response: `{"items":["operation-2"]}`},
		{method: http.MethodPut, operationIDs: []string{}, response: `{"items":[]}`},
	}
	requestIndex := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requestIndex >= len(requests) {
			t.Errorf("unexpected extra request: %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected request", http.StatusInternalServerError)
			return
		}
		expected := requests[requestIndex]
		requestIndex++
		if r.Method != expected.method || r.URL.Path != "/connectors/panorama/connector-id/operations" {
			t.Errorf("request = %s %s, want %s /connectors/panorama/connector-id/operations", r.Method, r.URL.Path, expected.method)
		}
		if got := r.URL.Query().Get("aid"); got != "1234" {
			t.Errorf("aid = %q, want 1234", got)
		}
		if expected.method == http.MethodPut {
			var operationIDs []string
			if err := json.NewDecoder(r.Body).Decode(&operationIDs); err != nil {
				t.Errorf("decode request body: %v", err)
			}
			if !reflect.DeepEqual(operationIDs, expected.operationIDs) {
				t.Errorf("operation IDs = %#v, want %#v", operationIDs, expected.operationIDs)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(expected.response))
	}))
	defer server.Close()

	data := schema.TestResourceDataRaw(t, schemas.ConnectorAssignmentSchema, map[string]interface{}{
		"connector_type": "panorama",
		"connector_id":   "connector-id",
		"operation_ids":  []interface{}{"operation-1"},
	})
	apiClient := assignmentTestClient(server)
	if err := resourceConnectorAssignmentCreate(data, apiClient); err != nil {
		t.Fatalf("create assignment: %v", err)
	}
	if got := data.Id(); got != "panorama/connector-id" {
		t.Fatalf("assignment ID = %q, want panorama/connector-id", got)
	}
	if got := expandOperationIDs(data); !reflect.DeepEqual(got, []string{"operation-1"}) {
		t.Fatalf("created assignment state = %#v, want operation-1", got)
	}

	if err := data.Set("operation_ids", []string{"operation-2"}); err != nil {
		t.Fatalf("set changed operation IDs: %v", err)
	}
	if err := resourceConnectorAssignmentUpdate(data, apiClient); err != nil {
		t.Fatalf("update assignment: %v", err)
	}
	if got := expandOperationIDs(data); !reflect.DeepEqual(got, []string{"operation-2"}) {
		t.Fatalf("updated assignment state = %#v, want operation-2", got)
	}

	if err := resourceConnectorAssignmentDelete(data, apiClient); err != nil {
		t.Fatalf("remove assignment: %v", err)
	}
	if got := data.Id(); got != "" {
		t.Fatalf("assignment ID after removal = %q, want empty", got)
	}
	if requestIndex != len(requests) {
		t.Fatalf("received %d requests, want %d", requestIndex, len(requests))
	}
}

func TestPanoramaConnectorAssignmentAPIErrorHandling(t *testing.T) {
	for _, operation := range []string{"create", "update", "read", "delete"} {
		t.Run(operation, func(t *testing.T) {
			requestCount := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requestCount++
				wantMethod := http.MethodPut
				if operation == "read" {
					wantMethod = http.MethodGet
				}
				if r.Method != wantMethod || r.URL.Path != "/connectors/panorama/connector-id/operations" {
					t.Errorf("request = %s %s, want %s /connectors/panorama/connector-id/operations", r.Method, r.URL.Path, wantMethod)
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"message":"intentional assignment failure"}`))
			}))
			defer server.Close()

			data := schema.TestResourceDataRaw(t, schemas.ConnectorAssignmentSchema, map[string]interface{}{
				"connector_type": "panorama",
				"connector_id":   "connector-id",
				"operation_ids":  []interface{}{"operation-1"},
			})
			if operation != "create" {
				data.SetId("panorama/connector-id")
			}

			var err error
			apiClient := assignmentTestClient(server)
			switch operation {
			case "create":
				err = resourceConnectorAssignmentCreate(data, apiClient)
			case "update":
				err = resourceConnectorAssignmentUpdate(data, apiClient)
			case "read":
				err = resourceConnectorAssignmentRead(data, apiClient)
			case "delete":
				err = resourceConnectorAssignmentDelete(data, apiClient)
			}
			if err == nil || !strings.Contains(err.Error(), "400") {
				t.Fatalf("operation error = %v, want HTTP 400 error", err)
			}
			if requestCount != 1 {
				t.Fatalf("received %d requests, want exactly one", requestCount)
			}
			if operation == "create" && data.Id() != "" {
				t.Fatalf("failed create set assignment ID %q", data.Id())
			}
			if operation != "create" && data.Id() != "panorama/connector-id" {
				t.Fatalf("failed %s changed assignment ID to %q", operation, data.Id())
			}
		})
	}
}

func assignmentTestClient(server *httptest.Server) *client.APIClient {
	config := client.NewConfiguration().WithServerUrl(server.URL).WithAuthToken("test-token")
	config.HTTPClient = server.Client()
	config.Context = context.WithValue(context.Background(), accountGroupIdKey, "1234")
	return client.NewAPIClient(config)
}

func TestAssignmentNotFoundHandlingUsesHTTPStatus(t *testing.T) {
	directions := []struct {
		name string
	}{
		{name: "connector_to_operation"},
		{name: "operation_to_connector"},
	}
	operations := []struct {
		name   string
		method string
	}{
		{name: "read", method: http.MethodGet},
		{name: "delete", method: http.MethodPut},
	}
	responses := []struct {
		name      string
		status    int
		wantError bool
	}{
		{name: "forbidden_with_not_found_message", status: http.StatusForbidden, wantError: true},
		{name: "not_found", status: http.StatusNotFound},
	}

	for _, direction := range directions {
		for _, operation := range operations {
			for _, response := range responses {
				t.Run(direction.name+"/"+operation.name+"/"+response.name, func(t *testing.T) {
					path := "/connectors/conjur/connector-id/operations"
					resourceID := "conjur/connector-id"
					var data *schema.ResourceData
					if direction.name == "connector_to_operation" {
						data = schema.TestResourceDataRaw(t, schemas.ConnectorAssignmentSchema, map[string]interface{}{
							"connector_type": "conjur",
							"connector_id":   "connector-id",
							"operation_ids":  []interface{}{"operation-id"},
						})
					} else {
						path = "/operations/credential-vault/operation-id/connectors"
						resourceID = "credential-vault/operation-id"
						data = schema.TestResourceDataRaw(t, schemas.OperationConnectorAssignmentSchema, map[string]interface{}{
							"operation_type": "credential-vault",
							"operation_id":   "operation-id",
							"connector_ids":  []interface{}{"conjur-connector-id"},
						})
					}
					data.SetId(resourceID)

					requestCount := 0
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						requestCount++
						if r.Method != operation.method || r.URL.Path != path {
							t.Errorf("request = %s %s, want %s %s", r.Method, r.URL.Path, operation.method, path)
						}
						w.Header().Set("Content-Type", "application/json")
						w.WriteHeader(response.status)
						_, _ = w.Write([]byte(`{"message":"not found"}`))
					}))
					defer server.Close()

					apiClient := assignmentTestClient(server)
					var err error
					if direction.name == "connector_to_operation" {
						if operation.name == "read" {
							err = resourceConnectorAssignmentRead(data, apiClient)
						} else {
							err = resourceConnectorAssignmentDelete(data, apiClient)
						}
					} else if operation.name == "read" {
						err = resourceOperationConnectorAssignmentRead(data, apiClient)
					} else {
						err = resourceOperationConnectorAssignmentDelete(data, apiClient)
					}

					if response.wantError {
						if err == nil {
							t.Fatal("expected HTTP 403 to return an error")
						}
						if !strings.Contains(strings.ToLower(err.Error()), "not found") {
							t.Fatalf("error %q does not contain the mocked not-found message", err)
						}
						if got := data.Id(); got != resourceID {
							t.Fatalf("HTTP 403 changed assignment ID to %q, want %q", got, resourceID)
						}
					} else {
						if err != nil {
							t.Fatalf("HTTP 404 should be treated as already gone: %v", err)
						}
						if got := data.Id(); got != "" {
							t.Fatalf("HTTP 404 left assignment ID %q, want empty", got)
						}
					}
					if requestCount != 1 {
						t.Fatalf("received %d requests, want exactly one", requestCount)
					}
				})
			}
		}
	}
}
