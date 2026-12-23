package thousandeyes

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/thousandeyes/terraform-provider-thousandeyes/thousandeyes/schemas"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/connectors"
)

func TestPanoramaConnectorRequestAndResponseMapping(t *testing.T) {
	d := schema.TestResourceDataRaw(t, schemas.PanoramaConnectorSchema, map[string]interface{}{
		"name":   "Panorama test",
		"target": "https://panorama.example.com",
		"authentication": []interface{}{map[string]interface{}{
			"type":  "other-token",
			"token": "configured-token",
		}},
	})

	request, err := json.Marshal(buildPanoramaConnectorRequest(d))
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	var got map[string]interface{}
	if err := json.Unmarshal(request, &got); err != nil {
		t.Fatalf("unmarshal request: %v", err)
	}
	if got["type"] != "panorama" || got["name"] != "Panorama test" || got["target"] != "https://panorama.example.com" {
		t.Fatalf("unexpected Panorama request: %#v", got)
	}
	auth, ok := got["authentication"].(map[string]interface{})
	if !ok || auth["type"] != "other-token" || auth["token"] != "configured-token" {
		t.Fatalf("unexpected Panorama authentication request: %#v", got["authentication"])
	}

	response := &connectors.PanoramaConnector{
		Type:   "panorama",
		Name:   "Panorama test",
		Target: "https://panorama.example.com",
		Authentication: connectors.PanoramaTokenAuthenticationAsPanoramaConnectorAuth(
			&connectors.PanoramaTokenAuthentication{Type: "other-token", Token: "*****"},
		),
	}
	if err := setPanoramaConnectorResourceData(d, response); err != nil {
		t.Fatalf("set response data: %v", err)
	}
	authState := d.Get("authentication").([]interface{})[0].(map[string]interface{})
	if authState["token"] != "configured-token" {
		t.Fatalf("masked token was not preserved: %#v", authState)
	}

	keyGenData := schema.TestResourceDataRaw(t, schemas.PanoramaConnectorSchema, map[string]interface{}{
		"name":   "Panorama key generation test",
		"target": "https://panorama.example.com",
		"authentication": []interface{}{map[string]interface{}{
			"type":     "pan-key-gen",
			"username": "terraform",
			"password": "configured-password",
			"key_ttl":  30,
		}},
	})
	keyGenRequest := buildPanoramaConnectorRequest(keyGenData)
	keyGenAuth := keyGenRequest.Authentication.PanoramaKeyGenAuthentication
	if keyGenAuth == nil || keyGenAuth.Username != "terraform" || keyGenAuth.Password != "configured-password" || keyGenAuth.KeyTtl != 30 {
		t.Fatalf("unexpected Panorama key generation request: %#v", keyGenRequest.Authentication)
	}
}

func TestConjurConnectorRequestAndResponseMapping(t *testing.T) {
	d := schema.TestResourceDataRaw(t, schemas.ConjurConnectorSchema, map[string]interface{}{
		"name":    "Conjur test",
		"target":  "https://conjur.example.com",
		"account": "team",
		"authentication": []interface{}{map[string]interface{}{
			"host_id": "host/terraform",
			"api_key": "configured-key",
		}},
	})

	request, err := json.Marshal(buildConjurConnectorRequest(d))
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	var got map[string]interface{}
	if err := json.Unmarshal(request, &got); err != nil {
		t.Fatalf("unmarshal request: %v", err)
	}
	if got["type"] != "conjur" || got["account"] != "team" || got["name"] != "Conjur test" {
		t.Fatalf("unexpected Conjur request: %#v", got)
	}
	auth, ok := got["authentication"].(map[string]interface{})
	if !ok || auth["hostId"] != "host/terraform" || auth["apiKey"] != "configured-key" || auth["type"] != "conjur-host" {
		t.Fatalf("unexpected Conjur authentication request: %#v", got["authentication"])
	}

	var response connectors.ConjurConnector
	if err := json.Unmarshal(request, &response); err != nil {
		t.Fatalf("unmarshal Conjur response: %v", err)
	}
	if response.Type != connectors.CONNECTORTYPE_CONJUR {
		t.Fatalf("decoded connector type = %q, want %q", response.Type, connectors.CONNECTORTYPE_CONJUR)
	}
	response.Authentication.HostId = "*****"
	response.Authentication.ApiKey = "*****"
	if err := setConjurConnectorResourceData(d, &response); err != nil {
		t.Fatalf("set response data: %v", err)
	}
	if gotType := d.Get("type"); gotType != "conjur" {
		t.Fatalf("connector type = %q, want %q", gotType, "conjur")
	}
	authState := d.Get("authentication").([]interface{})[0].(map[string]interface{})
	if authState["host_id"] != "host/terraform" {
		t.Fatalf("masked host ID was not preserved: %#v", authState)
	}
	if authState["api_key"] != "configured-key" {
		t.Fatalf("masked API key was not preserved: %#v", authState)
	}
}

