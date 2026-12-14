package schemas

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

var ConjurConnectorSchema = map[string]*schema.Schema{
	"id": {
		Type:        schema.TypeString,
		Description: "The unique identifier of the CyberArk Conjur connector.",
		Computed:    true,
	},
	"name": {
		Type:         schema.TypeString,
		Description:  "The name of the CyberArk Conjur connector.",
		Required:     true,
		ValidateFunc: validation.StringIsNotEmpty,
	},
	"target": {
		Type:         schema.TypeString,
		Description:  "The URL of the CyberArk Conjur instance.",
		Required:     true,
		ValidateFunc: validation.StringIsNotEmpty,
	},
	"account": {
		Type:         schema.TypeString,
		Description:  "The CyberArk Conjur account name.",
		Required:     true,
		ValidateFunc: validation.StringIsNotEmpty,
	},
	"type": {
		Type:        schema.TypeString,
		Description: "The connector model type returned by the API.",
		Computed:    true,
	},
	"authentication": {
		Type:        schema.TypeList,
		Description: "CyberArk Conjur host authentication configuration.",
		Required:    true,
		MinItems:    1,
		MaxItems:    1,
		Elem: &schema.Resource{
			Schema: map[string]*schema.Schema{
				"host_id": {
					Type:         schema.TypeString,
					Description:  "The CyberArk Conjur host ID.",
					Required:     true,
					ValidateFunc: validation.StringIsNotEmpty,
				},
				"api_key": {
					Type:        schema.TypeString,
					Description: "The API key for the CyberArk Conjur host.",
					Required:    true,
					Sensitive:   true,
				},
				"type": {
					Type:        schema.TypeString,
					Description: "The authentication type used by the Conjur API.",
					Optional:    true,
					Default:     "basic",
					ValidateFunc: validation.StringInSlice([]string{
						"basic",
						"conjur-host",
					}, false),
				},
			},
		},
	},
	"last_modified_date": {
		Type:        schema.TypeString,
		Description: "The date when the connector was last modified.",
		Computed:    true,
	},
	"confirm_disabled_objects": {
		Type:        schema.TypeBool,
		Description: "Whether to confirm disabling affected objects when deleting this connector.",
		Optional:    true,
		Default:     false,
	},
}
