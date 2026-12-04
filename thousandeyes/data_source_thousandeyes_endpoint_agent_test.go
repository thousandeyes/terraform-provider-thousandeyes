package thousandeyes

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/thousandeyes/thousandeyes-sdk-go/v3/client"
)

func TestDataSourceEndpointAgentRead_Success(t *testing.T) {
	const (
		agentName = "Alice's laptop"
		agentID   = "endpoint-agent-123"
		aid       = "12345"
	)

	var requestCount int
	transport := endpointAgentRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		requestCount++
		if r.URL.Path != "/v7/endpoint/agents" {
			t.Errorf("expected path /v7/endpoint/agents, got %q", r.URL.Path)
		}
		if got := r.URL.Query().Get("agentName"); got != agentName {
			t.Errorf("expected agentName query %q, got %q", agentName, got)
		}
		if got := r.URL.Query().Get("aid"); got != aid {
			t.Errorf("expected aid query %q, got %q", aid, got)
		}
		return endpointAgentJSONResponse(http.StatusOK, `{"agents":[{"id":"other-id","name":"Other laptop"},{"id":"endpoint-agent-123","name":"Alice's laptop"}]}`), nil
	})

	d := schema.TestResourceDataRaw(t, dataSourceThousandeyesEndpointAgent().Schema, map[string]interface{}{
		"agent_name": agentName,
	})
	err := dataSourceEndpointAgentRead(d, newEndpointAgentTestClient(transport, aid))
	if err != nil {
		t.Fatalf("expected successful lookup, got %v", err)
	}
	if requestCount != 1 {
		t.Fatalf("expected one API request, got %d", requestCount)
	}
	if d.Id() != agentID {
		t.Fatalf("expected Terraform ID %q, got %q", agentID, d.Id())
	}
	if got := d.Get("agent_id").(string); got != agentID {
		t.Fatalf("expected agent_id %q, got %q", agentID, got)
	}
	if got := d.Get("agent_name").(string); got != agentName {
		t.Fatalf("expected agent_name %q, got %q", agentName, got)
	}
}

func TestDataSourceEndpointAgentRead_PaginatesUntilExactMatch(t *testing.T) {
	const agentName = "Alice's laptop"
	var requests int
	transport := endpointAgentRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		requests++
		if got := r.URL.Query().Get("agentName"); got != agentName {
			t.Errorf("request %d: expected agentName %q, got %q", requests, agentName, got)
		}
		switch requests {
		case 1:
			if got := r.URL.Query().Get("cursor"); got != "" {
				t.Errorf("first request should not have a cursor, got %q", got)
			}
			return endpointAgentJSONResponse(http.StatusOK, `{"agents":[{"id":"first-page-id","name":"Different laptop"}],"_links":{"next":{"href":"https://api.thousandeyes.com/v7/endpoint/agents?agentName=Alice%27s+laptop&cursor=page-two"}}}`), nil
		case 2:
			if got := r.URL.Query().Get("cursor"); got != "page-two" {
				t.Errorf("expected second-page cursor %q, got %q", "page-two", got)
			}
			return endpointAgentJSONResponse(http.StatusOK, `{"agents":[{"id":"endpoint-agent-456","name":"Alice's laptop"}]}`), nil
		default:
			t.Errorf("unexpected request %d", requests)
			return endpointAgentJSONResponse(http.StatusInternalServerError, `{}`), nil
		}
	})

	d := schema.TestResourceDataRaw(t, dataSourceThousandeyesEndpointAgent().Schema, map[string]interface{}{
		"agent_name": agentName,
	})
	if err := dataSourceEndpointAgentRead(d, newEndpointAgentTestClient(transport, "12345")); err != nil {
		t.Fatalf("expected successful lookup on second page, got %v", err)
	}
	if requests != 2 {
		t.Fatalf("expected two API requests, got %d", requests)
	}
	if d.Id() != "endpoint-agent-456" || d.Get("agent_id").(string) != "endpoint-agent-456" {
		t.Fatalf("expected second-page agent ID in state, got ID %q and agent_id %q", d.Id(), d.Get("agent_id").(string))
	}
}

