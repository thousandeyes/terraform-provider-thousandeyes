package thousandeyes

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/thousandeyes/terraform-provider-thousandeyes/thousandeyes/schemas"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/client"
)

func TestPanoramaConnectorMissingWriteOnlyCredentials(t *testing.T) {
	tests := []struct {
		authType       string
		operation      string
		responseAuth   string
		configuredAuth map[string]interface{}
		wantCredential string
	}{
		{
			authType:       "other-token",
			operation:      "create",
			responseAuth:   `{"type":"other-token"}`,
			configuredAuth: map[string]interface{}{"type": "other-token", "token": "configured-token"},
			wantCredential: "configured-token",
		},
		{
			authType:       "other-token",
			operation:      "update",
			responseAuth:   `{"type":"other-token"}`,
			configuredAuth: map[string]interface{}{"type": "other-token", "token": "configured-token"},
			wantCredential: "configured-token",
		},
		{
			authType:       "other-token",
			operation:      "read",
			responseAuth:   `{"type":"other-token"}`,
			configuredAuth: map[string]interface{}{"type": "other-token", "token": "configured-token"},
			wantCredential: "configured-token",
		},
		{
			authType:       "pan-key-gen",
			operation:      "create",
			responseAuth:   `{"type":"pan-key-gen","username":"terraform","keyTtl":30}`,
			configuredAuth: map[string]interface{}{"type": "pan-key-gen", "username": "terraform", "password": "configured-password", "key_ttl": 30},
			wantCredential: "configured-password",
		},
		{
			authType:       "pan-key-gen",
			operation:      "update",
			responseAuth:   `{"type":"pan-key-gen","username":"terraform","keyTtl":30}`,
			configuredAuth: map[string]interface{}{"type": "pan-key-gen", "username": "terraform", "password": "configured-password", "key_ttl": 30},
			wantCredential: "configured-password",
		},
		{
			authType:       "pan-key-gen",
			operation:      "read",
			responseAuth:   `{"type":"pan-key-gen","username":"terraform","keyTtl":30}`,
			configuredAuth: map[string]interface{}{"type": "pan-key-gen", "username": "terraform", "password": "configured-password", "key_ttl": 30},
			wantCredential: "configured-password",
		},
	}

	for _, test := range tests {
		t.Run(test.authType+"/"+test.operation, func(t *testing.T) {
			path := "/connectors/panorama/connector-id"
			if test.operation == "create" {
				path = "/connectors/panorama"
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if got := r.URL.Query().Get("aid"); got != "1234" {
					t.Errorf("aid = %q, want 1234", got)
				}
				if test.operation == "create" && r.Method == http.MethodPost {
					assertPanoramaAuthRequest(t, r, test.authType)
				} else if test.operation == "update" && r.Method == http.MethodPut {
					assertPanoramaAuthRequest(t, r, test.authType)
				} else if r.Method != http.MethodGet || r.URL.Path != "/connectors/panorama/connector-id" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
				}
				if r.URL.Path != path && r.URL.Path != "/connectors/panorama/connector-id" {
					t.Errorf("request path = %q", r.URL.Path)
				}

				w.Header().Set("Content-Type", "application/json")
				if test.operation == "create" && r.Method == http.MethodPost {
					w.WriteHeader(http.StatusCreated)
				}
				_, _ = fmt.Fprintf(w, `{"id":"connector-id","type":"panorama","name":"Panorama test","target":"https://panorama.example.com","authentication":%s}`, test.responseAuth)
			}))
			defer server.Close()

			data := schema.TestResourceDataRaw(t, schemas.PanoramaConnectorSchema, map[string]interface{}{
				"name":           "Panorama test",
				"target":         "https://panorama.example.com",
				"authentication": []interface{}{test.configuredAuth},
			})
			if test.operation != "create" {
				data.SetId("connector-id")
			}
			apiClient := panoramaConnectorTestClient(server)

			var err error
			switch test.operation {
			case "create":
				err = resourcePanoramaConnectorCreate(data, apiClient)
			case "update":
				err = resourcePanoramaConnectorUpdate(data, apiClient)
			case "read":
				err = resourcePanoramaConnectorRead(data, apiClient)
			}
			if err != nil {
				t.Fatalf("%s failed: %v", test.operation, err)
			}

			authState := data.Get("authentication").([]interface{})[0].(map[string]interface{})
			field := "token"
			if test.authType == "pan-key-gen" {
				field = "password"
			}
			if got := authState[field]; got != test.wantCredential {
				t.Fatalf("preserved %s = %#v, want %q", field, got, test.wantCredential)
			}
		})
	}
}

