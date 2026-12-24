package thousandeyes

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/require"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/client"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/tests"
)

type ResourceType struct {
	Name         string
	ResourceName string
	GetResource  func(id string) (interface{}, error)
}

var testClient *client.APIClient

var providerFactories = map[string]func() (*schema.Provider, error){
	"thousandeyes": func() (*schema.Provider, error) {
		return New()(), nil
	},
}

func init() {
}

func testAccPreCheck(t *testing.T) {
	providerFunc, _ := providerFactories["thousandeyes"]
	provider, err := providerFunc()
	require.Nil(t, err, "Error creating provider: %v", err)

	ctx := context.TODO()
	resourceData := schema.TestResourceDataRaw(t, provider.Schema, map[string]interface{}{})
	testClientRaw, diags := provider.ConfigureContextFunc(ctx, resourceData)

	require.False(t, diags != nil && diags.HasError(), "Error configuring client: %v", diags)

	testClient = testClientRaw.(*client.APIClient)
	require.NotNil(t, testClient, "Error converting client: unexpected type")
}

func testAccCheckResourceDestroy(resources []ResourceType, s *terraform.State) error {
	for _, resource := range resources {
		for _, rs := range s.RootModule().Resources {
			if rs.Type == resource.ResourceName {
				var err error
				id := rs.Primary.ID
				_, err = resource.GetResource(id)
				if err == nil {
					return fmt.Errorf("%s with id %s still exists", resource.ResourceName, rs.Primary.ID)
				}
			}
		}
	}
	return nil
}

func TestProviderInternalValidate(t *testing.T) {
	if err := Provider().InternalValidate(); err != nil {
		t.Fatalf("provider internal validation failed: %v", err)
	}
}

func TestProviderUserAgentIncludesBuildVersion(t *testing.T) {
	const releaseVersion = "3.5.0"
	previousVersion := providerVersion
	providerVersion = releaseVersion
	t.Cleanup(func() { providerVersion = previousVersion })

	var capturedUserAgent string

	provider := Provider()
	provider.TerraformVersion = "1.12.2"
	resourceData := schema.TestResourceDataRaw(t, provider.Schema, map[string]interface{}{
		"token":        "test-token",
		"api_endpoint": "https://api.invalid/v7",
	})
	configuredClient, diags := provider.ConfigureContextFunc(context.Background(), resourceData)
	require.False(t, diags.HasError(), "Error configuring client: %v", diags)

	apiClient := configuredClient.(*client.APIClient)
	apiClient.GetConfig().HTTPClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		capturedUserAgent = r.Header.Get("User-Agent")
		return jsonResponse(http.StatusNotFound, "{}"), nil
	})
	api := (*tests.HTTPServerTestsAPIService)(&apiClient.Common)
	_, _, _ = api.GetHttpServerTest("test-id").Execute()
	require.Contains(t, capturedUserAgent, "Terraform/1.12.2")
	require.Contains(t, capturedUserAgent, "Terraform-Plugin-SDK/")
	require.Contains(t, capturedUserAgent, "ThousandEyes-Terraform-Provider/"+releaseVersion)
}