func TestDataSourceEndpointAgentRead_NotFoundWhenNoExactNameMatch(t *testing.T) {
	transport := endpointAgentRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		return endpointAgentJSONResponse(http.StatusOK, `{"agents":[{"id":"partial-id","name":"Alice's laptop (backup)"}]}`), nil
	})
	d := schema.TestResourceDataRaw(t, dataSourceThousandeyesEndpointAgent().Schema, map[string]interface{}{
		"agent_name": "Alice's laptop",
	})
	err := dataSourceEndpointAgentRead(d, newEndpointAgentTestClient(transport, "12345"))
	if err == nil {
		t.Fatal("expected an error when no exact name match exists")
	}
	if !strings.Contains(err.Error(), "Alice's laptop") {
		t.Fatalf("expected no-match error to name the requested agent, got %v", err)
	}
}

func TestDataSourceEndpointAgentRead_PropagatesAPIError(t *testing.T) {
	transport := endpointAgentRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		return endpointAgentJSONResponse(http.StatusInternalServerError, `{"error":"temporary failure"}`), nil
	})
	d := schema.TestResourceDataRaw(t, dataSourceThousandeyesEndpointAgent().Schema, map[string]interface{}{
		"agent_name": "Alice's laptop",
	})
	err := dataSourceEndpointAgentRead(d, newEndpointAgentTestClient(transport, "12345"))
	if err == nil {
		t.Fatal("expected API error to be returned")
	}
}

func TestDataSourceEndpointAgentRead_RefreshesDriftedID(t *testing.T) {
	const agentName = "Alice's laptop"
	responses := []string{
		`{"agents":[{"id":"old-agent-id","name":"Alice's laptop"}]}`,
		`{"agents":[{"id":"new-agent-id","name":"Alice's laptop"}]}`,
	}
	var reads int
	transport := endpointAgentRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		if reads >= len(responses) {
			return nil, fmt.Errorf("unexpected extra API read %d", reads+1)
		}
		body := responses[reads]
		reads++
		return endpointAgentJSONResponse(http.StatusOK, body), nil
	})
	d := schema.TestResourceDataRaw(t, dataSourceThousandeyesEndpointAgent().Schema, map[string]interface{}{
		"agent_name": agentName,
	})
	apiClient := newEndpointAgentTestClient(transport, "12345")

	if err := dataSourceEndpointAgentRead(d, apiClient); err != nil {
		t.Fatalf("first read failed: %v", err)
	}
	if d.Id() != "old-agent-id" || d.Get("agent_id").(string) != "old-agent-id" {
		t.Fatalf("expected initial ID old-agent-id, got Terraform ID %q and agent_id %q", d.Id(), d.Get("agent_id").(string))
	}

	if err := dataSourceEndpointAgentRead(d, apiClient); err != nil {
		t.Fatalf("second read failed: %v", err)
	}
	if d.Id() != "new-agent-id" {
		t.Fatalf("expected refreshed Terraform ID new-agent-id, got %q", d.Id())
	}
	if got := d.Get("agent_id").(string); got != "new-agent-id" {
		t.Fatalf("expected refreshed agent_id new-agent-id, got %q", got)
	}
	if got := d.Get("agent_name").(string); got != agentName {
		t.Fatalf("expected configured name %q after refresh, got %q", agentName, got)
	}
}

func newEndpointAgentTestClient(transport http.RoundTripper, aid string) *client.APIClient {
	cfg := &client.Configuration{
		ServerURL: "https://api.example.test/v7",
		HTTPClient: &http.Client{
			Transport: transport,
		},
		Context: context.WithValue(context.Background(), accountGroupIdKey, aid),
	}
	httpClient := cfg.HTTPClient
	apiClient := client.NewAPIClient(cfg)
	// Bypass the SDK retry wrapper: these mocks test error handling, not retries.
	apiClient.GetConfig().HTTPClient = httpClient
	return apiClient
}

func endpointAgentJSONResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header: http.Header{
			"Content-Type": []string{"application/json"},
		},
		Body: io.NopCloser(strings.NewReader(body)),
	}
}

type endpointAgentRoundTripFunc func(r *http.Request) (*http.Response, error)

