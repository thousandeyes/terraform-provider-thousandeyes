package thousandeyes

import (
	"strings"

	"github.com/thousandeyes/thousandeyes-sdk-go/v3/dashboards"
)

// Color Grid still uses legacy ordering enums on the wire, while Terraform
// accepts any letter case and stores the values in lowercase.
func colorGridAPISortProperty(value string) dashboards.LegacyWidgetSortProperty {
	switch {
	case strings.EqualFold(value, "alphabetical"):
		return dashboards.LEGACYWIDGETSORTPROPERTY_ALPHABETICAL
	case strings.EqualFold(value, "value"):
		return dashboards.LEGACYWIDGETSORTPROPERTY_VALUE
	default:
		return ""
	}
}

func colorGridAPISortDirection(value string) dashboards.LegacyWidgetSortDirection {
	switch {
	case strings.EqualFold(value, "ascending"):
		return dashboards.LEGACYWIDGETSORTDIRECTION_ASCENDING
	case strings.EqualFold(value, "descending"):
		return dashboards.LEGACYWIDGETSORTDIRECTION_DESCENDING
	default:
		return ""
	}
}

func colorGridSortFromAPI(value string) string {
	if value == "unknown" {
		// The SDK replaces unrecognized API values with this sentinel.
		return ""
	}
	return strings.ToLower(value)
}
