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

// Default fixture values from acceptance_resources/account_group_quota/{basic,update}.tf.
// Live tests raise these when the account group's current assignment or usage is higher,
// because the API rejects a quota below units already consumed.
const (
	testAccAccountGroupQuotaCreateValue int64 = 100
	testAccAccountGroupQuotaUpdateValue int64 = 150
	testAccAccountGroupQuotaDriftValue  int64 = 200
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
	_, values := testAccPrepareAccountGroupQuota(t, orgID, aid, true)

	var primaryID string
	basic := testAccAccountGroupQuotaConfigWithValue("acceptance_resources/account_group_quota/basic.tf", values.create)
	updated := testAccAccountGroupQuotaConfigWithValue("acceptance_resources/account_group_quota/update.tf", values.update)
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
	_, values := testAccPrepareAccountGroupQuota(t, orgID, aid, true)
	config := testAccAccountGroupQuotaConfigWithValue("acceptance_resources/account_group_quota/basic.tf", values.create)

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

	config := testAccAccountGroupQuotaConfig("acceptance_resources/account_group_quota/basic.tf")

	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			testAccPrepareAccountGroupQuota(t, orgID, aid, false)
			t.Setenv("TE_TOKEN", token)
		},
		ProviderFactories: providerFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				// Create reads GET /quotas first. A token without quota-edit usually 403s
				// there with the quota-edit message. If GET /quotas omits orgId, create
				// falls back to the Account Groups API and the error names that permission.
				ExpectError: regexp.MustCompile("insufficient permissions"),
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

func testAccAccountGroupQuotaConfigWithValue(path string, value int64) string {
	config := testAccAccountGroupQuotaConfig(path)
	return regexp.MustCompile(`(?m)^\s*value\s*=\s*\d+\s*$`).ReplaceAllString(config, fmt.Sprintf("  value            = %d", value))
}

type accountGroupQuotaSnapshot struct {
	orgID       string
	aid         string
	orgQuota    usage.Quota
	hasOrgQuota bool
	original    *int64
	armed       bool
}

func testAccPrepareAccountGroupQuota(t *testing.T, orgID, aid string, requireCapacity bool) (*accountGroupQuotaSnapshot, testAccAccountGroupQuotaValues) {
	t.Helper()
	testAccVerifyAccountGroupOrganization(t, orgID, aid)
	snapshot := testAccSnapshotAccountGroupQuota(t, orgID, aid)
	values := testAccChooseAccountGroupQuotaValues(t, snapshot, aid)
	if requireCapacity {
		testAccRequirePreprovisionedQuota(t, snapshot, aid, values.drift)
	}
	snapshot.armCleanup(t)
	return snapshot, values
}

func testAccChooseAccountGroupQuotaValues(t *testing.T, snapshot *accountGroupQuotaSnapshot, aid string) testAccAccountGroupQuotaValues {
	t.Helper()
	create := testAccAccountGroupQuotaCreateValue
	if snapshot != nil && snapshot.original != nil && *snapshot.original > create {
		create = *snapshot.original
	}
	if used := testAccAccountGroupCloudUnitsUsed(t, aid); used > create {
		create = used
	}
	return testAccAccountGroupQuotaValues{
		create: create,
		update: create + (testAccAccountGroupQuotaUpdateValue - testAccAccountGroupQuotaCreateValue),
		drift:  create + (testAccAccountGroupQuotaDriftValue - testAccAccountGroupQuotaCreateValue),
	}
}

func testAccAccountGroupCloudUnitsUsed(t *testing.T, aid string) int64 {
	t.Helper()
	if testClient == nil || aid == "" {
		return 0
	}
	resp, _, err := (*usage.UsageAPIService)(&testClient.Common).GetUsage().Aid(aid).Execute()
	if err != nil || resp == nil || !resp.HasUsage() {
		return 0
	}
	details := resp.GetUsage()
	var floor int64
	if details.HasCloudUnitsUsed() && details.GetCloudUnitsUsed() > floor {
		floor = details.GetCloudUnitsUsed()
	}
	if details.HasCloudUnitsProjected() && details.GetCloudUnitsProjected() > floor {
		floor = details.GetCloudUnitsProjected()
	}
	return floor
}

func testAccSnapshotAccountGroupQuota(t *testing.T, orgID, aid string) *accountGroupQuotaSnapshot {
	t.Helper()
	if testClient == nil {
		t.Fatal("test client is not configured")
	}
	resp, _, err := quotasAPI(testClient).GetQuotas().Execute()
	if err != nil {
		t.Fatalf("failed to snapshot account group quotas: %v", err)
	}

	snapshot := &accountGroupQuotaSnapshot{
		orgID: orgID,
		aid:   aid,
	}
	if quota, ok := findOrganizationQuota(resp, orgID); ok {
		snapshot.orgQuota = quota
		snapshot.hasOrgQuota = true
	}
	assignment, found, lookupErr := lookupAccountGroupQuotaAssignment(testClient, resp, orgID, aid)
	if lookupErr != nil {
		t.Fatalf("failed to snapshot quota for account group %s: %v", aid, lookupErr)
	}
	if found && !assignment.HasValue() {
		t.Fatalf("quota assignment for organization %s and account group %s exists but has no value; refusing to treat it as absent", orgID, aid)
	}
	if found {
		value := assignment.GetValue()
		snapshot.original = &value
	}
	return snapshot
}

func (s *accountGroupQuotaSnapshot) armCleanup(t *testing.T) {
	t.Helper()
	if s == nil {
		return
	}
	s.armed = true
	t.Cleanup(func() {
		s.restore(t)
	})
}

func (s *accountGroupQuotaSnapshot) restore(t *testing.T) {
	t.Helper()
	if s == nil || !s.armed || testClient == nil {
		return
	}
	current, found, err := readAccountGroupQuotaAssignment(s.orgID, s.aid)
	if err != nil {
		t.Errorf("failed to read quota for account group %s before restore: %v", s.aid, err)
		return
	}
	if accountGroupQuotaMatchesSnapshot(found, current, s.original) {
		return
	}
	if s.original == nil {
		if err := unassignAccountGroupQuota(testClient, s.orgID, s.aid); err != nil {
			t.Errorf("failed to restore absent quota for account group %s: %v", s.aid, err)
		}
		return
	}
	if err := assignAccountGroupQuota(testClient, s.orgID, s.aid, *s.original); err != nil {
		t.Errorf("failed to restore quota %d for account group %s: %v", *s.original, s.aid, err)
	}
}

func readAccountGroupQuotaAssignment(orgID, aid string) (*int64, bool, error) {
	resp, _, err := quotasAPI(testClient).GetQuotas().Execute()
	if err != nil {
		return nil, false, err
	}
	assignment, found, lookupErr := lookupAccountGroupQuotaAssignment(testClient, resp, orgID, aid)
	if lookupErr != nil {
		return nil, false, lookupErr
	}
	if !found {
		return nil, false, nil
	}
	if !assignment.HasValue() {
		return nil, true, nil
	}
	value := assignment.GetValue()
	return &value, true, nil
}

func accountGroupQuotaMatchesSnapshot(found bool, current *int64, original *int64) bool {
	if !found {
		return original == nil
	}
	if original == nil || current == nil {
		return false
	}
	return *current == *original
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
