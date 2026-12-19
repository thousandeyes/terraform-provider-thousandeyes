package thousandeyes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/require"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/client"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/usage"
)

func TestParseAccountGroupQuotaID(t *testing.T) {
	orgID, accountGroupID, err := parseAccountGroupQuotaID("123/456")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if orgID != "123" || accountGroupID != "456" {
		t.Fatalf("unexpected parsed ID: %q/%q", orgID, accountGroupID)
	}
}

func TestParseAccountGroupQuotaIDRejectsInvalidIDs(t *testing.T) {
	for _, id := range []string{"", "123", "/456", "123/", "123/456/789"} {
		if _, _, err := parseAccountGroupQuotaID(id); err == nil {
			t.Errorf("expected invalid ID %q to fail", id)
		}
	}
}

func TestAccountGroupQuotaID(t *testing.T) {
	if got, want := accountGroupQuotaID("123", "456"), "123/456"; got != want {
		t.Fatalf("accountGroupQuotaID() = %q, want %q", got, want)
	}
}

func findAccountGroupQuotaAssignment(quotas *usage.Quotas, orgID, accountGroupID string) (usage.AccountGroupQuota, bool) {
	assignment, orgVerified, found, err := matchAccountGroupQuotaAssignment(quotas, orgID, accountGroupID)
	if err != nil || !found || !orgVerified {
		return usage.AccountGroupQuota{}, false
	}
	return assignment, true
}

func TestFindAccountGroupQuotaAssignmentScopesToOrganization(t *testing.T) {
	orgA := "org-a"
	orgB := "org-b"
	aid := "ag-1"
	otherAID := "ag-2"
	valueA := int64(10)
	valueB := int64(99)
	valueOther := int64(200)
	quotas := &usage.Quotas{
		Quotas: []usage.Quota{
			{
				OrganizationQuota: &usage.OrganizationQuota{OrgId: &orgA},
				AccountGroupQuotas: []usage.AccountGroupQuota{
					{Aid: &aid, Value: &valueA},
					{Aid: &otherAID, Value: &valueOther},
				},
			},
			{
				OrganizationQuota: &usage.OrganizationQuota{OrgId: &orgB},
				AccountGroupQuotas: []usage.AccountGroupQuota{
					{Aid: &aid, Value: &valueB},
				},
			},
		},
	}

	assignment, ok := findAccountGroupQuotaAssignment(quotas, orgA, aid)
	if !ok {
		t.Fatal("expected to find the assignment for org-a/ag-1")
	}
	if assignment.GetValue() != 10 {
		t.Fatalf("got value %d, want 10", assignment.GetValue())
	}

	if _, ok := findAccountGroupQuotaAssignment(quotas, "missing-org", aid); ok {
		t.Fatal("expected no match for an unknown organization")
	}

	omitted := &usage.Quotas{
		Quotas: []usage.Quota{
			{
				AccountGroupQuotas: []usage.AccountGroupQuota{
					{Aid: &aid, Value: &valueA},
				},
			},
		},
	}
	if _, ok := findAccountGroupQuotaAssignment(omitted, orgA, aid); ok {
		t.Fatal("expected no match when GET /quotas omits organizationQuota/orgId")
	}

	ambiguous := &usage.Quotas{
		Quotas: []usage.Quota{
			{
				OrganizationQuota: &usage.OrganizationQuota{OrgId: &orgA},
				AccountGroupQuotas: []usage.AccountGroupQuota{
					{Aid: &aid, Value: &valueA},
				},
			},
			{
				AccountGroupQuotas: []usage.AccountGroupQuota{
					{Aid: &aid, Value: &valueB},
				},
			},
		},
	}
	if _, _, _, err := matchAccountGroupQuotaAssignment(ambiguous, orgA, aid); err == nil || !errors.Is(err, errAmbiguousAccountGroupQuotaAssignment) {
		t.Fatalf("expected ambiguous match, got %v", err)
	}
	if _, ok := findAccountGroupQuotaAssignment(ambiguous, orgA, aid); ok {
		t.Fatal("expected no unique match when GET /quotas returns multiple assignments for the same account group")
	}
}

func TestQuotaAPIErrorInsufficientPermissions(t *testing.T) {
	err := quotaAPIError("assign", &http.Response{StatusCode: http.StatusForbidden}, fmt.Errorf("forbidden"))
	if err == nil || !strings.Contains(err.Error(), "insufficient permissions") || !strings.Contains(err.Error(), "Edit organization and account group quotas") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestQuotaAPIErrorOtherStatus(t *testing.T) {
	err := quotaAPIError("read", &http.Response{StatusCode: http.StatusInternalServerError}, fmt.Errorf("boom"))
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), "insufficient permissions") {
		t.Fatalf("unexpected insufficient-permissions wrapping: %v", err)
	}
}

func TestAssignAccountGroupQuotaSendsOnlySpecifiedAssignment(t *testing.T) {
	var gotBody usage.OrganizationsQuotasAssign
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/quotas/account-groups/assign" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected request", http.StatusNotFound)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
			http.Error(w, "read body", http.StatusBadRequest)
			return
		}
		if err := json.Unmarshal(body, &gotBody); err != nil {
			t.Errorf("unmarshal body: %v", err)
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
	defer server.Close()

	if err := assignAccountGroupQuota(testQuotaAPIClient(server), "org-a", "ag-1", 100); err != nil {
		t.Fatalf("assignAccountGroupQuota() error = %v", err)
	}
	if len(gotBody.Organizations) != 1 {
		t.Fatalf("got %d organizations, want 1", len(gotBody.Organizations))
	}
	org := gotBody.Organizations[0]
	if org.GetOrgId() != "org-a" {
		t.Fatalf("orgId = %q, want org-a", org.GetOrgId())
	}
	if len(org.AccountGroups) != 1 {
		t.Fatalf("got %d account groups, want 1", len(org.AccountGroups))
	}
	if org.AccountGroups[0].GetAid() != "ag-1" || org.AccountGroups[0].GetValue() != 100 {
		t.Fatalf("unexpected assignment %#v", org.AccountGroups[0])
	}
}

