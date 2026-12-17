package thousandeyes

import (
	"context"
	"fmt"
	"log"
	"sync"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/thousandeyes/terraform-provider-thousandeyes/thousandeyes/schemas"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/client"
)

func resourceAlertSuppressionWindowTestAssociation() *schema.Resource {
	return &schema.Resource{
		Schema: schemas.AlertSuppressionWindowTestAssociationSchema,
		Create: resourceAlertSuppressionWindowTestAssociationCreate,
		Read:   resourceAlertSuppressionWindowTestAssociationRead,
		Update: resourceAlertSuppressionWindowTestAssociationUpdate,
		Delete: resourceAlertSuppressionWindowTestAssociationDelete,
		Importer: &schema.ResourceImporter{
			StateContext: resourceAlertSuppressionWindowTestAssociationImport,
		},
		Description: "Manages a single test association on an existing alert suppression window.\n\nThis resource does not create or delete the window. It looks up the window in the configured account group, then adds or removes only the managed test ID.\n\nApply reads the current window first and writes the existing schedule, settings, and unrelated test associations back with the managed test change. Associations made outside Terraform for other tests are preserved. Removing this resource unassigns only the managed test.\n\nUpdates to the same window in one process are serialized per API endpoint and window so parallel resources keep each other's associations, including when one configuration omits account_group_id and another explicitly selects that same group. If two resources exchange test_id values on the same window, or window_id values for the same test, in one apply, the provider adds the new associations before removing old ones that are still claimed by another resource, so both associations remain. Refresh in this process records existing associations so a later apply can still keep both. Destroy leaves the window association in place when another resource in this process still claims it. Separate Terraform processes can still overwrite each other.\n\nChanging window_id adds the test to the new window and then removes it from the old window unless another resource in this process still claims the source or destination association. That cross-window update is not atomic. If the destination add, same-window replacement, or source removal fails, the provider keeps the original resource ID and attributes. If the move fails after a successful add, the provider attempts to roll back the destination unless another resource still claims it. If that rollback also fails, the error includes both failures and the destination window and test IDs so the leftover association can be removed.\n\nThe resource ID is window_id:test_id. ThousandEyes window IDs and test IDs do not contain colons.",
	}
}

func resourceAlertSuppressionWindowTestAssociationImport(_ context.Context, d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
	windowID, testID, err := parseAlertSuppressionWindowTestAssociationID(d.Id())
	if err != nil {
		return nil, err
	}

	apiClient := m.(*client.APIClient)
	window, err := getAlertSuppressionWindow(apiClient, windowID)
	if err != nil {
		if isAlertSuppressionWindowNotFound(err) {
			return nil, fmt.Errorf("cannot import alert suppression window test association %s:%s: unable to locate an alert suppression window with ID %q in the configured account group", windowID, testID, windowID)
		}
		return nil, err
	}
	if window == nil {
		return nil, fmt.Errorf("cannot import alert suppression window test association %s:%s: received an empty response while reading alert suppression window %q", windowID, testID, windowID)
	}
	contains, err := alertSuppressionWindowContainsTest(window, testID)
	if err != nil {
		return nil, err
	}
	if !contains {
		return nil, fmt.Errorf("cannot import alert suppression window test association %s:%s: the test is not associated with the window", windowID, testID)
	}

	if err := d.Set("window_id", windowID); err != nil {
		return nil, err
	}
	if err := d.Set("test_id", testID); err != nil {
		return nil, err
	}
	d.SetId(alertSuppressionWindowTestAssociationID(windowID, testID))
	addAlertSuppressionWindowAssociationRef(windowID, testID)
	return []*schema.ResourceData{d}, nil
}

func resourceAlertSuppressionWindowTestAssociationCreate(d *schema.ResourceData, m interface{}) error {
	apiClient := m.(*client.APIClient)
	windowID := d.Get("window_id").(string)
	testID := d.Get("test_id").(string)

	log.Printf("[INFO] Creating ThousandEyes alert suppression window test association for window %s and test %s", windowID, testID)

	if _, _, err := addTestToAlertSuppressionWindow(apiClient, windowID, testID); err != nil {
		return err
	}

	d.SetId(alertSuppressionWindowTestAssociationID(windowID, testID))
	addAlertSuppressionWindowAssociationRef(windowID, testID)
	return resourceAlertSuppressionWindowTestAssociationRead(d, m)
}

