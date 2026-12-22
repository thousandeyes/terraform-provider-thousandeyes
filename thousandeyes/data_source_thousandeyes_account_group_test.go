package thousandeyes

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/stretchr/testify/require"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/client"
)

func TestDataSourceThousandEyesAccountGroupOrganization(t *testing.T) {
	tests := []struct {
		name    string
		fields  string
		orgID   string
		orgName string
	}{
		{
			name:    "organization fields returned",
			fields:  `, "orgId": "org-42", "organizationName": "SRE Organization"`,
			orgID:   "org-42",
			orgName: "SRE Organization",
		},
		{name: "organization fields omitted"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/account-groups" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprintf(w, `{"accountGroups": [
					{"aid": "unnamed"},
					{"aid": "decoy", "accountGroupName": "SRE Sandbox", "orgId": "org-decoy"},
					{"aid": "123", "accountGroupName": "SRE"%s}
				]}`, tt.fields)
			}))
			defer server.Close()

			dataSource := Provider().DataSourcesMap["thousandeyes_account_group"]
			require.NotNil(t, dataSource)
			d := schema.TestResourceDataRaw(t, dataSource.Schema, map[string]interface{}{"name": "SRE"})
			apiClient := client.NewAPIClient(&client.Configuration{
				ServerURL:  server.URL,
				HTTPClient: server.Client(),
				Context:    context.Background(),
			})
			require.NoError(t, dataSource.Read(d, apiClient))
			require.Equal(t, "123", d.Id())
			require.Equal(t, "SRE", d.Get("name"))
			require.Equal(t, "123", d.Get("aid"))
			require.Equal(t, tt.orgID, d.Get("org_id"))
			require.Equal(t, tt.orgName, d.Get("organization_name"))
		})
	}
}