func TestResourceAccountGroupQuotaReadIgnoresUnrelatedAssignments(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/quotas" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected request", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
  "quotas": [
    {
      "organizationQuota": { "value": 1000, "orgId": "org-a" },
      "accountGroupQuotas": [
        { "value": 100, "aid": "ag-1" },
        { "value": 200, "aid": "ag-2" }
      ]
    },
    {
      "organizationQuota": { "value": 2000, "orgId": "org-b" },
      "accountGroupQuotas": [
        { "value": 99, "aid": "ag-1" }
      ]
    }
  ]
}`))
	}))
	defer server.Close()

	d := accountGroupQuotaResourceData(t, "org-a", "ag-1", "100")
	if err := resourceAccountGroupQuotaRead(d, testQuotaAPIClient(server)); err != nil {
		t.Fatalf("resourceAccountGroupQuotaRead() error = %v", err)
	}
	if got := d.Id(); got != "org-a/ag-1" {
		t.Fatalf("id = %q, want org-a/ag-1", got)
	}
	if got := d.Get("value"); got != 100 {
		t.Fatalf("value = %v, want 100", got)
	}
}

func TestResourceAccountGroupQuotaDeleteUnassignsOnlySpecifiedAssignment(t *testing.T) {
	var gotBody usage.OrganizationsQuotasUnassign
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/quotas/account-groups/unassign" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected request", http.StatusNotFound)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode body: %v", err)
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	d := accountGroupQuotaResourceData(t, "org-a", "ag-1", "100")
	if err := resourceAccountGroupQuotaDelete(d, testQuotaAPIClient(server)); err != nil {
		t.Fatalf("resourceAccountGroupQuotaDelete() error = %v", err)
	}
	if d.Id() != "" {
		t.Fatalf("id = %q, want empty after delete", d.Id())
	}
	if len(gotBody.Organizations) != 1 {
		t.Fatalf("got %d organizations, want 1", len(gotBody.Organizations))
	}
	org := gotBody.Organizations[0]
	if org.GetOrgId() != "org-a" {
		t.Fatalf("orgId = %q, want org-a", org.GetOrgId())
	}
	if len(org.AccountGroups) != 1 || org.AccountGroups[0] != "ag-1" {
		t.Fatalf("accountGroups = %#v, want [ag-1]", org.AccountGroups)
	}
}

func TestResourceAccountGroupQuotaPreservesUnrelatedAssignment(t *testing.T) {
	store := newQuotaAssignmentStore()
	store.setOrganizationQuota("org-a", 10000)
	store.setAccountGroup("ag-1", "org-a")
	store.setAccountGroup("ag-2", "org-a")
	store.assign("org-a", "ag-2", 200)

	server := httptest.NewServer(store.handler(t))
	defer server.Close()
	apiClient := testQuotaAPIClient(server)

	created := accountGroupQuotaResourceData(t, "org-a", "ag-1", "100")
	if err := resourceAccountGroupQuotaCreate(created, apiClient); err != nil {
		t.Fatalf("create: %v", err)
	}
	store.assertAssignment(t, "org-a", "ag-1", 100)
	store.assertAssignment(t, "org-a", "ag-2", 200)

	updated := accountGroupQuotaResourceData(t, "org-a", "ag-1", "150")
	if err := resourceAccountGroupQuotaUpdate(updated, apiClient); err != nil {
		t.Fatalf("update: %v", err)
	}
	store.assertAssignment(t, "org-a", "ag-1", 150)
	store.assertAssignment(t, "org-a", "ag-2", 200)

	if err := resourceAccountGroupQuotaDelete(updated, apiClient); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, ok := store.assignment("org-a", "ag-1"); ok {
		t.Fatal("expected managed assignment ag-1 to be removed")
	}
	store.assertAssignment(t, "org-a", "ag-2", 200)
}

func TestResourceAccountGroupQuotaAssignInsufficientPermissions(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"title":"Forbidden","status":403}`))
	}))
	defer server.Close()

	err := assignAccountGroupQuota(testQuotaAPIClient(server), "org-a", "ag-1", 100)
	if err == nil || !strings.Contains(err.Error(), "insufficient permissions") || !strings.Contains(err.Error(), "Edit organization and account group quotas") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestResourceAccountGroupQuotaImport(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
  "quotas": [
    {
      "organizationQuota": { "value": 1000, "orgId": "org-a" },
      "accountGroupQuotas": [
        { "value": 150, "aid": "ag-1" }
      ]
    }
  ]
}`))
	}))
	defer server.Close()

	d := resourceAccountGroupQuota().Data(&terraform.InstanceState{ID: "org-a/ag-1"})
	imported, err := resourceAccountGroupQuotaImport(context.Background(), d, testQuotaAPIClient(server))
	if err != nil {
		t.Fatalf("resourceAccountGroupQuotaImport() error = %v", err)
	}
	if len(imported) != 1 {
		t.Fatalf("imported %d resources, want 1", len(imported))
	}
	if imported[0].Get("organization_id") != "org-a" || imported[0].Get("account_group_id") != "ag-1" {
		t.Fatalf("unexpected imported identifiers: %#v", imported[0].State().Attributes)
	}
	if imported[0].Get("value") != 150 {
		t.Fatalf("value = %v, want 150", imported[0].Get("value"))
	}
}

func TestResourceAccountGroupQuotaImportRejectsInvalidID(t *testing.T) {
	d := resourceAccountGroupQuota().Data(&terraform.InstanceState{ID: "org-a"})
	if _, err := resourceAccountGroupQuotaImport(context.Background(), d, nil); err == nil {
		t.Fatal("expected invalid import ID to fail")
	}
}

func TestResourceAccountGroupQuotaReadMatchesOmittedOrganizationID(t *testing.T) {
	server := omittedQuotaOrgServer(t, omittedQuotaWithoutOrgID, "", `{"accountGroups":[{"aid":"ag-1","orgId":"org-a"}]}`)
	defer server.Close()

	d := accountGroupQuotaResourceData(t, "org-a", "ag-1", "12000")
	if err := resourceAccountGroupQuotaRead(d, testQuotaAPIClient(server)); err != nil {
		t.Fatalf("resourceAccountGroupQuotaRead() error = %v", err)
	}
	if got := d.Id(); got != "org-a/ag-1" {
		t.Fatalf("id = %q, want org-a/ag-1", got)
	}
	if got := d.Get("value"); got != 12000 {
		t.Fatalf("value = %v, want 12000", got)
	}
}

func TestResourceAccountGroupQuotaReadMatchesOmittedOrganizationIDFromList(t *testing.T) {
	server := omittedQuotaOrgServer(t, omittedQuotaWithoutOrganizationQuota, "", `{"accountGroups":[{"aid":"ag-1","orgId":"org-a"}]}`)
	defer server.Close()

	d := accountGroupQuotaResourceData(t, "org-a", "ag-1", "12000")
	if err := resourceAccountGroupQuotaRead(d, testQuotaAPIClient(server)); err != nil {
		t.Fatalf("resourceAccountGroupQuotaRead() error = %v", err)
	}
	if got := d.Id(); got != "org-a/ag-1" {
		t.Fatalf("id = %q, want org-a/ag-1", got)
	}
}

func TestResourceAccountGroupQuotaReadPreservesStateWhenOrganizationCannotBeVerified(t *testing.T) {
	server := omittedQuotaOrgServer(t, omittedQuotaWithoutOrgID, `{"aid":"ag-1"}`, `{"accountGroups":[{"aid":"ag-1"}]}`)
	defer server.Close()

	d := accountGroupQuotaResourceData(t, "org-a", "ag-1", "12000")
	err := resourceAccountGroupQuotaRead(d, testQuotaAPIClient(server))
	if err == nil || !strings.Contains(err.Error(), "cannot be matched because organization ownership could not be verified") {
		t.Fatalf("unexpected error: %v", err)
	}
	if d.Id() != "org-a/ag-1" {
		t.Fatalf("id = %q, want preserved org-a/ag-1", d.Id())
	}
}

func TestResourceAccountGroupQuotaImportOmittedOrganizationID(t *testing.T) {
	server := omittedQuotaOrgServer(t, omittedQuotaWithoutOrgID, "", `{"accountGroups":[{"aid":"ag-1","orgId":"org-a"}]}`)
	defer server.Close()

	d := resourceAccountGroupQuota().Data(&terraform.InstanceState{ID: "org-a/ag-1"})
	imported, err := resourceAccountGroupQuotaImport(context.Background(), d, testQuotaAPIClient(server))
	if err != nil {
		t.Fatalf("resourceAccountGroupQuotaImport() error = %v", err)
	}
	if len(imported) != 1 {
		t.Fatalf("imported %d resources, want 1", len(imported))
	}
	if imported[0].Get("value") != 12000 {
		t.Fatalf("value = %v, want 12000", imported[0].Get("value"))
	}
}

func TestResourceAccountGroupQuotaImportOmittedOrganizationIDFromList(t *testing.T) {
	server := omittedQuotaOrgServer(t, omittedQuotaWithoutOrganizationQuota, "", `{"accountGroups":[{"aid":"ag-1","orgId":"org-a"}]}`)
	defer server.Close()

	d := resourceAccountGroupQuota().Data(&terraform.InstanceState{ID: "org-a/ag-1"})
	imported, err := resourceAccountGroupQuotaImport(context.Background(), d, testQuotaAPIClient(server))
	if err != nil {
		t.Fatalf("resourceAccountGroupQuotaImport() error = %v", err)
	}
	if len(imported) != 1 {
		t.Fatalf("imported %d resources, want 1", len(imported))
	}
	if imported[0].Get("value") != 12000 {
		t.Fatalf("value = %v, want 12000", imported[0].Get("value"))
	}
}

func TestResourceAccountGroupQuotaImportErrorsWhenOrganizationCannotBeVerified(t *testing.T) {
	server := omittedQuotaOrgServer(t, omittedQuotaWithoutOrganizationQuota, `{"aid":"ag-1"}`, `{"accountGroups":[{"aid":"ag-1"}]}`)
	defer server.Close()

	d := resourceAccountGroupQuota().Data(&terraform.InstanceState{ID: "org-a/ag-1"})
	_, err := resourceAccountGroupQuotaImport(context.Background(), d, testQuotaAPIClient(server))
	if err == nil || !strings.Contains(err.Error(), "cannot be matched because organization ownership could not be verified") {
		t.Fatalf("unexpected error: %v", err)
	}
}

const omittedQuotaWithoutOrgID = `{
  "quotas": [
    {
      "organizationQuota": { "value": 1000000 },
      "accountGroupQuotas": [
        { "value": 12000, "aid": "ag-1" }
      ]
    }
  ]
}`

const omittedQuotaWithoutOrganizationQuota = `{
  "quotas": [
    {
      "accountGroupQuotas": [
        { "value": 12000, "aid": "ag-1" }
      ]
    }
  ]
}`

func omittedQuotaOrgServer(t *testing.T, quotasBody, accountGroupBody, accountGroupListBody string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/quotas":
			_, _ = w.Write([]byte(quotasBody))
		case r.Method == http.MethodGet && r.URL.Path == "/account-groups/ag-1":
			if accountGroupBody == "" {
				t.Errorf("unexpected account group detail request")
				http.Error(w, "unexpected request", http.StatusNotFound)
				return
			}
			_, _ = w.Write([]byte(accountGroupBody))
		case r.Method == http.MethodGet && r.URL.Path == "/account-groups":
			if accountGroupListBody == "" {
				t.Errorf("unexpected account group list request")
				http.Error(w, "unexpected request", http.StatusNotFound)
				return
			}
			_, _ = w.Write([]byte(accountGroupListBody))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected request", http.StatusNotFound)
		}
	}))
}

func TestResourceAccountGroupQuotaReadMatchesOmittedOrganizationIDFromDetail(t *testing.T) {
	server := omittedQuotaOrgServer(t, omittedQuotaWithoutOrgID, `{"aid":"ag-1","orgId":"org-a"}`, `{"accountGroups":[{"aid":"ag-1"}]}`)
	defer server.Close()

	d := accountGroupQuotaResourceData(t, "org-a", "ag-1", "12000")
	if err := resourceAccountGroupQuotaRead(d, testQuotaAPIClient(server)); err != nil {
		t.Fatalf("resourceAccountGroupQuotaRead() error = %v", err)
	}
	if got := d.Id(); got != "org-a/ag-1" {
		t.Fatalf("id = %q, want org-a/ag-1", got)
	}
}

func TestAccountGroupQuotaValuesUsesConfiguredBase(t *testing.T) {
	values, err := testAccChooseAccountGroupQuotaValues(&accountGroupQuotaSnapshot{}, 400, 0)
	require.NoError(t, err)
	require.Equal(t, testAccAccountGroupQuotaValues{create: 400, update: 401, drift: 402}, values)
}

func TestAccountGroupQuotaValuesUsesAssignmentAndUsageFloors(t *testing.T) {
	original := int64(12000)
	snapshot := &accountGroupQuotaSnapshot{original: &original}
	values, err := testAccChooseAccountGroupQuotaValues(snapshot, 100, 11000)
	require.NoError(t, err)
	require.Equal(t, testAccAccountGroupQuotaValues{create: 12000, update: 12001, drift: 12002}, values)
	values, err = testAccChooseAccountGroupQuotaValues(snapshot, 100, 13000)
	require.NoError(t, err)
	require.Equal(t, testAccAccountGroupQuotaValues{create: 13000, update: 13001, drift: 13002}, values)
}

func TestAccountGroupQuotaConfigUsesParameterizedFixture(t *testing.T) {
	got := testAccAccountGroupQuotaConfigWithValue(12000)
	for _, reference := range []string{
		"quota_value = 12000",
		"local.quota_value",
		"var.quota_account_group_name",
		"data.thousandeyes_account_group.primary.org_id",
		"data.thousandeyes_account_group.primary.aid",
	} {
		require.Contains(t, got, reference)
	}
}

func TestAccountGroupQuotaMatchesSnapshot(t *testing.T) {
	value := int64(100)
	other := int64(150)
	if !accountGroupQuotaMatchesSnapshot(false, nil, nil) {
		t.Fatal("expected no cleanup write when the assignment is still absent")
	}
	if accountGroupQuotaMatchesSnapshot(true, &value, nil) {
		t.Fatal("expected a restore when the test created an assignment")
	}
	if accountGroupQuotaMatchesSnapshot(false, nil, &value) {
		t.Fatal("expected a restore when the test removed an assignment")
	}
	if !accountGroupQuotaMatchesSnapshot(true, &value, &value) {
		t.Fatal("expected no cleanup write when the assignment is unchanged")
	}
	if accountGroupQuotaMatchesSnapshot(true, &other, &value) {
		t.Fatal("expected a restore when the assignment value changed")
	}
}

func TestAccountGroupQuotaRestoreActionStopsWhenValueMissing(t *testing.T) {
	original := int64(100)
	if got := accountGroupQuotaRestoreAction(true, nil, &original); got != restoreQuotaStopMissingValue {
		t.Fatalf("restore action = %v, want stop without modifying a missing value", got)
	}
}

func TestAccountGroupQuotaRestoreActionLeavesDeniedRequestUntouched(t *testing.T) {
	value := int64(100)
	if got := accountGroupQuotaRestoreAction(true, &value, &value); got != restoreQuotaNone {
		t.Fatalf("restore action = %v, want none when a denied request left the quota unchanged", got)
	}
	if got := accountGroupQuotaRestoreAction(false, nil, nil); got != restoreQuotaNone {
		t.Fatalf("restore action = %v, want none when the assignment was already absent", got)
	}
}

func TestAccountGroupQuotaRestoreStopsWhenAssignmentHasNoValue(t *testing.T) {
	assigned, unassigned := false, false
	server := httptest.NewServer(quotaRestoreServer(t, `{
  "quotas": [
    {
      "organizationQuota": { "value": 1000, "orgId": "org-a" },
      "accountGroupQuotas": [
        { "aid": "ag-1" }
      ]
    }
  ]
}`, &assigned, &unassigned))
	defer server.Close()

	original := int64(100)
	snapshot := &accountGroupQuotaSnapshot{orgID: "org-a", aid: "ag-1", original: &original, armed: true}
	err := snapshot.restoreWithClient(testQuotaAPIClient(server))
	if err == nil || !strings.Contains(err.Error(), "has no value") || !strings.Contains(err.Error(), "refusing to modify") {
		t.Fatalf("unexpected restore error: %v", err)
	}
	if assigned || unassigned {
		t.Fatal("cleanup modified an assignment with a missing value")
	}
}

func TestAccountGroupQuotaChangeMadeByTestIgnoresExternalValue(t *testing.T) {
	original := int64(100)
	external := int64(999)
	update := int64(150)
	values := testAccAccountGroupQuotaValues{create: 100, update: 150, drift: 200}
	if accountGroupQuotaChangeMadeByTest(true, &external, &original, values) {
		t.Fatal("expected an unrelated quota value not to be treated as a test change")
	}
	if !accountGroupQuotaChangeMadeByTest(true, &update, &original, values) {
		t.Fatal("expected the test update value to be treated as a test change")
	}
	if !accountGroupQuotaChangeMadeByTest(false, nil, &original, values) {
		t.Fatal("expected removal of a snapshot assignment to be treated as a test change")
	}
}

func TestAccountGroupQuotaRestoreDoesNotWriteExternalChange(t *testing.T) {
	assigned, unassigned := false, false
	server := httptest.NewServer(quotaRestoreServer(t, `{
  "quotas": [
    {
      "organizationQuota": { "value": 1000, "orgId": "org-a" },
      "accountGroupQuotas": [
        { "value": 999, "aid": "ag-1" }
      ]
    }
  ]
}`, &assigned, &unassigned))
	defer server.Close()

	original := int64(100)
	snapshot := &accountGroupQuotaSnapshot{
		orgID:    "org-a",
		aid:      "ag-1",
		original: &original,
		values:   testAccAccountGroupQuotaValues{create: 100, update: 150, drift: 200},
		armed:    true,
	}
	if err := snapshot.restoreWithClient(testQuotaAPIClient(server)); err == nil || !strings.Contains(err.Error(), "refusing to overwrite") {
		t.Fatalf("restoreWithClient() did not report the external change: %v", err)
	}
	if assigned || unassigned {
		t.Fatal("cleanup overwrote a quota value the test did not assign")
	}
}

func TestAccountGroupQuotaFixtureWithoutOrganizationQuota(t *testing.T) {
	const original int64 = 100
	store := newQuotaAssignmentStore()
	store.setAccountGroup("ag-1", "org-a")
	store.setAccountGroup("unrelated", "org-a")
	store.setAccountGroup("other-org", "org-b")
	store.assign("org-a", "ag-1", original)
	store.assign("org-a", "unrelated", 75)
	store.assign("org-b", "other-org", 50)
	quotaHandler := store.handler(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/usage" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{"usage":{"tests":[{"aid":"ag-1","cloudUnitsUsed":90}]}}`)
			return
		}
		quotaHandler.ServeHTTP(w, r)
	}))
	defer server.Close()
	apiClient := testQuotaAPIClient(server)

	snapshot := testAccPrepareAccountGroupQuota(t, apiClient, "org-a", "ag-1", 80)
	if snapshot.original == nil || *snapshot.original != original || snapshot.values.drift != original+2 {
		t.Fatalf("unexpected target quota snapshot: original %v, test values %+v", snapshot.original, snapshot.values)
	}
	if got, ok := snapshot.unrelated["unrelated"]; len(snapshot.unrelated) != 1 || !ok || got != 75 {
		t.Fatalf("unexpected unrelated quota snapshot: %v", snapshot.unrelated)
	}
	snapshot.armed = true

	// Simulate restoring an assignment after Terraform removed it.
	store.unassign("org-a", "ag-1")
	if err := snapshot.restoreWithClient(apiClient); err != nil {
		t.Fatal(err)
	}
	store.assertAssignment(t, "org-a", "ag-1", original)
	store.assign("org-b", "other-org", 51)
	if err := snapshot.checkUnrelated(apiClient); err != nil {
		t.Fatal(err)
	}
	store.assign("org-a", "unrelated", 76)
	if err := snapshot.checkUnrelated(apiClient); err == nil {
		t.Fatal("an unrelated quota change was not detected")
	}
}

