package thousandeyes

import (
	"fmt"
	"net/http"
	"os"
	"regexp"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/acctest"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/connectors"
)

const (
	accStreamingConnector  = "thousandeyes_connector.streaming"
	accStreamingOperation  = "thousandeyes_opentelemetry_operation.streaming"
	accStreamingAssignment = "thousandeyes_connector_assignment.streaming"
	accStreamingTestTagEnv = "TE_ACC_STREAMING_TEST_TAG_ID"

	// These are dummy credentials for connector tests with disabled operations.
	accHECToken         = "00000000-0000-4000-8000-000000000001"
	accOTLPToken        = "terraform-acceptance-otlp"
	accRotatedOTLPToken = "terraform-acceptance-otlp-rotated"
)

func TestAccThousandEyesStreamingConnector(t *testing.T) {
	splunkAuth := fmt.Sprintf(`
  authentication {
    type  = "splunk-hec-token"
    token = %q
  }
`, accHECToken)
	for _, tc := range []struct {
		kind, targetEnv, updateTargetEnv string
		createSettings, updateSettings   string
		token, updateToken               string
		ignoreOnImport                   []string
		checkCreate, checkUpdate         resource.TestCheckFunc
	}{
		{
			kind: connectorTypeSplunkHEC, targetEnv: "TE_ACC_SPLUNK_HEC_TARGET",
			createSettings: splunkAuth + `
  source      = "terraform-acceptance"
  source_type = "terraform-acceptance-source"
  index       = "terraform_acceptance"
`,
			updateSettings: splunkAuth,
			token:          accHECToken,
			updateToken:    accHECToken,
			ignoreOnImport: []string{"authentication.0.token"},
			checkCreate:    testAccCheckSplunkSettings("terraform-acceptance", "terraform-acceptance-source", "terraform_acceptance"),
			checkUpdate:    testAccCheckSplunkSettings("ThousandEyesOTel", "ThousandEyesOTel", ""),
		},
		{
			kind: connectorTypeOpenTelemetry, targetEnv: "TE_ACC_OTLP_HTTP_TARGET",
			updateTargetEnv: "TE_ACC_OTLP_GRPC_TARGET",
			createSettings:  testAccOTLPSettings("http", accOTLPToken, "lower"),
			updateSettings:  testAccOTLPSettings("grpc", accRotatedOTLPToken, "rotated"),
			token:           accOTLPToken,
			updateToken:     accRotatedOTLPToken,
			ignoreOnImport:  []string{"authentication.0.token", "headers.0.value", "headers.1.value"},
			checkCreate:     testAccCheckOTLPHeaders("http", "lower"),
			checkUpdate:     testAccCheckOTLPHeaders("grpc", "rotated"),
		},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			requireConnectorAcceptance(t)
			target := os.Getenv(tc.targetEnv)
			if target == "" {
				t.Skipf("set %s to a staging-approved destination to run this connector case", tc.targetEnv)
			}
			updateTarget := target
			if tc.updateTargetEnv != "" {
				updateTarget = os.Getenv(tc.updateTargetEnv)
				if updateTarget == "" {
					t.Skipf("set %s to a staging-approved destination to test the transport update", tc.updateTargetEnv)
				}
			}
			name := acctest.RandomWithPrefix("tf-acc-" + tc.kind)
			const replacementOperation = "thousandeyes_opentelemetry_operation.replacement"
			selector := testAccOpenTelemetryTagSelector(requireStreamingTestTagID(t))
			operations := testAccOpenTelemetryConfig("streaming", name+"-operation", "metric", "v2", "test-result", selector) +
				testAccOpenTelemetryConfig("replacement", name+"-replacement", "metric", "v2", "test-result", selector)
			connector := testAccStreamingConnectorConfig(name, tc.kind, target, tc.createSettings)
			updatedConnector := testAccStreamingConnectorConfig(name+"-updated", tc.kind, updateTarget, tc.updateSettings)
			createConfig := operations + connector + testAccStreamingAssignmentConfig("["+accStreamingOperation+".id]")
			replaceConfig := operations + updatedConnector + testAccStreamingAssignmentConfig("["+replacementOperation+".id]")
			unassignedConfig := operations + updatedConnector
			clearConfig := unassignedConfig + testAccStreamingAssignmentConfig("[]")
			twoOperationsConfig := unassignedConfig + testAccStreamingAssignmentConfig("["+accStreamingOperation+".id, "+replacementOperation+".id]")
			var connectorID string
			resource.Test(t, resource.TestCase{
				PreCheck:          func() { testAccPreCheck(t) },
				ProviderFactories: providerFactories,
				CheckDestroy: resource.ComposeTestCheckFunc(
					testAccCheckStreamingDestroyed(accStreamingConnector, resourceConnector()),
					testAccCheckStreamingDestroyed(accStreamingOperation, resourceOpenTelemetryOperation()),
					testAccCheckStreamingDestroyed(replacementOperation, resourceOpenTelemetryOperation()),
				),
				Steps: []resource.TestStep{
					{
						Config: createConfig,
						Check: resource.ComposeTestCheckFunc(
							testAccCheckResourceExistsAndStoreID(accStreamingConnector, &connectorID),
							resource.TestCheckResourceAttr(accStreamingConnector, "type", tc.kind),
							resource.TestCheckResourceAttr(accStreamingConnector, "name", name),
							resource.TestCheckResourceAttr(accStreamingConnector, "authentication.0.token", tc.token),
							resource.TestCheckResourceAttr(accStreamingAssignment, "connector_type", tc.kind),
							resource.TestCheckResourceAttrPair(accStreamingAssignment, "connector_id", accStreamingConnector, "id"),
							resource.TestCheckResourceAttr(accStreamingAssignment, "operation_ids.#", "1"),
							resource.TestCheckTypeSetElemAttrPair(accStreamingAssignment, "operation_ids.*", accStreamingOperation, "id"),
							tc.checkCreate,
						),
					},
					testAccStreamingImport(accStreamingConnector, tc.kind, &connectorID, tc.ignoreOnImport),
					testAccStreamingImport(accStreamingAssignment, tc.kind, &connectorID, nil),
					{
						Config:      twoOperationsConfig,
						PlanOnly:    true,
						ExpectError: regexp.MustCompile("supports at most one operation"),
					},
					{
						Config: replaceConfig,
						Check: resource.ComposeTestCheckFunc(
							testAccCheckDependentResourceHasCorrectID(accStreamingConnector, "id", &connectorID),
							resource.TestCheckResourceAttr(accStreamingConnector, "name", name+"-updated"),
							resource.TestCheckResourceAttr(accStreamingConnector, "target", updateTarget),
							resource.TestCheckResourceAttr(accStreamingConnector, "authentication.0.token", tc.updateToken),
							resource.TestCheckResourceAttr(accStreamingAssignment, "operation_ids.#", "1"),
							resource.TestCheckTypeSetElemAttrPair(accStreamingAssignment, "operation_ids.*", replacementOperation, "id"),
							tc.checkUpdate,
						),
					},
					{
						Config: clearConfig,
						Check: resource.ComposeTestCheckFunc(
							resource.TestCheckResourceAttr(accStreamingAssignment, "operation_ids.#", "0"),
							testAccCheckStreamingUnassigned(tc.kind, &connectorID),
						),
					},
					{
						Config: replaceConfig,
						Check:  resource.TestCheckTypeSetElemAttrPair(accStreamingAssignment, "operation_ids.*", replacementOperation, "id"),
					},
					{
						Config: unassignedConfig,
						Check: resource.ComposeTestCheckFunc(
							testAccCheckDependentResourceHasCorrectID(accStreamingConnector, "id", &connectorID),
							testAccCheckStreamingUnassigned(tc.kind, &connectorID),
						),
					},
					{Config: unassignedConfig, PlanOnly: true},
				},
			})
		})
	}
}

