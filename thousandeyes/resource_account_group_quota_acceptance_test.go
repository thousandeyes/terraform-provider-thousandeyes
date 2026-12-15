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
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/usage"
)

// Fixture values from acceptance_resources/account_group_quota/{basic,update}.tf.
const (
	testAccAccountGroupQuotaCreateValue int64 = 100
	testAccAccountGroupQuotaUpdateValue int64 = 150
	testAccAccountGroupQuotaDriftValue  int64 = 200
)

func TestAccThousandEyesAccountGroupQuota(t *testing.T) {
	testAccRequireQuotaAcceptance(t)
	orgID, aid := testAccAccountGroupQuotaIDs(t)
	testAccPreCheck(t)
	testAccVerifyAccountGroupOrganization(t, orgID, aid)
	snapshot := testAccProtectAccountGroupQuotas(t, orgID, aid)
	testAccRequirePreprovisionedQuota(t, snapshot, aid, testAccAccountGroupQuotaDriftValue)

	var primaryID string
	basic := testAccAccountGroupQuotaConfig("acceptance_resources/account_group_quota/basic.tf")
	updated := testAccAccountGroupQuotaConfig("acceptance_resources/account_group_quota/update.tf")
	removed := testAccAccountGroupQuotaConfig("acceptance_resources/account_group_quota/remove_primary.tf")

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
					resource.TestCheckResourceAttr("thousandeyes_account_group_quota.primary", "value", strconv.FormatInt(testAccAccountGroupQuotaCreateValue, 10)),
					testAccCheckAccountGroupQuotaValue(orgID, aid, testAccAccountGroupQuotaCreateValue),
				),
			},
			{
				RefreshState: true,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("thousandeyes_account_group_quota.primary", "value", strconv.FormatInt(testAccAccountGroupQuotaCreateValue, 10)),
				),
			},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					testAccCheckDependentResourceHasCorrectID("thousandeyes_account_group_quota.primary", "id", &primaryID),
					resource.TestCheckResourceAttr("thousandeyes_account_group_quota.primary", "value", strconv.FormatInt(testAccAccountGroupQuotaUpdateValue, 10)),
					testAccCheckAccountGroupQuotaValue(orgID, aid, testAccAccountGroupQuotaUpdateValue),
				),
			},
			{
				ResourceName:      "thousandeyes_account_group_quota.primary",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: removed,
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
	testAccRequirePreprovisionedQuota(t, snapshot, aid, testAccAccountGroupQuotaDriftValue)
	config := testAccAccountGroupQuotaConfig("acceptance_resources/account_group_quota/basic.tf")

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
					if err := assignAccountGroupQuota(testClient, orgID, aid, testAccAccountGroupQuotaDriftValue); err != nil {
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

	config := testAccAccountGroupQuotaConfig("acceptance_resources/account_group_quota/basic.tf")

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
		t.Fatalf("could not verify account group %s organization: %v", aid, err)
	}
	if got != orgID {
		t.Fatalf("TE_AID %s belongs to organization %s, but TE_ORG_ID is %s", aid, got, orgID)
	}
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

type accountGroupQuotaSnapshot struct {
	orgID       string
	orgQuota    usage.Quota
	hasOrgQuota bool
	values      map[string]*int64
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
}

func testAccRequirePreprovisionedQuota(t *testing.T, snapshot *accountGroupQuotaSnapshot, aid string, needed int64) {
	t.Helper()
	if snapshot == nil || !snapshot.hasOrgQuota {
		t.Fatalf("organization %s has no pre-provisioned organization quota in GET /quotas; account group quota tests require remaining capacity of at least %d", snapshotOrgID(snapshot), needed)
	}
	remaining := quotaRemainingForAccountGroup(snapshot.orgQuota, aid)
	if remaining < needed {
		t.Fatalf("organization %s has remaining account-group quota capacity %d for account group %s; need at least %d. Pre-provision organization quota before running this test", snapshot.orgID, remaining, aid, needed)
	}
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
