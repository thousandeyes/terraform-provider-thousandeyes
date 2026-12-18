package schemas

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

var PanoramaConnectorSchema = map[string]*schema.Schema{
	"id": {
		Type:        schema.TypeString,
		Description: "The unique identifier of the Panorama connector.",
		Computed:    true,
	},
	"name": {
		Type:         schema.TypeString,
		Description:  "The name of the Panorama connector.",
		Required:     true,
		ValidateFunc: validation.StringIsNotEmpty,
	},
	"target": {
		Type:         schema.TypeString,
		Description:  "The URL of the Panorama instance.",
		Required:     true,
		ValidateFunc: validation.StringIsNotEmpty,
	},
	"type": {
		Type:        schema.TypeString,
		Description: "The connector type, which is always panorama.",
		Computed:    true,
	},
	"authentication": {
		Type:        schema.TypeList,
		Description: "Authentication configuration for the Panorama connector.",
		Required:    true,
		MinItems:    1,
		MaxItems:    1,
		Elem: &schema.Resource{
			Schema: map[string]*schema.Schema{
				"type": {
					Type:        schema.TypeString,
					Description: "Authentication method: pan-key-gen or other-token.",
					Required:    true,
					ValidateFunc: validation.StringInSlice([]string{
						"pan-key-gen",
						"other-token",
					}, false),
				},
				"username": {
					Type:        schema.TypeString,
					Description: "Panorama username used to generate an API key.",
					Optional:    true,
				},
				"password": {
					Type:        schema.TypeString,
					Description: "Panorama password used to generate an API key.",
					Optional:    true,
					Sensitive:   true,
				},
				"key_ttl": {
					Type:        schema.TypeInt,
					Description: "Required when authentication type is pan-key-gen. Lifetime in minutes for a generated Panorama API key; minimum 30.",
					Optional:    true,
				},
				"token": {
					Type:        schema.TypeString,
					Description: "An existing Panorama API key.",
					Optional:    true,
					Sensitive:   true,
				},
			},
		},
	},
	"last_modified_date": {
		Type:        schema.TypeString,
		Description: "The date when the connector was last modified.",
		Computed:    true,
	},
}
