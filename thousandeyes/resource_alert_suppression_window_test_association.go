package thousandeyes

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"sync"
	"time"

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
		Description: `Manages a single test association on an existing alert suppression window.

This resource does not create or delete the window. It looks up the window in the configured account group, then adds or removes only the managed test ID.

Apply reads the current window first and writes the existing schedule, settings, and unrelated test associations back with the managed test change. Associations made outside Terraform for other tests are preserved. Removing this resource unassigns only the managed test.

If an add or replacement returns an error or an empty response, the provider reads the window again to verify whether the requested test association changes took effect before updating Terraform state.

The provider serializes writes and claim changes per API endpoint and window within one provider process, including when one configuration omits account_group_id and another explicitly selects the same group. Each resource instance has a distinct claim, and repeated reads of the same instance do not add another claim. When multiple claims are known to the same provider process, moving or destroying one owner leaves the association in place for the others.

Use one Terraform resource per window/test pair for reliable ownership across provider processes. The claim registry is in memory. When Terraform starts a fresh provider process for the apply phase, it cannot see claims recorded during planning. This can happen with or without a saved plan. Moving or destroying one of multiple owners can then remove their shared association. Concurrent runs in separate processes can also overwrite each other's changes.

Changing window_id adds the test to the new window and then removes it from the old window unless another resource in this process still claims the source association. That cross-window update is not atomic. If source removal returns an error, the provider checks the source again. If the source association is already gone, the provider finishes the move. If the source still contains the test, the provider rolls back the destination only if this move added the association and no other resource claims it. If the source cannot be checked, the provider leaves the destination association in place. On an unsuccessful move or same-window replacement, the provider keeps the original resource ID and attributes. If verification or rollback fails, the error identifies the destination association that may remain.

The resource ID is window_id:test_id. ThousandEyes window IDs and test IDs do not contain colons.`,
	}
}

func resourceAlertSuppressionWindowTestAssociationImport(_ context.Context, d *schema.ResourceData, m interface{}) ([]*schema.ResourceData, error) {
	windowID, testID, err := parseAlertSuppressionWindowTestAssociationID(d.Id())
	if err != nil {
		return nil, err
	}

	apiClient := m.(*client.APIClient)
	unlock := lockAlertSuppressionWindows(apiClient, windowID)
	defer unlock()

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
	addAlertSuppressionWindowAssociationClaim(apiClient, windowID, testID, alertSuppressionWindowAssociationClaimID(d))
	return []*schema.ResourceData{d}, nil
}

func resourceAlertSuppressionWindowTestAssociationCreate(d *schema.ResourceData, m interface{}) error {
	apiClient := m.(*client.APIClient)
	windowID := d.Get("window_id").(string)
	testID := d.Get("test_id").(string)

	log.Printf("[INFO] Creating ThousandEyes alert suppression window test association for window %s and test %s", windowID, testID)

	unlock := lockAlertSuppressionWindows(apiClient, windowID)
	defer unlock()

	if _, _, err := addTestToAlertSuppressionWindowLocked(apiClient, windowID, testID); err != nil {
		return err
	}

	d.SetId(alertSuppressionWindowTestAssociationID(windowID, testID))
	addAlertSuppressionWindowAssociationClaim(apiClient, windowID, testID, alertSuppressionWindowAssociationClaimID(d))
	return readAlertSuppressionWindowTestAssociationLocked(d, apiClient, windowID, testID)
}

func resourceAlertSuppressionWindowTestAssociationRead(d *schema.ResourceData, m interface{}) error {
	apiClient := m.(*client.APIClient)
	windowID, testID, err := alertSuppressionWindowTestAssociationIDs(d)
	if err != nil {
		return err
	}

	unlock := lockAlertSuppressionWindows(apiClient, windowID)
	defer unlock()
	return readAlertSuppressionWindowTestAssociationLocked(d, apiClient, windowID, testID)
}