func TestAccountGroupQuotaRestoreDoesNotWriteWhenDeniedRequestLeftQuotaUnchanged(t *testing.T) {
	assigned, unassigned := false, false
	server := httptest.NewServer(quotaRestoreServer(t, `{
  "quotas": [
    {
      "organizationQuota": { "value": 1000, "orgId": "org-a" },
      "accountGroupQuotas": [
        { "value": 100, "aid": "ag-1" }
      ]
    }
  ]
}`, &assigned, &unassigned))
	defer server.Close()

	original := int64(100)
	snapshot := &accountGroupQuotaSnapshot{orgID: "org-a", aid: "ag-1", original: &original, armed: true}
	if err := snapshot.restoreWithClient(testQuotaAPIClient(server)); err != nil {
		t.Fatalf("restoreWithClient() error = %v", err)
	}
	if assigned || unassigned {
		t.Fatal("cleanup wrote a quota that a denied request left unchanged")
	}
}

func quotaRestoreServer(t *testing.T, quotasBody string, assigned, unassigned *bool) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/quotas":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(quotasBody))
		case r.Method == http.MethodPost && r.URL.Path == "/quotas/account-groups/assign":
			*assigned = true
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		case r.Method == http.MethodPost && r.URL.Path == "/quotas/account-groups/unassign":
			*unassigned = true
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected request", http.StatusNotFound)
		}
	}
}

