package thousandeyes

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/require"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/client"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/connectors"
)

func TestCredentialVaultOperationRefreshHasEmptyPlanAfterUpdate(t *testing.T) {
	operationID := "operation-id"
	firstID, secondID := "id-first", "id-second"
	first := credentialVaultTestSecret("first", "team/first")
	second := credentialVaultTestSecret("second", "team/second")
	tests := []struct {
		name     string
		secrets  []interface{}
		wantIDs  []string
		wantPUTs int
		confirm  bool
	}{
		{
			name:     "remove first mapping",
			secrets:  []interface{}{second},
			wantIDs:  []string{secondID},
			wantPUTs: 1,
		},
		{
			name:     "reorder mappings",
			secrets:  []interface{}{second, first},
			wantIDs:  []string{secondID, firstID},
			wantPUTs: 1,
		},
		{
			name:    "enable deletion confirmation",
			secrets: []interface{}{first, second},
			wantIDs: []string{firstID, secondID},
			confirm: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			ctx := context.Background()
			status := connectors.OperationStatus("connected")
			operation := connectors.CredentialVaultOperation{
				Id: &operationID, Name: "Credential test", Status: &status,
				Secrets: []connectors.CredentialVaultSecret{
					{Id: &firstID, Name: "first", SecretKey: "team/first"},
					{Id: &secondID, Name: "second", SecretKey: "team/second"},
				},
			}

			puts, deletes := 0, 0
			apiClient := client.NewAPIClient(&client.Configuration{
				ServerURL: "https://api.thousandeyes.com/v7",
				Context:   ctx,
				HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					if r.URL.Path != "/v7/operations/credential-vault/"+operationID {
						t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
						return jsonResponse(http.StatusBadRequest, "{}"), nil
					}
					switch r.Method {
					case http.MethodGet:
					case http.MethodPut:
						puts++
						var request connectors.CredentialVaultOperation
						if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
							t.Errorf("decode operation update: %v", err)
							return jsonResponse(http.StatusBadRequest, "{}"), nil
						}
						operation.Secrets = request.Secrets
					case http.MethodDelete:
						deletes++
						if got := r.URL.Query().Get("confirmDisabledObjects"); got != "true" {
							t.Errorf("delete confirmation = %q, want true", got)
						}
						return jsonResponse(http.StatusNoContent, ""), nil
					default:
						t.Errorf("unexpected request method %s", r.Method)
						return jsonResponse(http.StatusBadRequest, "{}"), nil
					}
					body, err := json.Marshal(operation)
					if err != nil {
						return nil, err
					}
					return jsonResponse(http.StatusOK, string(body)), nil
				})},
			})

			resource := resourceCredentialVaultOperation()
			data := resource.Data(&terraform.InstanceState{ID: operationID})
			imported, err := resource.Importer.StateContext(ctx, data, apiClient)
			require.NoError(t, err)
			require.Len(t, imported, 1)
			prior, diagnostics := resource.RefreshWithoutUpgrade(ctx, imported[0].State(), apiClient)
			require.False(t, diagnostics.HasError(), "refresh import: %v", diagnostics)

			config := terraform.NewResourceConfigRaw(map[string]interface{}{
				"name":                     "Credential test",
				"secrets":                  test.secrets,
				"confirm_disabled_objects": test.confirm,
			})
			diff, err := resource.Diff(ctx, prior, config, apiClient)
			require.NoError(t, err)
			require.False(t, diff.Empty(), "expected an update plan")
			if test.confirm {
				require.Len(t, diff.Attributes, 1)
				require.Contains(t, diff.Attributes, "confirm_disabled_objects")
			}
			updated, diagnostics := resource.Apply(ctx, prior, diff, apiClient)
			require.False(t, diagnostics.HasError(), "apply update: %v", diagnostics)
			require.Equal(t, test.wantPUTs, puts, "Credential Vault PUT count")
			refreshed, diagnostics := resource.RefreshWithoutUpgrade(ctx, updated, apiClient)
			require.False(t, diagnostics.HasError(), "refresh update: %v", diagnostics)
			for i, id := range test.wantIDs {
				require.Equal(t, id, refreshed.Attributes[fmt.Sprintf("secrets.%d.id", i)])
			}
			diff, err = resource.Diff(ctx, refreshed, config, apiClient)
			require.NoError(t, err)
			require.True(t, diff.Empty(), "expected an empty plan after refresh: %#v", diff)

			if test.confirm {
				require.Equal(t, "true", refreshed.Attributes["confirm_disabled_objects"])
				deleted, diagnostics := resource.Apply(ctx, refreshed, &terraform.InstanceDiff{Destroy: true}, apiClient)
				require.False(t, diagnostics.HasError(), "apply deletion: %v", diagnostics)
				require.Nil(t, deleted)
				require.Equal(t, 1, deletes)
			}
		})
	}
}

func credentialVaultTestSecret(name, secretKey string) map[string]interface{} {
	return map[string]interface{}{"name": name, "secret_key": secretKey}
}
