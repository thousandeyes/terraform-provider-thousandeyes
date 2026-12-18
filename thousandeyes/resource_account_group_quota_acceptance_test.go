package thousandeyes

import (
	"fmt"
	"maps"
	"math"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/require"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/administrative"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/client"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/usage"
)

const (
	testAccQuotaDataSourceName = "data.thousandeyes_account_group.primary"
	testAccQuotaResourceName   = "thousandeyes_account_group_quota.primary"
	testAccQuotaBasicFixture   = "acceptance_resources/account_group_quota/basic.tf"
)

func TestAccThousandEyesAccountGroupQuota(t *testing.T) {
	groupName, baseValue := testAccQuotaPreCheck(t, "TE_TOKEN")
	testAccRunQuotaCase(t, testAccQuotaLifecycle(t, groupName, baseValue))
}

func testAccQuotaLifecycle(t *testing.T, groupName string, baseValue int64) resource.TestCase {
	t.Helper()
	apiClient := testClient
	group := testAccQuotaLookupAccountGroup(t, apiClient, groupName)
	orgID, aid := group.GetOrgId(), group.GetAid()
	snapshot := testAccPrepareAccountGroupQuota(t, orgID, aid, baseValue)
	values := snapshot.values
	basic := testAccAccountGroupQuotaConfigWithValue(values.create)
	updated := testAccAccountGroupQuotaConfigWithValue(values.update)
	removed := testAccAccountGroupQuotaConfig("acceptance_resources/account_group_quota/remove_primary.tf")

	checkUnrelated := func(_ *terraform.State) error { return snapshot.checkUnrelated(apiClient) }
	checkQuota := func(value int64) resource.TestCheckFunc {
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(testAccQuotaDataSourceName, "name", groupName),
			resource.TestCheckResourceAttr(testAccQuotaDataSourceName, "aid", aid),
			resource.TestCheckResourceAttr(testAccQuotaDataSourceName, "org_id", orgID),
			resource.TestCheckResourceAttr(testAccQuotaDataSourceName, "organization_name", group.GetOrganizationName()),
			resource.TestCheckResourceAttr(testAccQuotaResourceName, "id", accountGroupQuotaID(orgID, aid)),
			resource.TestCheckResourceAttr(testAccQuotaResourceName, "organization_id", orgID),
			resource.TestCheckResourceAttr(testAccQuotaResourceName, "account_group_id", aid),
			resource.TestCheckResourceAttr(testAccQuotaResourceName, "value", strconv.FormatInt(value, 10)),
			testAccCheckAccountGroupQuotaValue(orgID, aid, value),
			checkUnrelated,
		)
	}

	return resource.TestCase{
		ProviderFactories: providerFactories,
		CheckDestroy:      testAccCheckAccountGroupQuotaDestroy,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					require.NoError(t, snapshot.checkOriginal(apiClient))
					require.NoError(t, snapshot.checkUnrelated(apiClient))
					snapshot.armCleanup(t, apiClient)
					if snapshot.original != nil {
						// Start absent so create exercises a new assignment.
						require.NoError(t, unassignAccountGroupQuota(apiClient, orgID, aid))
						require.NoError(t, testAccCheckAccountGroupQuotaAbsent(orgID, aid))
						require.NoError(t, snapshot.checkUnrelated(apiClient))
					}
				},
				Config: basic,
				Check:  checkQuota(values.create),
			},
			{
				RefreshState: true,
				Check:        checkQuota(values.create),
			},
			{
				Config: updated,
				Check:  checkQuota(values.update),
			},
			{
				ResourceName:      testAccQuotaResourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				PreConfig: func() {
					require.NoError(t, assignAccountGroupQuota(apiClient, orgID, aid, values.drift))
					require.NoError(t, testAccCheckAccountGroupQuotaValue(orgID, aid, values.drift)(nil))
					require.NoError(t, snapshot.checkUnrelated(apiClient))
				},
				Config:             updated,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: updated,
				Check:  checkQuota(values.update),
			},
			{
				Config: removed,
				Check: resource.ComposeTestCheckFunc(
					func(_ *terraform.State) error { return testAccCheckAccountGroupQuotaAbsent(orgID, aid) },
					testAccCheckNoManagedAccountGroupQuota(testAccQuotaResourceName),
					checkUnrelated,
				),
			},
		},
	}
}

func TestAccThousandEyesAccountGroupQuotaInsufficientPermissions(t *testing.T) {
	groupName, baseValue := testAccQuotaPreCheck(t, "TE_READONLY_TOKEN")
	testAccRunQuotaCase(t, testAccQuotaInsufficientPermissions(t, groupName, baseValue))
}

