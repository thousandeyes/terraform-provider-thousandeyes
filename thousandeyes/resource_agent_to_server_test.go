package thousandeyes

import (
	"fmt"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/tests"
)

func TestAccThousandEyesAgentToServer(t *testing.T) {
	var resourceName = "thousandeyes_agent_to_server.test"
	var testCases = []struct {
		name                 string
		createResourceFile   string
		updateResourceFile   string
		resourceName         string
		createTestName       string
		updateTestName       string
		checkDestroyFunction func(*terraform.State) error
		checkCreateFunc      []resource.TestCheckFunc
		checkUpdateFunc      []resource.TestCheckFunc
	}{
		{
			name:                 "create_udate_delete_agent_to_server_test",
			createResourceFile:   "acceptance_resources/agent_to_server/basic.tf",
			updateResourceFile:   "acceptance_resources/agent_to_server/update.tf",
			resourceName:         resourceName,
			createTestName:       "User Acceptance Test - Agent To Server",
			updateTestName:       "User Acceptance Test - Agent To Server (Updated)",
			checkDestroyFunction: testAccCheckAgentToServerResourceDestroy,
			checkCreateFunc: []resource.TestCheckFunc{
				resource.TestCheckResourceAttr(resourceName, "server", "api.stg.thousandeyes.com"),
				resource.TestCheckResourceAttr(resourceName, "protocol", "tcp"),
				resource.TestCheckResourceAttr(resourceName, "interval", "120"),
				resource.TestCheckResourceAttr(resourceName, "probe_mode", "sack"),
				resource.TestCheckResourceAttr(resourceName, "alerts_enabled", "true"),
				resource.TestCheckResourceAttr(resourceName, "alert_rules.#", "2"),
				resource.TestCheckResourceAttr(resourceName, "port", "81"),
			},
			checkUpdateFunc: []resource.TestCheckFunc{
				resource.TestCheckResourceAttr(resourceName, "server", "api.stg.thousandeyes.com"),
				resource.TestCheckResourceAttr(resourceName, "protocol", "tcp"),
				resource.TestCheckResourceAttr(resourceName, "interval", "300"),
				resource.TestCheckResourceAttr(resourceName, "probe_mode", "sack"),
				resource.TestCheckResourceAttr(resourceName, "alerts_enabled", "true"),
				resource.TestCheckResourceAttr(resourceName, "alert_rules.#", "2"),
				resource.TestCheckResourceAttr(resourceName, "port", "82"),
			},
		},
		{
			name:                 "tcp_to_icmp_protocol_change",
			createResourceFile:   "acceptance_resources/agent_to_server/tcp_to_icmp.tf",
			updateResourceFile:   "acceptance_resources/agent_to_server/icmp_from_tcp.tf",
			resourceName:         resourceName,
			createTestName:       "UAT - Agent To Server TCP",
			updateTestName:       "UAT - Agent To Server ICMP",
			checkDestroyFunction: testAccCheckAgentToServerResourceDestroy,
			checkCreateFunc: []resource.TestCheckFunc{
				resource.TestCheckResourceAttr(resourceName, "server", "api.stg.thousandeyes.com"),
				resource.TestCheckResourceAttr(resourceName, "protocol", "tcp"),
				resource.TestCheckResourceAttr(resourceName, "interval", "120"),
				resource.TestCheckResourceAttr(resourceName, "alerts_enabled", "false"),
				resource.TestCheckResourceAttr(resourceName, "port", "443"),
			},
			checkUpdateFunc: []resource.TestCheckFunc{
				resource.TestCheckResourceAttr(resourceName, "server", "api.stg.thousandeyes.com"),
				resource.TestCheckResourceAttr(resourceName, "protocol", "icmp"),
				resource.TestCheckResourceAttr(resourceName, "interval", "120"),
				resource.TestCheckResourceAttr(resourceName, "alerts_enabled", "false"),
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			runID := strconv.FormatInt(time.Now().UnixNano(), 36)
			createTestName := fmt.Sprintf("%s %s", tc.createTestName, runID)
			updateTestName := fmt.Sprintf("%s %s", tc.updateTestName, runID)
			checkCreate := append(tc.checkCreateFunc, resource.TestCheckResourceAttr(resourceName, "test_name", createTestName))
			checkUpdate := append(tc.checkUpdateFunc, resource.TestCheckResourceAttr(resourceName, "test_name", updateTestName))
			resource.Test(t, resource.TestCase{
				PreCheck:          func() { testAccPreCheck(t) },
				ProviderFactories: providerFactories,
				CheckDestroy:      tc.checkDestroyFunction,
				Steps: []resource.TestStep{
					{
						Config: testAccThousandEyesAgentToServerConfig(t, tc.createResourceFile, createTestName),
						Check:  resource.ComposeTestCheckFunc(checkCreate...),
					},
					{
						Config: testAccThousandEyesAgentToServerConfig(t, tc.updateResourceFile, updateTestName),
						Check:  resource.ComposeTestCheckFunc(checkUpdate...),
					},
				},
			})
		})
	}
	t.Run("update_without_alert_rules", func(t *testing.T) {
		testAccAlertRulesOmitted(t, "thousandeyes_agent_to_server.test", "thousandeyes_agent_to_server", "agent_to_server", getAgentToServer)
	})
}

func testAccCheckAgentToServerResourceDestroy(s *terraform.State) error {
	resourceList := []ResourceType{
		{
			ResourceName: "thousandeyes_agent_to_server",
			GetResource: func(id string) (interface{}, error) {
				return getAgentToServer(id)
			}},
	}
	return testAccCheckResourceDestroy(resourceList, s)
}

func testAccThousandEyesAgentToServerConfig(t *testing.T, testResource, testName string) string {
	content, err := os.ReadFile(testResource)
	if err != nil {
		panic(err)
	}
	return testAccConfigWithTestName(t, string(content), testResource, testName)
}

func getAgentToServer(id string) (interface{}, error) {
	api := (*tests.AgentToServerTestsAPIService)(&testClient.Common)
	req := api.GetAgentToServerTest(id).Expand(knownExpandTestOptions())
	req = SetAidFromContext(testClient.GetConfig().Context, req)
	resp, _, err := req.Execute()
	return resp, err
}