func TestCredentialVaultOperationRequestAndResponseMapping(t *testing.T) {
	d := schema.TestResourceDataRaw(t, schemas.CredentialVaultOperationSchema, map[string]interface{}{
		"name": "Credential test",
		"secrets": []interface{}{map[string]interface{}{
			"name":       "username",
			"secret_key": "team/app/username",
		}},
	})

	request, err := json.Marshal(buildCredentialVaultOperationRequest(d))
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	var got map[string]interface{}
	if err := json.Unmarshal(request, &got); err != nil {
		t.Fatalf("unmarshal request: %v", err)
	}
	want := map[string]interface{}{
		"type": "credential-vault",
		"name": "Credential test",
		"secrets": []interface{}{map[string]interface{}{
			"name":      "username",
			"secretKey": "team/app/username",
		}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("request mapping = %#v, want %#v", got, want)
	}

	status := connectors.OperationStatus("connected")
	id := "secret-id"
	response := &connectors.CredentialVaultOperation{
		Name:   "Credential test",
		Status: &status,
		Secrets: []connectors.CredentialVaultSecret{{
			Id:        &id,
			Name:      "username",
			SecretKey: "team/app/username",
		}},
	}
	if err := setCredentialVaultOperationResourceData(d, response); err != nil {
		t.Fatalf("set response data: %v", err)
	}
	if d.Get("type").(string) != "credential-vault" || d.Get("status").(string) != "connected" {
		t.Fatalf("unexpected computed operation state: type=%q status=%q", d.Get("type"), d.Get("status"))
	}
	secrets := d.Get("secrets").([]interface{})
	if len(secrets) != 1 || secrets[0].(map[string]interface{})["id"] != "secret-id" {
		t.Fatalf("unexpected secret state: %#v", secrets)
	}
}

func TestBuildCredentialVaultSecretsMatchesIDsByMappingName(t *testing.T) {
	first := map[string]interface{}{"id": "id-first", "name": "first", "secret_key": "team/first"}
	second := map[string]interface{}{"id": "id-second", "name": "second", "secret_key": "team/second"}
	third := map[string]interface{}{"id": "id-third", "name": "third", "secret_key": "team/third"}

	tests := []struct {
		name    string
		prior   []interface{}
		planned []interface{}
		wantIDs []string
	}{
		{
			name:    "removing first mapping",
			prior:   []interface{}{first, second, third},
			planned: []interface{}{second, third},
			wantIDs: []string{"id-second", "id-third"},
		},
		{
			name:    "reordering mappings",
			prior:   []interface{}{first, second, third},
			planned: []interface{}{third, first, second},
			wantIDs: []string{"id-third", "id-first", "id-second"},
		},
		{
			name: "changing secret key",
			prior: []interface{}{map[string]interface{}{
				"id": "id-username", "name": "username", "secret_key": "team/app/old-username",
			}},
			planned: []interface{}{map[string]interface{}{
				"name": "username", "secret_key": "team/app/new-username",
			}},
			wantIDs: []string{"id-username"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := buildCredentialVaultSecrets(test.planned, test.prior)
			if len(got) != len(test.wantIDs) {
				t.Fatalf("built %d mappings, want %d", len(got), len(test.wantIDs))
			}
			for i, wantID := range test.wantIDs {
				if got[i].Id == nil || *got[i].Id != wantID {
					t.Errorf("mapping %d ID = %v, want %q", i, got[i].Id, wantID)
				}
			}
		})
	}
}