func testAccQuotaInsufficientPermissions(t *testing.T, groupName string, baseValue int64) resource.TestCase {
	t.Helper()
	testAccQuotaLookupAccountGroup(t, testClient, groupName)
	// Verify denial before Terraform attempts create so a mistakenly privileged
	// token cannot modify the staging quota.
	_, response, err := quotasAPI(testClient).GetQuotas().Execute()
	require.Error(t, err, "TE_READONLY_TOKEN must not be able to read quotas")
	require.NotNil(t, response, "expected a quota API response")
	require.Equal(t, http.StatusForbidden, response.StatusCode, "TE_READONLY_TOKEN must be valid but lack the quota-management permission")

	return resource.TestCase{
		ProviderFactories: providerFactories,
		Steps: []resource.TestStep{
			{
				Config:      testAccAccountGroupQuotaConfigWithValue(baseValue),
				ExpectError: regexp.MustCompile(`(?s)unable to read ThousandEyes account group quota:\W+insufficient\W+permissions;.*Edit\W+organization\W+and\W+account\W+group\W+quotas`),
			},
		},
	}
}

func testAccQuotaPreCheck(t *testing.T, tokenEnv string) (string, int64) {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}
	token := os.Getenv(tokenEnv)
	require.NotEmpty(t, strings.TrimSpace(token), "%s is required for quota acceptance", tokenEnv)
	require.NotEmpty(t, strings.TrimSpace(os.Getenv("TE_API_ENDPOINT")), "TE_API_ENDPOINT is required for quota acceptance")
	groupName := os.Getenv("TE_ACCOUNT_GROUP_NAME")
	require.NotEmpty(t, strings.TrimSpace(groupName), "TE_ACCOUNT_GROUP_NAME is required for quota acceptance")
	baseValue, err := strconv.ParseInt(os.Getenv("TE_QUOTA_BASE_VALUE"), 10, strconv.IntSize)
	require.NoError(t, err, "TE_QUOTA_BASE_VALUE must be an integer")
	require.GreaterOrEqual(t, baseValue, int64(0), "TE_QUOTA_BASE_VALUE cannot be negative")
	t.Setenv("TE_TOKEN", token)
	t.Setenv("TE_AID", "")
	t.Setenv("TF_VAR_quota_account_group_name", groupName)
	testAccPreCheck(t)
	return groupName, baseValue
}

func testAccRunQuotaCase(t *testing.T, testCase resource.TestCase) {
	t.Helper()
	// The fixtures are already loaded, so the SDK needn't symlink any files.
	t.Chdir(t.TempDir())
	resource.Test(t, testCase)
}

// Resolve the fixture independently for API preflight, verification, and cleanup.
// Terraform itself gets both quota IDs from the data source in the HCL fixture.
func testAccQuotaLookupAccountGroup(t *testing.T, apiClient *client.APIClient, groupName string) administrative.AccountGroupInfo {
	t.Helper()
	resp, _, err := accountGroupsAPI(apiClient).GetAccountGroups().Execute()
	require.NoError(t, err, "could not list account groups")
	var matches []administrative.AccountGroupInfo
	for _, group := range resp.GetAccountGroups() {
		if group.GetAccountGroupName() == groupName {
			matches = append(matches, group)
		}
	}
	require.Len(t, matches, 1, "expected one account group named %q", groupName)
	group := matches[0]
	require.NotEmpty(t, group.GetAid(), "account group is missing aid")
	require.NotEmpty(t, group.GetOrgId(), "account group is missing orgId")
	require.NotEmpty(t, group.GetOrganizationName(), "account group is missing organizationName")
	return group
}

type testAccAccountGroupQuotaValues struct {
	create int64
	update int64
	drift  int64
}

func testAccAccountGroupQuotaConfig(path string) string {
	content, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	return string(content)
}

func testAccAccountGroupQuotaConfigWithValue(value int64) string {
	return fmt.Sprintf("%s\nlocals {\n  quota_value = %d\n}\n", testAccAccountGroupQuotaConfig(testAccQuotaBasicFixture), value)
}

type accountGroupQuotaSnapshot struct {
	orgID       string
	aid         string
	orgQuota    usage.Quota
	hasOrgQuota bool
	original    *int64
	unrelated   map[string]int64
	values      testAccAccountGroupQuotaValues
	armed       bool
}

