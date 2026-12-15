package thousandeyes

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/thousandeyes/terraform-provider-thousandeyes/thousandeyes/schemas"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/administrative"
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
		Description: "Manages a quota assignment for one account group within an organization. The resource uses the ThousandEyes Quotas API to assign, read, update, and remove the quota. Assigning or removing a quota is scoped to the configured organization and account group; other account-group assignments are preserved.\n\nThe API token must have the `Edit organization and account group quotas` management permission. The `GET /quotas` operation used to refresh state also requires this permission. A token without the permission will receive an actionable insufficient-permissions error.\n\n`GET /quotas` may omit `organizationQuota` or `orgId`. Create and update skip the Account Groups API only when the exact account-group assignment includes this organization ID. An organization ID on a different quota object is not enough. When the target assignment omits `orgId`, or the assignment is not yet present, the provider verifies the exact account group and organization with `GET /account-groups` (list account groups) before assigning, so a write cannot succeed and then fail during refresh. That call requires permission to list account groups. If the list cannot confirm the group and organization, the provider falls back to `GET /account-groups/{id}`, which requires the `View all account groups settings` permission. If GET /quotas returns more than one match for the account group, or ownership cannot be verified, the provider returns an error and leaves existing Terraform state unchanged.",
	}
	return &resource
}

