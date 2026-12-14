package thousandeyes

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/thousandeyes/terraform-provider-thousandeyes/thousandeyes/schemas"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/client"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/usage"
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
		Description: "Manages a quota assignment for one account group within an organization. The resource uses the ThousandEyes Quotas API to assign, read, update, and remove the quota. Assigning or removing a quota is scoped to the configured organization and account group; other account-group assignments are preserved.\n\nThe API token must have the `Edit organization and account group quotas` management permission. The `GET /quotas` operation used to refresh state also requires this permission. A token without the permission will receive an actionable insufficient-permissions error.",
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
	resp, httpResp, err := quotasAPI(apiClient).GetQuotas().Execute()
	if err != nil {
		return quotaAPIError("read", httpResp, err)
	}

	if resp == nil {
		return fmt.Errorf("unable to read ThousandEyes account group quota: API returned an empty quotas response")
	}

	assignment, ok := findAccountGroupQuotaAssignment(resp, orgID, accountGroupID)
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
	body := usage.OrganizationsQuotasUnassign{
		Organizations: []usage.OrganizationQuotaUnassignment{{
			OrgId:         &orgID,
			AccountGroups: []string{accountGroupID},
		}},
	}
	response, err := quotasAPI(apiClient).UnassignOrganizationsAccountGroupsQuotas().OrganizationsQuotasUnassign(body).Execute()
	if err != nil && !IsNotFoundError(err) {
		return quotaAPIError("remove", response, err)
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
	body := usage.OrganizationsQuotasAssign{
		Organizations: []usage.OrganizationQuotaAssignment{{
			OrgId: &orgID,
			AccountGroups: []usage.AccountGroupQuota{{
				Aid:   &accountGroupID,
				Value: &value,
			}},
		}},
	}
	_, httpResp, err := quotasAPI(apiClient).AssignOrganizationsAccountGroupsQuotas().OrganizationsQuotasAssign(body).Execute()
	if err != nil {
		return quotaAPIError("assign", httpResp, err)
	}
	return nil
}

func quotasAPI(apiClient *client.APIClient) *usage.QuotasAPIService {
	return (*usage.QuotasAPIService)(&apiClient.Common)
}

func findAccountGroupQuotaAssignment(quotas *usage.Quotas, orgID, accountGroupID string) (usage.AccountGroupQuota, bool) {
	if quotas == nil {
		return usage.AccountGroupQuota{}, false
	}
	for _, quota := range quotas.GetQuotas() {
		if !accountGroupQuotaOrganizationMatches(quota, orgID) {
			continue
		}
		for _, assignment := range quota.GetAccountGroupQuotas() {
			if assignment.GetAid() == accountGroupID {
				return assignment, true
			}
		}
	}
	return usage.AccountGroupQuota{}, false
}

func accountGroupQuotaOrganizationMatches(quota usage.Quota, orgID string) bool {
	// The quotas response nests account-group assignments under the corresponding
	// organization quota. The SDK model does not expose an organization ID on
	// AccountGroupQuota itself, so use the organization ID when present.
	organizationQuota, ok := quota.GetOrganizationQuotaOk()
	if !ok || organizationQuota == nil || !organizationQuota.HasOrgId() {
		// Do not infer organization ownership when the API omits it. Returning
		// false prevents a same-ID account group in another organization from being
		// mistaken for this resource's assignment.
		return false
	}
	return organizationQuota.GetOrgId() == orgID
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

func quotaAPIError(action string, response *http.Response, err error) error {
	if response != nil && response.StatusCode == http.StatusForbidden {
		return fmt.Errorf("unable to %s ThousandEyes account group quota: insufficient permissions; the API token requires the 'Edit organization and account group quotas' management permission: %w", action, err)
	}
	return fmt.Errorf("unable to %s ThousandEyes account group quota: %w", action, err)
}
