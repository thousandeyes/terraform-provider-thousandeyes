package thousandeyes

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/thousandeyes/terraform-provider-thousandeyes/thousandeyes/schemas"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/client"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/usage"
)

func resourceAccountGroupQuota() *schema.Resource {
	resource := schema.Resource{
		Schema: schemas.AccountGroupQuotaSchema,
		Create: resourceAccountGroupQuotaCreate,
		Read:   resourceAccountGroupQuotaRead,
		Update: resourceAccountGroupQuotaUpdate,
		Delete: resourceAccountGroupQuotaDelete,
		Importer: &schema.ResourceImporter{
			StateContext: resourceAccountGroupQuotaImport,
		},
		Description: "Manages a quota assignment for one account group within an organization. The resource assigns, reads, updates, and removes the quota for the configured organization and account group while preserving other account-group assignments.\n\nThe API token must have the `Edit organization and account group quotas` management permission. Import IDs use the format `<organization_id>/<account_group_id>`.",
	}
	return &resource
}

func resourceAccountGroupQuotaCreate(d *schema.ResourceData, m interface{}) error {
	apiClient := m.(*client.APIClient)
	orgID := d.Get("organization_id").(string)
	accountGroupID := d.Get("account_group_id").(string)
	log.Printf("[INFO] Assigning ThousandEyes quota to account group %s in organization %s", accountGroupID, orgID)

	if err := assignAccountGroupQuota(apiClient, orgID, accountGroupID, int64(d.Get("value").(int))); err != nil {
		return err
	}
	d.SetId(accountGroupQuotaID(orgID, accountGroupID))
	return resourceAccountGroupQuotaRead(d, m)
}

func resourceAccountGroupQuotaRead(d *schema.ResourceData, m interface{}) error {
	apiClient := m.(*client.APIClient)
	orgID, accountGroupID, err := accountGroupQuotaIdentifiers(d)
	if err != nil {
		return err
	}

	log.Printf("[INFO] Reading ThousandEyes quota assignment for account group %s in organization %s", accountGroupID, orgID)
	resp, err := readAccountGroupQuotas(apiClient)
	if err != nil {
		return err
	}

	assignment, ok, err := lookupAccountGroupQuotaAssignment(resp, accountGroupID)
	if err != nil {
		return err
	}
	if !ok {
		log.Printf("[INFO] ThousandEyes quota assignment for organization %s and account group %s not found; removing from state", orgID, accountGroupID)
		d.SetId("")
		return nil
	}
	if !assignment.HasValue() {
		return fmt.Errorf("quota assignment for organization %s and account group %s has no value", orgID, accountGroupID)
	}
	if err := d.Set("organization_id", orgID); err != nil {
		return err
	}
	if err := d.Set("account_group_id", accountGroupID); err != nil {
		return err
	}
	if err := d.Set("value", int(assignment.GetValue())); err != nil {
		return err
	}
	d.SetId(accountGroupQuotaID(orgID, accountGroupID))
	return nil
}

func resourceAccountGroupQuotaUpdate(d *schema.ResourceData, m interface{}) error {
	apiClient := m.(*client.APIClient)
	orgID := d.Get("organization_id").(string)
	accountGroupID := d.Get("account_group_id").(string)
	log.Printf("[INFO] Updating ThousandEyes quota assignment for account group %s in organization %s", accountGroupID, orgID)

	if err := assignAccountGroupQuota(apiClient, orgID, accountGroupID, int64(d.Get("value").(int))); err != nil {
		return err
	}
	return resourceAccountGroupQuotaRead(d, m)
}

func resourceAccountGroupQuotaDelete(d *schema.ResourceData, m interface{}) error {
	apiClient := m.(*client.APIClient)
	orgID, accountGroupID, err := accountGroupQuotaIdentifiers(d)
	if err != nil {
		return err
	}

	log.Printf("[INFO] Removing ThousandEyes quota assignment for account group %s in organization %s", accountGroupID, orgID)
	if err := unassignAccountGroupQuota(apiClient, orgID, accountGroupID); err != nil {
		return err
	}
	d.SetId("")
	return nil
}

func resourceAccountGroupQuotaImport(_ context.Context, d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
	orgID, accountGroupID, err := parseAccountGroupQuotaID(d.Id())
	if err != nil {
		return nil, err
	}
	if err := d.Set("organization_id", orgID); err != nil {
		return nil, err
	}
	if err := d.Set("account_group_id", accountGroupID); err != nil {
		return nil, err
	}
	if err := resourceAccountGroupQuotaRead(d, m); err != nil {
		return nil, err
	}
	if d.Id() == "" {
		return nil, fmt.Errorf("quota assignment for organization %s and account group %s was not found", orgID, accountGroupID)
	}
	return []*schema.ResourceData{d}, nil
}