func resourceAccountGroupQuotaCreate(d *schema.ResourceData, m interface{}) error {
	apiClient := m.(*client.APIClient)
	orgID := d.Get("organization_id").(string)
	accountGroupID := d.Get("account_group_id").(string)
	log.Printf("[INFO] Assigning ThousandEyes quota to account group %s in organization %s", accountGroupID, orgID)

	if err := verifyAccountGroupQuotaBeforeWrite(apiClient, orgID, accountGroupID); err != nil {
		return err
	}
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

	assignment, ok, err := lookupAccountGroupQuotaAssignment(apiClient, resp, orgID, accountGroupID)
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

	if err := verifyAccountGroupQuotaBeforeWrite(apiClient, orgID, accountGroupID); err != nil {
		return err
	}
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

// verifyAccountGroupQuotaBeforeWrite skips the Account Groups API only when
// matchAccountGroupQuotaAssignment uniquely verifies this account group under the
// configured organization ID — the same match refresh uses. An organization ID on a
// different quota object is not enough. If the target assignment omits orgId, or is
// not yet present, ownership is verified before assign so a write cannot succeed and
// then fail during refresh. Multiple matches for the same account group are ambiguous
// and block the write.
func verifyAccountGroupQuotaBeforeWrite(apiClient *client.APIClient, orgID, accountGroupID string) error {
	quotas, err := readAccountGroupQuotas(apiClient)
	if err != nil {
		return err
	}
	_, orgVerified, found, err := matchAccountGroupQuotaAssignment(quotas, orgID, accountGroupID)
	if err != nil {
		return fmt.Errorf("quota assignment for organization %s and account group %s cannot be assigned because the match is ambiguous: %w", orgID, accountGroupID, err)
	}
	if found && orgVerified {
		return nil
	}
	return verifyAccountGroupQuotaOwnership(apiClient, orgID, accountGroupID)
}

func accountGroupsAPI(apiClient *client.APIClient) *administrative.AccountGroupsAPIService {
	return (*administrative.AccountGroupsAPIService)(&apiClient.Common)
}

// lookupAccountGroupQuotaAssignment returns the assignment for orgID/accountGroupID.
// GET /quotas may omit organizationQuota or orgId. In that case ownership is verified
// through the Account Groups API before the assignment is treated as a match. Multiple
// matches for the same account group are ambiguous. If ownership cannot be verified,
// an error is returned so Terraform state is left unchanged.
func lookupAccountGroupQuotaAssignment(apiClient *client.APIClient, quotas *usage.Quotas, orgID, accountGroupID string) (usage.AccountGroupQuota, bool, error) {
	assignment, orgVerified, found, err := matchAccountGroupQuotaAssignment(quotas, orgID, accountGroupID)
	if err != nil {
		return usage.AccountGroupQuota{}, false, fmt.Errorf("quota assignment for organization %s and account group %s cannot be matched because the match is ambiguous: %w", orgID, accountGroupID, err)
	}
	if !found {
		return usage.AccountGroupQuota{}, false, nil
	}
	if orgVerified {
		return assignment, true, nil
	}

	accountGroupOrgID, err := accountGroupOrganizationID(apiClient, accountGroupID)
	if err != nil {
		return usage.AccountGroupQuota{}, false, fmt.Errorf("quota assignment for organization %s and account group %s cannot be matched because organization ownership could not be verified: %w", orgID, accountGroupID, err)
	}
	if accountGroupOrgID != orgID {
		return usage.AccountGroupQuota{}, false, nil
	}
	return assignment, true, nil
}

func findAccountGroupQuotaAssignment(quotas *usage.Quotas, orgID, accountGroupID string) (usage.AccountGroupQuota, bool) {
	assignment, orgVerified, found, err := matchAccountGroupQuotaAssignment(quotas, orgID, accountGroupID)
	if err != nil || !found || !orgVerified {
		return usage.AccountGroupQuota{}, false
	}
	return assignment, true
}

func matchAccountGroupQuotaAssignment(quotas *usage.Quotas, orgID, accountGroupID string) (usage.AccountGroupQuota, bool, bool, error) {
	if quotas == nil {
		return usage.AccountGroupQuota{}, false, false, nil
	}

	var verified []usage.AccountGroupQuota
	var unverified []usage.AccountGroupQuota
	for _, quota := range quotas.GetQuotas() {
		quotaOrgID, orgKnown := accountGroupQuotaOrganizationID(quota)
		for _, assignment := range quota.GetAccountGroupQuotas() {
			if assignment.GetAid() != accountGroupID {
				continue
			}
			if orgKnown {
				if quotaOrgID == orgID {
					verified = append(verified, assignment)
				}
				continue
			}
			unverified = append(unverified, assignment)
		}
	}
	if len(verified)+len(unverified) > 1 {
		return usage.AccountGroupQuota{}, false, false, errAmbiguousAccountGroupQuotaAssignment
	}
	if len(verified) == 1 {
		return verified[0], true, true, nil
	}
	if len(unverified) == 1 {
		return unverified[0], false, true, nil
	}
	return usage.AccountGroupQuota{}, false, false, nil
}

func accountGroupQuotaOrganizationID(quota usage.Quota) (string, bool) {
	organizationQuota, ok := quota.GetOrganizationQuotaOk()
	if !ok || organizationQuota == nil || !organizationQuota.HasOrgId() {
		return "", false
	}
	orgID := organizationQuota.GetOrgId()
	if orgID == "" {
		return "", false
	}
	return orgID, true
}

var (
	errAccountGroupOrganizationOmitted      = errors.New("account group response did not include an organization ID")
	errAmbiguousAccountGroupQuotaAssignment = errors.New("GET /quotas returned multiple matches for this account group")
)

func verifyAccountGroupQuotaOwnership(apiClient *client.APIClient, orgID, accountGroupID string) error {
	got, err := accountGroupOrganizationID(apiClient, accountGroupID)
	if err != nil {
		return fmt.Errorf("quota assignment for organization %s and account group %s cannot be assigned because organization ownership could not be verified: %w", orgID, accountGroupID, err)
	}
	if got != orgID {
		return fmt.Errorf("account group %s belongs to organization %s, not %s", accountGroupID, got, orgID)
	}
	return nil
}

func accountGroupOrganizationID(apiClient *client.APIClient, accountGroupID string) (string, error) {
	orgID, listErr := accountGroupOrganizationIDFromList(apiClient, accountGroupID)
	if listErr == nil {
		return orgID, nil
	}
	// Prefer GET /account-groups when it can confirm the exact group and organization.
	// Use GET /account-groups/{id} only when the list cannot verify ownership.
	orgID, getErr := accountGroupOrganizationIDFromGet(apiClient, accountGroupID)
	if getErr == nil {
		return orgID, nil
	}
	if errors.Is(listErr, errAccountGroupOrganizationOmitted) && errors.Is(getErr, errAccountGroupOrganizationOmitted) {
		return "", errAccountGroupOrganizationOmitted
	}
	if listErr != nil {
		return "", fmt.Errorf("%w: %v", listErr, getErr)
	}
	return "", getErr
}

func accountGroupOrganizationIDFromGet(apiClient *client.APIClient, accountGroupID string) (string, error) {
	resp, httpResp, err := accountGroupsAPI(apiClient).GetAccountGroup(accountGroupID).Execute()
	if err != nil {
		if httpResp != nil && httpResp.StatusCode == http.StatusForbidden {
			return "", fmt.Errorf("unable to verify organization ownership of account group %s: insufficient permissions; GET /account-groups/{id} requires the 'View all account groups settings' permission: %w", accountGroupID, err)
		}
		return "", fmt.Errorf("unable to verify organization ownership of account group %s: %w", accountGroupID, err)
	}
	if resp == nil {
		return "", fmt.Errorf("account group %s response was empty", accountGroupID)
	}
	if resp.HasOrgId() && resp.GetOrgId() != "" {
		return resp.GetOrgId(), nil
	}
	return "", errAccountGroupOrganizationOmitted
}

func accountGroupOrganizationIDFromList(apiClient *client.APIClient, accountGroupID string) (string, error) {
	resp, httpResp, err := accountGroupsAPI(apiClient).GetAccountGroups().Execute()
	if err != nil {
		if httpResp != nil && httpResp.StatusCode == http.StatusForbidden {
			return "", fmt.Errorf("unable to verify organization ownership of account group %s from the account group list: insufficient permissions: %w", accountGroupID, err)
		}
		return "", fmt.Errorf("unable to verify organization ownership of account group %s from the account group list: %w", accountGroupID, err)
	}
	if resp == nil {
		return "", fmt.Errorf("account group list response was empty")
	}
	for _, group := range resp.GetAccountGroups() {
		if group.GetAid() != accountGroupID {
			continue
		}
		if group.HasOrgId() && group.GetOrgId() != "" {
			return group.GetOrgId(), nil
		}
		return "", errAccountGroupOrganizationOmitted
	}
	return "", fmt.Errorf("account group %s was not found in the account group list", accountGroupID)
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
