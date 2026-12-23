package schemas

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

var OperationConnectorAssignmentSchema = map[string]*schema.Schema{
	"id": {
		Type:        schema.TypeString,
		Description: "The ID of this assignment resource.",
		Computed:    true,
	},
	"operation_type": {
		Type:        schema.TypeString,
		Description: "The API operation path type. Supported values are webhooks and credential-vault.",
		Required:    true,
		ForceNew:    true,
		ValidateFunc: validation.StringInSlice([]string{
			"webhooks",
			"credential-vault",
		}, false),
	},
	"operation_id": {
		Type:        schema.TypeString,
		Description: "The ID of the operation whose connector assignments are managed by this resource.",
		Required:    true,
		ForceNew:    true,
	},
	"connector_ids": {
		Type:        schema.TypeSet,
		Description: "The connector ID assigned to the operation. This list is authoritative and replaces existing assignments; the API supports at most one connector.",
		Required:    true,
		MaxItems:    1,
		Elem: &schema.Schema{
			Type:         schema.TypeString,
			ValidateFunc: validation.StringIsNotEmpty,
		},
	},
	"confirm_disabled_objects": {
		Type:        schema.TypeBool,
		Description: "Whether to confirm disabling affected objects when changing Credential Vault assignments.",
		Optional:    true,
		Default:     false,
	},
}