func TestValidatePanoramaConnectorAuthenticationValuesKeyTTL(t *testing.T) {
	for _, test := range []struct {
		keyTTL  int
		wantErr bool
	}{
		{keyTTL: 29, wantErr: true},
		{keyTTL: 30, wantErr: false},
	} {
		t.Run(fmt.Sprintf("key_ttl_%d", test.keyTTL), func(t *testing.T) {
			config := terraform.NewResourceConfigRaw(map[string]interface{}{
				"name":   "Panorama test",
				"target": "https://panorama.example.com",
				"authentication": []interface{}{map[string]interface{}{
					"type":     "pan-key-gen",
					"username": "terraform",
					"password": "configured-password",
					"key_ttl":  test.keyTTL,
				}},
			})
			_, err := resourcePanoramaConnector().Diff(context.Background(), nil, config, nil)
			if (err != nil) != test.wantErr {
				t.Fatalf("validation error = %v, wantErr %v", err, test.wantErr)
			}
		})
	}
}

func TestValidatePanoramaConnectorAuthenticationDiffDefersUnknownValues(t *testing.T) {
	const unknownTerraformValue = "74D93920-ED26-11E3-AC10-0800200C9A66"
	tests := []struct {
		name string
		auth map[string]interface{}
	}{
		{
			name: "unknown token",
			auth: map[string]interface{}{"type": "other-token", "token": unknownTerraformValue},
		},
		{
			name: "unknown password",
			auth: map[string]interface{}{"type": "pan-key-gen", "username": "terraform", "password": unknownTerraformValue, "key_ttl": 30},
		},
		{
			name: "unknown authentication type",
			auth: map[string]interface{}{"type": unknownTerraformValue, "token": "configured-token"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			config := terraform.NewResourceConfigRaw(map[string]interface{}{
				"name":           "Panorama test",
				"target":         "https://panorama.example.com",
				"authentication": []interface{}{test.auth},
			})
			if _, err := resourcePanoramaConnector().Diff(context.Background(), nil, config, nil); err != nil {
				t.Fatalf("plan validation should defer unknown values, got %v", err)
			}
		})
	}
}

func TestPanoramaConnectorRejectsInvalidRuntimeTTLBeforeRequest(t *testing.T) {
	requestReceived := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requestReceived <- struct{}{}
	}))
	defer server.Close()

	data := schema.TestResourceDataRaw(t, schemas.PanoramaConnectorSchema, map[string]interface{}{
		"name":   "Panorama test",
		"target": "https://panorama.example.com",
		"authentication": []interface{}{map[string]interface{}{
			"type":     "pan-key-gen",
			"username": "terraform",
			"password": "configured-password",
			"key_ttl":  29,
		}},
	})
	err := resourcePanoramaConnectorCreate(data, panoramaConnectorTestClient(server))
	if err == nil {
		t.Fatal("expected runtime validation to reject key_ttl 29")
	}
	select {
	case <-requestReceived:
		t.Fatal("invalid authentication was sent to the API")
	default:
	}
}

func assertPanoramaAuthRequest(t *testing.T, r *http.Request, authType string) {
	t.Helper()
	var body struct {
		Authentication map[string]interface{} `json:"authentication"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		t.Errorf("decode request body: %v", err)
		return
	}
	if body.Authentication["type"] != authType {
		t.Errorf("authentication type = %#v, want %q", body.Authentication["type"], authType)
	}
	field, expected := "token", "configured-token"
	if authType == "pan-key-gen" {
		field, expected = "password", "configured-password"
	}
	if body.Authentication[field] != expected {
		t.Errorf("authentication %s = %#v, want %q", field, body.Authentication[field], expected)
	}
}

func panoramaConnectorTestClient(server *httptest.Server) *client.APIClient {
	config := client.NewConfiguration().WithServerUrl(server.URL).WithAuthToken("test-token")
	config.HTTPClient = &http.Client{
		Transport: panoramaConnectorAuthResponseTransport{base: server.Client().Transport},
	}
	config.Context = context.WithValue(context.Background(), accountGroupIdKey, "1234")
	return client.NewAPIClient(config)
}
