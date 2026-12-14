package thousandeyes

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/client"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/usage"
)

type testAccAccountGroupQuotaValues struct {
	create int64
	update int64
	drift  int64
}

func TestAccThousandEyesAccountGroupQuota(t *testing.T) {
	testAccRequireQuotaAcceptance(t)
	orgID, aid := testAccAccountGroupQuotaIDs(t)
	testAccPreCheck(t)
	testAccVerifyAccountGroupOrganization(t, orgID, aid)
	snapshot := testAccProtectAccountGroupQuotas(t, orgID, aid)
	testAccEnsureOrganizationQuota(t, snapshot, aid)
	minValue := testAccMustProbeAccountGroupQuota(t, &orgID, snapshot, aid)
	values := testAccMustChooseAccountGroupQuotaValues(t, snapshot, aid, minValue)

	var primaryID string
	basic := testAccAccountGroupQuotaResourceConfig(orgID, aid, values.create)
	updated := testAccAccountGroupQuotaResourceConfig(orgID, aid, values.update)

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: providerFactories,
		CheckDestroy:      testAccCheckAccountGroupQuotaDestroy,
		Steps: []resource.TestStep{
			{
				Config: basic,
				Check: resource.ComposeTestCheckFunc(
					testAccCheckResourceExistsAndStoreID("thousandeyes_account_group_quota.primary", &primaryID),
					resource.TestCheckResourceAttr("thousandeyes_account_group_quota.primary", "organization_id", orgID),
					resource.TestCheckResourceAttr("thousandeyes_account_group_quota.primary", "account_group_id", aid),
					resource.TestCheckResourceAttr("thousandeyes_account_group_quota.primary", "value", strconv.FormatInt(values.create, 10)),
					testAccCheckAccountGroupQuotaValue(orgID, aid, values.create),
				),
			},
			{
				RefreshState: true,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("thousandeyes_account_group_quota.primary", "value", strconv.FormatInt(values.create, 10)),
				),
			},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					testAccCheckDependentResourceHasCorrectID("thousandeyes_account_group_quota.primary", "id", &primaryID),
					resource.TestCheckResourceAttr("thousandeyes_account_group_quota.primary", "value", strconv.FormatInt(values.update, 10)),
					testAccCheckAccountGroupQuotaValue(orgID, aid, values.update),
				),
			},
			{
				ResourceName:      "thousandeyes_account_group_quota.primary",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: "# Omit thousandeyes_account_group_quota.primary so Terraform destroys it.\n",
				Check: resource.ComposeTestCheckFunc(
					func(_ *terraform.State) error { return testAccCheckAccountGroupQuotaAbsent(orgID, aid) },
					testAccCheckNoManagedAccountGroupQuota("thousandeyes_account_group_quota.primary"),
				),
			},
		},
	})
}

func TestAccThousandEyesAccountGroupQuotaDrift(t *testing.T) {
	testAccRequireQuotaAcceptance(t)
	orgID, aid := testAccAccountGroupQuotaIDs(t)
	testAccPreCheck(t)
	testAccVerifyAccountGroupOrganization(t, orgID, aid)
	snapshot := testAccProtectAccountGroupQuotas(t, orgID, aid)
	testAccEnsureOrganizationQuota(t, snapshot, aid)
	minValue := testAccMustProbeAccountGroupQuota(t, &orgID, snapshot, aid)
	values := testAccMustChooseAccountGroupQuotaValues(t, snapshot, aid, minValue)
	config := testAccAccountGroupQuotaResourceConfig(orgID, aid, values.create)

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: providerFactories,
		CheckDestroy:      testAccCheckAccountGroupQuotaDestroy,
		Steps: []resource.TestStep{
			{
				Config: config,
			},
			{
				PreConfig: func() {
					if err := assignAccountGroupQuota(testClient, orgID, aid, values.drift); err != nil {
						t.Fatalf("failed to introduce quota drift: %v", err)
					}
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestAccThousandEyesAccountGroupQuotaInsufficientPermissions(t *testing.T) {
	token := os.Getenv("TE_READONLY_TOKEN")
	orgID := os.Getenv("TE_ORG_ID")
	aid := os.Getenv("TE_AID")
	if token == "" {
		t.Skip("TE_READONLY_TOKEN must be set to a token without quota-management permission")
	}
	if orgID == "" || aid == "" {
		t.Skip("TE_ORG_ID and TE_AID are required")
	}

	config := fmt.Sprintf(`resource "thousandeyes_account_group_quota" "test" {
  organization_id  = %q
  account_group_id = %q
  value            = 1
}
`, orgID, aid)

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			testAccProtectAccountGroupQuotas(t, orgID, aid)
			t.Setenv("TE_TOKEN", token)
		},
		ProviderFactories: providerFactories,
		Steps: []resource.TestStep{
			{
				Config:      config,
				ExpectError: regexp.MustCompile("insufficient permissions.*Edit organization and account group quotas"),
			},
		},
	})
}

func testAccRequireQuotaAcceptance(t *testing.T) {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}
}