func resourceAlertSuppressionWindowTestAssociationRead(d *schema.ResourceData, m interface{}) error {
	apiClient := m.(*client.APIClient)
	windowID, testID, err := alertSuppressionWindowTestAssociationIDs(d)
	if err != nil {
		return err
	}

	log.Printf("[INFO] Reading ThousandEyes alert suppression window test association for window %s and test %s", windowID, testID)

	window, err := getAlertSuppressionWindow(apiClient, windowID)
	if err != nil {
		if isAlertSuppressionWindowNotFound(err) {
			log.Printf("[INFO] Alert suppression window %s not found, removing test association from state", windowID)
			removeAlertSuppressionWindowAssociationRef(windowID, testID)
			d.SetId("")
			return nil
		}
		return err
	}
	if window == nil {
		return fmt.Errorf("received an empty response while reading alert suppression window %q", windowID)
	}
	contains, err := alertSuppressionWindowContainsTest(window, testID)
	if err != nil {
		return err
	}
	if !contains {
		log.Printf("[INFO] Test %s is not associated with alert suppression window %s, removing association from state", testID, windowID)
		removeAlertSuppressionWindowAssociationRef(windowID, testID)
		d.SetId("")
		return nil
	}

	if err := d.Set("window_id", windowID); err != nil {
		return err
	}
	if err := d.Set("test_id", testID); err != nil {
		return err
	}
	d.SetId(alertSuppressionWindowTestAssociationID(windowID, testID))
	ensureAlertSuppressionWindowAssociationRef(windowID, testID)
	return nil
}

func resourceAlertSuppressionWindowTestAssociationUpdate(d *schema.ResourceData, m interface{}) error {
	apiClient := m.(*client.APIClient)

	oldWindowID, oldTestID, err := parseAlertSuppressionWindowTestAssociationID(d.Id())
	if err != nil {
		return err
	}
	newWindowID := d.Get("window_id").(string)
	newTestID := d.Get("test_id").(string)

	log.Printf("[INFO] Updating ThousandEyes alert suppression window test association from window %s test %s to window %s test %s", oldWindowID, oldTestID, newWindowID, newTestID)

	if oldWindowID == newWindowID {
		if oldTestID != newTestID {
			keepOld := shouldKeepOldAlertSuppressionWindowTest(oldWindowID, oldTestID, newWindowID, newTestID)
			if _, err := replaceTestOnAlertSuppressionWindow(apiClient, newWindowID, oldTestID, newTestID, keepOld); err != nil {
				return restoreAlertSuppressionWindowTestAssociationStateOnError(d, oldWindowID, oldTestID, err)
			}
		}
	} else {
		unlock := lockAlertSuppressionWindows(apiClient, oldWindowID, newWindowID)
		defer unlock()
		_, added, err := addTestToAlertSuppressionWindowLocked(apiClient, newWindowID, newTestID)
		if err != nil {
			return restoreAlertSuppressionWindowTestAssociationStateOnError(d, oldWindowID, oldTestID, err)
		}
		if !shouldKeepOldAlertSuppressionWindowTest(oldWindowID, oldTestID, newWindowID, newTestID) {
			if _, err := removeTestFromAlertSuppressionWindowLocked(apiClient, oldWindowID, oldTestID); err != nil && !isAlertSuppressionWindowNotFound(err) {
				if added && alertSuppressionWindowAssociationRefCount(newWindowID, newTestID) == 0 {
					if _, rollbackErr := removeTestFromAlertSuppressionWindowLocked(apiClient, newWindowID, newTestID); rollbackErr != nil {
						log.Printf("[WARN] Rollback failed for alert suppression window test association %s: %v", d.Id(), rollbackErr)
						err = fmt.Errorf("%v; also failed to roll back the destination association on window %q for test %q: %w", err, newWindowID, newTestID, rollbackErr)
					}
				}
				return restoreAlertSuppressionWindowTestAssociationStateOnError(d, oldWindowID, oldTestID, err)
			}
		}
	}

	d.SetId(alertSuppressionWindowTestAssociationID(newWindowID, newTestID))
	transferAlertSuppressionWindowAssociationRef(oldWindowID, oldTestID, newWindowID, newTestID)
	return resourceAlertSuppressionWindowTestAssociationRead(d, m)
}

func resourceAlertSuppressionWindowTestAssociationDelete(d *schema.ResourceData, m interface{}) error {
	apiClient := m.(*client.APIClient)
	windowID, testID, err := alertSuppressionWindowTestAssociationIDs(d)
	if err != nil {
		return err
	}

	log.Printf("[INFO] Deleting ThousandEyes alert suppression window test association for window %s and test %s", windowID, testID)

	if alertSuppressionWindowAssociationRefCount(windowID, testID) > 1 {
		removeAlertSuppressionWindowAssociationRef(windowID, testID)
		d.SetId("")
		return nil
	}

	if _, err := removeTestFromAlertSuppressionWindow(apiClient, windowID, testID); err != nil && !isAlertSuppressionWindowNotFound(err) {
		return err
	}

	removeAlertSuppressionWindowAssociationRef(windowID, testID)
	d.SetId("")
	return nil
}

