package thousandeyes

import (
	"context"
	"fmt"
	"log"
	"net/http"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/thousandeyes/terraform-provider-thousandeyes/thousandeyes/schemas"
	previewConnectors "github.com/thousandeyes/thousandeyes-sdk-go/v4/connectors"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/client"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/connectors"
)

const (
	connectorTypePanorama = "panorama"
	connectorTypeConjur   = "conjur"
)

func resourceConnectorAssignment() *schema.Resource {
	return &schema.Resource{
		Schema: schemas.ConnectorAssignmentSchema,
		Create: resourceConnectorAssignmentCreate,
		Read:   resourceConnectorAssignmentRead,
		Update: resourceConnectorAssignmentUpdate,
		Delete: resourceConnectorAssignmentDelete,
		CustomizeDiff: func(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
			if !telemetryPlanValueKnown(d, "connector_type") {
				return nil
			}
			connectorType := d.Get("connector_type").(string)
			if !isStreamingConnector(connectorType) {
				return nil
			}
			return validateConnectorOperationCount(connectorType, knownConnectorOperationCount(d))
		},
		Description: "Manages operation assignments for a generic, Splunk HEC, OpenTelemetry, Panorama, or Conjur connector. Streaming connectors support at most one operation. This resource replaces all existing assignments with the configured operation IDs. Use an empty set to remove all assignments. Do not manage the same relationship with this resource and `thousandeyes_operation_connector_assignment`.",
		Importer: &schema.ResourceImporter{
			StateContext: resourceConnectorAssignmentImport,
		},
	}
}