func testAccPrepareAccountGroupQuota(t *testing.T, orgID, aid string, baseValue int64) *accountGroupQuotaSnapshot {
	t.Helper()
	snapshot := testAccSnapshotAccountGroupQuota(t, orgID, aid)
	usageFloor := testAccAccountGroupCloudUnitsUsed(t, aid)
	if snapshot.original != nil && *snapshot.original < usageFloor {
		t.Fatalf("account group %s has quota %d below its usage floor of %d; the original quota may not be restorable", aid, *snapshot.original, usageFloor)
	}
	values, err := testAccChooseAccountGroupQuotaValues(snapshot, baseValue, usageFloor)
	require.NoError(t, err)
	snapshot.values = values
	testAccRequirePreprovisionedQuota(t, snapshot, aid, snapshot.values.drift)
	unrelated, err := unrelatedAccountGroupQuotaValues(snapshot.orgQuota, aid)
	if err != nil {
		t.Fatal(err)
	}
	if len(unrelated) == 0 {
		t.Fatalf("organization %s must have at least one unrelated account-group quota assignment", orgID)
	}
	snapshot.unrelated = unrelated
	return snapshot
}

func testAccChooseAccountGroupQuotaValues(snapshot *accountGroupQuotaSnapshot, baseValue, usageFloor int64) (testAccAccountGroupQuotaValues, error) {
	create := max(baseValue, usageFloor)
	if snapshot != nil && snapshot.original != nil && *snapshot.original > create {
		create = *snapshot.original
	}
	if create > int64(math.MaxInt)-2 {
		return testAccAccountGroupQuotaValues{}, fmt.Errorf("quota %d leaves no room for distinct update and drift values", create)
	}
	// Adjacent values prove update and drift without consuming extra quota headroom.
	return testAccAccountGroupQuotaValues{
		create: create,
		update: create + 1,
		drift:  create + 2,
	}, nil
}

func testAccAccountGroupCloudUnitsUsed(t *testing.T, aid string) int64 {
	t.Helper()
	// GET /usage?aid=... uses aid as organization context. cloudUnitsUsed is still
	// organization-wide. Expand tests and sum units for this account group only.
	resp, _, err := (*usage.UsageAPIService)(&testClient.Common).GetUsage().Aid(aid).Expand([]usage.ExpandUsageOptions{usage.EXPANDUSAGEOPTIONS_TEST}).Execute()
	if err != nil {
		t.Fatalf("could not read usage for account group %s: %v", aid, err)
	}
	if details, ok := resp.GetUsageOk(); !ok || details == nil {
		t.Fatalf("usage response for account group %s is missing usage details", aid)
	}
	return accountGroupCloudUnitsUsedFromUsage(resp, aid)
}

