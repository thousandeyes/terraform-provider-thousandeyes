package thousandeyes

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/client"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/endpointtests"
)

func endpointTestLookupSchema() map[string]*schema.Schema {
	return map[string]*schema.Schema{
		"test_id": {
			Type:        schema.TypeString,
			Computed:    true,
			Description: "The ID of the Endpoint test.",
		},
		"test_name": {
			Type:        schema.TypeString,
			Required:    true,
			Description: "The exact name of the Endpoint test to look up.",
		},
	}
}

func dataSourceThousandeyesEndpointScheduledTest() *schema.Resource {
	return &schema.Resource{
		Read:        dataSourceThousandeyesEndpointScheduledTestRead,
		Schema:      endpointTestLookupSchema(),
		Description: "Looks up a scheduled Endpoint test by exact test name. When configured, account_group_id (or TE_AID) scopes the lookup. A missing test returns an error; if multiple tests match, the first match is returned.",
	}
}

func dataSourceThousandeyesEndpointScheduledTestRead(d *schema.ResourceData, meta interface{}) error {
	apiClient := meta.(*client.APIClient)
	api := (*endpointtests.EndpointScheduledTestsAPIService)(&apiClient.Common)

	testName := d.Get("test_name").(string)
	if testName == "" {
		return fmt.Errorf("test_name must be set")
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

	var found interface {
		GetTestName() string
		GetTestId() string
	}
	for i := range resp.GetTests() {
		test, ok := resp.GetTests()[i].GetActualInstance().(interface {
			GetTestName() string
			GetTestId() string
		})
		if !ok || test.GetTestName() != testName {
			continue
		}
		found = test
		break
	}
	if found == nil {
		return fmt.Errorf("unable to locate a scheduled Endpoint test with exact name %q", testName)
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
		Description: "Looks up a dynamic Endpoint Agent-to-Server test by exact test name. When configured, account_group_id (or TE_AID) scopes the lookup. A missing test returns an error; if multiple tests match, the first match is returned.",
	}
}

func dataSourceThousandeyesEndpointDynamicTestRead(d *schema.ResourceData, meta interface{}) error {
	apiClient := meta.(*client.APIClient)
	api := (*endpointtests.AgentToServerEndpointDynamicTestsAPIService)(&apiClient.Common)

	testName := d.Get("test_name").(string)
	if testName == "" {
		return fmt.Errorf("test_name must be set")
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
	for i := range resp.GetTests() {
		test := &resp.GetTests()[i]
		if test.GetTestName() != testName {
			continue
		}
		found = test
		break
	}
	if found == nil {
		return fmt.Errorf("unable to locate a dynamic Endpoint test with exact name %q", testName)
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