func assignAccountGroupQuota(apiClient *client.APIClient, orgID, accountGroupID string, value int64) error {
	accountGroup := usage.NewAccountGroupQuota()
	accountGroup.SetAid(accountGroupID)
	accountGroup.SetValue(value)

	organization := usage.NewOrganizationQuotaAssignment()
	organization.SetOrgId(orgID)
	organization.SetAccountGroups([]usage.AccountGroupQuota{*accountGroup})

	body := usage.NewOrganizationsQuotasAssign()
	body.SetOrganizations([]usage.OrganizationQuotaAssignment{*organization})

	_, httpResp, err := quotasAPI(apiClient).AssignOrganizationsAccountGroupsQuotas().OrganizationsQuotasAssign(*body).Execute()
	if err != nil {
		return quotaAPIError("assign", httpResp, err)
	}
	return nil
}

func unassignAccountGroupQuota(apiClient *client.APIClient, orgID, accountGroupID string) error {
	body := usage.OrganizationsQuotasUnassign{
		Organizations: []usage.OrganizationQuotaUnassignment{{
			OrgId:         &orgID,
			AccountGroups: []string{accountGroupID},
		}},
	}
	response, err := quotasAPI(apiClient).UnassignOrganizationsAccountGroupsQuotas().OrganizationsQuotasUnassign(body).Execute()
	if err != nil {
		if quotaAssignmentAlreadyRemoved(response) {
			return nil
		}
		return quotaAPIError("remove", response, err)
	}
	return nil
}

func quotasAPI(apiClient *client.APIClient) *usage.QuotasAPIService {
	return (*usage.QuotasAPIService)(&apiClient.Common)
}

func readAccountGroupQuotas(apiClient *client.APIClient) (*usage.Quotas, error) {
	resp, httpResp, err := quotasAPI(apiClient).GetQuotas().Execute()
	if err != nil {
		return nil, quotaAPIError("read", httpResp, err)
	}
	if resp == nil {
		return nil, fmt.Errorf("unable to read ThousandEyes account group quota: API returned an empty quotas response")
	}
	return resp, nil
}

// lookupAccountGroupQuotaAssignment finds the account-group assignment by its
// globally unique account-group ID. The API validates the org/account-group pair
// when assigning or unassigning the quota.
func lookupAccountGroupQuotaAssignment(quotas *usage.Quotas, accountGroupID string) (usage.AccountGroupQuota, bool, error) {
	if quotas == nil {
		return usage.AccountGroupQuota{}, false, nil
	}

	var matches []usage.AccountGroupQuota
	for _, quota := range quotas.GetQuotas() {
		for _, assignment := range quota.GetAccountGroupQuotas() {
			if assignment.GetAid() == accountGroupID {
				matches = append(matches, assignment)
			}
		}
	}
	if len(matches) > 1 {
		return usage.AccountGroupQuota{}, false, fmt.Errorf("GET /quotas returned multiple assignments for account group %s", accountGroupID)
	}
	if len(matches) == 1 {
		return matches[0], true, nil
	}
	return usage.AccountGroupQuota{}, false, nil
}

func accountGroupQuotaIdentifiers(d *schema.ResourceData) (string, string, error) {
	orgID := d.Get("organization_id").(string)
	accountGroupID := d.Get("account_group_id").(string)
	if orgID != "" && accountGroupID != "" {
		return orgID, accountGroupID, nil
	}
	return parseAccountGroupQuotaID(d.Id())
}

func accountGroupQuotaID(orgID, accountGroupID string) string {
	return orgID + "/" + accountGroupID
}

func parseAccountGroupQuotaID(id string) (string, string, error) {
	parts := strings.Split(id, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", fmt.Errorf("invalid account group quota import ID %q; expected <organization_id>/<account_group_id>", id)
	}
	return parts[0], parts[1], nil
}

// quotaAssignmentAlreadyRemoved reports whether unassign failed because the assignment
// is already gone. Only HTTP 404 is treated as already removed. A 403 whose body
// contains "not found" is still a permissions failure and must not clear state.
func quotaAssignmentAlreadyRemoved(response *http.Response) bool {
	return response != nil && response.StatusCode == http.StatusNotFound
}

func quotaAPIError(action string, response *http.Response, err error) error {
	if response != nil && response.StatusCode == http.StatusForbidden {
		return fmt.Errorf("unable to %s ThousandEyes account group quota: insufficient permissions; the API token requires the 'Edit organization and account group quotas' management permission: %w", action, err)
	}
	return fmt.Errorf("unable to %s ThousandEyes account group quota: %w", action, err)
}