func TestAccountGroupCloudUnitsUsedIgnoresOrganizationWideTotals(t *testing.T) {
	orgUsed := int64(50000)
	orgProjected := int64(80000)
	groupUsed := int64(100)
	groupProjected := int64(150)
	otherUsed := int64(49900)
	aid := "ag-1"
	otherAID := "ag-2"
	resp := &usage.Usage{
		Usage: &usage.UsageDetails{
			CloudUnitsUsed:      &orgUsed,
			CloudUnitsProjected: &orgProjected,
			Tests: []usage.TestUsage{
				{Aid: &aid, CloudUnitsUsed: &groupUsed, CloudUnitsProjected: &groupProjected},
				{Aid: &otherAID, CloudUnitsUsed: &otherUsed},
			},
		},
	}
	if got := accountGroupCloudUnitsUsedFromUsage(resp, aid); got != groupProjected {
		t.Fatalf("account group usage = %d, want %d from tests for that group, not org-wide %d", got, groupProjected, orgUsed)
	}
	if got := accountGroupCloudUnitsUsedFromUsage(resp, "missing"); got != 0 {
		t.Fatalf("missing account group usage = %d, want 0 so fixture values are used", got)
	}
	orgOnly := &usage.Usage{
		Usage: &usage.UsageDetails{
			CloudUnitsUsed:      &orgUsed,
			CloudUnitsProjected: &orgProjected,
		},
	}
	if got := accountGroupCloudUnitsUsedFromUsage(orgOnly, aid); got != 0 {
		t.Fatalf("usage without tests = %d, want 0 so fixture values are used instead of org-wide totals", got)
	}
}

