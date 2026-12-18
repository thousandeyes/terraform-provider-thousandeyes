package thousandeyes

import (
	"fmt"
	"log"
	"strings"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/alerts"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/client"
)

func dataSourceThousandEyesAlertSuppressionWindow() *schema.Resource {
	return &schema.Resource{
		Read: dataSourceThousandEyesAlertSuppressionWindowRead,
		Schema: map[string]*schema.Schema{
			"window_id": {
				Type:         schema.TypeString,
				Optional:     true,
				Computed:     true,
				ValidateFunc: validation.StringIsNotEmpty,
				AtLeastOneOf: []string{"window_id", "name"},
				Description:  "Alert suppression window ID to look up. When set, the window is fetched by ID in the configured account group. If name is also set, it must match the stored window name.",
			},
			"name": {
				Type:         schema.TypeString,
				Optional:     true,
				Computed:     true,
				ValidateFunc: validation.StringIsNotEmpty,
				AtLeastOneOf: []string{"window_id", "name"},
				Description:  "Exact alert suppression window name to match. Required when window_id is not set. Matching is case-sensitive.",
			},
		},
		Description: "Looks up an existing alert suppression window in the configured account group by window ID or by exact name. No match returns an error. Multiple name matches are ambiguous and return an error; look up by window_id instead. When both window_id and name are set, the window is fetched by ID and the name must match.",
	}
}

func dataSourceThousandEyesAlertSuppressionWindowRead(d *schema.ResourceData, meta interface{}) error {
	windowID := d.Get("window_id").(string)
	name := d.Get("name").(string)
	lookupByID := windowID != ""
	if !lookupByID && name == "" {
		return fmt.Errorf("provide window_id or name")
	}

	apiClient := meta.(*client.APIClient)
	log.Printf("[INFO] Looking up ThousandEyes alert suppression window")

	var foundID, foundName string
	if lookupByID {
		window, err := findAlertSuppressionWindowByID(apiClient, windowID)
		if err != nil {
			return err
		}
		foundID = window.GetAlertSuppressionWindowId()
		foundName = window.GetName()
		if name != "" && foundName != name {
			return fmt.Errorf("alert suppression window %q is named %q, which does not match the configured name %q", windowID, foundName, name)
		}
	} else {
		window, err := findAlertSuppressionWindowByName(apiClient, name)
		if err != nil {
			return err
		}
		foundID = window.GetAlertSuppressionWindowId()
		foundName = window.GetName()
	}

	if foundID == "" {
		return fmt.Errorf("matched alert suppression window was returned without an ID")
	}

	d.SetId(foundID)
	if err := d.Set("window_id", foundID); err != nil {
		return err
	}
	if err := d.Set("name", foundName); err != nil {
		return err
	}
	return nil
}

func findAlertSuppressionWindowByID(apiClient *client.APIClient, windowID string) (*alerts.AlertSuppressionWindowDetail, error) {
	window, err := getAlertSuppressionWindowIdentity(apiClient, windowID)
	if err != nil {
		if isAlertSuppressionWindowNotFound(err) {
			return nil, fmt.Errorf("unable to locate an alert suppression window with ID %q in the configured account group", windowID)
		}
		return nil, err
	}
	if window == nil {
		return nil, fmt.Errorf("received an empty response while looking up an alert suppression window")
	}
	return window, nil
}

func findAlertSuppressionWindowByName(apiClient *client.APIClient, name string) (*alerts.AlertSuppressionWindow, error) {
	windows, err := listConfiguredAlertSuppressionWindows(apiClient)
	if err != nil {
		return nil, err
	}

	var matches []*alerts.AlertSuppressionWindow
	for i := range windows {
		window := &windows[i]
		if window.GetName() == name {
			matches = append(matches, window)
		}
	}
	switch len(matches) {
	case 0:
		return nil, fmt.Errorf("unable to locate an alert suppression window with name %q in the configured account group", name)
	case 1:
		return matches[0], nil
	default:
		ids := make([]string, 0, len(matches))
		for _, window := range matches {
			id := window.GetAlertSuppressionWindowId()
			if id == "" {
				id = "<missing>"
			}
			ids = append(ids, id)
		}
		return nil, fmt.Errorf("multiple alert suppression windows named %q were found in the configured account group (IDs: %s); look up by window_id instead", name, strings.Join(ids, ", "))
	}
}
