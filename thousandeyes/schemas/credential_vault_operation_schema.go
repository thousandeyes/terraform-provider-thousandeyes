package schemas

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

var CredentialVaultOperationSchema = map[string]*schema.Schema{
	"id": {
		Type:        schema.TypeString,
		Description: "The unique identifier of the Credential Vault operation.",
		Computed:    true,
	},
	"name": {
		Type:         schema.TypeString,
		Description:  "The name of the Credential Vault operation.",
		Required:     true,
		ValidateFunc: validation.StringIsNotEmpty,
	},
	"secrets": {
		Type:        schema.TypeList,
		Description: "The Conjur secrets used by this operation.",
		Required:    true,
		MinItems:    1,
		Elem: &schema.Resource{
			Schema: map[string]*schema.Schema{
				"id": {
					Type:        schema.TypeString,
					Description: "The ID of the secret mapping.",
					Computed:    true,
				},
				"name": {
					Type:         schema.TypeString,
					Description:  "The name of the secret mapping.",
					Required:     true,
					ValidateFunc: validation.StringIsNotEmpty,
				},
				"secret_key": {
					Type:         schema.TypeString,
					Description:  "The key or path of the secret in Conjur.",
					Required:     true,
					ValidateFunc: validation.StringIsNotEmpty,
				},
			},
		},
	},
	"type": {
		Type:        schema.TypeString,
		Description: "The operation type, which is always credential-vault.",
		Computed:    true,
	},
	"status": {
		Type:        schema.TypeString,
		Description: "The current status of the Credential Vault operation.",
		Computed:    true,
	},
	"confirm_disabled_objects": {
		Type:        schema.TypeBool,
		Description: "Whether to confirm disabling affected objects when deleting this operation.",
		Optional:    true,
		Default:     false,
	},
}