func TestResourceAccountGroupQuotaCreateDoesNotAssignWhenOwnershipCannotBeVerified(t *testing.T) {
	assigned := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/quotas":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"quotas":[{"accountGroupQuotas":[{"value":100,"aid":"ag-1"}]}]}`))
		case r.Method == http.MethodGet && r.URL.Path == "/account-groups":
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"title":"Forbidden","status":403}`))
		case r.Method == http.MethodGet && r.URL.Path == "/account-groups/ag-1":
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"title":"Forbidden","status":403}`))
		case r.Method == http.MethodPost && r.URL.Path == "/quotas/account-groups/assign":
			assigned = true
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected request", http.StatusNotFound)
		}
	}))
	defer server.Close()

	d := accountGroupQuotaResourceData(t, "org-a", "ag-1", "100")
	err := resourceAccountGroupQuotaCreate(d, testQuotaAPIClient(server))
	if err == nil || !strings.Contains(err.Error(), "cannot be assigned because organization ownership could not be verified") {
		t.Fatalf("unexpected error: %v", err)
	}
	if assigned {
		t.Fatal("assign was called before ownership was verified")
	}
}

func TestResourceAccountGroupQuotaCreateAssignsWhenExactAssignmentIncludesOrganizationID(t *testing.T) {
	listed := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/quotas":
			_, _ = w.Write([]byte(`{
  "quotas": [
    {
      "organizationQuota": { "value": 1000, "orgId": "org-a" },
      "accountGroupQuotas": [
        { "value": 100, "aid": "ag-1" }
      ]
    }
  ]
}`))
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/account-groups"):
			listed = true
			t.Errorf("unexpected account group request %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected request", http.StatusForbidden)
		case r.Method == http.MethodPost && r.URL.Path == "/quotas/account-groups/assign":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected request", http.StatusNotFound)
		}
	}))
	defer server.Close()

	d := accountGroupQuotaResourceData(t, "org-a", "ag-1", "100")
	if err := resourceAccountGroupQuotaCreate(d, testQuotaAPIClient(server)); err != nil {
		t.Fatalf("resourceAccountGroupQuotaCreate() error = %v", err)
	}
	if listed {
		t.Fatal("account groups API was called even though the exact assignment included orgId")
	}
	if d.Id() != "org-a/ag-1" {
		t.Fatalf("id = %q, want org-a/ag-1", d.Id())
	}
}

