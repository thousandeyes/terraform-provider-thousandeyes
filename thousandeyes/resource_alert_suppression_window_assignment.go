package thousandeyes

import (
	"context"
	"fmt"
	"slices"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/thousandeyes/terraform-provider-thousandeyes/thousandeyes/schemas"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/alerts"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/client"
)

func resourceAlertSuppressionWindowAssignment() *schema.Resource {
	return &schema.Resource{
		Schema: schemas.AlertSuppressionWindowAssignmentSchema,
		Create: resourceAlertSuppressionWindowAssignmentCreate,
		Read:   resourceAlertSuppressionWindowAssignmentRead,
		Update: resourceAlertSuppressionWindowAssignmentUpdate,
		Delete: resourceAlertSuppressionWindowAssignmentDelete,
		CustomizeDiff: func(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
			if d.HasChange("test_ids") {
				return d.SetNewComputed("managed_test_ids")
			}
			return nil
		},
		Description: `Manages a set of test assignments on one existing alert suppression window in the configured account group.

The resource preserves the window's schedule, settings, and test associations outside its managed set. Adding an already associated test to test_ids brings that association under Terraform management. Keep one assignment resource per window so the same test association is not managed twice.

Refresh detects missing managed associations, and the next apply restores any still listed in test_ids. Removing IDs from test_ids or destroying this resource detaches only its managed tests. The window itself is never deleted. Changing window_id replaces the assignment resource.

The provider serializes writes to the same window within a single provider process. The API replaces the test list as a whole, so avoid concurrent writes to the same window from separate Terraform runs or other clients.`,
	}
}

func resourceAlertSuppressionWindowAssignmentCreate(d *schema.ResourceData, m interface{}) error {
	windowID := d.Get("window_id").(string)
	desired := alertSuppressionWindowAssignmentIDs(d.Get("test_ids"))
	if err := reconcileAlertSuppressionWindowAssignments(m.(*client.APIClient), windowID, nil, desired); err != nil {
		return err
	}
	d.SetId(windowID)
	return d.Set("managed_test_ids", desired)
}

func resourceAlertSuppressionWindowAssignmentRead(d *schema.ResourceData, m interface{}) error {
	window, err := getAlertSuppressionWindow(m.(*client.APIClient), d.Id())
	if isAlertSuppressionWindowNotFound(err) {
		d.SetId("")
		return nil
	}
	if err != nil {
		return err
	}
	current, err := alertSuppressionWindowTestIDs(window)
	if err != nil {
		return err
	}
	managed := alertSuppressionWindowAssignmentIDs(d.Get("managed_test_ids"))
	present := alertSuppressionWindowIDSet(current)
	attached := make([]string, 0, len(managed))
	for _, id := range managed {
		if _, ok := present[id]; ok {
			attached = append(attached, id)
		}
	}
	return d.Set("test_ids", attached)
}

func resourceAlertSuppressionWindowAssignmentUpdate(d *schema.ResourceData, m interface{}) error {
	prior, _ := d.GetChange("managed_test_ids")
	desired := alertSuppressionWindowAssignmentIDs(d.Get("test_ids"))
	if err := reconcileAlertSuppressionWindowAssignments(m.(*client.APIClient), d.Id(), alertSuppressionWindowAssignmentIDs(prior), desired); err != nil {
		// Keep the prior ownership in state so an unsuccessful update doesn't
		// make Terraform forget which associations it may need to remove.
		d.Partial(true)
		return err
	}
	return d.Set("managed_test_ids", desired)
}

func resourceAlertSuppressionWindowAssignmentDelete(d *schema.ResourceData, m interface{}) error {
	prior, _ := d.GetChange("managed_test_ids")
	err := reconcileAlertSuppressionWindowAssignments(m.(*client.APIClient), d.Id(), alertSuppressionWindowAssignmentIDs(prior), nil)
	if err != nil && !isAlertSuppressionWindowNotFound(err) {
		d.Partial(true)
		return err
	}
	d.SetId("")
	return nil
}

func alertSuppressionWindowAssignmentIDs(raw interface{}) []string {
	values := raw.(*schema.Set).List()
	ids := make([]string, 0, len(values))
	for _, value := range values {
		ids = append(ids, value.(string))
	}
	return ids
}

func alertSuppressionWindowIDSet(ids []string) map[string]struct{} {
	set := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		set[id] = struct{}{}
	}
	return set
}

func reconcileAlertSuppressionWindowAssignments(apiClient *client.APIClient, windowID string, prior, desired []string) error {
	unlock := lockAlertSuppressionWindow(apiClient, windowID)
	defer unlock()

	window, err := getAlertSuppressionWindow(apiClient, windowID)
	if err != nil {
		return err
	}
	current, err := alertSuppressionWindowTestIDs(window)
	if err != nil {
		return err
	}

	desiredSet := alertSuppressionWindowIDSet(desired)
	removed := make(map[string]struct{}, len(prior))
	for _, id := range prior {
		if _, keep := desiredSet[id]; !keep {
			removed[id] = struct{}{}
		}
	}
	next := make([]string, 0, len(current)+len(desired))
	present := alertSuppressionWindowIDSet(current)
	for _, id := range current {
		if _, drop := removed[id]; !drop {
			next = append(next, id)
		}
	}
	for _, id := range desired {
		if _, ok := present[id]; !ok {
			next = append(next, id)
		}
	}
	if slices.Equal(current, next) {
		return nil
	}

	updated, putErr := updateAlertSuppressionWindow(apiClient, windowID, alertSuppressionWindowRequestFromDetail(window, next))
	if putErr == nil {
		putErr = verifyAlertSuppressionWindowAssignments(updated, desired, removed)
		if putErr == nil {
			return nil
		}
	}

	// A PUT can commit even if its response is unreadable. Confirm only the
	// assignments this resource intended to change.
	observed, err := getAlertSuppressionWindow(apiClient, windowID)
	if err == nil {
		err = verifyAlertSuppressionWindowAssignments(observed, desired, removed)
	}
	if err != nil {
		return fmt.Errorf("could not confirm assignment update on alert suppression window %q (%v): %w", windowID, putErr, err)
	}
	return nil
}

func verifyAlertSuppressionWindowAssignments(window *alerts.AlertSuppressionWindowDetail, desired []string, removed map[string]struct{}) error {
	ids, err := alertSuppressionWindowTestIDs(window)
	if err != nil {
		return err
	}
	present := alertSuppressionWindowIDSet(ids)
	for _, id := range desired {
		if _, ok := present[id]; !ok {
			return fmt.Errorf("test %q is still missing from the window", id)
		}
	}
	for id := range removed {
		if _, ok := present[id]; ok {
			return fmt.Errorf("test %q is still associated with the window", id)
		}
	}
	return nil
}