func alertSuppressionWindowTestAssociationIDs(d *schema.ResourceData) (string, string, error) {
	if d.Id() != "" {
		if windowID, testID, err := parseAlertSuppressionWindowTestAssociationID(d.Id()); err == nil {
			return windowID, testID, nil
		}
	}
	windowID := d.Get("window_id").(string)
	testID := d.Get("test_id").(string)
	if windowID != "" && testID != "" {
		return windowID, testID, nil
	}
	return parseAlertSuppressionWindowTestAssociationID(d.Id())
}

func restoreAlertSuppressionWindowTestAssociationState(d *schema.ResourceData, windowID, testID string) error {
	if err := d.Set("window_id", windowID); err != nil {
		return err
	}
	if err := d.Set("test_id", testID); err != nil {
		return err
	}
	d.SetId(alertSuppressionWindowTestAssociationID(windowID, testID))
	return nil
}

func restoreAlertSuppressionWindowTestAssociationStateOnError(d *schema.ResourceData, windowID, testID string, err error) error {
	if restoreErr := restoreAlertSuppressionWindowTestAssociationState(d, windowID, testID); restoreErr != nil {
		return fmt.Errorf("%v; also failed to restore prior state: %w", err, restoreErr)
	}
	return err
}

// Process-local counts of managed window_id:test_id associations. Replacements
// keep the source association when another resource in this process still
// holds the destination identity, or more than one resource still holds the source.
var alertSuppressionWindowAssociationRefs = struct {
	mu sync.Mutex
	n  map[string]int
}{
	n: map[string]int{},
}

func addAlertSuppressionWindowAssociationRef(windowID, testID string) {
	if windowID == "" || testID == "" {
		return
	}
	key := alertSuppressionWindowTestAssociationID(windowID, testID)
	alertSuppressionWindowAssociationRefs.mu.Lock()
	defer alertSuppressionWindowAssociationRefs.mu.Unlock()
	alertSuppressionWindowAssociationRefs.n[key]++
}

func ensureAlertSuppressionWindowAssociationRef(windowID, testID string) {
	if windowID == "" || testID == "" {
		return
	}
	key := alertSuppressionWindowTestAssociationID(windowID, testID)
	alertSuppressionWindowAssociationRefs.mu.Lock()
	defer alertSuppressionWindowAssociationRefs.mu.Unlock()
	if alertSuppressionWindowAssociationRefs.n[key] == 0 {
		alertSuppressionWindowAssociationRefs.n[key] = 1
	}
}

func removeAlertSuppressionWindowAssociationRef(windowID, testID string) {
	if windowID == "" || testID == "" {
		return
	}
	key := alertSuppressionWindowTestAssociationID(windowID, testID)
	alertSuppressionWindowAssociationRefs.mu.Lock()
	defer alertSuppressionWindowAssociationRefs.mu.Unlock()
	switch alertSuppressionWindowAssociationRefs.n[key] {
	case 0:
		return
	case 1:
		delete(alertSuppressionWindowAssociationRefs.n, key)
	default:
		alertSuppressionWindowAssociationRefs.n[key]--
	}
}

func transferAlertSuppressionWindowAssociationRef(oldWindowID, oldTestID, newWindowID, newTestID string) {
	if oldWindowID == newWindowID && oldTestID == newTestID {
		return
	}
	removeAlertSuppressionWindowAssociationRef(oldWindowID, oldTestID)
	addAlertSuppressionWindowAssociationRef(newWindowID, newTestID)
}

func alertSuppressionWindowAssociationRefCount(windowID, testID string) int {
	if windowID == "" || testID == "" {
		return 0
	}
	key := alertSuppressionWindowTestAssociationID(windowID, testID)
	alertSuppressionWindowAssociationRefs.mu.Lock()
	defer alertSuppressionWindowAssociationRefs.mu.Unlock()
	return alertSuppressionWindowAssociationRefs.n[key]
}

func shouldKeepOldAlertSuppressionWindowTest(oldWindowID, oldTestID, newWindowID, newTestID string) bool {
	if oldWindowID == newWindowID && oldTestID == newTestID {
		return false
	}
	return alertSuppressionWindowAssociationRefCount(newWindowID, newTestID) > 0 || alertSuppressionWindowAssociationRefCount(oldWindowID, oldTestID) > 1
}
