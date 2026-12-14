package thousandeyes

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/thousandeyes/terraform-provider-thousandeyes/thousandeyes/schemas"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/connectors"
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
			"key_ttl":  10,
		}},
	})
	keyGenRequest := buildPanoramaConnectorRequest(keyGenData)
	keyGenAuth := keyGenRequest.Authentication.PanoramaKeyGenAuthentication
	if keyGenAuth == nil || keyGenAuth.Username != "terraform" || keyGenAuth.Password != "configured-password" || keyGenAuth.KeyTtl != 10 {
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
			"type":    "basic",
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
	if got["type"] != "generic" || got["account"] != "team" || got["name"] != "Conjur test" {
		t.Fatalf("unexpected Conjur request: %#v", got)
	}
	auth, ok := got["authentication"].(map[string]interface{})
	if !ok || auth["hostId"] != "host/terraform" || auth["apiKey"] != "configured-key" || auth["type"] != "basic" {
		t.Fatalf("unexpected Conjur authentication request: %#v", got["authentication"])
	}

	response := &connectors.ConjurConnector{
		Type:    connectors.CONNECTORTYPE_GENERIC,
		Name:    "Conjur test",
		Target:  "https://conjur.example.com",
		Account: "team",
		Authentication: connectors.ConjurHostAuthentication{
			HostId: "host/terraform",
			ApiKey: "*****",
			Type:   connectors.AuthenticationType("basic"),
		},
	}
	if err := setConjurConnectorResourceData(d, response); err != nil {
		t.Fatalf("set response data: %v", err)
	}
	authState := d.Get("authentication").([]interface{})[0].(map[string]interface{})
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
	updateRequest, err := json.Marshal(buildCredentialVaultOperationRequest(d))
	if err != nil {
		t.Fatalf("marshal update request: %v", err)
	}
	var updateBody map[string]interface{}
	if err := json.Unmarshal(updateRequest, &updateBody); err != nil {
		t.Fatalf("unmarshal update request: %v", err)
	}
	updateSecrets := updateBody["secrets"].([]interface{})
	if updateSecrets[0].(map[string]interface{})["id"] != "secret-id" {
		t.Fatalf("update request omitted the computed secret ID: %#v", updateSecrets)
	}
}
