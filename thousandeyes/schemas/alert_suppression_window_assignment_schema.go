package schemas

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

var AlertSuppressionWindowAssignmentSchema = map[string]*schema.Schema{
	"id": {
		Type:        schema.TypeString,
		Description: "The ID of the suppression window.",
		Computed:    true,
	},
	"window_id": {
		Type:         schema.TypeString,
		Description:  "The ID of the existing alert suppression window. Look it up with the `thousandeyes_alert_suppression_window` data source.",
		Required:     true,
		ForceNew:     true,
		ValidateFunc: validation.StringIsNotWhiteSpace,
	},
	"test_ids": {
		Type:        schema.TypeSet,
		Description: "The unordered set of tests to assign to the window. An empty set detaches every test previously managed by this assignment.",
		Required:    true,
		Elem:        &schema.Schema{Type: schema.TypeString, ValidateFunc: validation.StringIsNotWhiteSpace},
	},
	"managed_test_ids": {
		Type:        schema.TypeSet,
		Description: "The last applied set of test IDs. This tracks which associations belong to this assignment even when refresh finds that a test was detached outside Terraform.",
		Computed:    true,
		Elem:        &schema.Schema{Type: schema.TypeString},
	},
}