func TestResourceAccountGroupQuotaCreateDoesNotAssignWhenAssignmentMissingDespiteKnownOrganizationID(t *testing.T) {
	assigned := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/quotas":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
  "quotas": [
    {
      "organizationQuota": { "value": 1000, "orgId": "org-a" },
      "accountGroupQuotas": [
        { "value": 50, "aid": "ag-other" }
      ]
    }
  ]
}`))
		case r.Method == http.MethodGet && r.URL.Path == "/account-groups":
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"title":"Forbidden","status":403}`))
		case r.Method == http.MethodGet && r.URL.Path == "/account-groups/ag-1":
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"title":"Forbidden","status":403}`))
		case r.Method == http.MethodPost && r.URL.Path == "/quotas/account-groups/assign":
			assigned = true
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected request", http.StatusNotFound)
		}
	}))
	defer server.Close()

	d := accountGroupQuotaResourceData(t, "org-a", "ag-1", "100")
	err := resourceAccountGroupQuotaCreate(d, testQuotaAPIClient(server))
	if err == nil || !strings.Contains(err.Error(), "cannot be assigned because organization ownership could not be verified") {
		t.Fatalf("unexpected error: %v", err)
	}
	if assigned {
		t.Fatal("assign was called when the target assignment was missing and ownership was not verified")
	}
}

func TestResourceAccountGroupQuotaCreateDoesNotAssignWhenTargetAssignmentOmitsOrgIdDespiteOrgIdElsewhere(t *testing.T) {
	assigned := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/quotas":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
  "quotas": [
    {
      "organizationQuota": { "value": 1000, "orgId": "org-a" },
      "accountGroupQuotas": [
        { "value": 50, "aid": "ag-other" }
      ]
    },
    {
      "accountGroupQuotas": [
        { "value": 100, "aid": "ag-1" }
      ]
    }
  ]
}`))
		case r.Method == http.MethodGet && r.URL.Path == "/account-groups":
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"title":"Forbidden","status":403}`))
		case r.Method == http.MethodGet && r.URL.Path == "/account-groups/ag-1":
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"title":"Forbidden","status":403}`))
		case r.Method == http.MethodPost && r.URL.Path == "/quotas/account-groups/assign":
			assigned = true
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected request", http.StatusNotFound)
		}
	}))
	defer server.Close()

	d := accountGroupQuotaResourceData(t, "org-a", "ag-1", "100")
	err := resourceAccountGroupQuotaCreate(d, testQuotaAPIClient(server))
	if err == nil || !strings.Contains(err.Error(), "cannot be assigned because organization ownership could not be verified") {
		t.Fatalf("unexpected error: %v", err)
	}
	if assigned {
		t.Fatal("assign was called when the target assignment omitted orgId")
	}
}

