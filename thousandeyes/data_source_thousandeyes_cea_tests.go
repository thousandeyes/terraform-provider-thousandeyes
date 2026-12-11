package thousandeyes

import (
	"fmt"
	"log"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/thousandeyes/thousandeyes-sdk-go/v3/client"
	"github.com/thousandeyes/thousandeyes-sdk-go/v3/tests"
)

func dataSourceThousandeyesCeaTest() *schema.Resource {
	return &schema.Resource{
		Read: dataSourceThousandeyesCeaTestRead,
		Schema: map[string]*schema.Schema{
			"test_id": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The ID of the configured synthetic test.",
			},
			"test_name": {
				Type:        schema.TypeString,
				Required:    true,
				Description: "The exact name of the configured synthetic test to look up.",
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
		Description: "Looks up a configured Network and App Synthetic test using Cloud and Enterprise Agents by exact test name. When configured, account_group_id (or TE_AID) scopes the lookup. Saved events are excluded. A missing test returns an error; if multiple tests match, the first match is returned.",
	}
}

func dataSourceThousandeyesCeaTestRead(d *schema.ResourceData, meta interface{}) error {
	apiClient := meta.(*client.APIClient)
	api := (*tests.TestsAPIService)(&apiClient.Common)

	testName := d.Get("test_name").(string)
	if testName == "" {
		return fmt.Errorf("test_name must be set")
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
	for i := range resp.GetTests() {
		test := &resp.GetTests()[i]
		if test.GetSavedEvent() {
			continue
		}
		if test.GetTestName() != testName {
			continue
		}
		found = test
		break
	}
	if found == nil {
		return fmt.Errorf("unable to locate a configured synthetic test with exact name %q", testName)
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
