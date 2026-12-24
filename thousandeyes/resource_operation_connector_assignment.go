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

func resourceOperationConnectorAssignment() *schema.Resource {
	return &schema.Resource{
		Schema:      schemas.OperationConnectorAssignmentSchema,
		Create:      resourceOperationConnectorAssignmentCreate,
		Read:        resourceOperationConnectorAssignmentRead,
		Update:      resourceOperationConnectorAssignmentUpdate,
		Delete:      resourceOperationConnectorAssignmentDelete,
		Description: "Manages the connector assignment for a Webhook or Credential Vault operation. The resource uses PUT replace-all semantics and the API supports at most one connector per operation. Do not manage the same relationship with `thousandeyes_connector_assignment`.",
		Importer: &schema.ResourceImporter{
			StateContext: resourceOperationConnectorAssignmentImport,
		},
	}
}

func resourceOperationConnectorAssignmentImport(_ context.Context, d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
	operationType, operationID, found := strings.Cut(d.Id(), "/")
	if !found || operationType == "" || operationID == "" {
		return nil, fmt.Errorf("operation connector assignment import ID must be <operation-type>/<operation-id>")
	}
	if err := d.Set("operation_type", operationType); err != nil {
		return nil, err
	}
	if err := d.Set("operation_id", operationID); err != nil {
		return nil, err
	}
	return []*schema.ResourceData{d}, resourceOperationConnectorAssignmentRead(d, m)
}

func resourceOperationConnectorAssignmentCreate(d *schema.ResourceData, m interface{}) error {
	operationType := d.Get("operation_type").(string)
	operationID := d.Get("operation_id").(string)
	log.Printf("[INFO] Creating operation connector assignment for %s operation %s", operationType, operationID)

	if _, _, err := setOperationConnectors(m.(*client.APIClient), operationType, operationID, expandConnectorIDs(d), d.Get("confirm_disabled_objects").(bool)); err != nil {
		return err
	}
	d.SetId(operationConnectorAssignmentResourceID(operationType, operationID))
	return resourceOperationConnectorAssignmentRead(d, m)
}

func resourceOperationConnectorAssignmentRead(d *schema.ResourceData, m interface{}) error {
	apiClient := m.(*client.APIClient)
	operationType := d.Get("operation_type").(string)
	operationID := d.Get("operation_id").(string)
	if operationID == "" {
		operationType, operationID, _ = strings.Cut(d.Id(), "/")
	}
	log.Printf("[INFO] Reading connector assignments for %s operation %s", operationType, operationID)

	connectorIDs, httpResp, err := getOperationConnectors(apiClient, operationType, operationID)
	if err != nil {
		if httpResp != nil && httpResp.StatusCode == http.StatusNotFound {
			log.Printf("[INFO] Operation %s not found, removing connector assignment from state", operationID)
			d.SetId("")
			return nil
		}
		return err
	}

	if err := d.Set("operation_type", operationType); err != nil {
		return err
	}
	if err := d.Set("operation_id", operationID); err != nil {
		return err
	}
	if err := d.Set("connector_ids", connectorIDs); err != nil {
		return err
	}
	d.SetId(operationConnectorAssignmentResourceID(operationType, operationID))
	return nil
}

func resourceOperationConnectorAssignmentUpdate(d *schema.ResourceData, m interface{}) error {
	operationType := d.Get("operation_type").(string)
	operationID := d.Get("operation_id").(string)
	log.Printf("[INFO] Updating connector assignments for %s operation %s", operationType, operationID)
	if _, _, err := setOperationConnectors(m.(*client.APIClient), operationType, operationID, expandConnectorIDs(d), d.Get("confirm_disabled_objects").(bool)); err != nil {
		return err
	}
	return resourceOperationConnectorAssignmentRead(d, m)
}

func resourceOperationConnectorAssignmentDelete(d *schema.ResourceData, m interface{}) error {
	operationType := d.Get("operation_type").(string)
	operationID := d.Get("operation_id").(string)
	if operationID == "" {
		operationType, operationID, _ = strings.Cut(d.Id(), "/")
	}
	log.Printf("[INFO] Removing connector assignments from %s operation %s", operationType, operationID)
	_, httpResp, err := setOperationConnectors(m.(*client.APIClient), operationType, operationID, []string{}, d.Get("confirm_disabled_objects").(bool))
	if err != nil && (httpResp == nil || httpResp.StatusCode != http.StatusNotFound) {
		return err
	}
	d.SetId("")
	return nil
}

func expandConnectorIDs(d *schema.ResourceData) []string {
	raw := d.Get("connector_ids").(*schema.Set).List()
	connectorIDs := make([]string, 0, len(raw))
	for _, item := range raw {
		connectorIDs = append(connectorIDs, item.(string))
	}
	return connectorIDs
}

func getOperationConnectors(apiClient *client.APIClient, operationType, operationID string) ([]string, *http.Response, error) {
	api := (*connectors.OperationConnectorsAPIService)(&apiClient.Common)
	req := api.GetOperationConnectors(operationType, operationID)
	assignments, response, err := SetAidFromContext(apiClient.GetConfig().Context, req).Execute()
	if err != nil {
		return nil, response, err
	}
	if assignments == nil {
		return nil, response, fmt.Errorf("operation connector assignments response is nil")
	}
	references, ok := assignments.GetConnectorsOk()
	if !ok {
		return assignments.GetItems(), response, nil
	}
	ids := make([]string, 0, len(references))
	for _, connector := range references {
		if connector.GetId() == "" {
			return nil, response, fmt.Errorf("assigned connector was returned without an ID")
		}
		ids = append(ids, connector.GetId())
	}
	return ids, response, nil
}

func setOperationConnectors(apiClient *client.APIClient, operationType, operationID string, connectorIDs []string, confirmDisabledObjects bool) (*connectors.ConnectorAssignments, *http.Response, error) {
	api := (*connectors.OperationConnectorsAPIService)(&apiClient.Common)
	req := api.SetOperationConnectors(operationType, operationID).RequestBody(connectorIDs)
	if operationType == "credential-vault" {
		req = req.ConfirmDisabledObjects(confirmDisabledObjects)
	}
	req = SetAidFromContext(apiClient.GetConfig().Context, req)
	resp, httpResp, err := req.Execute()
	return resp, httpResp, err
}

func operationConnectorAssignmentResourceID(operationType, operationID string) string {
	return operationType + "/" + operationID
}
