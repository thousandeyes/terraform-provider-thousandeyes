package schemas

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

var AlertSuppressionWindowTestAssociationSchema = map[string]*schema.Schema{
	"id": {
		Type:        schema.TypeString,
		Description: "The ID of this resource. Formatted as `<window_id>:<test_id>`. ThousandEyes window IDs and test IDs do not contain colons.",
		Computed:    true,
	},
	"window_id": {
		Type:         schema.TypeString,
		Description:  "The ID of the existing alert suppression window to associate with the test. Look this up with the `thousandeyes_alert_suppression_window` data source.",
		Required:     true,
		ValidateFunc: validation.StringIsNotEmpty,
	},
	"test_id": {
		Type:         schema.TypeString,
		Description:  "The ID of the test whose alerts should be suppressed by the window. This resource manages only this test association.",
		Required:     true,
		ValidateFunc: validation.StringIsNotEmpty,
	},
	"claim_id": {
		Type:        schema.TypeString,
		Description: "Opaque identifier for this resource instance. Distinguishes multiple resources that manage the same window and test so refresh does not collapse their claims.",
		Computed:    true,
	},
}
