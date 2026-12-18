package thousandeyes

import (
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/connectors"
)

const (
	acceptancePanoramaTarget            = "https://panorama.example.com"
	acceptancePanoramaToken             = "placeholder-panorama-api-key"
	acceptanceConjurTarget              = "https://conjur.example.com"
	acceptanceConjurAccount             = "terraform-acceptance"
	acceptanceConjurHostID              = "host/terraform-acceptance"
	acceptanceConjurAPIKey              = "placeholder-conjur-api-key"
	acceptanceCredentialVaultSecretName = "terraform-acceptance"
	acceptanceCredentialVaultSecretKey  = "terraform/acceptance/placeholder"
)

func TestAccPanoramaConnectorCRUD(t *testing.T) {
	requireConnectorAcceptance(t)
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
				Config: panoramaConnectorAcceptanceConfig(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", name),
					resource.TestCheckResourceAttr(resourceName, "type", "panorama"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
			},
			{
				Config:             panoramaConnectorAcceptanceConfig(name),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: panoramaConnectorAcceptanceConfig(name + " updated"),
				Check:  resource.TestCheckResourceAttr(resourceName, "name", name+" updated"),
			},
			{
				Config:             panoramaConnectorAcceptanceConfig(name + " updated"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccConjurConnectorCRUD(t *testing.T) {
	requireConnectorAcceptance(t)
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
				Config: conjurConnectorAcceptanceConfig(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", name),
					resource.TestCheckResourceAttr(resourceName, "account", acceptanceConjurAccount),
					resource.TestCheckResourceAttr(resourceName, "type", "conjur"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
				),
			},
			{
				Config:             conjurConnectorAcceptanceConfig(name),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: conjurConnectorAcceptanceConfig(name + " updated"),
				Check:  resource.TestCheckResourceAttr(resourceName, "name", name+" updated"),
			},
			{
				Config:             conjurConnectorAcceptanceConfig(name + " updated"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccCredentialVaultOperationCRUD(t *testing.T) {
	requireConnectorAcceptance(t)
	resourceName := "thousandeyes_credential_vault_operation.test"
	name := fmt.Sprintf("Terraform Credential Vault %d", time.Now().UnixNano())
	updatedSecretKey := acceptanceCredentialVaultSecretKey + "-updated"
	secretMappingID := ""
	checkSecretMappingID := func(s *terraform.State) error {
		resourceState, ok := s.RootModule().Resources[resourceName]
		if !ok {
			return fmt.Errorf("Credential Vault operation %s not found in state", resourceName)
		}
		id := resourceState.Primary.Attributes["secrets.0.id"]
		if id == "" {
			return fmt.Errorf("Credential Vault mapping ID is empty")
		}
		if secretMappingID != "" && secretMappingID != id {
			return fmt.Errorf("Credential Vault mapping ID changed from %q to %q during update", secretMappingID, id)
		}
		secretMappingID = id
		return nil
	}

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
				Config: credentialVaultAcceptanceConfig(name),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", name),
					resource.TestCheckResourceAttr(resourceName, "type", "credential-vault"),
					resource.TestCheckResourceAttr(resourceName, "secrets.#", "1"),
					resource.TestCheckResourceAttrSet(resourceName, "id"),
					checkSecretMappingID,
				),
			},
			{
				Config:             credentialVaultAcceptanceConfig(name),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: credentialVaultAcceptanceConfigWithSecretKey(name, updatedSecretKey),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "secrets.0.secret_key", updatedSecretKey),
					checkSecretMappingID,
				),
			},
			{
				Config:             credentialVaultAcceptanceConfigWithSecretKey(name, updatedSecretKey),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: credentialVaultAcceptanceConfigWithSecretKey(name+" updated", updatedSecretKey),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(resourceName, "name", name+" updated"),
					checkSecretMappingID,
				),
			},
			{
				Config:             credentialVaultAcceptanceConfigWithSecretKey(name+" updated", updatedSecretKey),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func TestAccCredentialVaultOperationConnectorAssignments(t *testing.T) {
	requireConnectorAcceptance(t)
	name := fmt.Sprintf("CV assignment %09d", time.Now().UnixNano()%1_000_000_000)

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: providerFactories,
		CheckDestroy: func(s *terraform.State) error {
			for _, rs := range s.RootModule().Resources {
				if rs.Type != "thousandeyes_operation_connector_assignment" {
					continue
				}
				operationType, operationID, _ := strings.Cut(rs.Primary.ID, "/")
				assignments, httpResp, err := getOperationConnectors(testClient, operationType, operationID)
				if err != nil && (httpResp == nil || httpResp.StatusCode != http.StatusNotFound) {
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
				Config: credentialVaultAssignmentAcceptanceConfig(name, "thousandeyes_conjur_connector.primary.id"),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr("thousandeyes_operation_connector_assignment.test", "operation_type", "credential-vault"),
					resource.TestCheckResourceAttr("thousandeyes_operation_connector_assignment.test", "connector_ids.#", "1"),
				),
			},
			{
				Config:             credentialVaultAssignmentAcceptanceConfig(name, "thousandeyes_conjur_connector.primary.id"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: credentialVaultAssignmentAcceptanceConfig(name, "thousandeyes_conjur_connector.alternate.id"),
				Check:  resource.TestCheckResourceAttr("thousandeyes_operation_connector_assignment.test", "connector_ids.#", "1"),
			},
			{
				Config:             credentialVaultAssignmentAcceptanceConfig(name, "thousandeyes_conjur_connector.alternate.id"),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: credentialVaultAssignmentAcceptanceConfig(name, ""),
				Check:  resource.TestCheckResourceAttr("thousandeyes_operation_connector_assignment.test", "connector_ids.#", "0"),
			},
		},
	})
}

func TestAccConjurConnectorCredentialVaultAssignments(t *testing.T) {
	requireConnectorAcceptance(t)
	name := fmt.Sprintf("Conjur assignment %09d", time.Now().UnixNano()%1_000_000_000)
	assignmentName := "thousandeyes_connector_assignment.test"

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: providerFactories,
		CheckDestroy: func(s *terraform.State) error {
			for _, rs := range s.RootModule().Resources {
				if rs.Type != "thousandeyes_connector_assignment" {
					continue
				}
				assignments, httpResp, err := getConnectorOperationsForType(testClient, "conjur", rs.Primary.Attributes["connector_id"])
				if err != nil && (httpResp == nil || httpResp.StatusCode != http.StatusNotFound) {
					return err
				}
				if assignments != nil && len(assignments.Items) != 0 {
					return fmt.Errorf("expected no Conjur connector assignments after destroy, found %d", len(assignments.Items))
				}
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: conjurConnectorAssignmentAcceptanceConfig(name, []string{"thousandeyes_credential_vault_operation.primary.id"}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(assignmentName, "connector_type", "conjur"),
					resource.TestCheckResourceAttr(assignmentName, "operation_ids.#", "1"),
					resource.TestCheckTypeSetElemAttrPair(
						assignmentName,
						"operation_ids.*",
						"thousandeyes_credential_vault_operation.primary",
						"id",
					),
				),
			},
			{
				Config:             conjurConnectorAssignmentAcceptanceConfig(name, []string{"thousandeyes_credential_vault_operation.primary.id"}),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: conjurConnectorAssignmentAcceptanceConfig(name, []string{"thousandeyes_credential_vault_operation.alternate.id"}),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttr(assignmentName, "operation_ids.#", "1"),
					resource.TestCheckTypeSetElemAttrPair(
						assignmentName,
						"operation_ids.*",
						"thousandeyes_credential_vault_operation.alternate",
						"id",
					),
				),
			},
			{
				Config:             conjurConnectorAssignmentAcceptanceConfig(name, []string{"thousandeyes_credential_vault_operation.alternate.id"}),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: conjurConnectorAssignmentAcceptanceConfig(name, []string{}),
				Check:  resource.TestCheckResourceAttr(assignmentName, "operation_ids.#", "0"),
			},
			{
				Config:             conjurConnectorAssignmentAcceptanceConfig(name, []string{}),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
		},
	})
}

func requireConnectorAcceptance(t *testing.T) {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}
}

