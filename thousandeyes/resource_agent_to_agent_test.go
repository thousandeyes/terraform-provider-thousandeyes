package thousandeyes

import (
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/tests"
)

func TestAccThousandEyesAgentToAgent(t *testing.T) {
	var httpResourceName = "thousandeyes_agent_to_agent.test"
	var testCases = []struct {
		name                 string
		createResourceFile   string
		updateResourceFile   string
		resourceName         string
		checkDestroyFunction func(*terraform.State) error
		checkCreateFunc      []resource.TestCheckFunc
		checkUpdateFunc      []resource.TestCheckFunc
	}{
		{
			name:                 "create_update_delete_agent_to_agent_test",
			createResourceFile:   "acceptance_resources/agent_to_agent/basic.tf",
			updateResourceFile:   "acceptance_resources/agent_to_agent/update.tf",
			resourceName:         httpResourceName,
			checkDestroyFunction: testAccCheckAgentToAgentResourceDestroy,
			checkCreateFunc: []resource.TestCheckFunc{
				resource.TestCheckResourceAttr(httpResourceName, "direction", "bidirectional"),
				resource.TestCheckResourceAttr(httpResourceName, "protocol", "tcp"),
				resource.TestCheckResourceAttr(httpResourceName, "interval", "120"),
				resource.TestCheckResourceAttr(httpResourceName, "alerts_enabled", "true"),
				resource.TestCheckResourceAttr(httpResourceName, "alert_rules.#", "2"),
			},
			checkUpdateFunc: []resource.TestCheckFunc{
				resource.TestCheckResourceAttr(httpResourceName, "direction", "bidirectional"),
				resource.TestCheckResourceAttr(httpResourceName, "protocol", "tcp"),
				resource.TestCheckResourceAttr(httpResourceName, "interval", "300"),
				resource.TestCheckResourceAttr(httpResourceName, "alerts_enabled", "true"),
				resource.TestCheckResourceAttr(httpResourceName, "alert_rules.#", "2"),
				resource.TestCheckResourceAttr(httpResourceName, "monitors.#", "0"),
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			suffix := testAccTestNameSuffix()
			createConfig, createName := testAccConfigWithTestNameSuffix(t, testAccThousandEyesAgentToAgentConfig(tc.createResourceFile), suffix)
			updateConfig, updateName := testAccConfigWithTestNameSuffix(t, testAccThousandEyesAgentToAgentConfig(tc.updateResourceFile), suffix)
			createChecks := append([]resource.TestCheckFunc{resource.TestCheckResourceAttr(tc.resourceName, "test_name", createName)}, tc.checkCreateFunc...)
			updateChecks := append([]resource.TestCheckFunc{resource.TestCheckResourceAttr(tc.resourceName, "test_name", updateName)}, tc.checkUpdateFunc...)
			resource.Test(t, resource.TestCase{
				PreCheck:          func() { testAccPreCheck(t) },
				ProviderFactories: providerFactories,
				CheckDestroy:      tc.checkDestroyFunction,
				Steps: []resource.TestStep{
					{
						Config: createConfig,
						Check:  resource.ComposeTestCheckFunc(createChecks...),
					},
					{
						Config:   createConfig,
						PlanOnly: true,
					},
					{
						Config: updateConfig,
						Check:  resource.ComposeTestCheckFunc(updateChecks...),
					},
					{
						Config:   updateConfig,
						PlanOnly: true,
					},
				},
			})
		})
	}
	t.Run("update_without_alert_rules", func(t *testing.T) {
		testAccAlertRulesOmitted(t, "thousandeyes_agent_to_agent.test", "thousandeyes_agent_to_agent", "agent_to_agent", getAgentToAgent)
	})
}

func testAccCheckAgentToAgentResourceDestroy(s *terraform.State) error {
	resourceList := []ResourceType{
		{
			ResourceName: "thousandeyes_agent_to_agent",
			GetResource: func(id string) (interface{}, error) {
				return getAgentToAgent(id)
			}},
	}
	return testAccCheckResourceDestroy(resourceList, s)
}

func testAccThousandEyesAgentToAgentConfig(testResource string) string {
	content, err := os.ReadFile(testResource)
	if err != nil {
		panic(err)
	}
	return string(content)
}

func getAgentToAgent(id string) (interface{}, error) {
	api := (*tests.AgentToAgentTestsAPIService)(&testClient.Common)
	req := api.GetAgentToAgentTest(id).Expand(knownExpandTestOptions())
	req = SetAidFromContext(testClient.GetConfig().Context, req)
	resp, _, err := req.Execute()
	return resp, err
}