// accountGroupCloudUnitsUsedFromUsage sums test-level usage for aid. It ignores
// organization-wide cloudUnitsUsed/cloudUnitsProjected on the usage payload.
func accountGroupCloudUnitsUsedFromUsage(resp *usage.Usage, aid string) int64 {
	if resp == nil || aid == "" {
		return 0
	}
	details, ok := resp.GetUsageOk()
	if !ok || details == nil {
		return 0
	}
	var used, projected int64
	for _, testUsage := range details.GetTests() {
		if testUsage.GetAid() != aid {
			continue
		}
		if testUsage.HasCloudUnitsUsed() {
			used += testUsage.GetCloudUnitsUsed()
		}
		if testUsage.HasCloudUnitsProjected() {
			projected += testUsage.GetCloudUnitsProjected()
		}
	}
	if projected > used {
		return projected
	}
	return used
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

func (s *accountGroupQuotaSnapshot) armCleanup(t *testing.T, apiClient *client.APIClient) {
	t.Helper()
	s.armed = true
	t.Cleanup(func() {
		if err := s.restoreWithClient(apiClient); err != nil {
			t.Error(err)
		}
		if err := s.checkUnrelated(apiClient); err != nil {
			t.Error(err)
		}
	})
}

func (s *accountGroupQuotaSnapshot) checkOriginal(apiClient *client.APIClient) error {
	current, found, err := readAccountGroupQuotaAssignment(apiClient, s.orgID, s.aid)
	if err != nil {
		return fmt.Errorf("failed to verify original quota for account group %s: %w", s.aid, err)
	}
	if !accountGroupQuotaMatchesSnapshot(found, current, s.original) {
		return fmt.Errorf("account group %s quota does not match its original assignment", s.aid)
	}
	return nil
}

func (s *accountGroupQuotaSnapshot) checkUnrelated(apiClient *client.APIClient) error {
	resp, err := readAccountGroupQuotas(apiClient)
	if err != nil {
		return err
	}
	quota, ok := findOrganizationQuota(resp, s.orgID)
	if !ok {
		return fmt.Errorf("organization quota %s disappeared while verifying unrelated assignments", s.orgID)
	}
	current, err := unrelatedAccountGroupQuotaValues(quota, s.aid)
	if err != nil {
		return err
	}
	if !maps.Equal(current, s.unrelated) {
		return fmt.Errorf("unrelated account-group quotas changed in organization %s: got %v, originally %v", s.orgID, current, s.unrelated)
	}
	return nil
}

func unrelatedAccountGroupQuotaValues(quota usage.Quota, aid string) (map[string]int64, error) {
	assignments := make(map[string]int64)
	for _, assignment := range quota.GetAccountGroupQuotas() {
		otherAid := assignment.GetAid()
		if otherAid == aid {
			continue
		}
		if otherAid == "" || !assignment.HasValue() {
			return nil, fmt.Errorf("unrelated account-group quota assignment is missing an aid or a value")
		}
		if _, exists := assignments[otherAid]; exists {
			return nil, fmt.Errorf("duplicate unrelated quota assignment for account group %s", otherAid)
		}
		assignments[otherAid] = assignment.GetValue()
	}
	return assignments, nil
}

func (s *accountGroupQuotaSnapshot) restoreWithClient(apiClient *client.APIClient) error {
	if s == nil || !s.armed || apiClient == nil {
		return nil
	}
	current, found, err := readAccountGroupQuotaAssignment(apiClient, s.orgID, s.aid)
	if err != nil {
		return fmt.Errorf("failed to read quota for account group %s before restore: %w", s.aid, err)
	}
	action := accountGroupQuotaRestoreAction(found, current, s.original)
	if action == restoreQuotaAssign || action == restoreQuotaUnassign {
		if !accountGroupQuotaChangeMadeByTest(found, current, s.original, s.values) {
			return fmt.Errorf("quota for account group %s changed to a value not assigned by the test; refusing to overwrite it", s.aid)
		}
	}
	switch action {
	case restoreQuotaStopMissingValue:
		return fmt.Errorf("quota assignment for organization %s and account group %s has no value; refusing to modify it", s.orgID, s.aid)
	case restoreQuotaNone:
		return nil
	case restoreQuotaUnassign:
		if err := unassignAccountGroupQuota(apiClient, s.orgID, s.aid); err != nil {
			return fmt.Errorf("failed to restore absent quota for account group %s: %w", s.aid, err)
		}
	case restoreQuotaAssign:
		if err := assignAccountGroupQuota(apiClient, s.orgID, s.aid, *s.original); err != nil {
			return fmt.Errorf("failed to restore quota %d for account group %s: %w", *s.original, s.aid, err)
		}
	}
	return s.checkOriginal(apiClient)
}

func readAccountGroupQuotaAssignment(apiClient *client.APIClient, orgID, aid string) (*int64, bool, error) {
	resp, err := readAccountGroupQuotas(apiClient)
	if err != nil {
		return nil, false, err
	}
	assignment, found, lookupErr := lookupAccountGroupQuotaAssignment(apiClient, resp, orgID, aid)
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

type accountGroupQuotaRestoreDecision int

const (
	restoreQuotaNone accountGroupQuotaRestoreDecision = iota
	restoreQuotaAssign
	restoreQuotaUnassign
	restoreQuotaStopMissingValue
)

func accountGroupQuotaRestoreAction(found bool, current, original *int64) accountGroupQuotaRestoreDecision {
	if found && current == nil {
		return restoreQuotaStopMissingValue
	}
	if accountGroupQuotaMatchesSnapshot(found, current, original) {
		return restoreQuotaNone
	}
	if original == nil {
		return restoreQuotaUnassign
	}
	return restoreQuotaAssign
}

// accountGroupQuotaChangeMadeByTest reports whether current looks like a value this
// test assigned (create/update/drift) or a removal of a snapshot the test owned.
// An unrelated value is left untouched.
func accountGroupQuotaChangeMadeByTest(found bool, current, original *int64, values testAccAccountGroupQuotaValues) bool {
	if !found {
		return original != nil
	}
	if current == nil {
		return false
	}
	for _, value := range []int64{values.create, values.update, values.drift} {
		if *current == value {
			return true
		}
	}
	return false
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