func TestAccThousandEyesOpenTelemetryOperation(t *testing.T) {
	for _, tc := range []struct {
		signal, version, source string
		filter, exclusion       string
	}{
		{"metric", "v1", "test-result", "excluded_metrics", "api.metrics.completion"},
		{"metric", "v2", "test-result", "excluded_metrics", "http.server.request.duration"},
		{"log", "v2", "activity-log", "excluded_attributes", "thousandeyes.account.name"},
		{"trace", "v2", "netpath", "excluded_attributes", "cloud.availability_zone"},
	} {
		t.Run(tc.signal+"_"+tc.version, func(t *testing.T) {
			name := acctest.RandomWithPrefix("tf-acc-otel")
			settings := fmt.Sprintf("  %s = [%q]\n", tc.filter, tc.exclusion)
			var selector string
			var operationID string
			checks := []resource.TestCheckFunc{
				testAccCheckResourceExistsAndStoreID(accStreamingOperation, &operationID),
				resource.TestCheckResourceAttr(accStreamingOperation, "signal", tc.signal),
				resource.TestCheckResourceAttr(accStreamingOperation, "data_model_version", tc.version),
				resource.TestCheckTypeSetElemAttr(accStreamingOperation, "sources.*", tc.source),
				resource.TestCheckTypeSetElemAttr(accStreamingOperation, tc.filter+".*", tc.exclusion),
			}
			updateChecks := []resource.TestCheckFunc{
				testAccCheckDependentResourceHasCorrectID(accStreamingOperation, "id", &operationID),
				resource.TestCheckResourceAttr(accStreamingOperation, "name", name+"-updated"),
				resource.TestCheckResourceAttr(accStreamingOperation, tc.filter+".#", "0"),
			}
			if tc.source == "test-result" {
				tagID := requireStreamingTestTagID(t)
				selector = testAccOpenTelemetryTagSelector(tagID)
				checkSelector := resource.TestCheckTypeSetElemAttr(
					accStreamingOperation, "network_app_synthetics_tests.0.tag_ids.*", tagID,
				)
				checks = append(checks, checkSelector)
				updateChecks = append(updateChecks, checkSelector)
			}
			if tc.signal == "metric" && tc.version == "v2" {
				settings += "  test_types = [\"http-server\"]\n"
				checks = append(checks, resource.TestCheckTypeSetElemAttr(accStreamingOperation, "test_types.*", "http-server"))
				updateChecks = append(updateChecks, resource.TestCheckResourceAttr(accStreamingOperation, "test_types.#", "0"))
			}
			createConfig := testAccOpenTelemetryConfig("streaming", name, tc.signal, tc.version, tc.source, selector+settings)
			updateConfig := testAccOpenTelemetryConfig("streaming", name+"-updated", tc.signal, tc.version, tc.source, selector)
			steps := []resource.TestStep{
				{
					Config: createConfig,
					Check:  resource.ComposeTestCheckFunc(checks...),
				},
				{
					ResourceName:            accStreamingOperation,
					ImportState:             true,
					ImportStateVerify:       true,
					ImportStateVerifyIgnore: []string{"status"},
				},
				{
					Config: updateConfig,
					Check:  resource.ComposeTestCheckFunc(updateChecks...),
				},
				{Config: updateConfig, PlanOnly: true},
			}
			if tc.version == "v1" {
				replaceConfig := testAccOpenTelemetryConfig("streaming", name+"-v2", tc.signal, "v2", tc.source, selector)
				steps = append(steps, resource.TestStep{
					Config: replaceConfig,
					Check: resource.ComposeTestCheckFunc(
						resource.TestCheckResourceAttr(accStreamingOperation, "data_model_version", "v2"),
						testAccCheckOperationReplaced(&operationID),
					),
				})
			}
			resource.Test(t, resource.TestCase{
				PreCheck:          func() { testAccPreCheck(t) },
				ProviderFactories: providerFactories,
				CheckDestroy:      testAccCheckStreamingDestroyed(accStreamingOperation, resourceOpenTelemetryOperation()),
				Steps:             steps,
			})
		})
	}
}

