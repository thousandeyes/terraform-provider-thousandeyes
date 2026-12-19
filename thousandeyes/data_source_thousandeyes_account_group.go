package thousandeyes

import (
	"fmt"
	"log"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/administrative"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/client"
)

func dataSourceThousandeyesAccountGroup() *schema.Resource {
	return &schema.Resource{
		Read: dataSourceThousandeyesAccountGroupRead,

		Schema: map[string]*schema.Schema{
			"name": {
				Type:        schema.TypeString,
				Required:    true,
				Description: "The name of the account group.",
			},
			"aid": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The unique ID for the account group.",
			},
			"org_id": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The ID for the organization associated with the account group.",
			},
			"organization_name": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "The name of the organization associated with the account group.",
			},
		},
		Description: "This data source allows you to configure a ThousandEyes account group. For more information, see [What is an Account Group](https://docs.thousandeyes.com/product-documentation/user-management/account-groups/what-is-an-account-group).",
	}
}

func dataSourceThousandeyesAccountGroupRead(d *schema.ResourceData, meta interface{}) error {
	apiClient := meta.(*client.APIClient)
	api := (*administrative.AccountGroupsAPIService)(&apiClient.Common)

	log.Printf("[INFO] Reading Thousandeyes account group")

	searchName := d.Get("name").(string)

	resp, _, err := api.GetAccountGroups().Execute()
	if err != nil {
		return err
	}

	for _, account := range resp.GetAccountGroups() {
		if account.GetAccountGroupName() != searchName {
			continue
		}

		aid := account.GetAid()
		if aid == "" {
			return fmt.Errorf("account group %q did not include an aid", searchName)
		}
		log.Printf("[INFO] ## Found AccountGroup ID: %s - name: %s", aid, searchName)

		for attribute, value := range map[string]string{
			"aid":               aid,
			"org_id":            account.GetOrgId(),
			"organization_name": account.GetOrganizationName(),
		} {
			if err := d.Set(attribute, value); err != nil {
				return err
			}
		}
		d.SetId(aid)
		return nil
	}

	return fmt.Errorf("unable to locate any account group with the name: %s", searchName)
}
