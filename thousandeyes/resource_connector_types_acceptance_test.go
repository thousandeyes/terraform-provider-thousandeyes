package thousandeyes

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/connectors"
)

func TestAccPanoramaConnectorCRUD(t *testing.T) {
	env := requireConnectorAcceptanceEnv(t, "TE_PANORAMA_TARGET", "TE_PANORAMA_TOKEN")
	resourceName := "thousandeyes_panorama_connector.test"
	name := fmt.Sprintf("Terraform Panorama %d", time.Now().UnixNano())

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: providerFactories,
		CheckDestroy: func(s *terraform.State) error {
			return testAccCheckResourceDestroy([]ResourceType{{
				ResourceName: "thousandeyes_panorama_connector",
				GetResource: func(id string) (interface{}, error) {
					return getPanoramaConnector(id)
				},
			}}, s)
		},
		Steps: []resource.TestStep{
			{
				Config: panoramaConnectorAcceptanceConfig(name, env["TE_PANORAMA_TARGET"], env["TE_PANORAMA_TOKEN"]),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", name),
					resource.TestCheckResourceAttr(resourceName, "type", "panorama"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
			},
			{
				Config:             panoramaConnectorAcceptanceConfig(name, env["TE_PANORAMA_TARGET"], env["TE_PANORAMA_TOKEN"]),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: panoramaConnectorAcceptanceConfig(name+" updated", env["TE_PANORAMA_TARGET"], env["TE_PANORAMA_TOKEN"]),
				Check:  resource.TestCheckResourceAttr(resourceName, "name", name+" updated"),
			},
			{
				Config:             panoramaConnectorAcceptanceConfig(name+" updated", env["TE_PANORAMA_TARGET"], env["TE_PANORAMA_TOKEN"]),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccConjurConnectorCRUD(t *testing.T) {
	env := requireConnectorAcceptanceEnv(t, "TE_CONJUR_TARGET", "TE_CONJUR_ACCOUNT", "TE_CONJUR_HOST_ID", "TE_CONJUR_API_KEY")
	resourceName := "thousandeyes_conjur_connector.test"
	name := fmt.Sprintf("Terraform Conjur %d", time.Now().UnixNano())

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: providerFactories,
		CheckDestroy: func(s *terraform.State) error {
			return testAccCheckResourceDestroy([]ResourceType{{
				ResourceName: "thousandeyes_conjur_connector",
				GetResource: func(id string) (interface{}, error) {
					return getConjurConnector(id)
				},
			}}, s)
		},
		Steps: []resource.TestStep{
			{
				Config: conjurConnectorAcceptanceConfig(name, env),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", name),
					resource.TestCheckResourceAttr(resourceName, "account", env["TE_CONJUR_ACCOUNT"]),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
			},
			{
				Config:             conjurConnectorAcceptanceConfig(name, env),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: conjurConnectorAcceptanceConfig(name+" updated", env),
				Check:  resource.TestCheckResourceAttr(resourceName, "name", name+" updated"),
			},
			{
				Config:             conjurConnectorAcceptanceConfig(name+" updated", env),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccCredentialVaultOperationCRUD(t *testing.T) {
	env := requireConnectorAcceptanceEnv(t, "TE_CREDENTIAL_VAULT_SECRET_NAME", "TE_CREDENTIAL_VAULT_SECRET_KEY")
	resourceName := "thousandeyes_credential_vault_operation.test"
	name := fmt.Sprintf("Terraform Credential Vault %d", time.Now().UnixNano())

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: providerFactories,
		CheckDestroy: func(s *terraform.State) error {
			return testAccCheckResourceDestroy([]ResourceType{{
				ResourceName: "thousandeyes_credential_vault_operation",
				GetResource: func(id string) (interface{}, error) {
					return getCredentialVaultOperation(id)
				},
			}}, s)
		},
		Steps: []resource.TestStep{
			{
				Config: credentialVaultAcceptanceConfig(name, env),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", name),
					resource.TestCheckResourceAttr(resourceName, "type", "credential-vault"),
					resource.TestCheckResourceAttr(resourceName, "secrets.#", "1"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
			},
			{
				Config:             credentialVaultAcceptanceConfig(name, env),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: credentialVaultAcceptanceConfig(name+" updated", env),
				Check:  resource.TestCheckResourceAttr(resourceName, "name", name+" updated"),
			},
			{
				Config:             credentialVaultAcceptanceConfig(name+" updated", env),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccPanoramaConnectorAssignments(t *testing.T) {
	env := requireConnectorAcceptanceEnv(t, "TE_PANORAMA_TARGET", "TE_PANORAMA_TOKEN")
	name := fmt.Sprintf("Terraform Panorama assignment %d", time.Now().UnixNano())
	firstID := "thousandeyes_webhook_operation.first.id"
	secondID := "thousandeyes_webhook_operation.second.id"

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: providerFactories,
		CheckDestroy: func(s *terraform.State) error {
			for _, rs := range s.RootModule().Resources {
				if rs.Type != "thousandeyes_connector_assignment" {
					continue
				}
				assignments, err := getConnectorOperationsForType(testClient, "panorama", rs.Primary.Attributes["connector_id"])
				if err != nil && !IsNotFoundError(err) {
					return err
				}
				if assignments != nil && len(assignments.Items) != 0 {
					return fmt.Errorf("expected no Panorama connector assignments after destroy, found %d", len(assignments.Items))
				}
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: panoramaAssignmentAcceptanceConfig(name, env, []string{firstID}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("thousandeyes_connector_assignment.test", "connector_type", "panorama"),
					resource.TestCheckResourceAttr("thousandeyes_connector_assignment.test", "operation_ids.#", "1"),
				),
			},
			{
				Config:             panoramaAssignmentAcceptanceConfig(name, env, []string{firstID}),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: panoramaAssignmentAcceptanceConfig(name, env, []string{secondID}),
				Check:  resource.TestCheckResourceAttr("thousandeyes_connector_assignment.test", "operation_ids.#", "1"),
			},
			{
				Config:             panoramaAssignmentAcceptanceConfig(name, env, []string{secondID}),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: panoramaAssignmentAcceptanceConfig(name, env, []string{}),
				Check:  resource.TestCheckResourceAttr("thousandeyes_connector_assignment.test", "operation_ids.#", "0"),
			},
		},
	})
}

func TestAccCredentialVaultOperationConnectorAssignments(t *testing.T) {
	env := requireConnectorAcceptanceEnv(t,
		"TE_CONJUR_TARGET",
		"TE_CONJUR_ACCOUNT",
		"TE_CONJUR_HOST_ID",
		"TE_CONJUR_API_KEY",
		"TE_CREDENTIAL_VAULT_SECRET_NAME",
		"TE_CREDENTIAL_VAULT_SECRET_KEY",
	)
	name := fmt.Sprintf("Terraform Credential Vault assignment %d", time.Now().UnixNano())

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: providerFactories,
		CheckDestroy: func(s *terraform.State) error {
			for _, rs := range s.RootModule().Resources {
				if rs.Type != "thousandeyes_operation_connector_assignment" {
					continue
				}
				operationType, operationID, _ := strings.Cut(rs.Primary.ID, "/")
				assignments, err := getOperationConnectors(testClient, operationType, operationID)
				if err != nil && !IsNotFoundError(err) {
					return err
				}
				if assignments != nil && len(assignments.Items) != 0 {
					return fmt.Errorf("expected no operation connector assignments after destroy, found %d", len(assignments.Items))
				}
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: credentialVaultAssignmentAcceptanceConfig(name, env, "thousandeyes_conjur_connector.primary.id"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("thousandeyes_operation_connector_assignment.test", "operation_type", "credential-vault"),
					resource.TestCheckResourceAttr("thousandeyes_operation_connector_assignment.test", "connector_ids.#", "1"),
				),
			},
			{
				Config:             credentialVaultAssignmentAcceptanceConfig(name, env, "thousandeyes_conjur_connector.primary.id"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: credentialVaultAssignmentAcceptanceConfig(name, env, "thousandeyes_conjur_connector.alternate.id"),
				Check:  resource.TestCheckResourceAttr("thousandeyes_operation_connector_assignment.test", "connector_ids.#", "1"),
			},
			{
				Config:             credentialVaultAssignmentAcceptanceConfig(name, env, "thousandeyes_conjur_connector.alternate.id"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: credentialVaultAssignmentAcceptanceConfig(name, env, ""),
				Check:  resource.TestCheckResourceAttr("thousandeyes_operation_connector_assignment.test", "connector_ids.#", "0"),
			},
		},
	})
}

func requireConnectorAcceptanceEnv(t *testing.T, keys ...string) map[string]string {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}
	values := make(map[string]string, len(keys))
	for _, key := range keys {
		value := os.Getenv(key)
		if value == "" {
			t.Skipf("Acceptance test requires environment variable %s", key)
		}
		values[key] = value
	}
	return values
}

func panoramaConnectorAcceptanceConfig(name, target, token string) string {
	return fmt.Sprintf(`resource "thousandeyes_panorama_connector" "test" {
  name   = %s
  target = %s
  authentication {
    type  = "other-token"
    token = %s
  }
}`, strconv.Quote(name), strconv.Quote(target), strconv.Quote(token))
}

func conjurConnectorAcceptanceConfig(name string, env map[string]string) string {
	return fmt.Sprintf(`resource "thousandeyes_conjur_connector" "test" {
  name    = %s
  target  = %s
  account = %s
  authentication {
    host_id = %s
    api_key = %s
    type    = "basic"
  }
  confirm_disabled_objects = true
}`,
		strconv.Quote(name),
		strconv.Quote(env["TE_CONJUR_TARGET"]),
		strconv.Quote(env["TE_CONJUR_ACCOUNT"]),
		strconv.Quote(env["TE_CONJUR_HOST_ID"]),
		strconv.Quote(env["TE_CONJUR_API_KEY"]),
	)
}

func credentialVaultAcceptanceConfig(name string, env map[string]string) string {
	return fmt.Sprintf(`resource "thousandeyes_credential_vault_operation" "test" {
  name = %s
  secrets {
    name       = %s
    secret_key = %s
  }
  confirm_disabled_objects = true
}`,
		strconv.Quote(name),
		strconv.Quote(env["TE_CREDENTIAL_VAULT_SECRET_NAME"]),
		strconv.Quote(env["TE_CREDENTIAL_VAULT_SECRET_KEY"]),
	)
}

func panoramaAssignmentAcceptanceConfig(name string, env map[string]string, operationIDs []string) string {
	operations := make([]string, 0, len(operationIDs))
	for _, operationID := range operationIDs {
		operations = append(operations, operationID)
	}
	return fmt.Sprintf(`resource "thousandeyes_panorama_connector" "test" {
  name   = %s
  target = %s
  authentication {
    type  = "other-token"
    token = %s
  }
}
resource "thousandeyes_webhook_operation" "first" {
  name     = %s
  category = "alerts"
  status   = "pending"
  enabled  = false
}
resource "thousandeyes_webhook_operation" "second" {
  name     = %s
  category = "alerts"
  status   = "pending"
  enabled  = false
}
resource "thousandeyes_connector_assignment" "test" {
  connector_type = "panorama"
  connector_id   = thousandeyes_panorama_connector.test.id
  operation_ids  = [%s]
}`,
		strconv.Quote(name),
		strconv.Quote(env["TE_PANORAMA_TARGET"]),
		strconv.Quote(env["TE_PANORAMA_TOKEN"]),
		strconv.Quote(name+" webhook 1"),
		strconv.Quote(name+" webhook 2"),
		strings.Join(operations, ", "),
	)
}

func credentialVaultAssignmentAcceptanceConfig(name string, env map[string]string, connectorReference string) string {
	connectorIDs := "[]"
	if connectorReference != "" {
		connectorIDs = "[" + connectorReference + "]"
	}
	connectorConfig := func(resourceName, connectorName string) string {
		return fmt.Sprintf(`resource "thousandeyes_conjur_connector" "%s" {
  name    = %s
  target  = %s
  account = %s
  authentication {
    host_id = %s
    api_key = %s
    type    = "basic"
  }
  confirm_disabled_objects = true
}`,
			resourceName,
			strconv.Quote(connectorName),
			strconv.Quote(env["TE_CONJUR_TARGET"]),
			strconv.Quote(env["TE_CONJUR_ACCOUNT"]),
			strconv.Quote(env["TE_CONJUR_HOST_ID"]),
			strconv.Quote(env["TE_CONJUR_API_KEY"]),
		)
	}
	return connectorConfig("primary", name+" Conjur primary") + "\n" +
		connectorConfig("alternate", name+" Conjur alternate") + "\n" +
		fmt.Sprintf(`resource "thousandeyes_credential_vault_operation" "test" {
  name = %s
  secrets {
    name       = %s
    secret_key = %s
  }
  confirm_disabled_objects = true
}
resource "thousandeyes_operation_connector_assignment" "test" {
  operation_type = "credential-vault"
  operation_id   = thousandeyes_credential_vault_operation.test.id
  connector_ids  = %s
  confirm_disabled_objects = true
}`,
			strconv.Quote(name),
			strconv.Quote(env["TE_CREDENTIAL_VAULT_SECRET_NAME"]),
			strconv.Quote(env["TE_CREDENTIAL_VAULT_SECRET_KEY"]),
			connectorIDs,
		)
}

func getPanoramaConnector(id string) (interface{}, error) {
	api := (*connectors.PanoramaConnectorsAPIService)(&testClient.Common)
	req := api.GetPanoramaConnector(id)
	req = SetAidFromContext(testClient.GetConfig().Context, req)
	resp, _, err := req.Execute()
	return resp, err
}

func getConjurConnector(id string) (interface{}, error) {
	api := (*connectors.CyberArkConjurConnectorsAPIService)(&testClient.Common)
	req := api.GetConjurConnector(id)
	req = SetAidFromContext(testClient.GetConfig().Context, req)
	resp, _, err := req.Execute()
	return resp, err
}

func getCredentialVaultOperation(id string) (interface{}, error) {
	api := (*connectors.CredentialVaultOperationsAPIService)(&testClient.Common)
	req := api.GetCredentialVaultOperation(id)
	req = SetAidFromContext(testClient.GetConfig().Context, req)
	resp, _, err := req.Execute()
	return resp, err
}