func TestResourceAccountGroupQuotaCreateDoesNotAssignWhenAssignmentMatchIsAmbiguous(t *testing.T) {
	assigned := false
	listed := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/quotas":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
  "quotas": [
    {
      "organizationQuota": { "value": 1000, "orgId": "org-a" },
      "accountGroupQuotas": [
        { "value": 100, "aid": "ag-1" }
      ]
    },
    {
      "accountGroupQuotas": [
        { "value": 200, "aid": "ag-1" }
      ]
    }
  ]
}`))
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/account-groups"):
			listed = true
			t.Errorf("unexpected account group request %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected request", http.StatusForbidden)
		case r.Method == http.MethodPost && r.URL.Path == "/quotas/account-groups/assign":
			assigned = true
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected request", http.StatusNotFound)
		}
	}))
	defer server.Close()

	d := accountGroupQuotaResourceData(t, "org-a", "ag-1", "100")
	err := resourceAccountGroupQuotaCreate(d, testQuotaAPIClient(server))
	if err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("unexpected error: %v", err)
	}
	if assigned {
		t.Fatal("assign was called for an ambiguous quota match")
	}
	if listed {
		t.Fatal("account groups API was called for an ambiguous quota match")
	}
}

func TestResourceAccountGroupQuotaReadPreservesStateWhenAssignmentMatchIsAmbiguous(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/quotas" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected request", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
  "quotas": [
    {
      "organizationQuota": { "value": 1000, "orgId": "org-a" },
      "accountGroupQuotas": [
        { "value": 100, "aid": "ag-1" }
      ]
    },
    {
      "accountGroupQuotas": [
        { "value": 200, "aid": "ag-1" }
      ]
    }
  ]
}`))
	}))
	defer server.Close()

	d := accountGroupQuotaResourceData(t, "org-a", "ag-1", "100")
	err := resourceAccountGroupQuotaRead(d, testQuotaAPIClient(server))
	if err == nil || !strings.Contains(err.Error(), "ambiguous") {
		t.Fatalf("unexpected error: %v", err)
	}
	if d.Id() != "org-a/ag-1" {
		t.Fatalf("id = %q, want preserved org-a/ag-1", d.Id())
	}
}

func TestResourceAccountGroupQuotaCreateInsufficientPermissionsOnGetQuotas(t *testing.T) {
	assigned := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/quotas":
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"title":"Forbidden","status":403}`))
		case r.Method == http.MethodPost && r.URL.Path == "/quotas/account-groups/assign":
			assigned = true
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected request", http.StatusNotFound)
		}
	}))
	defer server.Close()

	d := accountGroupQuotaResourceData(t, "org-a", "ag-1", "100")
	err := resourceAccountGroupQuotaCreate(d, testQuotaAPIClient(server))
	if err == nil || !strings.Contains(err.Error(), "insufficient permissions") || !strings.Contains(err.Error(), "Edit organization and account group quotas") {
		t.Fatalf("unexpected error: %v", err)
	}
	if assigned {
		t.Fatal("assign was called after GET /quotas returned 403")
	}
}

func TestResourceAccountGroupQuotaReadPreservesStateOnAccountGroupForbidden(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/quotas":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
  "quotas": [
    {
      "organizationQuota": { "value": 1000 },
      "accountGroupQuotas": [
        { "value": 100, "aid": "ag-1" }
      ]
    }
  ]
}`))
		case r.Method == http.MethodGet && r.URL.Path == "/account-groups":
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"title":"Forbidden","status":403}`))
		case r.Method == http.MethodGet && r.URL.Path == "/account-groups/ag-1":
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"title":"Forbidden","status":403}`))
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected request", http.StatusNotFound)
		}
	}))
	defer server.Close()

	d := accountGroupQuotaResourceData(t, "org-a", "ag-1", "100")
	err := resourceAccountGroupQuotaRead(d, testQuotaAPIClient(server))
	if err == nil || !strings.Contains(err.Error(), "cannot be matched because organization ownership could not be verified") || !strings.Contains(err.Error(), "insufficient permissions") {
		t.Fatalf("unexpected error: %v", err)
	}
	if d.Id() != "org-a/ag-1" {
		t.Fatalf("id = %q, want preserved org-a/ag-1", d.Id())
	}
}

