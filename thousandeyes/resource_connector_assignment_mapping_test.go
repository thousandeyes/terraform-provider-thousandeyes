package thousandeyes

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/thousandeyes/thousandeyes-sdk-go/v4/client"
)

func TestSetConnectorOperationsForTypeRequestMapping(t *testing.T) {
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
			if _, err := setConnectorOperationsForType(apiClient, tt.connectorType, "connector-id", tt.operationIDs, tt.confirmDisabledObjects); err != nil {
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
	if _, err := setOperationConnectors(apiClient, "credential-vault", "operation-id", []string{"conjur-connector-id"}, true); err != nil {
		t.Fatalf("set operation connectors: %v", err)
	}
}

func assignmentTestClient(server *httptest.Server) *client.APIClient {
	config := client.NewConfiguration().WithServerUrl(server.URL).WithAuthToken("test-token")
	config.HTTPClient = server.Client()
	config.Context = context.WithValue(context.Background(), accountGroupIdKey, "1234")
	return client.NewAPIClient(config)
}