func readAlertSuppressionWindowTestAssociationLocked(d *schema.ResourceData, apiClient *client.APIClient, windowID, testID string) error {
	log.Printf("[INFO] Reading ThousandEyes alert suppression window test association for window %s and test %s", windowID, testID)

	window, err := getAlertSuppressionWindow(apiClient, windowID)
	if err != nil {
		if isAlertSuppressionWindowNotFound(err) {
			log.Printf("[INFO] Alert suppression window %s not found, removing test association from state", windowID)
			removeAlertSuppressionWindowAssociationClaim(apiClient, windowID, testID, existingAlertSuppressionWindowAssociationClaimID(d))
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
		removeAlertSuppressionWindowAssociationClaim(apiClient, windowID, testID, existingAlertSuppressionWindowAssociationClaimID(d))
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
	addAlertSuppressionWindowAssociationClaim(apiClient, windowID, testID, alertSuppressionWindowAssociationClaimID(d))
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

	// Serialize the ownership decision, remote write, and claim transfer
	// together, including when both identities are on the same window.
	unlock := lockAlertSuppressionWindows(apiClient, oldWindowID, newWindowID)
	defer unlock()

	claimID := alertSuppressionWindowAssociationClaimID(d)
	if oldWindowID == newWindowID {
		if oldTestID != newTestID {
			keepOld := hasOtherAlertSuppressionWindowAssociationClaims(apiClient, oldWindowID, oldTestID, claimID)
			if _, err := replaceTestOnAlertSuppressionWindowLocked(apiClient, newWindowID, oldTestID, newTestID, keepOld); err != nil {
				return restoreAlertSuppressionWindowTestAssociationStateOnError(d, oldWindowID, oldTestID, err)
			}
		}
	} else {
		_, added, err := addTestToAlertSuppressionWindowLocked(apiClient, newWindowID, newTestID)
		if err != nil {
			return restoreAlertSuppressionWindowTestAssociationStateOnError(d, oldWindowID, oldTestID, err)
		}
		if !hasOtherAlertSuppressionWindowAssociationClaims(apiClient, oldWindowID, oldTestID, claimID) {
			rollbackDestination := added && !hasOtherAlertSuppressionWindowAssociationClaims(apiClient, newWindowID, newTestID, "")
			if err := removeAlertSuppressionWindowMoveSourceLocked(apiClient, oldWindowID, oldTestID, newWindowID, newTestID, rollbackDestination); err != nil {
				return restoreAlertSuppressionWindowTestAssociationStateOnError(d, oldWindowID, oldTestID, err)
			}
		}
	}

	d.SetId(alertSuppressionWindowTestAssociationID(newWindowID, newTestID))
	transferAlertSuppressionWindowAssociationClaim(apiClient, oldWindowID, oldTestID, newWindowID, newTestID, claimID)
	return readAlertSuppressionWindowTestAssociationLocked(d, apiClient, newWindowID, newTestID)
}

func removeAlertSuppressionWindowMoveSourceLocked(apiClient *client.APIClient, oldWindowID, oldTestID, newWindowID, newTestID string, rollbackDestination bool) error {
	_, removeErr := removeTestFromAlertSuppressionWindowLocked(apiClient, oldWindowID, oldTestID)
	if removeErr == nil {
		return nil
	}

	// A PUT can commit even if its response is unreadable. Only undo the
	// destination add after confirming the source still contains the test.
	source, verifyErr := getAlertSuppressionWindow(apiClient, oldWindowID)
	if isAlertSuppressionWindowNotFound(verifyErr) {
		return nil
	}
	if verifyErr == nil {
		var contains bool
		contains, verifyErr = alertSuppressionWindowContainsTest(source, oldTestID)
		if verifyErr == nil && !contains {
			return nil
		}
	}
	if verifyErr != nil {
		return fmt.Errorf("%w; could not verify the source association on window %q for test %q: %w; left the destination association on window %q for test %q in place", removeErr, oldWindowID, oldTestID, verifyErr, newWindowID, newTestID)
	}
	if rollbackDestination {
		if _, rollbackErr := removeTestFromAlertSuppressionWindowLocked(apiClient, newWindowID, newTestID); rollbackErr != nil {
			return fmt.Errorf("%w; also failed to roll back the destination association on window %q for test %q: %w", removeErr, newWindowID, newTestID, rollbackErr)
		}
	}
	return removeErr
}

func resourceAlertSuppressionWindowTestAssociationDelete(d *schema.ResourceData, m interface{}) error {
	apiClient := m.(*client.APIClient)
	windowID, testID, err := alertSuppressionWindowTestAssociationIDs(d)
	if err != nil {
		return err
	}

	log.Printf("[INFO] Deleting ThousandEyes alert suppression window test association for window %s and test %s", windowID, testID)

	unlock := lockAlertSuppressionWindows(apiClient, windowID)
	defer unlock()

	claimID := existingAlertSuppressionWindowAssociationClaimID(d)
	if hasOtherAlertSuppressionWindowAssociationClaims(apiClient, windowID, testID, claimID) {
		removeAlertSuppressionWindowAssociationClaim(apiClient, windowID, testID, claimID)
		d.SetId("")
		return nil
	}

	if _, err := removeTestFromAlertSuppressionWindowLocked(apiClient, windowID, testID); err != nil && !isAlertSuppressionWindowNotFound(err) {
		return err
	}

	removeAlertSuppressionWindowAssociationClaim(apiClient, windowID, testID, claimID)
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

// Scope ownership to the same API endpoint and window as the write lock.
type alertSuppressionWindowAssociationClaimKey struct {
	windowKey string
	testID    string
}

func associationClaimKey(apiClient *client.APIClient, windowID, testID string) alertSuppressionWindowAssociationClaimKey {
	return alertSuppressionWindowAssociationClaimKey{alertSuppressionWindowLockKey(apiEndpointFromClient(apiClient), windowID), testID}
}

// Each association has a set of opaque claim IDs so repeated reads of the
// same resource instance are idempotent and do not discard other owners.
var alertSuppressionWindowAssociationRefs = struct {
	mu     sync.Mutex
	owners map[alertSuppressionWindowAssociationClaimKey]map[string]struct{}
}{
	owners: map[alertSuppressionWindowAssociationClaimKey]map[string]struct{}{},
}

func newAlertSuppressionWindowAssociationClaimID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

func existingAlertSuppressionWindowAssociationClaimID(d *schema.ResourceData) string {
	if v, ok := d.Get("claim_id").(string); ok {
		return v
	}
	return ""
}

func alertSuppressionWindowAssociationClaimID(d *schema.ResourceData) string {
	if claimID := existingAlertSuppressionWindowAssociationClaimID(d); claimID != "" {
		return claimID
	}
	claimID := newAlertSuppressionWindowAssociationClaimID()
	_ = d.Set("claim_id", claimID)
	return claimID
}

func addAlertSuppressionWindowAssociationClaim(apiClient *client.APIClient, windowID, testID, claimID string) {
	if windowID == "" || testID == "" || claimID == "" {
		return
	}
	key := associationClaimKey(apiClient, windowID, testID)
	alertSuppressionWindowAssociationRefs.mu.Lock()
	defer alertSuppressionWindowAssociationRefs.mu.Unlock()
	owners := alertSuppressionWindowAssociationRefs.owners[key]
	if owners == nil {
		owners = map[string]struct{}{}
		alertSuppressionWindowAssociationRefs.owners[key] = owners
	}
	owners[claimID] = struct{}{}
}

func removeAlertSuppressionWindowAssociationClaim(apiClient *client.APIClient, windowID, testID, claimID string) {
	if windowID == "" || testID == "" || claimID == "" {
		return
	}
	key := associationClaimKey(apiClient, windowID, testID)
	alertSuppressionWindowAssociationRefs.mu.Lock()
	defer alertSuppressionWindowAssociationRefs.mu.Unlock()
	owners := alertSuppressionWindowAssociationRefs.owners[key]
	if owners == nil {
		return
	}
	delete(owners, claimID)
	if len(owners) == 0 {
		delete(alertSuppressionWindowAssociationRefs.owners, key)
	}
}

func transferAlertSuppressionWindowAssociationClaim(apiClient *client.APIClient, oldWindowID, oldTestID, newWindowID, newTestID, claimID string) {
	if oldWindowID == newWindowID && oldTestID == newTestID {
		return
	}
	removeAlertSuppressionWindowAssociationClaim(apiClient, oldWindowID, oldTestID, claimID)
	addAlertSuppressionWindowAssociationClaim(apiClient, newWindowID, newTestID, claimID)
}

// An empty claimID checks for any registered owner.
func hasOtherAlertSuppressionWindowAssociationClaims(apiClient *client.APIClient, windowID, testID, claimID string) bool {
	if windowID == "" || testID == "" {
		return false
	}
	key := associationClaimKey(apiClient, windowID, testID)
	alertSuppressionWindowAssociationRefs.mu.Lock()
	defer alertSuppressionWindowAssociationRefs.mu.Unlock()
	owners := alertSuppressionWindowAssociationRefs.owners[key]
	if claimID != "" {
		if _, mine := owners[claimID]; mine {
			return len(owners) > 1
		}
	}
	return len(owners) > 0
}
