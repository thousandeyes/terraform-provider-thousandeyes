package schemas

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/usage"
)

// Structs used for mapping
var _ = usage.AccountGroupQuota{}
var _ = usage.OrganizationQuotaAssignment{}
var _ = usage.OrganizationQuotaUnassignment{}

var AccountGroupQuotaSchema = map[string]*schema.Schema{
	"id": {
		Type:        schema.TypeString,
		Description: "The resource identifier in the format `<organization_id>/<account_group_id>`.",
		Computed:    true,
	},
	"organization_id": {
		Type:         schema.TypeString,
		Description:  "The ID of the organization to which the account group belongs.",
		Required:     true,
		ForceNew:     true,
		ValidateFunc: validation.StringIsNotEmpty,
	},
	"account_group_id": {
		Type:         schema.TypeString,
		Description:  "The ID of the account group receiving the quota assignment.",
		Required:     true,
		ForceNew:     true,
		ValidateFunc: validation.StringIsNotEmpty,
	},
	"value": {
		Type:         schema.TypeInt,
		Description:  "The quota value assigned to the account group.",
		Required:     true,
		ValidateFunc: validation.IntAtLeast(0),
	},
}
