package thousandeyes

import (
	"fmt"
	"log"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/thousandeyes/terraform-provider-thousandeyes/thousandeyes/schemas"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/client"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/connectors"
)

const conjurConnectorType = connectors.ConnectorType("conjur")

func resourceConjurConnector() *schema.Resource {
	return &schema.Resource{
		Schema:      schemas.ConjurConnectorSchema,
		Create:      resourceConjurConnectorCreate,
		Read:        resourceConjurConnectorRead,
		Update:      resourceConjurConnectorUpdate,
		Delete:      resourceConjurConnectorDelete,
		Description: "Manages a CyberArk Conjur connector.",
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},
	}
}

func resourceConjurConnectorCreate(d *schema.ResourceData, m interface{}) error {
	apiClient := m.(*client.APIClient)
	api := (*connectors.CyberArkConjurConnectorsAPIService)(&apiClient.Common)
	log.Printf("[INFO] Creating ThousandEyes CyberArk Conjur Connector")

	req := api.CreateConjurConnector().ConjurConnector(*buildConjurConnectorRequest(d))
	req = SetAidFromContext(apiClient.GetConfig().Context, req)
	resp, _, err := req.Execute()
	if err != nil {
		return err
	}
	if resp == nil || resp.Id == nil || *resp.Id == "" {
		return fmt.Errorf("create Conjur connector response missing id")
	}
	d.SetId(*resp.Id)
	return resourceConjurConnectorRead(d, m)
}

func resourceConjurConnectorRead(d *schema.ResourceData, m interface{}) error {
	apiClient := m.(*client.APIClient)
	api := (*connectors.CyberArkConjurConnectorsAPIService)(&apiClient.Common)
	log.Printf("[INFO] Reading ThousandEyes CyberArk Conjur Connector %s", d.Id())

	req := api.GetConjurConnector(d.Id())
	req = SetAidFromContext(apiClient.GetConfig().Context, req)
	resp, httpResp, err := req.Execute()
	if err != nil {
		if httpResp != nil && httpResp.StatusCode == 404 {
			log.Printf("[INFO] Conjur Connector %s not found, removing from state", d.Id())
			d.SetId("")
			return nil
		}
		return err
	}
	return setConjurConnectorResourceData(d, resp)
}

func resourceConjurConnectorUpdate(d *schema.ResourceData, m interface{}) error {
	apiClient := m.(*client.APIClient)
	api := (*connectors.CyberArkConjurConnectorsAPIService)(&apiClient.Common)
	log.Printf("[INFO] Updating ThousandEyes CyberArk Conjur Connector %s", d.Id())

	req := api.UpdateConjurConnector(d.Id()).ConjurConnector(*buildConjurConnectorRequest(d))
	req = SetAidFromContext(apiClient.GetConfig().Context, req)
	if _, _, err := req.Execute(); err != nil {
		return err
	}
	return resourceConjurConnectorRead(d, m)
}

func resourceConjurConnectorDelete(d *schema.ResourceData, m interface{}) error {
	apiClient := m.(*client.APIClient)
	api := (*connectors.CyberArkConjurConnectorsAPIService)(&apiClient.Common)
	log.Printf("[INFO] Deleting ThousandEyes CyberArk Conjur Connector %s", d.Id())

	req := api.DeleteConjurConnector(d.Id()).ConfirmDisabledObjects(d.Get("confirm_disabled_objects").(bool))
	req = SetAidFromContext(apiClient.GetConfig().Context, req)
	if _, err := req.Execute(); err != nil {
		return err
	}
	d.SetId("")
	return nil
}

func buildConjurConnectorRequest(d *schema.ResourceData) *connectors.ConjurConnector {
	authList := d.Get("authentication").([]interface{})
	authMap := authList[0].(map[string]interface{})
	authType := authMap["type"].(string)

	return &connectors.ConjurConnector{
		Type:    conjurConnectorType,
		Name:    d.Get("name").(string),
		Target:  d.Get("target").(string),
		Account: d.Get("account").(string),
		Authentication: *connectors.NewConjurHostAuthentication(
			authMap["host_id"].(string),
			authMap["api_key"].(string),
			connectors.AuthenticationType(authType),
		),
	}
}

func setConjurConnectorResourceData(d *schema.ResourceData, connector *connectors.ConjurConnector) error {
	if connector == nil {
		return fmt.Errorf("Conjur connector response is nil")
	}
	priorList, _ := d.Get("authentication").([]interface{})
	prior := map[string]interface{}{}
	if len(priorList) > 0 {
		prior, _ = priorList[0].(map[string]interface{})
	}

	if err := d.Set("name", connector.Name); err != nil {
		return err
	}
	if err := d.Set("target", connector.Target); err != nil {
		return err
	}
	if err := d.Set("account", connector.Account); err != nil {
		return err
	}
	// SDK v4.1.1 decodes "conjur" as "unknown" because its generated enum is outdated.
	if err := d.Set("type", string(conjurConnectorType)); err != nil {
		return err
	}
	if connector.LastModifiedDate != nil {
		if err := d.Set("last_modified_date", time.UnixMilli(*connector.LastModifiedDate).UTC().Format(time.RFC3339)); err != nil {
			return err
		}
	} else if err := d.Set("last_modified_date", nil); err != nil {
		return err
	}

	hostID := connector.Authentication.HostId
	if shouldFallbackAuthField(hostID) {
		if value, ok := prior["host_id"].(string); ok && value != "" {
			hostID = value
		}
	}
	apiKey := connector.Authentication.ApiKey
	if shouldFallbackAuthField(apiKey) {
		if value, ok := prior["api_key"].(string); ok && value != "" {
			apiKey = value
		}
	}
	authMap := map[string]interface{}{
		"host_id": hostID,
		"api_key": apiKey,
		"type":    string(connector.Authentication.Type),
	}
	return d.Set("authentication", []interface{}{authMap})
}
