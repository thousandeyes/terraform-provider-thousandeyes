package thousandeyes

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/thousandeyes/terraform-provider-thousandeyes/thousandeyes/schemas"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/client"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/connectors"
)

func resourceConnectorAssignment() *schema.Resource {
	return &schema.Resource{
		Schema:      schemas.ConnectorAssignmentSchema,
		Create:      resourceConnectorAssignmentCreate,
		Read:        resourceConnectorAssignmentRead,
		Update:      resourceConnectorAssignmentUpdate,
		Delete:      resourceConnectorAssignmentDelete,
		Description: "Manages all operation assignments for a generic, Panorama, or Conjur connector. This resource is authoritative for the connector and uses PUT replace-all semantics. To add or remove an operation, provide the complete desired list in `operation_ids`; an empty list removes all assignments. Do not manage the same relationship with this resource and `thousandeyes_operation_connector_assignment`.",
		Importer: &schema.ResourceImporter{
			StateContext: resourceConnectorAssignmentImport,
		},
	}
}

func resourceConnectorAssignmentImport(_ context.Context, d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
	id := d.Id()
	connectorType := "generic"
	connectorID := id
	if separator := strings.IndexByte(id, '/'); separator >= 0 {
		connectorType = id[:separator]
		connectorID = id[separator+1:]
		if connectorType != "panorama" && connectorType != "conjur" {
			return nil, fmt.Errorf("connector assignment import ID must be <connector-type>/<connector-id>")
		}
	}
	if connectorID == "" {
		return nil, fmt.Errorf("connector assignment import ID is empty")
	}
	if err := d.Set("connector_type", connectorType); err != nil {
		return nil, err
	}
	if err := d.Set("connector_id", connectorID); err != nil {
		return nil, err
	}
	if err := d.Set("confirm_disabled_objects", false); err != nil {
		return nil, err
	}
	return []*schema.ResourceData{d}, resourceConnectorAssignmentRead(d, m)
}

func resourceConnectorAssignmentCreate(d *schema.ResourceData, m interface{}) error {
	connectorID := d.Get("connector_id").(string)
	connectorType := d.Get("connector_type").(string)
	log.Printf("[INFO] Creating ThousandEyes Connector Assignment for connector %s", connectorID)

	if _, _, err := setConnectorOperationsForType(m.(*client.APIClient), connectorType, connectorID, expandOperationIDs(d), d.Get("confirm_disabled_objects").(bool)); err != nil {
		return err
	}

	d.SetId(connectorAssignmentResourceID(connectorType, connectorID))
	return resourceConnectorAssignmentRead(d, m)
}

func resourceConnectorAssignmentRead(d *schema.ResourceData, m interface{}) error {
	apiClient := m.(*client.APIClient)
	connectorID := d.Get("connector_id").(string)
	connectorType := d.Get("connector_type").(string)
	if connectorID == "" {
		connectorID = d.Id()
	}

	log.Printf("[INFO] Reading ThousandEyes Connector Assignment for connector %s", connectorID)

	assignments, httpResp, err := getConnectorOperationsForType(apiClient, connectorType, connectorID)
	if err != nil {
		if httpResp != nil && httpResp.StatusCode == http.StatusNotFound {
			log.Printf("[INFO] Connector %s not found, removing connector assignment from state", connectorID)
			d.SetId("")
			return nil
		}
		return err
	}

	items := []string{}
	if assignments != nil && assignments.Items != nil {
		items = assignments.Items
	}

	if err := d.Set("connector_id", connectorID); err != nil {
		return err
	}
	if err := d.Set("operation_ids", items); err != nil {
		return err
	}

	d.SetId(connectorAssignmentResourceID(connectorType, connectorID))
	return nil
}

func resourceConnectorAssignmentUpdate(d *schema.ResourceData, m interface{}) error {
	connectorID := d.Get("connector_id").(string)
	connectorType := d.Get("connector_type").(string)
	log.Printf("[INFO] Updating ThousandEyes Connector Assignment for connector %s", connectorID)

	if _, _, err := setConnectorOperationsForType(m.(*client.APIClient), connectorType, connectorID, expandOperationIDs(d), d.Get("confirm_disabled_objects").(bool)); err != nil {
		return err
	}

	return resourceConnectorAssignmentRead(d, m)
}