func panoramaConnectorAcceptanceConfig(name string) string {
	return fmt.Sprintf(`resource "thousandeyes_panorama_connector" "test" {
  name   = %s
  target = %s
  authentication {
    type  = "other-token"
    token = %s
  }
}`, strconv.Quote(name), strconv.Quote(acceptancePanoramaTarget), strconv.Quote(acceptancePanoramaToken))
}

func conjurConnectorAcceptanceConfig(name string) string {
	return conjurConnectorAcceptanceResourceConfig("test", name)
}

func conjurConnectorAcceptanceResourceConfig(resourceName, name string) string {
	return fmt.Sprintf(`resource "thousandeyes_conjur_connector" "%s" {
  name    = %s
  target  = %s
  account = %s
  authentication {
    host_id = %s
    api_key = %s
    type    = "conjur-host"
  }
  confirm_disabled_objects = true
}`,
		resourceName,
		strconv.Quote(name),
		strconv.Quote(acceptanceConjurTarget),
		strconv.Quote(acceptanceConjurAccount),
		strconv.Quote(acceptanceConjurHostID),
		strconv.Quote(acceptanceConjurAPIKey),
	)
}

func credentialVaultAcceptanceConfig(name string) string {
	return credentialVaultAcceptanceConfigWithSecretKey(name, acceptanceCredentialVaultSecretKey)
}