func (f endpointAgentRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestDataSourceThousandeyesTestRead_LookupByExactNameExcludesSavedEvents(t *testing.T) {
	const (
		testName = "Production API"
		testID   = "test-123"
		aid      = "456"
	)
	transport := endpointAgentRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/v7/tests" {
			t.Errorf("expected path /v7/tests, got %q", r.URL.Path)
		}
		if got := r.URL.Query().Get("aid"); got != aid {
			t.Errorf("expected aid %q, got %q", aid, got)
		}
		return endpointAgentJSONResponse(http.StatusOK, `{
			"tests": [
				{"testId":"snapshot-1","testName":"Production API","type":"api","savedEvent":true},
				{"testId":"test-123","testName":"Production API","type":"api","interval":60,"enabled":true,"alertsEnabled":false,"description":"Production API availability"}
			]
		}`), nil
	})
	d := schema.TestResourceDataRaw(t, dataSourceThousandeyesTest().Schema, map[string]interface{}{
		"test_name": testName,
	})

	if err := dataSourceThousandeyesTestRead(d, newEndpointAgentTestClient(transport, aid)); err != nil {
		t.Fatalf("expected exact-name lookup to succeed, got %v", err)
	}
	if d.Id() != testID {
		t.Fatalf("expected Terraform ID %q, got %q", testID, d.Id())
	}
	if got := d.Get("test_id").(string); got != testID {
		t.Fatalf("expected test_id %q, got %q", testID, got)
	}
	if got := d.Get("test_name").(string); got != testName {
		t.Fatalf("expected test_name %q, got %q", testName, got)
	}
	if got := d.Get("test_type").(string); got != "api" {
		t.Fatalf("expected test_type api, got %q", got)
	}
	if got := d.Get("interval").(int); got != 60 {
		t.Fatalf("expected interval 60, got %d", got)
	}
	if got := d.Get("enabled").(bool); !got {
		t.Fatal("expected enabled to be true")
	}
	if got := d.Get("alerts_enabled").(bool); got {
		t.Fatal("expected alerts_enabled to be false")
	}
	if got := d.Get("description").(string); got != "Production API availability" {
		t.Fatalf("unexpected description %q", got)
	}
}

func TestDataSourceThousandeyesTestRead_LookupByID(t *testing.T) {
	const testID = "test-456"
	transport := endpointAgentRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		return endpointAgentJSONResponse(http.StatusOK, `{
			"tests": [
				{"testId":"test-123","testName":"Other test","type":"http-server"},
				{"testId":"test-456","testName":"Target test","type":"http-server"}
			]
		}`), nil
	})
	d := schema.TestResourceDataRaw(t, dataSourceThousandeyesTest().Schema, map[string]interface{}{
		"test_id": testID,
	})

	if err := dataSourceThousandeyesTestRead(d, newEndpointAgentTestClient(transport, "")); err != nil {
		t.Fatalf("expected ID lookup to succeed, got %v", err)
	}
	if d.Id() != testID || d.Get("test_name").(string) != "Target test" {
		t.Fatalf("unexpected lookup result: ID %q, name %q", d.Id(), d.Get("test_name"))
	}
}

func TestDataSourceThousandeyesTestRead_NotFound(t *testing.T) {
	transport := endpointAgentRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		return endpointAgentJSONResponse(http.StatusOK, `{"tests":[{"testId":"other","testName":"Other test"}]}`), nil
	})
	d := schema.TestResourceDataRaw(t, dataSourceThousandeyesTest().Schema, map[string]interface{}{
		"test_name": "Missing test",
	})

	err := dataSourceThousandeyesTestRead(d, newEndpointAgentTestClient(transport, ""))
	if err == nil || !strings.Contains(err.Error(), `exact name "Missing test"`) {
		t.Fatalf("expected a descriptive not-found error, got %v", err)
	}
}

func TestDataSourceThousandeyesTestRead_AmbiguousName(t *testing.T) {
	transport := endpointAgentRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		return endpointAgentJSONResponse(http.StatusOK, `{
			"tests": [
				{"testId":"test-1","testName":"Duplicate"},
				{"testId":"test-2","testName":"Duplicate"}
			]
		}`), nil
	})
	d := schema.TestResourceDataRaw(t, dataSourceThousandeyesTest().Schema, map[string]interface{}{
		"test_name": "Duplicate",
	})

	err := dataSourceThousandeyesTestRead(d, newEndpointAgentTestClient(transport, ""))
	if err == nil || !strings.Contains(err.Error(), "use test_id") {
		t.Fatalf("expected ambiguity error to recommend test_id, got %v", err)
	}
}

