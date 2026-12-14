package thousandeyes

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/thousandeyes/terraform-provider-thousandeyes/thousandeyes/schemas"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/client"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/connectors"
)

func resourcePanoramaConnector() *schema.Resource {
	return &schema.Resource{
		Schema:        schemas.PanoramaConnectorSchema,
		Create:        resourcePanoramaConnectorCreate,
		Read:          resourcePanoramaConnectorRead,
		Update:        resourcePanoramaConnectorUpdate,
		Delete:        resourcePanoramaConnectorDelete,
		CustomizeDiff: validatePanoramaConnectorAuthentication,
		Description:   "Manages a Palo Alto Networks Panorama connector.",
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},
	}
}

func resourcePanoramaConnectorCreate(d *schema.ResourceData, m interface{}) error {
	apiClient := m.(*client.APIClient)
	api := (*connectors.PanoramaConnectorsAPIService)(&apiClient.Common)
	log.Printf("[INFO] Creating ThousandEyes Panorama Connector")

	req := api.CreatePanoramaConnector().PanoramaConnector(*buildPanoramaConnectorRequest(d))
	req = SetAidFromContext(apiClient.GetConfig().Context, req)
	resp, _, err := req.Execute()
	if err != nil {
		return err
	}
	if resp == nil || resp.Id == nil || *resp.Id == "" {
		return fmt.Errorf("create Panorama connector response missing id")
	}
	d.SetId(*resp.Id)
	return resourcePanoramaConnectorRead(d, m)
}

func resourcePanoramaConnectorRead(d *schema.ResourceData, m interface{}) error {
	apiClient := m.(*client.APIClient)
	api := (*connectors.PanoramaConnectorsAPIService)(&apiClient.Common)
	log.Printf("[INFO] Reading ThousandEyes Panorama Connector %s", d.Id())

	req := api.GetPanoramaConnector(d.Id())
	req = SetAidFromContext(apiClient.GetConfig().Context, req)
	resp, httpResp, err := req.Execute()
	if err != nil {
		if httpResp != nil && httpResp.StatusCode == 404 {
			log.Printf("[INFO] Panorama Connector %s not found, removing from state", d.Id())
			d.SetId("")
			return nil
		}
		return err
	}
	return setPanoramaConnectorResourceData(d, resp)
}

func resourcePanoramaConnectorUpdate(d *schema.ResourceData, m interface{}) error {
	apiClient := m.(*client.APIClient)
	api := (*connectors.PanoramaConnectorsAPIService)(&apiClient.Common)
	log.Printf("[INFO] Updating ThousandEyes Panorama Connector %s", d.Id())

	req := api.UpdatePanoramaConnector(d.Id()).PanoramaConnector(*buildPanoramaConnectorRequest(d))
	req = SetAidFromContext(apiClient.GetConfig().Context, req)
	if _, _, err := req.Execute(); err != nil {
		return err
	}
	return resourcePanoramaConnectorRead(d, m)
}

func resourcePanoramaConnectorDelete(d *schema.ResourceData, m interface{}) error {
	apiClient := m.(*client.APIClient)
	api := (*connectors.PanoramaConnectorsAPIService)(&apiClient.Common)
	log.Printf("[INFO] Deleting ThousandEyes Panorama Connector %s", d.Id())

	req := api.DeletePanoramaConnector(d.Id())
	req = SetAidFromContext(apiClient.GetConfig().Context, req)
	if _, err := req.Execute(); err != nil {
		return err
	}
	d.SetId("")
	return nil
}

func buildPanoramaConnectorRequest(d *schema.ResourceData) *connectors.PanoramaConnector {
	authList := d.Get("authentication").([]interface{})
	authMap := authList[0].(map[string]interface{})
	authType := authMap["type"].(string)

	var auth connectors.PanoramaConnectorAuth
	switch authType {
	case "pan-key-gen":
		auth = connectors.PanoramaKeyGenAuthenticationAsPanoramaConnectorAuth(&connectors.PanoramaKeyGenAuthentication{
			Username: authMap["username"].(string),
			Password: authMap["password"].(string),
			KeyTtl:   int64(authMap["key_ttl"].(int)),
			Type:     authType,
		})
	case "other-token":
		auth = connectors.PanoramaTokenAuthenticationAsPanoramaConnectorAuth(&connectors.PanoramaTokenAuthentication{
			Token: authMap["token"].(string),
			Type:  authType,
		})
	}

	return &connectors.PanoramaConnector{
		Type:           "panorama",
		Name:           d.Get("name").(string),
		Target:         d.Get("target").(string),
		Authentication: auth,
	}
}

func validatePanoramaConnectorAuthentication(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
	authList, ok := d.Get("authentication").([]interface{})
	if !ok || len(authList) == 0 {
		return fmt.Errorf("authentication is required")
	}
	authMap, ok := authList[0].(map[string]interface{})
	if !ok {
		return fmt.Errorf("authentication must be an object")
	}

	switch authMap["type"].(string) {
	case "pan-key-gen":
		for _, field := range []string{"username", "password"} {
			if authMap[field].(string) == "" {
				return fmt.Errorf("authentication.%s is required when type is pan-key-gen", field)
			}
		}
		if authMap["key_ttl"].(int) < 1 {
			return fmt.Errorf("authentication.key_ttl must be at least 1 when type is pan-key-gen")
		}
	case "other-token":
		if authMap["token"].(string) == "" {
			return fmt.Errorf("authentication.token is required when type is other-token")
		}
	}
	return nil
}

func setPanoramaConnectorResourceData(d *schema.ResourceData, connector *connectors.PanoramaConnector) error {
	if connector == nil {
		return fmt.Errorf("Panorama connector response is nil")
	}
	if err := d.Set("name", connector.Name); err != nil {
		return err
	}
	if err := d.Set("target", connector.Target); err != nil {
		return err
	}
	if err := d.Set("type", connector.Type); err != nil {
		return err
	}
	if connector.LastModifiedDate != nil {
		if err := d.Set("last_modified_date", time.UnixMilli(*connector.LastModifiedDate).UTC().Format(time.RFC3339)); err != nil {
			return err
		}
	} else if err := d.Set("last_modified_date", nil); err != nil {
		return err
	}

	priorList, _ := d.Get("authentication").([]interface{})
	prior := map[string]interface{}{}
	if len(priorList) > 0 {
		prior, _ = priorList[0].(map[string]interface{})
	}

	var authMap map[string]interface{}
	switch {
	case connector.Authentication.PanoramaKeyGenAuthentication != nil:
		auth := connector.Authentication.PanoramaKeyGenAuthentication
		password := auth.Password
		if shouldFallbackAuthField(password) {
			if value, ok := prior["password"].(string); ok && value != "" {
				password = value
			}
		}
		authMap = map[string]interface{}{
			"type":     auth.Type,
			"username": auth.Username,
			"password": password,
			"key_ttl":  int(auth.KeyTtl),
		}
	case connector.Authentication.PanoramaTokenAuthentication != nil:
		auth := connector.Authentication.PanoramaTokenAuthentication
		token := auth.Token
		if shouldFallbackAuthField(token) {
			if value, ok := prior["token"].(string); ok && value != "" {
				token = value
			}
		}
		authMap = map[string]interface{}{
			"type":  auth.Type,
			"token": token,
		}
	default:
		return fmt.Errorf("Panorama connector response missing supported authentication")
	}
	return d.Set("authentication", []interface{}{authMap})
}