func testAccStreamingConnectorConfig(name, kind, target, settings string) string {
	return fmt.Sprintf(`
resource "thousandeyes_connector" "streaming" {
  name   = %q
  type   = %q
  target = %q
%s
}
`, name, kind, target, settings)
}

func testAccStreamingAssignmentConfig(operationIDs string) string {
	return fmt.Sprintf(`
resource "thousandeyes_connector_assignment" "streaming" {
  connector_id   = thousandeyes_connector.streaming.id
  connector_type = thousandeyes_connector.streaming.type
  operation_ids  = %s
}
`, operationIDs)
}

func requireStreamingTestTagID(t *testing.T) string {
	t.Helper()
	requireConnectorAcceptance(t)
	tagID := os.Getenv(accStreamingTestTagEnv)
	if tagID == "" {
		t.Skipf("set %s to a pre-existing dedicated test tag ID in the acceptance account group", accStreamingTestTagEnv)
	}
	return tagID
}

func testAccOpenTelemetryTagSelector(tagID string) string {
	return fmt.Sprintf(`
  network_app_synthetics_tests {
    tag_ids = [%q]
  }
`, tagID)
}

func testAccOpenTelemetryConfig(label, name, signal, version, source, settings string) string {
	return fmt.Sprintf(`
resource "thousandeyes_opentelemetry_operation" %q {
  name               = %q
  enabled            = false
  signal             = %q
  data_model_version = %q
  sources            = [%q]
%s
}
`, label, name, signal, version, source, settings)
}

func testAccOTLPSettings(transport, token, lowerValue string) string {
	return fmt.Sprintf(`
  transport = %q

  authentication {
    type  = "bearer-token"
    token = %q
  }

  headers {
    name  = "X-Terraform-Test"
    value = "upper"
  }

  headers {
    name  = "x-terraform-test"
    value = %q
  }
`, transport, token, lowerValue)
}

