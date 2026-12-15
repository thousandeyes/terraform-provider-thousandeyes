package thousandeyes

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/thousandeyes/terraform-provider-thousandeyes/thousandeyes/schemas"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/connectors"
)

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
