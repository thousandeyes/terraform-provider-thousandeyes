package thousandeyes

import (
	"fmt"
	"log"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/thousandeyes/terraform-provider-thousandeyes/thousandeyes/schemas"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/client"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/connectors"
)

func resourceCredentialVaultOperation() *schema.Resource {
	return &schema.Resource{
		Schema:      schemas.CredentialVaultOperationSchema,
		Create:      resourceCredentialVaultOperationCreate,
		Read:        resourceCredentialVaultOperationRead,
		Update:      resourceCredentialVaultOperationUpdate,
		Delete:      resourceCredentialVaultOperationDelete,
		Description: "Manages a Credential Vault operation and its Conjur secret mappings.",
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},
	}
}

func resourceCredentialVaultOperationCreate(d *schema.ResourceData, m interface{}) error {
	apiClient := m.(*client.APIClient)
	api := (*connectors.CredentialVaultOperationsAPIService)(&apiClient.Common)
	log.Printf("[INFO] Creating ThousandEyes Credential Vault Operation")

	req := api.CreateCredentialVaultOperation().CredentialVaultOperation(*buildCredentialVaultOperationRequest(d))
	req = SetAidFromContext(apiClient.GetConfig().Context, req)
	resp, _, err := req.Execute()
	if err != nil {
		return err
	}
	if resp == nil || resp.Id == nil || *resp.Id == "" {
		return fmt.Errorf("create Credential Vault operation response missing id")
	}
	d.SetId(*resp.Id)
	return resourceCredentialVaultOperationRead(d, m)
}

func resourceCredentialVaultOperationRead(d *schema.ResourceData, m interface{}) error {
	apiClient := m.(*client.APIClient)
	api := (*connectors.CredentialVaultOperationsAPIService)(&apiClient.Common)
	log.Printf("[INFO] Reading ThousandEyes Credential Vault Operation %s", d.Id())

	req := api.GetCredentialVaultOperation(d.Id())
	req = SetAidFromContext(apiClient.GetConfig().Context, req)
	resp, httpResp, err := req.Execute()
	if err != nil {
		if httpResp != nil && httpResp.StatusCode == 404 {
			log.Printf("[INFO] Credential Vault Operation %s not found, removing from state", d.Id())
			d.SetId("")
			return nil
		}
		return err
	}
	return setCredentialVaultOperationResourceData(d, resp)
}

func resourceCredentialVaultOperationUpdate(d *schema.ResourceData, m interface{}) error {
	apiClient := m.(*client.APIClient)
	api := (*connectors.CredentialVaultOperationsAPIService)(&apiClient.Common)
	log.Printf("[INFO] Updating ThousandEyes Credential Vault Operation %s", d.Id())

	req := api.UpdateCredentialVaultOperation(d.Id()).CredentialVaultOperation(*buildCredentialVaultOperationRequest(d))
	req = SetAidFromContext(apiClient.GetConfig().Context, req)
	if _, _, err := req.Execute(); err != nil {
		return err
	}
	return resourceCredentialVaultOperationRead(d, m)
}

func resourceCredentialVaultOperationDelete(d *schema.ResourceData, m interface{}) error {
	apiClient := m.(*client.APIClient)
	api := (*connectors.CredentialVaultOperationsAPIService)(&apiClient.Common)
	log.Printf("[INFO] Deleting ThousandEyes Credential Vault Operation %s", d.Id())

	req := api.DeleteCredentialVaultOperation(d.Id()).ConfirmDisabledObjects(d.Get("confirm_disabled_objects").(bool))
	req = SetAidFromContext(apiClient.GetConfig().Context, req)
	if _, err := req.Execute(); err != nil {
		return err
	}
	d.SetId("")
	return nil
}

func buildCredentialVaultOperationRequest(d *schema.ResourceData) *connectors.CredentialVaultOperation {
	rawSecrets := d.Get("secrets").([]interface{})
	priorSecrets, _ := d.GetChange("secrets")
	priorSecretList, _ := priorSecrets.([]interface{})
	secrets := buildCredentialVaultSecrets(rawSecrets, priorSecretList)
	operationType := connectors.OperationType("credential-vault")
	return &connectors.CredentialVaultOperation{
		Name:    d.Get("name").(string),
		Secrets: secrets,
		Type:    &operationType,
	}
}

type credentialVaultSecretIdentity struct {
	name      string
	secretKey string
}

func buildCredentialVaultSecrets(rawSecrets, priorSecrets []interface{}) []connectors.CredentialVaultSecret {
	idsByIdentity := make(map[credentialVaultSecretIdentity][]string, len(priorSecrets))
	for _, rawSecret := range priorSecrets {
		secret := rawSecret.(map[string]interface{})
		id, _ := secret["id"].(string)
		if id == "" {
			continue
		}
		identity := credentialVaultSecretIdentity{
			name:      secret["name"].(string),
			secretKey: secret["secret_key"].(string),
		}
		idsByIdentity[identity] = append(idsByIdentity[identity], id)
	}

	secrets := make([]connectors.CredentialVaultSecret, 0, len(rawSecrets))
	for _, rawSecret := range rawSecrets {
		secret := rawSecret.(map[string]interface{})
		expanded := connectors.CredentialVaultSecret{
			Name:      secret["name"].(string),
			SecretKey: secret["secret_key"].(string),
		}
		identity := credentialVaultSecretIdentity{
			name:      expanded.Name,
			secretKey: expanded.SecretKey,
		}
		if ids := idsByIdentity[identity]; len(ids) > 0 {
			id := ids[0]
			expanded.Id = &id
			idsByIdentity[identity] = ids[1:]
		}
		secrets = append(secrets, expanded)
	}
	return secrets
}

func setCredentialVaultOperationResourceData(d *schema.ResourceData, operation *connectors.CredentialVaultOperation) error {
	if operation == nil {
		return fmt.Errorf("Credential Vault operation response is nil")
	}
	if err := d.Set("name", operation.Name); err != nil {
		return err
	}
	if err := d.Set("type", "credential-vault"); err != nil {
		return err
	}
	if operation.Status != nil {
		if err := d.Set("status", string(*operation.Status)); err != nil {
			return err
		}
	} else if err := d.Set("status", nil); err != nil {
		return err
	}

	secrets := make([]interface{}, 0, len(operation.Secrets))
	for _, secret := range operation.Secrets {
		var id interface{}
		if secret.Id != nil {
			id = *secret.Id
		}
		secrets = append(secrets, map[string]interface{}{
			"id":         id,
			"name":       secret.Name,
			"secret_key": secret.SecretKey,
		})
	}
	return d.Set("secrets", secrets)
}