func TestDataSourceThousandeyesTestRead_PropagatesAPIError(t *testing.T) {
	transport := endpointAgentRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		return endpointAgentJSONResponse(http.StatusInternalServerError, `{"error":"temporary failure"}`), nil
	})
	d := schema.TestResourceDataRaw(t, dataSourceThousandeyesTest().Schema, map[string]interface{}{
		"test_id": "test-123",
	})

	if err := dataSourceThousandeyesTestRead(d, newEndpointAgentTestClient(transport, "")); err == nil {
		t.Fatal("expected API error to be returned")
	}
}

func TestDataSourceThousandeyesTestRead_RejectsInvalidSelector(t *testing.T) {
	tests := []struct {
		name   string
		config map[string]interface{}
	}{
		{name: "missing selector", config: map[string]interface{}{}},
		{name: "both selectors", config: map[string]interface{}{"test_id": "test-123", "test_name": "Target"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transport := endpointAgentRoundTripFunc(func(r *http.Request) (*http.Response, error) {
				return nil, fmt.Errorf("unexpected API request for invalid selector")
			})
			d := schema.TestResourceDataRaw(t, dataSourceThousandeyesTest().Schema, tt.config)
			err := dataSourceThousandeyesTestRead(d, newEndpointAgentTestClient(transport, ""))
			if err == nil || !strings.Contains(err.Error(), "exactly one of test_id or test_name") {
				t.Fatalf("expected selector validation error, got %v", err)
			}
		})
	}
}

func TestAccThousandEyesTestDataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}

	testCases := []struct {
		name        string
		testIDEnv   string
		description string
	}{
		{name: "cloud-agent", testIDEnv: "TE_CLOUD_TEST_ID", description: "an existing synthetic test using Cloud Agents"},
		{name: "enterprise-agent", testIDEnv: "TE_ENTERPRISE_TEST_ID", description: "an existing synthetic test using Enterprise Agents"},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			testID := os.Getenv(tc.testIDEnv)
			if testID == "" {
				t.Skipf("set %s to the ID of %s to run this acceptance test", tc.testIDEnv, tc.description)
			}
			token := os.Getenv("TE_TOKEN")
			if token == "" {
				t.Fatal("TE_TOKEN must be set to run this acceptance test")
			}

			config := fmt.Sprintf(`
provider "thousandeyes" {
  token = %q
}

data "thousandeyes_test" "selected" {
  test_id = %q
}
`, token, testID)

			resource.Test(t, resource.TestCase{
				PreCheck:          func() { testAccPreCheck(t) },
				ProviderFactories: providerFactories,
				Steps: []resource.TestStep{{
					Config: config,
					Check: resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr("data.thousandeyes_test.selected", "test_id", testID),
						resource.TestCheckResourceAttrSet("data.thousandeyes_test.selected", "test_name"),
					),
				}},
			})
		})
	}
}

func TestAccThousandEyesEndpointTestDataSources(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}
	if os.Getenv("TE_TOKEN") == "" {
		t.Fatal("TE_TOKEN must be set to run Endpoint data source acceptance tests")
	}

	testCases := []struct {
		name        string
		testIDEnv   string
		dataSource  string
		description string
	}{
		{
			name:        "scheduled",
			testIDEnv:   "TE_ENDPOINT_SCHEDULED_TEST_ID",
			dataSource:  "thousandeyes_endpoint_scheduled_test",
			description: "an existing scheduled Endpoint test",
		},
		{
			name:        "dynamic",
			testIDEnv:   "TE_ENDPOINT_DYNAMIC_TEST_ID",
			dataSource:  "thousandeyes_endpoint_dynamic_test",
			description: "an existing dynamic Endpoint Agent-to-Server test",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			testID := os.Getenv(tc.testIDEnv)
			if testID == "" {
				t.Skipf("set %s to the ID of %s to run this acceptance test", tc.testIDEnv, tc.description)
			}

			config := fmt.Sprintf(`
provider "thousandeyes" {}

data "%s" "selected" {
  test_id = %q
}
`, tc.dataSource, testID)

			resource.Test(t, resource.TestCase{
				PreCheck:          func() { testAccPreCheck(t) },
				ProviderFactories: providerFactories,
				Steps: []resource.TestStep{{
					Config: config,
					Check: resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr("data."+tc.dataSource+".selected", "test_id", testID),
						resource.TestCheckResourceAttrSet("data."+tc.dataSource+".selected", "test_name"),
					),
				}},
			})
		})
	}
}