func resourceConnectorAssignmentImport(_ context.Context, d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
	connectorType, connectorID, err := parseConnectorImportID(d.Id())
	if err != nil {
		return nil, err
	}
	switch connectorType {
	case connectorTypeGeneric, connectorTypeSplunkHEC, connectorTypeOpenTelemetry, connectorTypePanorama, connectorTypeConjur:
	default:
		return nil, fmt.Errorf("unsupported connector assignment import type %q", connectorType)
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
	d.SetId(connectorAssignmentResourceID(connectorType, connectorID))
	return []*schema.ResourceData{d}, resourceConnectorAssignmentRead(d, m)
}

func resourceConnectorAssignmentCreate(d *schema.ResourceData, m interface{}) error {
	connectorID := d.Get("connector_id").(string)
	connectorType := d.Get("connector_type").(string)
	log.Printf("[INFO] Creating ThousandEyes Connector Assignment for connector %s", connectorID)

	if _, err := setConnectorOperations(m.(*client.APIClient), connectorType, connectorID, expandOperationIDs(d), d.Get("confirm_disabled_objects").(bool)); err != nil {
		return err
	}

	d.SetId(connectorAssignmentResourceID(connectorType, connectorID))
	return resourceConnectorAssignmentRead(d, m)
}

func resourceConnectorAssignmentRead(d *schema.ResourceData, m interface{}) error {
	apiClient := m.(*client.APIClient)
	connectorID := d.Get("connector_id").(string)
	if connectorID == "" {
		connectorID = d.Id()
	}
	connectorType := d.Get("connector_type").(string)
	if connectorType == "" {
		connectorType = connectorTypeGeneric
	}

	log.Printf("[INFO] Reading ThousandEyes Connector Assignment for connector %s", connectorID)

	items, response, err := getConnectorOperations(apiClient, connectorType, connectorID)
	if err != nil {
		if response != nil && response.StatusCode == http.StatusNotFound {
			log.Printf("[INFO] Connector %s not found, removing connector assignment from state", connectorID)
			d.SetId("")
			return nil
		}
		return err
	}

	if err := d.Set("connector_id", connectorID); err != nil {
		return err
	}
	if err := d.Set("connector_type", connectorType); err != nil {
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

	if _, err := setConnectorOperations(m.(*client.APIClient), connectorType, connectorID, expandOperationIDs(d), d.Get("confirm_disabled_objects").(bool)); err != nil {
		return err
	}

	return resourceConnectorAssignmentRead(d, m)
}

func resourceConnectorAssignmentDelete(d *schema.ResourceData, m interface{}) error {
	connectorID := d.Get("connector_id").(string)
	if connectorID == "" {
		connectorID = d.Id()
	}

	connectorType := d.Get("connector_type").(string)
	log.Printf("[INFO] Deleting ThousandEyes Connector Assignment for connector %s", connectorID)

	response, err := setConnectorOperations(m.(*client.APIClient), connectorType, connectorID, []string{}, d.Get("confirm_disabled_objects").(bool))
	if err != nil && (response == nil || response.StatusCode != http.StatusNotFound) {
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

func knownConnectorOperationCount(d *schema.ResourceDiff) int {
	if telemetryPlanValueKnown(d, "operation_ids") {
		return d.Get("operation_ids").(*schema.Set).Len()
	}
	raw := d.GetRawConfig()
	if !raw.IsKnown() || raw.IsNull() || !raw.Type().HasAttribute("operation_ids") {
		return 0
	}
	operations := raw.GetAttr("operation_ids")
	if !operations.IsKnown() || operations.IsNull() {
		return 0
	}
	// Unknown IDs may resolve to duplicates, but they cannot reduce the number of known distinct IDs.
	known := make(map[string]struct{})
	for ids := operations.ElementIterator(); ids.Next(); {
		_, id := ids.Element()
		if id.IsKnown() && !id.IsNull() {
			known[id.AsString()] = struct{}{}
		}
	}
	return len(known)
}

func getConnectorOperations(apiClient *client.APIClient, connectorType, connectorID string) ([]string, *http.Response, error) {
	ctx := apiClient.GetConfig().Context
	switch connectorType {
	case connectorTypePanorama:
		api := (*connectors.PanoramaConnectorsAPIService)(&apiClient.Common)
		assignments, response, err := SetAidFromContext(ctx, api.GetPanoramaConnectorOperations(connectorID)).Execute()
		return assignments.GetItems(), response, err
	case connectorTypeConjur:
		api := (*connectors.CyberArkConjurConnectorsAPIService)(&apiClient.Common)
		assignments, response, err := SetAidFromContext(ctx, api.GetConjurConnectorOperations(connectorID)).Execute()
		return assignments.GetItems(), response, err
	}

	sdkClient := connectorSDKClient(apiClient)
	var assignments *previewConnectors.OperationAssignments
	var response *http.Response
	var err error
	switch connectorType {
	case connectorTypeSplunkHEC:
		api := (*previewConnectors.SplunkHECConnectorsAPIService)(&sdkClient.Common)
		assignments, response, err = SetAidFromContext(ctx, api.ListSplunkHecConnectorOperations(connectorID)).Execute()
	case connectorTypeOpenTelemetry:
		api := (*previewConnectors.OpenTelemetryConnectorsAPIService)(&sdkClient.Common)
		assignments, response, err = SetAidFromContext(ctx, api.ListOpenTelemetryConnectorOperations(connectorID)).Execute()
	case "", connectorTypeGeneric:
		api := (*previewConnectors.GenericConnectorsAPIService)(&sdkClient.Common)
		assignments, response, err = SetAidFromContext(ctx, api.ListGenericConnectorOperations(connectorID)).Execute()
	default:
		return nil, response, fmt.Errorf("unsupported connector type %q", connectorType)
	}
	if err != nil {
		return nil, response, err
	}
	if assignments == nil {
		return nil, response, fmt.Errorf("connector operation assignments response is nil")
	}
	operations, ok := assignments.GetOperationsOk()
	if !ok {
		return assignments.GetItems(), response, nil
	}
	items := make([]string, 0, len(operations))
	for _, operation := range operations {
		if operation.GetId() == "" {
			return nil, response, fmt.Errorf("assigned operation was returned without an ID")
		}
		items = append(items, operation.GetId())
	}
	return items, response, nil
}

func validateConnectorOperationCount(connectorType string, count int) error {
	if isStreamingConnector(connectorType) && count > 1 {
		return fmt.Errorf("connector type %q supports at most one operation", connectorType)
	}
	return nil
}

func setConnectorOperations(apiClient *client.APIClient, connectorType, connectorID string, operationIDs []string, confirmDisabledObjects bool) (*http.Response, error) {
	ctx := apiClient.GetConfig().Context
	switch connectorType {
	case connectorTypePanorama:
		api := (*connectors.PanoramaConnectorsAPIService)(&apiClient.Common)
		_, response, err := SetAidFromContext(ctx, api.SetPanoramaConnectorOperations(connectorID).RequestBody(operationIDs)).Execute()
		return response, err
	case connectorTypeConjur:
		api := (*connectors.CyberArkConjurConnectorsAPIService)(&apiClient.Common)
		req := api.SetConjurConnectorOperations(connectorID).RequestBody(operationIDs).ConfirmDisabledObjects(confirmDisabledObjects)
		_, response, err := SetAidFromContext(ctx, req).Execute()
		return response, err
	}

	if err := validateConnectorOperationCount(connectorType, len(operationIDs)); err != nil {
		return nil, err
	}
	sdkClient := connectorSDKClient(apiClient)
	var response *http.Response
	var err error
	switch connectorType {
	case connectorTypeSplunkHEC:
		api := (*previewConnectors.SplunkHECConnectorsAPIService)(&sdkClient.Common)
		_, response, err = SetAidFromContext(ctx, api.SetSplunkHecConnectorOperations(connectorID).RequestBody(operationIDs)).Execute()
	case connectorTypeOpenTelemetry:
		api := (*previewConnectors.OpenTelemetryConnectorsAPIService)(&sdkClient.Common)
		_, response, err = SetAidFromContext(ctx, api.SetOpenTelemetryConnectorOperations(connectorID).RequestBody(operationIDs)).Execute()
	case "", connectorTypeGeneric:
		api := (*previewConnectors.GenericConnectorsAPIService)(&sdkClient.Common)
		_, response, err = SetAidFromContext(ctx, api.SetGenericConnectorOperations(connectorID).RequestBody(operationIDs)).Execute()
	default:
		return nil, fmt.Errorf("unsupported connector type %q", connectorType)
	}
	return response, err
}

func connectorAssignmentResourceID(connectorType, connectorID string) string {
	switch connectorType {
	case connectorTypePanorama, connectorTypeConjur:
		return connectorType + "/" + connectorID
	default:
		return connectorID
	}
}