func testAccAccountGroupQuotaIDs(t *testing.T) (string, string) {
	t.Helper()
	orgID := os.Getenv("TE_ORG_ID")
	aid := os.Getenv("TE_AID")
	if orgID == "" || aid == "" {
		t.Skip("TE_ORG_ID and TE_AID must identify the Terraform providers organization and account group")
	}
	return orgID, aid
}

func testAccVerifyAccountGroupOrganization(t *testing.T, orgID, aid string) {
	t.Helper()
	got, err := accountGroupOrganizationID(testClient, aid)
	if err != nil {
		t.Logf("could not verify account group %s organization: %v", aid, err)
		return
	}
	if got != orgID {
		t.Fatalf("TE_AID %s belongs to organization %s, but TE_ORG_ID is %s", aid, got, orgID)
	}
}

func testAccMustProbeAccountGroupQuota(t *testing.T, orgID *string, snapshot *accountGroupQuotaSnapshot, aid string) int64 {
	t.Helper()
	if orgID == nil {
		t.Fatal("organization ID is required")
	}
	remaining := int64(0)
	if snapshot != nil && snapshot.hasOrgQuota {
		remaining = quotaRemainingForAccountGroup(snapshot.orgQuota, aid)
	}
	value, usedOrg, err := testAccTryAssignAccountGroupQuota(t, *orgID, aid, remaining, snapshot)
	if err != nil {
		t.Fatalf("account group %s in organization %s rejected quota assignment: %v", aid, *orgID, err)
	}
	if usedOrg != "" && usedOrg != *orgID {
		t.Logf("using organization %s from a successful quota assignment instead of %s", usedOrg, *orgID)
		*orgID = usedOrg
	}
	t.Logf("using account group %s in organization %s with probe quota %d", aid, *orgID, value)
	return value
}

