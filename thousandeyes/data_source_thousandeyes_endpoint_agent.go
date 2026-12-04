package thousandeyes

import (
	"fmt"
	"log"
	"net/url"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/thousandeyes/thousandeyes-sdk-go/v3/client"
	"github.com/thousandeyes/thousandeyes-sdk-go/v3/endpointagents"
	"github.com/thousandeyes/thousandeyes-sdk-go/v3/endpointtests"
)

func dataSourceThousandeyesEndpointAgent() *schema.Resource {
	return &schema.Resource{
		Read: dataSourceEndpointAgentRead,
		Schema: map[string]*schema.Schema{
			"agent_name": {
				Type:        schema.TypeString,
				Required:    true,
				Description: "The exact name of the Endpoint Agent to look up.",
			},
			"agent_id": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The unique ID of the Endpoint Agent.",
			},
		},
		Description: "Use this data source to look up an existing ThousandEyes Endpoint Agent by exact name. For more information, see [List Endpoint Agents](https://developer.cisco.com/docs/thousandeyes/list-endpoint-agents/).",
	}
}

func dataSourceEndpointAgentRead(d *schema.ResourceData, meta interface{}) error {
	apiClient := meta.(*client.APIClient)
	api := (*endpointagents.EndpointAgentsAPIService)(&apiClient.Common)
	searchName := d.Get("agent_name").(string)

	log.Printf("[INFO] Reading ThousandEyes Endpoint Agent %q", searchName)

	var cursor string
	for {
		req := api.GetEndpointAgents().AgentName(searchName)
		req = SetAidFromContext(apiClient.GetConfig().Context, req)
		if cursor != "" {
			req = req.Cursor(cursor)
		}

		resp, _, err := req.Execute()
		if err != nil {
			return err
		}
		if resp == nil {
			return fmt.Errorf("received an empty response while looking up Endpoint Agent %q", searchName)
		}

		for _, agent := range resp.GetAgents() {
			if agent.GetName() != searchName {
				continue
			}

			agentID := agent.GetId()
			if agentID == "" {
				return fmt.Errorf("endpoint agent %q was returned without an ID", searchName)
			}

			d.SetId(agentID)
			if err := d.Set("agent_name", agent.GetName()); err != nil {
				return err
			}
			if err := d.Set("agent_id", agentID); err != nil {
				return err
			}
			return nil
		}

		links := resp.GetLinks()
		next, ok := links.GetNextOk()
		if !ok || next == nil || next.GetHref() == "" {
			break
		}

		nextURL, err := url.Parse(next.GetHref())
		if err != nil {
			return fmt.Errorf("unable to parse next Endpoint Agents page link: %w", err)
		}
		cursor = nextURL.Query().Get("cursor")
		if cursor == "" {
			return fmt.Errorf("next Endpoint Agents page link did not contain a cursor")
		}
	}

	return fmt.Errorf("unable to locate any Endpoint Agent with the name: %s", searchName)
}

func endpointTestLookupSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"test_id": {
			Type:         schema.TypeString,
			Optional:     true,
			Computed:     true,
			ExactlyOneOf: []string{"test_name"},
			Description:  "The exact ID of the Endpoint test to look up.",
		},
		"test_name": {
			Type:         schema.TypeString,
			Optional:     true,
			Computed:     true,
			ExactlyOneOf: []string{"test_id"},
			Description:  "The exact name of the Endpoint test to look up.",
		},
	}
}

func dataSourceThousandeyesEndpointScheduledTest() *schema.Resource {
	return &schema.Resource{
		Read:        dataSourceThousandeyesEndpointScheduledTestRead,
		Schema:      endpointTestLookupSchema(),
		Description: "Looks up a scheduled Endpoint test using exactly one of test_id or test_name; test_name matching is exact. When configured, account_group_id (or TE_AID) scopes the lookup. A missing test or ambiguous name returns an error; use test_id to select a unique test.",
	}
}

