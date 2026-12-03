package thousandeyes

import (
	"fmt"
	"log"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/thousandeyes/thousandeyes-sdk-go/v3/agents"
	"github.com/thousandeyes/thousandeyes-sdk-go/v3/client"
	"github.com/thousandeyes/thousandeyes-sdk-go/v3/tests"
)

func dataSourceThousandeyesAgent() *schema.Resource {
	return &schema.Resource{
		Read: dataSourceThousandeyesAgentRead,

		Schema: map[string]*schema.Schema{
			"agent_name": {
				Type:        schema.TypeString,
				Required:    true,
				Description: "The name of the agent.",
			},
			"agent_id": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The unique ID of the agent.",
			},
			"ip_addresses": {
				Type:        schema.TypeList,
				Elem:        &schema.Schema{Type: schema.TypeString},
				Computed:    true,
				Description: "The array of IP Addresses entries for the agent.",
			},
		},
		Description: "This data source allows you to define a ThousandEyes agent. For more information, see [Global Vantage Points](https://docs.thousandeyes.com/product-documentation/global-vantage-points).",
	}
}

func dataSourceThousandeyesAgentRead(d *schema.ResourceData, meta interface{}) error {
	apiClient := meta.(*client.APIClient)
	api := (*agents.CloudAndEnterpriseAgentsAPIService)(&apiClient.Common)

	log.Printf("[INFO] Reading Thousandeyes agent")

	searchName := d.Get("agent_name").(string)

	req := api.GetAgents()
	req = SetAidFromContext(apiClient.GetConfig().Context, req)

	resp, _, err := req.Execute()
	if err != nil {
		return err
	}

	var found *agents.AgentResponse

	for _, agent := range resp.GetAgents() {
		if *agent.AgentResponse.AgentName == searchName {
			found = agent.AgentResponse
			break
		}
	}

	if found == nil {
		return fmt.Errorf("unable to locate any agent with the name: %s", searchName)
	}
	log.Printf("[INFO] ## Found Agent agent_id: %d - name: %s", found.AgentId, *found.AgentName)

	d.SetId(*found.AgentId)
	err = d.Set("agent_name", found.AgentName)
	if err != nil {
		return err
	}
	err = d.Set("agent_id", found.AgentId)
	if err != nil {
		return err
	}
	err = d.Set("ip_addresses", found.IpAddresses)
	if err != nil {
		return err
	}

	return nil
}

func dataSourceThousandeyesTest() *schema.Resource {
	return &schema.Resource{
		Read: dataSourceThousandeyesTestRead,
		Schema: map[string]*schema.Schema{
			"test_id": {
				Type:         schema.TypeString,
				Optional:     true,
				Computed:     true,
				ExactlyOneOf: []string{"test_name"},
				Description:  "The exact ID of the configured synthetic test to look up.",
			},
			"test_name": {
				Type:         schema.TypeString,
				Optional:     true,
				Computed:     true,
				ExactlyOneOf: []string{"test_id"},
				Description:  "The exact name of the configured synthetic test to look up.",
			},
			"test_type": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The configured synthetic test type.",
			},
			"interval": {
				Type:        schema.TypeInt,
				Computed:    true,
				Description: "The configured test interval in seconds.",
			},
			"enabled": {
				Type:        schema.TypeBool,
				Computed:    true,
				Description: "Whether the test is enabled.",
			},
			"alerts_enabled": {
				Type:        schema.TypeBool,
				Computed:    true,
				Description: "Whether alerts are enabled for the test.",
			},
			"description": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The description of the test.",
			},
		},
		Description: "Looks up a configured synthetic test using Cloud and Enterprise Agents. Set exactly one of test_id or test_name; names are matched exactly. When configured, account_group_id (or TE_AID) scopes the lookup. Saved events are excluded. A missing test or ambiguous name returns an error; use test_id to select a unique test.",
	}
}

func dataSourceThousandeyesTestRead(d *schema.ResourceData, meta interface{}) error {
	apiClient := meta.(*client.APIClient)
	api := (*tests.TestsAPIService)(&apiClient.Common)

	testID := d.Get("test_id").(string)
	testName := d.Get("test_name").(string)
	if (testID == "") == (testName == "") {
		return fmt.Errorf("exactly one of test_id or test_name must be set")
	}

	log.Printf("[INFO] Looking up configured synthetic test")
	req := api.GetTests()
	req = SetAidFromContext(apiClient.GetConfig().Context, req)
	resp, _, err := req.Execute()
	if err != nil {
		return err
	}
	if resp == nil {
		return fmt.Errorf("received an empty response while looking up configured synthetic test")
	}

	var found *tests.SimpleTest
	matches := 0
	for i := range resp.GetTests() {
		test := &resp.GetTests()[i]
		if test.GetSavedEvent() {
			continue
		}
		if testID != "" && test.GetTestId() != testID {
			continue
		}
		if testName != "" && test.GetTestName() != testName {
			continue
		}
		found = test
		matches++
	}
	if matches == 0 {
		if testID != "" {
			return fmt.Errorf("unable to locate a configured synthetic test with ID %q", testID)
		}
		return fmt.Errorf("unable to locate a configured synthetic test with exact name %q", testName)
	}
	if matches > 1 {
		return fmt.Errorf("configured synthetic test name %q matched %d tests; use test_id to select a unique test", testName, matches)
	}
	if found.GetTestId() == "" {
		return fmt.Errorf("configured synthetic test %q was returned without an ID", found.GetTestName())
	}

	d.SetId(found.GetTestId())
	if err := d.Set("test_id", found.GetTestId()); err != nil {
		return err
	}
	if err := d.Set("test_name", found.GetTestName()); err != nil {
		return err
	}
	if err := d.Set("test_type", string(found.GetType())); err != nil {
		return err
	}
	if err := d.Set("interval", int(found.GetInterval())); err != nil {
		return err
	}
	if err := d.Set("enabled", found.GetEnabled()); err != nil {
		return err
	}
	if err := d.Set("alerts_enabled", found.GetAlertsEnabled()); err != nil {
		return err
	}
	if err := d.Set("description", found.GetDescription()); err != nil {
		return err
	}
	return nil
}