func TestDataSourceEndpointTestLookups(t *testing.T) {
	testCases := []struct {
		name string
		path string
		new  func() *schema.Resource
		read func(*schema.ResourceData, interface{}) error
	}{
		{
			name: "scheduled",
			path: "/v7/endpoint/tests/scheduled-tests",
			new:  dataSourceThousandeyesEndpointScheduledTest,
			read: dataSourceThousandeyesEndpointScheduledTestRead,
		},
		{
			name: "dynamic",
			path: "/v7/endpoint/tests/dynamic-tests/agent-to-server",
			new:  dataSourceThousandeyesEndpointDynamicTest,
			read: dataSourceThousandeyesEndpointDynamicTestRead,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			for _, lookup := range []struct {
				name          string
				response      string
				wantErr       string
				wantID        string
				selector      string
				selectorValue string
				wantName      string
			}{
				{
					name:          "matches exact name and applies account group",
					response:      `{"tests":[{"testId":"endpoint-test-1","testName":"Production endpoint","type":"agent-to-server"}]}`,
					wantID:        "endpoint-test-1",
					selector:      "test_name",
					selectorValue: "Production endpoint",
					wantName:      "Production endpoint",
				},
				{
					name:          "matches ID",
					response:      `{"tests":[{"testId":"other","testName":"Other","type":"agent-to-server"},{"testId":"endpoint-test-1","testName":"Production endpoint","type":"agent-to-server"}]}`,
					wantID:        "endpoint-test-1",
					selector:      "test_id",
					selectorValue: "endpoint-test-1",
					wantName:      "Production endpoint",
				},
				{
					name:          "missing test",
					response:      `{"tests":[{"testId":"other","testName":"Other","type":"agent-to-server"}]}`,
					wantErr:       `exact name "Missing"`,
					selector:      "test_name",
					selectorValue: "Missing",
				},
				{
					name:          "ambiguous name",
					response:      `{"tests":[{"testId":"endpoint-test-1","testName":"Duplicate","type":"agent-to-server"},{"testId":"endpoint-test-2","testName":"Duplicate","type":"agent-to-server"}]}`,
					wantErr:       "use test_id",
					selector:      "test_name",
					selectorValue: "Duplicate",
				},
			} {
				t.Run(lookup.name, func(t *testing.T) {
					const aid = "456"
					transport := endpointAgentRoundTripFunc(func(r *http.Request) (*http.Response, error) {
						if r.URL.Path != tc.path {
							t.Errorf("expected path %q, got %q", tc.path, r.URL.Path)
						}
						if got := r.URL.Query().Get("aid"); got != aid {
							t.Errorf("expected aid %q, got %q", aid, got)
						}
						return endpointAgentJSONResponse(http.StatusOK, lookup.response), nil
					})
					d := schema.TestResourceDataRaw(t, tc.new().Schema, map[string]interface{}{
						lookup.selector: lookup.selectorValue,
					})
					err := tc.read(d, newEndpointAgentTestClient(transport, aid))
					if lookup.wantErr != "" {
						if err == nil || !strings.Contains(err.Error(), lookup.wantErr) {
							t.Fatalf("expected error containing %q, got %v", lookup.wantErr, err)
						}
						return
					}
					if err != nil {
						t.Fatalf("expected lookup to succeed, got %v", err)
					}
					if d.Id() != lookup.wantID || d.Get("test_id").(string) != lookup.wantID {
						t.Fatalf("expected test ID %q, got Terraform ID %q and test_id %q", lookup.wantID, d.Id(), d.Get("test_id").(string))
					}
					if got := d.Get("test_name").(string); got != lookup.wantName {
						t.Fatalf("expected test_name %q, got %q", lookup.wantName, got)
					}
				})
			}
		})
	}
}