func dataSourceThousandeyesEndpointScheduledTestRead(d *schema.ResourceData, meta interface{}) error {
	apiClient := meta.(*client.APIClient)
	api := (*endpointtests.EndpointScheduledTestsAPIService)(&apiClient.Common)

	testID := d.Get("test_id").(string)
	testName := d.Get("test_name").(string)
	if (testID == "") == (testName == "") {
		return fmt.Errorf("exactly one of test_id or test_name must be set")
	}

	req := api.GetEndpointScheduledTests()
	req = SetAidFromContext(apiClient.GetConfig().Context, req)
	resp, _, err := req.Execute()
	if err != nil {
		return err
	}
	if resp == nil {
		return fmt.Errorf("received an empty response while looking up scheduled Endpoint test")
	}

	var found *endpointtests.EndpointTest
	matches := 0
	for i := range resp.GetTests() {
		test := &resp.GetTests()[i]
		if testID != "" && test.GetTestId() != testID {
			continue
		}
		if testName != "" && test.GetTestName() != testName {
			continue
		}
		found = test
		matches++
	}
	if err := validateEndpointTestLookupResult(testID, testName, matches); err != nil {
		return err
	}
	if found.GetTestId() == "" {
		return fmt.Errorf("scheduled Endpoint test %q was returned without an ID", found.GetTestName())
	}

	d.SetId(found.GetTestId())
	if err := d.Set("test_id", found.GetTestId()); err != nil {
		return err
	}
	if err := d.Set("test_name", found.GetTestName()); err != nil {
		return err
	}
	return nil
}

func dataSourceThousandeyesEndpointDynamicTest() *schema.Resource {
	return &schema.Resource{
		Read:        dataSourceThousandeyesEndpointDynamicTestRead,
		Schema:      endpointTestLookupSchema(),
		Description: "Looks up a dynamic Endpoint Agent-to-Server test using exactly one of test_id or test_name; test_name matching is exact. When configured, account_group_id (or TE_AID) scopes the lookup. A missing test or ambiguous name returns an error; use test_id to select a unique test.",
	}
}

func dataSourceThousandeyesEndpointDynamicTestRead(d *schema.ResourceData, meta interface{}) error {
	apiClient := meta.(*client.APIClient)
	api := (*endpointtests.AgentToServerEndpointDynamicTestsAPIService)(&apiClient.Common)

	testID := d.Get("test_id").(string)
	testName := d.Get("test_name").(string)
	if (testID == "") == (testName == "") {
		return fmt.Errorf("exactly one of test_id or test_name must be set")
	}

	req := api.GetAgentToServerEndpointDynamicTests()
	req = SetAidFromContext(apiClient.GetConfig().Context, req)
	resp, _, err := req.Execute()
	if err != nil {
		return err
	}
	if resp == nil {
		return fmt.Errorf("received an empty response while looking up dynamic Endpoint test")
	}

	var found *endpointtests.DynamicTest
	matches := 0
	for i := range resp.GetTests() {
		test := &resp.GetTests()[i]
		if testID != "" && test.GetTestId() != testID {
			continue
		}
		if testName != "" && test.GetTestName() != testName {
			continue
		}
		found = test
		matches++
	}
	if err := validateEndpointTestLookupResult(testID, testName, matches); err != nil {
		return err
	}
	if found.GetTestId() == "" {
		return fmt.Errorf("dynamic Endpoint test %q was returned without an ID", found.GetTestName())
	}

	d.SetId(found.GetTestId())
	if err := d.Set("test_id", found.GetTestId()); err != nil {
		return err
	}
	if err := d.Set("test_name", found.GetTestName()); err != nil {
		return err
	}
	return nil
}

func validateEndpointTestLookupResult(testID, testName string, matches int) error {
	if matches == 0 {
		if testID != "" {
			return fmt.Errorf("unable to locate an Endpoint test with ID %q", testID)
		}
		return fmt.Errorf("unable to locate an Endpoint test with exact name %q", testName)
	}
	if matches > 1 {
		if testID != "" {
			return fmt.Errorf("endpoint test ID %q matched %d tests", testID, matches)
		}
		return fmt.Errorf("endpoint test name %q matched %d tests; use test_id to select a unique test", testName, matches)
	}
	return nil
}
