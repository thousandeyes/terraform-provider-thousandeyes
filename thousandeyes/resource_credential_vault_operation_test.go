package thousandeyes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/thousandeyes/terraform-provider-thousandeyes/thousandeyes/schemas"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/connectors"
)

func TestCredentialVaultOperationConfirmationOnlyUpdateAfterImport(t *testing.T) {
	const operationID = "operation-id"
	const mappingID = "mapping-id"
	const response = `{"id":"operation-id","name":"Credential test","type":"credential-vault","secrets":[{"id":"mapping-id","name":"username","secretKey":"team/username"}]}`

	var deletes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/operations/credential-vault/"+operationID {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		switch r.Method {
		case http.MethodDelete:
			deletes.Add(1)
			if got := r.URL.Query().Get("confirmDisabledObjects"); got != "true" {
				t.Errorf("delete confirmation = %q, want true", got)
			}
			w.WriteHeader(http.StatusNoContent)
			return
		case http.MethodGet:
		default:
			t.Errorf("unexpected %s request when only changing deletion confirmation", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(response))
	}))
	defer server.Close()

	ctx := context.Background()
	resource := resourceCredentialVaultOperation()
	apiClient := assignmentTestClient(server)
	data := resource.Data(&terraform.InstanceState{ID: operationID})
	imported, err := resource.Importer.StateContext(ctx, data, apiClient)
	if err != nil {
		t.Fatalf("import operation: %v", err)
	}
	prior, diagnostics := resource.RefreshWithoutUpgrade(ctx, imported[0].State(), apiClient)
	if diagnostics.HasError() {
		t.Fatalf("refresh imported operation: %v", diagnostics)
	}

	config := terraform.NewResourceConfigRaw(map[string]interface{}{
		"name":                     "Credential test",
		"secrets":                  []interface{}{credentialVaultTestSecret("username", "team/username")},
		"confirm_disabled_objects": true,
	})
	diff, err := resource.Diff(ctx, prior, config, apiClient)
	if err != nil {
		t.Fatalf("plan confirmation update: %v", err)
	}
	if diff == nil || len(diff.Attributes) != 1 || diff.Attributes["confirm_disabled_objects"] == nil {
		t.Fatalf("expected a confirmation-only diff, got %#v", diff)
	}
	updated, diagnostics := resource.Apply(ctx, prior, diff, apiClient)
	if diagnostics.HasError() {
		t.Fatalf("apply confirmation update: %v", diagnostics)
	}
	if got := updated.Attributes["confirm_disabled_objects"]; got != "true" {
		t.Errorf("confirmation in state = %q, want true", got)
	}
	if got := updated.Attributes["secrets.0.id"]; got != mappingID {
		t.Errorf("mapping ID = %q, want %q", got, mappingID)
	}

	refreshed, diagnostics := resource.RefreshWithoutUpgrade(ctx, updated, apiClient)
	if diagnostics.HasError() {
		t.Fatalf("refresh updated operation: %v", diagnostics)
	}
	diff, err = resource.Diff(ctx, refreshed, config, apiClient)
	if err != nil {
		t.Fatalf("plan after refresh: %v", err)
	}
	if diff != nil && len(diff.Attributes) != 0 {
		t.Errorf("expected an empty plan after refresh, got %#v", diff.Attributes)
	}
	deleted, diagnostics := resource.Apply(ctx, refreshed, &terraform.InstanceDiff{Destroy: true}, apiClient)
	if diagnostics.HasError() {
		t.Fatalf("apply operation deletion: %v", diagnostics)
	}
	if deleted != nil || deletes.Load() != 1 {
		t.Errorf("expected one deletion and cleared state, got %d DELETE requests and state %#v", deletes.Load(), deleted)
	}
}

type credentialVaultMappingPlanCase struct {
	name     string
	prior    []interface{}
	planned  []interface{}
	priorIDs []string
}

