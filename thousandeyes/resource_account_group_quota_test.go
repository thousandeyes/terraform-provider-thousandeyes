package thousandeyes

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/client"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/usage"
)

func TestAccountGroupQuotaIDParsing(t *testing.T) {
	orgID, aid, err := parseAccountGroupQuotaID("org-1/ag-1")
	if err != nil || orgID != "org-1" || aid != "ag-1" {
		t.Fatalf("parseAccountGroupQuotaID() = %q, %q, %v", orgID, aid, err)
	}
	if got := accountGroupQuotaID(orgID, aid); got != "org-1/ag-1" {
		t.Fatalf("accountGroupQuotaID() = %q", got)
	}
	for _, id := range []string{"", "org-1", "/ag-1", "org-1/", "org-1/ag-1/extra"} {
		if _, _, err := parseAccountGroupQuotaID(id); err == nil {
			t.Errorf("parseAccountGroupQuotaID(%q) succeeded", id)
		}
	}
}

func TestQuotaAPIErrorInsufficientPermissions(t *testing.T) {
	err := quotaAPIError("assign", &http.Response{StatusCode: http.StatusForbidden}, fmt.Errorf("forbidden"))
	if err == nil || !strings.Contains(err.Error(), "insufficient permissions") || !strings.Contains(err.Error(), "Edit organization and account group quotas") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestAssignAccountGroupQuotaSendsOneAssignment(t *testing.T) {
	var body usage.OrganizationsQuotasAssign
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/quotas/account-groups/assign" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode assignment: %v", err)
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()

	if err := assignAccountGroupQuota(testQuotaAPIClient(server), "org-1", "ag-1", 1500); err != nil {
		t.Fatal(err)
	}
	if len(body.Organizations) != 1 || body.Organizations[0].GetOrgId() != "org-1" {
		t.Fatalf("unexpected organizations: %#v", body.Organizations)
	}
	assignments := body.Organizations[0].GetAccountGroups()
	if len(assignments) != 1 || assignments[0].GetAid() != "ag-1" || assignments[0].GetValue() != 1500 {
		t.Fatalf("unexpected account-group assignments: %#v", assignments)
	}
}

func TestAccountGroupQuotaCreateReadUpdateDelete(t *testing.T) {
	assignments := map[string]int64{"ag-other": 2000}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/quotas":
			_, _ = fmt.Fprintf(w, `{"quotas":[{"accountGroupQuotas":[`)
			first := true
			for aid, value := range assignments {
				if !first {
					_, _ = io.WriteString(w, ",")
				}
				first = false
				_, _ = fmt.Fprintf(w, `{"aid":%q,"value":%d}`, aid, value)
			}
			_, _ = io.WriteString(w, "]}]}")
		case r.Method == http.MethodPost && r.URL.Path == "/quotas/account-groups/assign":
			var request usage.OrganizationsQuotasAssign
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				http.Error(w, "invalid JSON", http.StatusBadRequest)
				return
			}
			for _, org := range request.GetOrganizations() {
				for _, assignment := range org.GetAccountGroups() {
					assignments[assignment.GetAid()] = assignment.GetValue()
				}
			}
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/quotas/account-groups/unassign":
			var request usage.OrganizationsQuotasUnassign
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				http.Error(w, "invalid JSON", http.StatusBadRequest)
				return
			}
			for _, org := range request.GetOrganizations() {
				for _, aid := range org.GetAccountGroups() {
					delete(assignments, aid)
				}
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	apiClient := testQuotaAPIClient(server)

	d := accountGroupQuotaResourceData(t, "org-1", "ag-1", "1500")
	if err := resourceAccountGroupQuotaCreate(d, apiClient); err != nil {
		t.Fatal(err)
	}
	if got := d.Id(); got != "org-1/ag-1" {
		t.Fatalf("created ID = %q", got)
	}
	if assignments["ag-1"] != 1500 || assignments["ag-other"] != 2000 {
		t.Fatalf("create changed unexpected assignments: %v", assignments)
	}

	if err := d.Set("value", 1600); err != nil {
		t.Fatal(err)
	}
	if err := resourceAccountGroupQuotaUpdate(d, apiClient); err != nil {
		t.Fatal(err)
	}
	if assignments["ag-1"] != 1600 || assignments["ag-other"] != 2000 {
		t.Fatalf("update changed unexpected assignments: %v", assignments)
	}

	if err := resourceAccountGroupQuotaDelete(d, apiClient); err != nil {
		t.Fatal(err)
	}
	if d.Id() != "" || len(assignments) != 1 || assignments["ag-other"] != 2000 {
		t.Fatalf("delete changed unexpected assignments: ID=%q assignments=%v", d.Id(), assignments)
	}
}

func TestResourceAccountGroupQuotaImport(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/quotas" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"quotas":[{"accountGroupQuotas":[{"aid":"ag-1","value":1500}]}]}`)
	}))
	defer server.Close()

	d := resourceAccountGroupQuota().Data(&terraform.InstanceState{ID: "org-1/ag-1"})
	states, err := resourceAccountGroupQuotaImport(context.Background(), d, testQuotaAPIClient(server))
	if err != nil || len(states) != 1 || states[0].Id() != "org-1/ag-1" || d.Get("value") != 1500 {
		t.Fatalf("import result = %#v, %v", states, err)
	}
	invalid := resourceAccountGroupQuota().Data(&terraform.InstanceState{ID: "invalid"})
	if _, err := resourceAccountGroupQuotaImport(context.Background(), invalid, nil); err == nil {
		t.Fatal("expected invalid import ID to fail")
	}
}

func testQuotaAPIClient(server *httptest.Server) *client.APIClient {
	return client.NewAPIClient(&client.Configuration{
		AuthToken:  "test-token",
		ServerURL:  server.URL,
		HTTPClient: server.Client(),
		Context:    context.Background(),
	})
}

func accountGroupQuotaResourceData(t *testing.T, orgID, aid, value string) *schema.ResourceData {
	t.Helper()
	return resourceAccountGroupQuota().Data(&terraform.InstanceState{
		ID: accountGroupQuotaID(orgID, aid),
		Attributes: map[string]string{
			"organization_id":  orgID,
			"account_group_id": aid,
			"value":            value,
		},
	})
}