func testAccTryAssignAccountGroupQuota(t *testing.T, orgID, aid string, remaining int64, snapshot *accountGroupQuotaSnapshot) (int64, string, error) {
	t.Helper()
	values := testAccQuotaProbeValues(remaining, snapshot, aid)
	var lastErr error
	for _, value := range values {
		if err := assignAccountGroupQuota(testClient, orgID, aid, value); err == nil {
			if unassignErr := unassignAccountGroupQuota(testClient, orgID, aid); unassignErr != nil {
				t.Logf("failed to remove probe quota for account group %s: %v", aid, unassignErr)
			}
			return value, orgID, nil
		} else {
			lastErr = err
		}
		if err := assignAccountGroupQuotaWithoutOrgID(testClient, aid, value); err == nil {
			usedOrg := orgIDFromAssignedAccountGroup(aid)
			if unassignErr := unassignAccountGroupQuotaWithoutOrgID(testClient, aid); unassignErr != nil {
				t.Logf("failed to remove probe quota assigned without orgId: %v", unassignErr)
			}
			if usedOrg == "" {
				usedOrg = orgID
			}
			return value, usedOrg, nil
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no probe values were attempted")
	}
	return 0, "", lastErr
}

func testAccQuotaProbeValues(remaining int64, snapshot *accountGroupQuotaSnapshot, aid string) []int64 {
	seen := map[int64]struct{}{}
	var values []int64
	add := func(value int64) {
		if value < 1 {
			return
		}
		if _, ok := seen[value]; ok {
			return
		}
		seen[value] = struct{}{}
		values = append(values, value)
	}
	if snapshot != nil {
		if current := snapshot.values[aid]; current != nil {
			add(*current)
			add(*current + 1)
		}
	}
	add(1)
	add(12000)
	if remaining > 0 {
		add(remaining)
	}
	return values
}

func orgIDFromAssignedAccountGroup(aid string) string {
	resp, _, err := quotasAPI(testClient).GetQuotas().Execute()
	if err != nil || resp == nil {
		return ""
	}
	for _, quota := range resp.GetQuotas() {
		for _, assignment := range quota.GetAccountGroupQuotas() {
			if assignment.GetAid() != aid {
				continue
			}
			if orgID, ok := accountGroupQuotaOrganizationID(quota); ok {
				return orgID
			}
		}
	}
	return ""
}

func testAccAccountGroupQuotaResourceConfig(orgID, aid string, value int64) string {
	return fmt.Sprintf(`resource "thousandeyes_account_group_quota" "primary" {
  organization_id  = %q
  account_group_id = %q
  value            = %d
}
`, orgID, aid, value)
}

func testAccAccountGroupQuotaConfig(path string) string {
	content, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	config := string(content)
	config = strings.ReplaceAll(config, "\"TE_ORG_ID\"", strconv.Quote(os.Getenv("TE_ORG_ID")))
	config = strings.ReplaceAll(config, "\"TE_AID\"", strconv.Quote(os.Getenv("TE_AID")))
	return config
}

const testAccTemporaryOrganizationQuota int64 = 1000000

type accountGroupQuotaSnapshot struct {
	orgID            string
	orgQuota         usage.Quota
	hasOrgQuota      bool
	originalOrgQuota *int64
	restoreOrgQuota  bool
	values           map[string]*int64
}

func testAccProtectAccountGroupQuotas(t *testing.T, orgID string, accountGroupIDs ...string) *accountGroupQuotaSnapshot {
	t.Helper()
	if testClient == nil {
		t.Fatal("test client is not configured")
	}
	resp, _, err := quotasAPI(testClient).GetQuotas().Execute()
	if err != nil {
		t.Fatalf("failed to snapshot account group quotas: %v", err)
	}

	snapshot := &accountGroupQuotaSnapshot{
		orgID:  orgID,
		values: make(map[string]*int64, len(accountGroupIDs)),
	}
	if quota, ok := findOrganizationQuota(resp, orgID); ok {
		snapshot.orgQuota = quota
		snapshot.hasOrgQuota = true
	} else if quota, ok := findUnverifiedOrganizationQuota(resp); ok {
		snapshot.orgQuota = quota
		snapshot.hasOrgQuota = true
	}
	for _, accountGroupID := range accountGroupIDs {
		if accountGroupID == "" {
			continue
		}
		assignment, found, lookupErr := lookupAccountGroupQuotaAssignment(testClient, resp, orgID, accountGroupID)
		if lookupErr != nil {
			t.Fatalf("failed to snapshot quota for account group %s: %v", accountGroupID, lookupErr)
		}
		if found && assignment.HasValue() {
			value := assignment.GetValue()
			snapshot.values[accountGroupID] = &value
			continue
		}
		snapshot.values[accountGroupID] = nil
	}
	t.Cleanup(func() {
		snapshot.restore(t)
	})
	return snapshot
}

func (s *accountGroupQuotaSnapshot) restore(t *testing.T) {
	t.Helper()
	if s == nil || testClient == nil {
		return
	}
	for accountGroupID, value := range s.values {
		if value == nil {
			if err := unassignAccountGroupQuota(testClient, s.orgID, accountGroupID); err != nil {
				t.Errorf("failed to restore absent quota for account group %s: %v", accountGroupID, err)
			}
			continue
		}
		if err := assignAccountGroupQuota(testClient, s.orgID, accountGroupID, *value); err != nil {
			t.Errorf("failed to restore quota %d for account group %s: %v", *value, accountGroupID, err)
		}
	}
	if !s.restoreOrgQuota {
		return
	}
	if s.originalOrgQuota == nil {
		if err := unassignOrganizationQuota(testClient, s.orgID); err != nil {
			t.Errorf("failed to remove temporary organization quota for %s: %v", s.orgID, err)
		}
		return
	}
	if err := assignOrganizationQuota(testClient, s.orgID, *s.originalOrgQuota); err != nil {
		t.Errorf("failed to restore organization quota %d for %s: %v", *s.originalOrgQuota, s.orgID, err)
	}
}

func testAccEnsureOrganizationQuota(t *testing.T, snapshot *accountGroupQuotaSnapshot, aid string) {
	t.Helper()
	if snapshot == nil {
		t.Fatal("quota snapshot is required")
	}
	if snapshot.hasOrgQuota && quotaRemainingForAccountGroup(snapshot.orgQuota, aid) >= 2 {
		return
	}

	if snapshot.hasOrgQuota {
		if orgQuota, ok := snapshot.orgQuota.GetOrganizationQuotaOk(); ok && orgQuota != nil {
			value := orgQuota.GetValue()
			snapshot.originalOrgQuota = &value
		}
	}

	otherAssigned := int64(0)
	if snapshot.hasOrgQuota {
		remaining := quotaRemainingForAccountGroup(snapshot.orgQuota, aid)
		if orgQuota, ok := snapshot.orgQuota.GetOrganizationQuotaOk(); ok && orgQuota != nil {
			otherAssigned = orgQuota.GetValue() - remaining
			if otherAssigned < 0 {
				otherAssigned = 0
			}
		}
	}
	needed := otherAssigned + testAccTemporaryOrganizationQuota
	if err := assignOrganizationQuota(testClient, snapshot.orgID, needed); err != nil {
		t.Fatalf("failed to assign a temporary organization quota of %d for %s: %v", needed, snapshot.orgID, err)
	}
	snapshot.restoreOrgQuota = true
	snapshot.reloadOrgQuota(t, needed)
	t.Logf("assigned temporary organization quota %d for %s; original will be restored after the test", needed, snapshot.orgID)
}

func (s *accountGroupQuotaSnapshot) reloadOrgQuota(t *testing.T, fallbackValue int64) {
	t.Helper()
	resp, _, err := quotasAPI(testClient).GetQuotas().Execute()
	if err != nil {
		t.Fatalf("failed to reload organization quotas: %v", err)
	}
	if quota, ok := findOrganizationQuota(resp, s.orgID); ok {
		s.orgQuota = quota
		s.hasOrgQuota = true
		return
	}
	if quota, ok := findUnverifiedOrganizationQuota(resp); ok {
		s.orgQuota = quota
		s.hasOrgQuota = true
		return
	}
	orgQuota := usage.NewOrganizationQuota(fallbackValue)
	orgQuota.SetOrgId(s.orgID)
	s.orgQuota = usage.Quota{OrganizationQuota: orgQuota}
	s.hasOrgQuota = true
}

func assignOrganizationQuota(apiClient *client.APIClient, orgID string, value int64) error {
	orgQuota := usage.NewOrganizationQuota(value)
	orgQuota.SetOrgId(orgID)
	body := usage.QuotasAssignRequest{
		Organizations: []usage.OrganizationQuota{*orgQuota},
	}
	_, httpResp, err := quotasAPI(apiClient).AssignOrganizationsQuotas().QuotasAssignRequest(body).Execute()
	if err != nil {
		return quotaAPIError("assign organization", httpResp, err)
	}
	return nil
}

func unassignOrganizationQuota(apiClient *client.APIClient, orgID string) error {
	body := usage.QuotasUnassign{Organizations: []string{orgID}}
	response, err := quotasAPI(apiClient).UnassignOrganizationsQuotas().QuotasUnassign(body).Execute()
	if err != nil {
		if quotaAssignmentAlreadyRemoved(response) {
			return nil
		}
		return quotaAPIError("remove organization", response, err)
	}
	return nil
}

func testAccMustChooseAccountGroupQuotaValues(t *testing.T, snapshot *accountGroupQuotaSnapshot, aid string, minValue int64) testAccAccountGroupQuotaValues {
	t.Helper()
	if snapshot == nil || !snapshot.hasOrgQuota {
		t.Fatalf("organization %s has no organization quota after setup", snapshotOrgID(snapshot))
	}
	remaining := quotaRemainingForAccountGroup(snapshot.orgQuota, aid)
	current := snapshot.values[aid]
	if minValue > 0 && (current == nil || *current < minValue) {
		value := minValue
		current = &value
	}
	create, update, drift, ok := chooseAccountGroupQuotaTestValues(remaining, current)
	if !ok {
		t.Fatalf("organization %s has remaining account-group quota capacity %d; need at least 2 units to assign and update a quota", snapshot.orgID, remaining)
	}
	t.Logf("using account group quota test values create=%d update=%d drift=%d (remaining=%d min=%d)", create, update, drift, remaining, minValue)
	return testAccAccountGroupQuotaValues{create: create, update: update, drift: drift}
}

func snapshotOrgID(snapshot *accountGroupQuotaSnapshot) string {
	if snapshot == nil {
		return ""
	}
	return snapshot.orgID
}

func findOrganizationQuota(quotas *usage.Quotas, orgID string) (usage.Quota, bool) {
	if quotas == nil {
		return usage.Quota{}, false
	}
	for _, quota := range quotas.GetQuotas() {
		quotaOrgID, ok := accountGroupQuotaOrganizationID(quota)
		if !ok || quotaOrgID != orgID || !quota.HasOrganizationQuota() {
			continue
		}
		return quota, true
	}
	return usage.Quota{}, false
}

func findUnverifiedOrganizationQuota(quotas *usage.Quotas) (usage.Quota, bool) {
	if quotas == nil {
		return usage.Quota{}, false
	}
	var found usage.Quota
	count := 0
	for _, quota := range quotas.GetQuotas() {
		if _, ok := accountGroupQuotaOrganizationID(quota); ok || !quota.HasOrganizationQuota() {
			continue
		}
		found = quota
		count++
	}
	if count == 1 {
		return found, true
	}
	return usage.Quota{}, false
}

func quotaRemainingForAccountGroup(quota usage.Quota, accountGroupID string) int64 {
	orgQuota, ok := quota.GetOrganizationQuotaOk()
	if !ok || orgQuota == nil {
		return 0
	}
	remaining := orgQuota.GetValue()
	for _, assignment := range quota.GetAccountGroupQuotas() {
		if assignment.GetAid() == accountGroupID {
			continue
		}
		if assignment.HasValue() {
			remaining -= assignment.GetValue()
		}
	}
	if remaining < 0 {
		return 0
	}
	return remaining
}

func chooseAccountGroupQuotaTestValues(remaining int64, current *int64) (create, update, drift int64, ok bool) {
	min := int64(1)
	if current != nil && *current > 1 {
		min = *current
	}
	if remaining < min+1 {
		if remaining >= 2 && min <= 1 {
			return 1, 2, 2, true
		}
		return 0, 0, 0, false
	}
	if remaining >= min+2 {
		return min, min + 1, min + 2, true
	}
	return min, min + 1, min + 1, true
}

func assignAccountGroupQuotaWithoutOrgID(apiClient *client.APIClient, accountGroupID string, value int64) error {
	return assignAccountGroupQuota(apiClient, "", accountGroupID, value)
}

func unassignAccountGroupQuotaWithoutOrgID(apiClient *client.APIClient, accountGroupID string) error {
	body := usage.OrganizationsQuotasUnassign{
		Organizations: []usage.OrganizationQuotaUnassignment{{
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

func testAccCheckAccountGroupQuotaValue(orgID, aid string, expected int64) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		resp, _, err := quotasAPI(testClient).GetQuotas().Execute()
		if err != nil {
			return err
		}
		assignment, ok, err := lookupAccountGroupQuotaAssignment(testClient, resp, orgID, aid)
		if err != nil {
			return err
		}
		if !ok || !assignment.HasValue() || assignment.GetValue() != expected {
			return fmt.Errorf("quota assignment for organization %s and account group %s did not have value %d", orgID, aid, expected)
		}
		return nil
	}
}

func testAccCheckAccountGroupQuotaDestroy(s *terraform.State) error {
	for _, resourceState := range s.RootModule().Resources {
		if resourceState.Type != "thousandeyes_account_group_quota" {
			continue
		}
		orgID, aid, err := parseAccountGroupQuotaID(resourceState.Primary.ID)
		if err != nil {
			return err
		}
		if err := testAccCheckAccountGroupQuotaAbsent(orgID, aid); err != nil {
			return err
		}
	}
	return nil
}

func testAccCheckAccountGroupQuotaAbsent(orgID, aid string) error {
	resp, _, err := quotasAPI(testClient).GetQuotas().Execute()
	if err != nil {
		return err
	}
	_, ok, lookupErr := lookupAccountGroupQuotaAssignment(testClient, resp, orgID, aid)
	if lookupErr != nil {
		return lookupErr
	}
	if ok {
		return fmt.Errorf("quota assignment for organization %s and account group %s still exists", orgID, aid)
	}
	return nil
}

func testAccCheckNoManagedAccountGroupQuota(name string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		if _, ok := s.RootModule().Resources[name]; ok {
			return fmt.Errorf("expected %s to be removed from state", name)
		}
		return nil
	}
}