func testAccStreamingImport(address, kind string, connectorID *string, ignore []string) resource.TestStep {
	return resource.TestStep{
		ResourceName:            address,
		ImportState:             true,
		ImportStateVerify:       true,
		ImportStateVerifyIgnore: ignore,
		ImportStateIdFunc: func(*terraform.State) (string, error) {
			return kind + "/" + *connectorID, nil
		},
	}
}

func testAccCheckSplunkSettings(source, sourceType, index string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		id := s.RootModule().Resources[accStreamingConnector].Primary.ID
		client := connectorSDKClient(connectorClientWithoutDebug(testClient))
		api := (*connectors.SplunkHECConnectorsAPIService)(&client.Common)
		connector, _, err := SetAidFromContext(client.GetConfig().Context, api.GetSplunkHecConnector(id)).Execute()
		if err != nil {
			return fmt.Errorf("read Splunk HEC connector %s: %w", id, err)
		}
		if connector == nil {
			return fmt.Errorf("Splunk HEC connector %s returned no data", id)
		}
		if connector.GetSource() != source || connector.GetSourceType() != sourceType || connector.GetIndex() != index {
			return fmt.Errorf("unexpected Splunk HEC overrides on connector %s", id)
		}
		if connector.Authentication.Token != "*****" {
			return fmt.Errorf("Splunk HEC connector %s returned an unmasked token", id)
		}
		return nil
	}
}

func testAccCheckOTLPHeaders(transport, lowerValue string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		id := s.RootModule().Resources[accStreamingConnector].Primary.ID
		client := connectorSDKClient(connectorClientWithoutDebug(testClient))
		api := (*connectors.OpenTelemetryConnectorsAPIService)(&client.Common)
		connector, _, err := SetAidFromContext(client.GetConfig().Context, api.GetOpenTelemetryConnector(id)).Execute()
		if err != nil {
			return fmt.Errorf("read OpenTelemetry connector %s: %w", id, err)
		}
		want := []connectors.Header{
			{Name: "X-Terraform-Test", Value: "*****"},
			{Name: "x-terraform-test", Value: "*****"},
		}
		if connector == nil || !slices.Equal(connector.Headers, want) {
			return fmt.Errorf("OpenTelemetry connector %s returned unexpected header names, order, or masks", id)
		}
		auth := connector.Authentication
		if auth == nil || auth.BearerTokenAuthentication == nil || auth.BearerTokenAuthentication.Token != "*****" {
			return fmt.Errorf("OpenTelemetry connector %s did not return a masked bearer token", id)
		}
		return resource.ComposeTestCheckFunc(
			resource.TestCheckResourceAttr(accStreamingConnector, "transport", transport),
			resource.TestCheckResourceAttr(accStreamingConnector, "headers.0.value", "upper"),
			resource.TestCheckResourceAttr(accStreamingConnector, "headers.1.value", lowerValue),
		)(s)
	}
}

func testAccCheckStreamingUnassigned(kind string, connectorID *string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		assigned, _, err := getConnectorOperations(testClient, kind, *connectorID)
		if err != nil {
			return fmt.Errorf("read assignments for connector %s: %w", *connectorID, err)
		}
		if len(assigned) != 0 {
			return fmt.Errorf("connector %s still has %d assigned operations", *connectorID, len(assigned))
		}
		return nil
	}
}

func testAccCheckOperationReplaced(originalID *string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		currentID := s.RootModule().Resources[accStreamingOperation].Primary.ID
		if currentID == *originalID {
			return fmt.Errorf("operation %s was updated in place", *originalID)
		}
		client := connectorSDKClient(testClient)
		api := (*connectors.OpenTelemetryOperationsAPIService)(&client.Common)
		_, response, err := SetAidFromContext(client.GetConfig().Context, api.GetOpenTelemetryOperation(*originalID)).Execute()
		if response == nil {
			return fmt.Errorf("read replaced operation %s: %w", *originalID, err)
		}
		if response.StatusCode != http.StatusNotFound {
			return fmt.Errorf("expected HTTP 404 for replaced operation %s, got HTTP %d", *originalID, response.StatusCode)
		}
		return nil
	}
}

func testAccCheckStreamingDestroyed(address string, res *schema.Resource) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		instance := s.RootModule().Resources[address]
		if instance == nil || instance.Primary == nil {
			return nil
		}
		data := res.Data(instance.Primary)
		if err := res.Read(data, testClient); err != nil {
			return fmt.Errorf("check that %s was destroyed: %w", address, err)
		}
		if data.Id() != "" {
			return fmt.Errorf("%s with ID %s still exists", address, data.Id())
		}
		return nil
	}
}