func TestCredentialVaultOperationRefreshHasEmptyPlanAfterMappingChanges(t *testing.T) {
	tests := []credentialVaultMappingPlanCase{
		{
			name:     "remove first mapping",
			prior:    []interface{}{credentialVaultTestSecret("first", "team/first"), credentialVaultTestSecret("second", "team/second")},
			planned:  []interface{}{credentialVaultTestSecret("second", "team/second")},
			priorIDs: []string{"id-first", "id-second"},
		},
		{
			name:     "reorder mappings",
			prior:    []interface{}{credentialVaultTestSecret("first", "team/first"), credentialVaultTestSecret("second", "team/second")},
			planned:  []interface{}{credentialVaultTestSecret("second", "team/second"), credentialVaultTestSecret("first", "team/first")},
			priorIDs: []string{"id-first", "id-second"},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			previous := schema.TestResourceDataRaw(t, schemas.CredentialVaultOperationSchema, map[string]interface{}{
				"name":    "Credential test",
				"secrets": test.prior,
			})
			previous.SetId("operation-id")
			status := connectors.OperationStatus("connected")
			priorResponse := &connectors.CredentialVaultOperation{
				Name:    "Credential test",
				Status:  &status,
				Secrets: credentialVaultTestResponseSecrets(test.prior, test.priorIDs),
			}
			if err := setCredentialVaultOperationResourceData(previous, priorResponse); err != nil {
				t.Fatalf("set prior response state: %v", err)
			}
			priorState := previous.State()

			resource := resourceCredentialVaultOperation()
			config := terraform.NewResourceConfigRaw(map[string]interface{}{
				"name":    "Credential test",
				"secrets": test.planned,
			})
			plannedDiff, err := resource.Diff(context.Background(), priorState, config, nil)
			if err != nil {
				t.Fatalf("compute changed mapping plan: %v", err)
			}

			plannedState := priorState.MergeDiff(plannedDiff)
			refreshed := resource.Data(plannedState)
			refreshed.SetId("operation-id")
			requestSecrets := buildCredentialVaultSecrets(test.planned, credentialVaultTestStateSecrets(test.prior, test.priorIDs))
			updatedResponse := &connectors.CredentialVaultOperation{
				Name:    "Credential test",
				Status:  &status,
				Secrets: requestSecrets,
			}
			if err := setCredentialVaultOperationResourceData(refreshed, updatedResponse); err != nil {
				t.Fatalf("set refreshed response state: %v", err)
			}

			refreshedDiff, err := resource.Diff(context.Background(), refreshed.State(), config, nil)
			if err != nil {
				t.Fatalf("compute post-refresh plan: %v", err)
			}
			if refreshedDiff != nil && len(refreshedDiff.Attributes) != 0 {
				t.Fatalf("post-refresh plan has changes: %#v", refreshedDiff.Attributes)
			}
		})
	}
}

func credentialVaultTestSecret(name, secretKey string) map[string]interface{} {
	return map[string]interface{}{"name": name, "secret_key": secretKey}
}

func credentialVaultTestStateSecrets(mappings []interface{}, ids []string) []interface{} {
	withIDs := make([]interface{}, len(mappings))
	for i, raw := range mappings {
		prior := raw.(map[string]interface{})
		withIDs[i] = map[string]interface{}{
			"id":         ids[i],
			"name":       prior["name"],
			"secret_key": prior["secret_key"],
		}
	}
	return withIDs
}

func credentialVaultTestResponseSecrets(secrets []interface{}, ids []string) []connectors.CredentialVaultSecret {
	response := make([]connectors.CredentialVaultSecret, len(secrets))
	for i, raw := range secrets {
		secret := raw.(map[string]interface{})
		id := ids[i]
		response[i] = connectors.CredentialVaultSecret{
			Id:        &id,
			Name:      secret["name"].(string),
			SecretKey: secret["secret_key"].(string),
		}
	}
	return response
}