func resourceConnectorAssignmentDelete(d *schema.ResourceData, m interface{}) error {
	connectorID := d.Get("connector_id").(string)
	connectorType := d.Get("connector_type").(string)
	if connectorID == "" {
		connectorID = d.Id()
	}

	log.Printf("[INFO] Deleting ThousandEyes Connector Assignment for connector %s", connectorID)

	_, httpResp, err := setConnectorOperationsForType(m.(*client.APIClient), connectorType, connectorID, []string{}, d.Get("confirm_disabled_objects").(bool))
	if err != nil && (httpResp == nil || httpResp.StatusCode != http.StatusNotFound) {
		return err
	}

	d.SetId("")
	return nil
}

func expandOperationIDs(d *schema.ResourceData) []string {
	raw := d.Get("operation_ids").(*schema.Set).List()
	operationIDs := make([]string, 0, len(raw))
	for _, item := range raw {
		operationIDs = append(operationIDs, item.(string))
	}
	return operationIDs
}

func getConnectorOperations(apiClient *client.APIClient, connectorID string) (*connectors.Assignments, *http.Response, error) {
	return getConnectorOperationsForType(apiClient, "generic", connectorID)
}

func setConnectorOperations(apiClient *client.APIClient, connectorID string, operationIDs []string) (*connectors.Assignments, *http.Response, error) {
	return setConnectorOperationsForType(apiClient, "generic", connectorID, operationIDs, false)
}

func getConnectorOperationsForType(apiClient *client.APIClient, connectorType, connectorID string) (*connectors.Assignments, *http.Response, error) {
	switch connectorType {
	case "generic":
		api := (*connectors.GenericConnectorsAPIService)(&apiClient.Common)
		req := api.ListGenericConnectorOperations(connectorID)
		req = SetAidFromContext(apiClient.GetConfig().Context, req)
		resp, httpResp, err := req.Execute()
		return resp, httpResp, err
	case "panorama":
		api := (*connectors.PanoramaConnectorsAPIService)(&apiClient.Common)
		req := api.GetPanoramaConnectorOperations(connectorID)
		req = SetAidFromContext(apiClient.GetConfig().Context, req)
		resp, httpResp, err := req.Execute()
		return resp, httpResp, err
	case "conjur":
		api := (*connectors.CyberArkConjurConnectorsAPIService)(&apiClient.Common)
		req := api.GetConjurConnectorOperations(connectorID)
		req = SetAidFromContext(apiClient.GetConfig().Context, req)
		resp, httpResp, err := req.Execute()
		return resp, httpResp, err
	default:
		return nil, nil, fmt.Errorf("unsupported connector type %q", connectorType)
	}
}

func setConnectorOperationsForType(apiClient *client.APIClient, connectorType, connectorID string, operationIDs []string, confirmDisabledObjects bool) (*connectors.Assignments, *http.Response, error) {
	switch connectorType {
	case "generic":
		api := (*connectors.GenericConnectorsAPIService)(&apiClient.Common)
		req := api.SetGenericConnectorOperations(connectorID).RequestBody(operationIDs)
		req = SetAidFromContext(apiClient.GetConfig().Context, req)
		resp, httpResp, err := req.Execute()
		return resp, httpResp, err
	case "panorama":
		api := (*connectors.PanoramaConnectorsAPIService)(&apiClient.Common)
		req := api.SetPanoramaConnectorOperations(connectorID).RequestBody(operationIDs)
		req = SetAidFromContext(apiClient.GetConfig().Context, req)
		resp, httpResp, err := req.Execute()
		return resp, httpResp, err
	case "conjur":
		api := (*connectors.CyberArkConjurConnectorsAPIService)(&apiClient.Common)
		req := api.SetConjurConnectorOperations(connectorID).RequestBody(operationIDs).ConfirmDisabledObjects(confirmDisabledObjects)
		req = SetAidFromContext(apiClient.GetConfig().Context, req)
		resp, httpResp, err := req.Execute()
		return resp, httpResp, err
	default:
		return nil, nil, fmt.Errorf("unsupported connector type %q", connectorType)
	}
}

func connectorAssignmentResourceID(connectorType, connectorID string) string {
	if connectorType == "generic" {
		return connectorID
	}
	return connectorType + "/" + connectorID
}
