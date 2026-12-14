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
)

func TestAccThousandEyesAccountGroupQuota(t *testing.T) {
	orgID := os.Getenv("TE_ORG_ID")
	aid := os.Getenv("TE_AID")
	otherAID := os.Getenv("TE_OTHER_AID")
	if orgID == "" || aid == "" || otherAID == "" {
		t.Skip("TE_ORG_ID, TE_AID, and TE_OTHER_AID must identify an organization and two account groups for quota acceptance tests")
	}

	var primaryID string
	var unrelatedID string
	basic := testAccAccountGroupQuotaConfig("acceptance_resources/account_group_quota/basic.tf")
	updated := testAccAccountGroupQuotaConfig("acceptance_resources/account_group_quota/update.tf")

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: providerFactories,
		CheckDestroy:      testAccCheckAccountGroupQuotaDestroy,
		Steps: []resource.TestStep{
			{
				Config: basic,
				Check: resource.ComposeTestCheckFunc(
					testAccCheckResourceExistsAndStoreID("thousandeyes_account_group_quota.primary", &primaryID),
					testAccCheckResourceExistsAndStoreID("thousandeyes_account_group_quota.unrelated", &unrelatedID),
					resource.TestCheckResourceAttr("thousandeyes_account_group_quota.primary", "organization_id", orgID),
					resource.TestCheckResourceAttr("thousandeyes_account_group_quota.primary", "account_group_id", aid),
					resource.TestCheckResourceAttr("thousandeyes_account_group_quota.primary", "value", "100"),
					resource.TestCheckResourceAttr("thousandeyes_account_group_quota.unrelated", "value", "200"),
					testAccCheckAccountGroupQuotaValue(orgID, aid, 100),
					testAccCheckAccountGroupQuotaValue(orgID, otherAID, 200),
				),
			},
			{
				RefreshState: true,
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("thousandeyes_account_group_quota.primary", "value", "100"),
					resource.TestCheckResourceAttr("thousandeyes_account_group_quota.unrelated", "value", "200"),
				),
			},
			{
				Config: updated,
				Check: resource.ComposeTestCheckFunc(
					testAccCheckDependentResourceHasCorrectID("thousandeyes_account_group_quota.primary", "id", &primaryID),
					testAccCheckDependentResourceHasCorrectID("thousandeyes_account_group_quota.unrelated", "id", &unrelatedID),
					resource.TestCheckResourceAttr("thousandeyes_account_group_quota.primary", "value", "150"),
					testAccCheckAccountGroupQuotaValue(orgID, aid, 150),
					testAccCheckAccountGroupQuotaValue(orgID, otherAID, 200),
				),
			},
			{
				ResourceName:      "thousandeyes_account_group_quota.primary",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: testAccAccountGroupQuotaConfig("acceptance_resources/account_group_quota/remove_primary.tf"),
				Check: resource.ComposeTestCheckFunc(
					func(_ *terraform.State) error { return testAccCheckAccountGroupQuotaAbsent(orgID, aid) },
					testAccCheckAccountGroupQuotaValue(orgID, otherAID, 200),
				),
			},
		},
	})
}

func TestAccThousandEyesAccountGroupQuotaDrift(t *testing.T) {
	orgID := os.Getenv("TE_ORG_ID")
	aid := os.Getenv("TE_AID")
	if orgID == "" || aid == "" || os.Getenv("TE_OTHER_AID") == "" {
		t.Skip("TE_ORG_ID, TE_AID, and TE_OTHER_AID are required")
	}
	config := testAccAccountGroupQuotaConfig("acceptance_resources/account_group_quota/basic.tf")
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: providerFactories,
		CheckDestroy:      testAccCheckAccountGroupQuotaDestroy,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					if err := assignAccountGroupQuota(testClient, orgID, aid, 175); err != nil {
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
	config := fmt.Sprintf(`provider "thousandeyes" {
  token = %s
}

resource "thousandeyes_account_group_quota" "test" {
  organization_id  = %q
  account_group_id = %q
  value            = 100
}
`, strconv.Quote(token), orgID, aid)
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: providerFactories,
		Steps: []resource.TestStep{
			{
				Config:      config,
				ExpectError: regexp.MustCompile("insufficient permissions.*Edit organization and account group quotas"),
			},
		},
	})
}

func testAccAccountGroupQuotaConfig(path string) string {
	content, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	config := string(content)
	config = strings.ReplaceAll(config, "\"TE_ORG_ID\"", strconv.Quote(os.Getenv("TE_ORG_ID")))
	config = strings.ReplaceAll(config, "\"TE_OTHER_AID\"", strconv.Quote(os.Getenv("TE_OTHER_AID")))
	config = strings.ReplaceAll(config, "\"TE_AID\"", strconv.Quote(os.Getenv("TE_AID")))
	return config
}

func testAccCheckAccountGroupQuotaValue(orgID, aid string, expected int64) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		resp, _, err := quotasAPI(testClient).GetQuotas().Execute()
		if err != nil {
			return err
		}
		assignment, ok := findAccountGroupQuotaAssignment(resp, orgID, aid)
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
	if _, ok := findAccountGroupQuotaAssignment(resp, orgID, aid); ok {
		return fmt.Errorf("quota assignment for organization %s and account group %s still exists", orgID, aid)
	}
	return nil
}