func credentialVaultAcceptanceConfigWithSecretKey(name, secretKey string) string {
	return credentialVaultOperationAcceptanceResourceConfig(
		"test",
		name,
		acceptanceCredentialVaultSecretName,
		secretKey,
	)
}

func credentialVaultOperationAcceptanceResourceConfig(resourceName, name, secretName, secretKey string) string {
	return fmt.Sprintf(`resource "thousandeyes_credential_vault_operation" "%s" {
  name = %s
  secrets {
    name       = %s
    secret_key = %s
  }
  confirm_disabled_objects = true
}`,
		resourceName,
		strconv.Quote(name),
		strconv.Quote(secretName),
		strconv.Quote(secretKey),
	)
}

func credentialVaultAssignmentAcceptanceConfig(name, connectorReference string) string {
	connectorIDs := "[]"
	if connectorReference != "" {
		connectorIDs = "[" + connectorReference + "]"
	}
	return conjurConnectorAcceptanceResourceConfig("primary", name+" Conjur primary") + "\n" +
		conjurConnectorAcceptanceResourceConfig("alternate", name+" Conjur alternate") + "\n" +
		credentialVaultOperationAcceptanceResourceConfig(
			"test",
			name,
			acceptanceCredentialVaultSecretName,
			acceptanceCredentialVaultSecretKey,
		) + "\n" +
		fmt.Sprintf(`resource "thousandeyes_operation_connector_assignment" "test" {
 operation_type = "credential-vault"
 operation_id   = thousandeyes_credential_vault_operation.test.id
 connector_ids  = %s
 confirm_disabled_objects = true
}`, connectorIDs)
}

func conjurConnectorAssignmentAcceptanceConfig(name string, operationReferences []string) string {
	return conjurConnectorAcceptanceResourceConfig("test", name+" Conjur") + "\n" +
		credentialVaultOperationAcceptanceResourceConfig(
			"primary",
			name+" Credential Vault primary",
			"primary",
			"terraform/acceptance/primary",
		) + "\n" +
		credentialVaultOperationAcceptanceResourceConfig(
			"alternate",
			name+" Credential Vault alternate",
			"alternate",
			"terraform/acceptance/alternate",
		) + "\n" +
		fmt.Sprintf(`resource "thousandeyes_connector_assignment" "test" {
 connector_type = "conjur"
 connector_id   = thousandeyes_conjur_connector.test.id
 operation_ids  = [%s]
 confirm_disabled_objects = true
}`, strings.Join(operationReferences, ", "))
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
