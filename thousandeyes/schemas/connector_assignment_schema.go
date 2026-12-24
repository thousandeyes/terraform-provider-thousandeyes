package schemas

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

var ConnectorAssignmentSchema = map[string]*schema.Schema{
	"id": {
		Type:        schema.TypeString,
		Description: "The ID of this resource. Matches `connector_id` for generic and streaming connectors and `<connector_type>/<connector_id>` for Panorama and Conjur connectors.",
		Computed:    true,
	},
	"connector_id": {
		Type:        schema.TypeString,
		Description: "The ID of the connector whose operation assignments are managed by this resource.",
		Required:    true,
		ForceNew:    true,
	},
	"connector_type": {
		Type:         schema.TypeString,
		Description:  "The connector type. Supported values are generic, splunk-hec, opentelemetry, panorama, and conjur.",
		Optional:     true,
		Default:      "generic",
		ForceNew:     true,
		ValidateFunc: validation.StringInSlice([]string{"generic", "splunk-hec", "opentelemetry", "panorama", "conjur"}, false),
		DiffSuppressFunc: func(_, old, new string, _ *schema.ResourceData) bool {
			return old == "" && new == "generic"
		},
	},
	"operation_ids": {
		Type:        schema.TypeSet,
		Description: "The operation IDs assigned to the connector. This set replaces all existing assignments on apply. Streaming connectors support at most one operation.",
		Required:    true,
		Elem: &schema.Schema{
			Type:         schema.TypeString,
			ValidateFunc: validation.StringIsNotEmpty,
		},
	},
	"confirm_disabled_objects": {
		Type:        schema.TypeBool,
		Description: "Whether to confirm disabling affected objects when changing Conjur connector assignments.",
		Optional:    true,
		Default:     false,
	},
}