func TestResourceAccountGroupQuotaDeletePreservesStateOnForbidden(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"title":"Forbidden","status":403,"detail":"not found"}`))
	}))
	defer server.Close()

	d := accountGroupQuotaResourceData(t, "org-a", "ag-1", "100")
	err := resourceAccountGroupQuotaDelete(d, testQuotaAPIClient(server))
	if err == nil || !strings.Contains(err.Error(), "insufficient permissions") || !strings.Contains(err.Error(), "Edit organization and account group quotas") {
		t.Fatalf("unexpected error: %v", err)
	}
	if d.Id() != "org-a/ag-1" {
		t.Fatalf("id = %q, want preserved org-a/ag-1", d.Id())
	}
}

func TestResourceAccountGroupQuotaDeleteClearsStateOnNotFound(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
	}))
	defer server.Close()

	d := accountGroupQuotaResourceData(t, "org-a", "ag-1", "100")
	if err := resourceAccountGroupQuotaDelete(d, testQuotaAPIClient(server)); err != nil {
		t.Fatalf("resourceAccountGroupQuotaDelete() error = %v", err)
	}
	if d.Id() != "" {
		t.Fatalf("id = %q, want empty after 404", d.Id())
	}
}

type quotaAssignmentStore struct {
	orgQuota      map[string]int64
	assignments   map[string]map[string]int64
	accountGroups map[string]string
}

func newQuotaAssignmentStore() *quotaAssignmentStore {
	return &quotaAssignmentStore{
		orgQuota:      map[string]int64{},
		assignments:   map[string]map[string]int64{},
		accountGroups: map[string]string{},
	}
}

func (s *quotaAssignmentStore) setOrganizationQuota(orgID string, value int64) {
	s.orgQuota[orgID] = value
}

func (s *quotaAssignmentStore) setAccountGroup(aid, orgID string) {
	s.accountGroups[aid] = orgID
}

func (s *quotaAssignmentStore) assign(orgID, aid string, value int64) {
	if s.assignments[orgID] == nil {
		s.assignments[orgID] = map[string]int64{}
	}
	s.assignments[orgID][aid] = value
}

func (s *quotaAssignmentStore) unassign(orgID, aid string) {
	delete(s.assignments[orgID], aid)
}

func (s *quotaAssignmentStore) assignment(orgID, aid string) (int64, bool) {
	value, ok := s.assignments[orgID][aid]
	return value, ok
}

func (s *quotaAssignmentStore) assertAssignment(t *testing.T, orgID, aid string, want int64) {
	t.Helper()
	got, ok := s.assignment(orgID, aid)
	if !ok {
		t.Fatalf("missing quota assignment for %s/%s", orgID, aid)
	}
	if got != want {
		t.Fatalf("quota assignment for %s/%s = %d, want %d", orgID, aid, got, want)
	}
}

func (s *quotaAssignmentStore) handler(t *testing.T) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/quotas":
			_, _ = w.Write(s.quotasJSON())
		case r.Method == http.MethodGet && r.URL.Path == "/account-groups":
			_, _ = w.Write(s.accountGroupsJSON())
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/account-groups/"):
			aid := strings.TrimPrefix(r.URL.Path, "/account-groups/")
			orgID, ok := s.accountGroups[aid]
			if !ok {
				http.Error(w, "not found", http.StatusNotFound)
				return
			}
			_, _ = fmt.Fprintf(w, `{"aid":%q,"orgId":%q}`, aid, orgID)
		case r.Method == http.MethodPost && r.URL.Path == "/quotas/account-groups/assign":
			var body usage.OrganizationsQuotasAssign
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode assign body: %v", err)
				http.Error(w, "invalid json", http.StatusBadRequest)
				return
			}
			for _, org := range body.Organizations {
				for _, assignment := range org.AccountGroups {
					s.assign(org.GetOrgId(), assignment.GetAid(), assignment.GetValue())
				}
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(s.quotasJSON())
		case r.Method == http.MethodPost && r.URL.Path == "/quotas/account-groups/unassign":
			var body usage.OrganizationsQuotasUnassign
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode unassign body: %v", err)
				http.Error(w, "invalid json", http.StatusBadRequest)
				return
			}
			for _, org := range body.Organizations {
				for _, aid := range org.AccountGroups {
					s.unassign(org.GetOrgId(), aid)
				}
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected request", http.StatusNotFound)
		}
	}
}

func (s *quotaAssignmentStore) quotasJSON() []byte {
	type assignment struct {
		Value int64  `json:"value"`
		Aid   string `json:"aid"`
	}
	type organizationQuota struct {
		Value int64  `json:"value"`
		OrgID string `json:"orgId"`
	}
	type quota struct {
		OrganizationQuota  *organizationQuota `json:"organizationQuota,omitempty"`
		AccountGroupQuotas []assignment       `json:"accountGroupQuotas"`
	}
	byOrg := make(map[string]quota)
	for orgID, orgValue := range s.orgQuota {
		byOrg[orgID] = quota{OrganizationQuota: &organizationQuota{Value: orgValue, OrgID: orgID}}
	}
	for orgID, assignments := range s.assignments {
		item := byOrg[orgID]
		for aid, value := range assignments {
			item.AccountGroupQuotas = append(item.AccountGroupQuotas, assignment{Value: value, Aid: aid})
		}
		byOrg[orgID] = item
	}
	payload := struct {
		Quotas []quota `json:"quotas"`
	}{}
	for _, item := range byOrg {
		payload.Quotas = append(payload.Quotas, item)
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return []byte(`{"quotas":[]}`)
	}
	return body
}

func (s *quotaAssignmentStore) accountGroupsJSON() []byte {
	type group struct {
		Aid   string `json:"aid"`
		OrgID string `json:"orgId"`
	}
	payload := struct {
		AccountGroups []group `json:"accountGroups"`
	}{}
	for aid, orgID := range s.accountGroups {
		payload.AccountGroups = append(payload.AccountGroups, group{Aid: aid, OrgID: orgID})
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return []byte(`{"accountGroups":[]}`)
	}
	return body
}

func testQuotaAPIClient(server *httptest.Server) *client.APIClient {
	return client.NewAPIClient(&client.Configuration{
		AuthToken:  "test-token",
		ServerURL:  server.URL,
		HTTPClient: server.Client(),
		Context:    context.Background(),
	})
}

func accountGroupQuotaResourceData(t *testing.T, orgID, accountGroupID, value string) *schema.ResourceData {
	t.Helper()
	d := resourceAccountGroupQuota().Data(&terraform.InstanceState{
		ID: accountGroupQuotaID(orgID, accountGroupID),
		Attributes: map[string]string{
			"organization_id":  orgID,
			"account_group_id": accountGroupID,
			"value":            value,
		},
	})
	return d
}
