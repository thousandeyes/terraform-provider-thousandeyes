package thousandeyes

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/require"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/alerts"
)

const (
	aswTestAID              = "account-group-456"
	aswWindowPathPrefix     = "/v7/alert-suppression-windows/"
	aswDefaultStartDate     = "2026-07-01T05:00:00Z"
	aswDefaultDuration      = 3600
	aswDefaultName          = "Monthly maintenance"
	aswDefaultRepeatJSON    = `{"type":"week","intervalType":"week","intervalLength":1,"daysOfWeek":["sun"]}`
	aswDefaultEndRepeatJSON = `{"type":"never"}`
)

func TestResourceAlertSuppressionWindowTestAssociationRegistered(t *testing.T) {
	if Provider().ResourcesMap["thousandeyes_alert_suppression_window_test_association"] == nil {
		t.Fatal("thousandeyes_alert_suppression_window_test_association resource is not registered")
	}
}

func TestAlertSuppressionWindowTestAssociationLifecyclePreservesOtherTestsAndSettings(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.put(newAlertSuppressionWindowState("2411", aswDefaultName, []string{"other-test"}))
	apiClient := newAlertSuppressionWindowTestClient(store.roundTrip(t), aswTestAID)
	r := resourceAlertSuppressionWindowTestAssociation()
	config := map[string]interface{}{
		"window_id": "2411",
		"test_id":   "managed-test",
	}
	data := schema.TestResourceDataRaw(t, r.Schema, config)

	require.NoError(t, r.Create(data, apiClient))
	require.Equal(t, "2411:managed-test", data.Id())
	require.Equal(t, []string{"other-test", "managed-test"}, store.mustGet("2411").TestIDs)
	store.assertUnchangedSettings(t, "2411")

	require.NoError(t, r.Read(data, apiClient))
	require.Equal(t, "2411", data.Get("window_id"))
	require.Equal(t, "managed-test", data.Get("test_id"))

	updated := r.Data(data.State())
	require.NoError(t, updated.Set("test_id", "replacement-test"))
	require.NoError(t, r.Update(updated, apiClient))
	require.Equal(t, "2411:replacement-test", updated.Id())
	require.Equal(t, []string{"other-test", "replacement-test"}, store.mustGet("2411").TestIDs)
	store.assertUnchangedSettings(t, "2411")

	require.NoError(t, r.Delete(updated, apiClient))
	require.Equal(t, "", updated.Id())
	require.Equal(t, []string{"other-test"}, store.mustGet("2411").TestIDs)
	store.assertUnchangedSettings(t, "2411")
}

func TestAlertSuppressionWindowTestAssociationLifecycleExchangePreservesBothTests(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.put(newAlertSuppressionWindowState("2411", aswDefaultName, []string{"other-test"}))
	apiClient := newAlertSuppressionWindowTestClient(store.roundTrip(t), aswTestAID)
	r := resourceAlertSuppressionWindowTestAssociation()

	dataA := schema.TestResourceDataRaw(t, r.Schema, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "test-a",
	})
	dataB := schema.TestResourceDataRaw(t, r.Schema, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "test-b",
	})
	require.NoError(t, r.Create(dataA, apiClient))
	require.NoError(t, r.Create(dataB, apiClient))
	require.Equal(t, []string{"other-test", "test-a", "test-b"}, store.mustGet("2411").TestIDs)

	require.NoError(t, dataA.Set("test_id", "test-b"))
	require.NoError(t, r.Update(dataA, apiClient))
	require.Equal(t, "2411:test-b", dataA.Id())
	if !stringSlicesEqualUnordered(store.mustGet("2411").TestIDs, []string{"other-test", "test-a", "test-b"}) {
		t.Fatalf("expected both tests to remain after the first half of the exchange, got %v", store.mustGet("2411").TestIDs)
	}

	require.NoError(t, dataB.Set("test_id", "test-a"))
	require.NoError(t, r.Update(dataB, apiClient))
	require.Equal(t, "2411:test-a", dataB.Id())
	if !stringSlicesEqualUnordered(store.mustGet("2411").TestIDs, []string{"other-test", "test-a", "test-b"}) {
		t.Fatalf("expected both tests to remain after exchanging associations, got %v", store.mustGet("2411").TestIDs)
	}
	store.assertUnchangedSettings(t, "2411")
}

func TestAlertSuppressionWindowTestAssociationApplyExchangePreservesBothTests(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.put(newAlertSuppressionWindowState("2411", aswDefaultName, []string{"other-test"}))
	apiClient := newAlertSuppressionWindowTestClient(store.roundTrip(t), aswTestAID)
	r := resourceAlertSuppressionWindowTestAssociation()

	dataA := schema.TestResourceDataRaw(t, r.Schema, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "test-a",
	})
	dataB := schema.TestResourceDataRaw(t, r.Schema, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "test-b",
	})
	require.NoError(t, r.Create(dataA, apiClient))
	require.NoError(t, r.Create(dataB, apiClient))

	stateA, diags := applyAlertSuppressionWindowTestAssociationUpdate(t, r, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "test-a",
	}, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "test-b",
	}, apiClient)
	require.False(t, diags.HasError(), "first half of the exchange failed: %v", diags)
	require.Equal(t, "2411:test-b", stateA.ID)
	if !stringSlicesEqualUnordered(store.mustGet("2411").TestIDs, []string{"other-test", "test-a", "test-b"}) {
		t.Fatalf("expected both tests to remain after the first half of the exchange, got %v", store.mustGet("2411").TestIDs)
	}

	stateB, diags := applyAlertSuppressionWindowTestAssociationUpdate(t, r, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "test-b",
	}, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "test-a",
	}, apiClient)
	require.False(t, diags.HasError(), "second half of the exchange failed: %v", diags)
	require.Equal(t, "2411:test-a", stateB.ID)
	if !stringSlicesEqualUnordered(store.mustGet("2411").TestIDs, []string{"other-test", "test-a", "test-b"}) {
		t.Fatalf("expected both tests to remain after exchanging associations, got %v", store.mustGet("2411").TestIDs)
	}
	store.assertUnchangedSettings(t, "2411")
}

func TestAlertSuppressionWindowTestAssociationLifecycleCrossWindowExchangePreservesBothAssociations(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.put(newAlertSuppressionWindowState("2411", "Window A", []string{"keep-a"}))
	store.put(newAlertSuppressionWindowState("2422", "Window B", []string{"keep-b"}))
	apiClient := newAlertSuppressionWindowTestClient(store.roundTrip(t), aswTestAID)
	r := resourceAlertSuppressionWindowTestAssociation()

	dataW1 := schema.TestResourceDataRaw(t, r.Schema, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "shared-test",
	})
	dataW2 := schema.TestResourceDataRaw(t, r.Schema, map[string]interface{}{
		"window_id": "2422",
		"test_id":   "shared-test",
	})
	require.NoError(t, r.Create(dataW1, apiClient))
	require.NoError(t, r.Create(dataW2, apiClient))
	require.Equal(t, []string{"keep-a", "shared-test"}, store.mustGet("2411").TestIDs)
	require.Equal(t, []string{"keep-b", "shared-test"}, store.mustGet("2422").TestIDs)

	require.NoError(t, dataW1.Set("window_id", "2422"))
	require.NoError(t, r.Update(dataW1, apiClient))
	require.Equal(t, "2422:shared-test", dataW1.Id())
	if !stringSlicesEqualUnordered(store.mustGet("2411").TestIDs, []string{"keep-a", "shared-test"}) {
		t.Fatalf("expected the source window to keep the test after the first half of the exchange, got %v", store.mustGet("2411").TestIDs)
	}
	if !stringSlicesEqualUnordered(store.mustGet("2422").TestIDs, []string{"keep-b", "shared-test"}) {
		t.Fatalf("expected the destination window to keep the test after the first half of the exchange, got %v", store.mustGet("2422").TestIDs)
	}

	require.NoError(t, dataW2.Set("window_id", "2411"))
	require.NoError(t, r.Update(dataW2, apiClient))
	require.Equal(t, "2411:shared-test", dataW2.Id())
	if !stringSlicesEqualUnordered(store.mustGet("2411").TestIDs, []string{"keep-a", "shared-test"}) {
		t.Fatalf("expected both windows to keep the test after exchanging window_id, got window 2411 %v", store.mustGet("2411").TestIDs)
	}
	if !stringSlicesEqualUnordered(store.mustGet("2422").TestIDs, []string{"keep-b", "shared-test"}) {
		t.Fatalf("expected both windows to keep the test after exchanging window_id, got window 2422 %v", store.mustGet("2422").TestIDs)
	}
	store.assertUnchangedSettings(t, "2411")
	store.assertUnchangedSettings(t, "2422")
}

func TestAlertSuppressionWindowTestAssociationApplyCrossWindowExchangePreservesBothAssociations(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.put(newAlertSuppressionWindowState("2411", "Window A", []string{"keep-a"}))
	store.put(newAlertSuppressionWindowState("2422", "Window B", []string{"keep-b"}))
	apiClient := newAlertSuppressionWindowTestClient(store.roundTrip(t), aswTestAID)
	r := resourceAlertSuppressionWindowTestAssociation()

	dataW1 := schema.TestResourceDataRaw(t, r.Schema, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "shared-test",
	})
	dataW2 := schema.TestResourceDataRaw(t, r.Schema, map[string]interface{}{
		"window_id": "2422",
		"test_id":   "shared-test",
	})
	require.NoError(t, r.Create(dataW1, apiClient))
	require.NoError(t, r.Create(dataW2, apiClient))

	stateW1, diags := applyAlertSuppressionWindowTestAssociationUpdate(t, r, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "shared-test",
	}, map[string]interface{}{
		"window_id": "2422",
		"test_id":   "shared-test",
	}, apiClient)
	require.False(t, diags.HasError(), "first half of the exchange failed: %v", diags)
	require.Equal(t, "2422:shared-test", stateW1.ID)
	if !stringSlicesEqualUnordered(store.mustGet("2411").TestIDs, []string{"keep-a", "shared-test"}) || !stringSlicesEqualUnordered(store.mustGet("2422").TestIDs, []string{"keep-b", "shared-test"}) {
		t.Fatalf("expected both windows to keep the test after the first half of the exchange, got %v and %v", store.mustGet("2411").TestIDs, store.mustGet("2422").TestIDs)
	}

	stateW2, diags := applyAlertSuppressionWindowTestAssociationUpdate(t, r, map[string]interface{}{
		"window_id": "2422",
		"test_id":   "shared-test",
	}, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "shared-test",
	}, apiClient)
	require.False(t, diags.HasError(), "second half of the exchange failed: %v", diags)
	require.Equal(t, "2411:shared-test", stateW2.ID)
	if !stringSlicesEqualUnordered(store.mustGet("2411").TestIDs, []string{"keep-a", "shared-test"}) || !stringSlicesEqualUnordered(store.mustGet("2422").TestIDs, []string{"keep-b", "shared-test"}) {
		t.Fatalf("expected both windows to keep the test after exchanging window_id, got %v and %v", store.mustGet("2411").TestIDs, store.mustGet("2422").TestIDs)
	}
	store.assertUnchangedSettings(t, "2411")
	store.assertUnchangedSettings(t, "2422")
}

func TestAlertSuppressionWindowTestAssociationReplaceAfterRefreshRemovesOldTest(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.put(newAlertSuppressionWindowState("2411", aswDefaultName, []string{"other-test"}))
	apiClient := newAlertSuppressionWindowTestClient(store.roundTrip(t), aswTestAID)
	r := resourceAlertSuppressionWindowTestAssociation()
	data := schema.TestResourceDataRaw(t, r.Schema, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "managed-test",
	})
	require.NoError(t, r.Create(data, apiClient))

	refreshed := r.Data(data.State())
	require.NoError(t, r.Read(refreshed, apiClient))
	refreshedAgain := r.Data(refreshed.State())
	require.NoError(t, r.Read(refreshedAgain, apiClient))

	updated := r.Data(refreshedAgain.State())
	require.NoError(t, updated.Set("test_id", "replacement-test"))
	require.NoError(t, r.Update(updated, apiClient))
	require.Equal(t, "2411:replacement-test", updated.Id())
	if !stringSlicesEqualUnordered(store.mustGet("2411").TestIDs, []string{"other-test", "replacement-test"}) {
		t.Fatalf("expected refresh not to keep the old test on replace, got %v", store.mustGet("2411").TestIDs)
	}
	store.assertUnchangedSettings(t, "2411")
}

func TestAlertSuppressionWindowTestAssociationCrossWindowExchangeAfterRefreshPreservesBothAssociations(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.put(newAlertSuppressionWindowState("2411", "Window A", []string{"keep-a"}))
	store.put(newAlertSuppressionWindowState("2422", "Window B", []string{"keep-b"}))
	apiClient := newAlertSuppressionWindowTestClient(store.roundTrip(t), aswTestAID)
	r := resourceAlertSuppressionWindowTestAssociation()

	dataW1 := schema.TestResourceDataRaw(t, r.Schema, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "shared-test",
	})
	dataW2 := schema.TestResourceDataRaw(t, r.Schema, map[string]interface{}{
		"window_id": "2422",
		"test_id":   "shared-test",
	})
	require.NoError(t, r.Create(dataW1, apiClient))
	require.NoError(t, r.Create(dataW2, apiClient))

	resetAlertSuppressionWindowAssociationClaimsForTest()
	refreshedW1 := r.Data(dataW1.State())
	refreshedW2 := r.Data(dataW2.State())
	require.NoError(t, r.Read(refreshedW1, apiClient))
	require.NoError(t, r.Read(refreshedW2, apiClient))

	require.NoError(t, refreshedW1.Set("window_id", "2422"))
	require.NoError(t, r.Update(refreshedW1, apiClient))
	require.NoError(t, refreshedW2.Set("window_id", "2411"))
	require.NoError(t, r.Update(refreshedW2, apiClient))

	if !stringSlicesEqualUnordered(store.mustGet("2411").TestIDs, []string{"keep-a", "shared-test"}) || !stringSlicesEqualUnordered(store.mustGet("2422").TestIDs, []string{"keep-b", "shared-test"}) {
		t.Fatalf("expected both windows to keep the test after a later-apply exchange, got %v and %v", store.mustGet("2411").TestIDs, store.mustGet("2422").TestIDs)
	}
	store.assertUnchangedSettings(t, "2411")
	store.assertUnchangedSettings(t, "2422")
}

func TestAlertSuppressionWindowTestAssociationDeleteKeepsAssociationWhenAnotherResourceClaimsIt(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.put(newAlertSuppressionWindowState("2411", aswDefaultName, []string{"keep-a", "shared-test"}))
	apiClient := newAlertSuppressionWindowTestClient(store.roundTrip(t), aswTestAID)
	r := resourceAlertSuppressionWindowTestAssociation()
	data := schema.TestResourceDataRaw(t, r.Schema, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "shared-test",
	})
	data.SetId("2411:shared-test")
	addAlertSuppressionWindowAssociationRef("2411", "shared-test")
	addAlertSuppressionWindowAssociationRef("2411", "shared-test")

	require.NoError(t, r.Delete(data, apiClient))
	require.Equal(t, "", data.Id())
	require.Equal(t, []string{"keep-a", "shared-test"}, store.mustGet("2411").TestIDs)
	if got := alertSuppressionWindowAssociationRefCount("2411", "shared-test"); got != 1 {
		t.Fatalf("expected one remaining claim, got %d", got)
	}
}

func TestAlertSuppressionWindowTestAssociationMoveSkipsSourceRemoveWhenDestinationIsClaimed(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.failPutIDs = map[string]bool{"2411": true}
	store.put(newAlertSuppressionWindowState("2411", "Window A", []string{"keep-a", "shared-test"}))
	store.put(newAlertSuppressionWindowState("2422", "Window B", []string{"keep-b"}))
	apiClient := newAlertSuppressionWindowTestClient(store.roundTrip(t), aswTestAID)
	r := resourceAlertSuppressionWindowTestAssociation()
	data := schema.TestResourceDataRaw(t, r.Schema, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "shared-test",
	})
	data.SetId("2411:shared-test")
	addAlertSuppressionWindowAssociationRef("2411", "shared-test")
	addAlertSuppressionWindowAssociationRef("2422", "shared-test")

	require.NoError(t, data.Set("window_id", "2422"))
	require.NoError(t, r.Update(data, apiClient))
	require.Equal(t, "2422:shared-test", data.Id())
	require.Equal(t, []string{"keep-a", "shared-test"}, store.mustGet("2411").TestIDs)
	require.Equal(t, []string{"keep-b", "shared-test"}, store.mustGet("2422").TestIDs)
}

func TestAlertSuppressionWindowAssociationRefKeepOldForExchangeOnly(t *testing.T) {
	resetAlertSuppressionWindowAssociationClaimsForTest()
	t.Cleanup(resetAlertSuppressionWindowAssociationClaimsForTest)

	addAlertSuppressionWindowAssociationRef("2411", "test-a")
	addAlertSuppressionWindowAssociationRef("2411", "test-b")
	if !shouldKeepOldAlertSuppressionWindowTest("2411", "test-a", "2411", "test-b") {
		t.Fatal("expected to keep the old test when another resource holds the new identity")
	}

	transferAlertSuppressionWindowAssociationRef("2411", "test-a", "2411", "test-b")
	if !shouldKeepOldAlertSuppressionWindowTest("2411", "test-b", "2411", "test-a") {
		t.Fatal("expected to keep the old test when more than one resource still holds it")
	}

	resetAlertSuppressionWindowAssociationClaimsForTest()
	addAlertSuppressionWindowAssociationRef("2411", "managed-test")
	if shouldKeepOldAlertSuppressionWindowTest("2411", "managed-test", "2411", "replacement-test") {
		t.Fatal("expected a single resource replacement to drop the old test")
	}

	resetAlertSuppressionWindowAssociationClaimsForTest()
	addAlertSuppressionWindowAssociationRef("2411", "shared-test")
	addAlertSuppressionWindowAssociationRef("2422", "shared-test")
	if !shouldKeepOldAlertSuppressionWindowTest("2411", "shared-test", "2422", "shared-test") {
		t.Fatal("expected to keep the source association when another resource holds the destination window")
	}

	transferAlertSuppressionWindowAssociationRef("2411", "shared-test", "2422", "shared-test")
	if !shouldKeepOldAlertSuppressionWindowTest("2422", "shared-test", "2411", "shared-test") {
		t.Fatal("expected to keep the source association when more than one resource still holds it")
	}

	resetAlertSuppressionWindowAssociationClaimsForTest()
	addAlertSuppressionWindowAssociationRef("2411", "shared-test")
	if shouldKeepOldAlertSuppressionWindowTest("2411", "shared-test", "2422", "shared-test") {
		t.Fatal("expected a single resource window move to drop the source association")
	}

	resetAlertSuppressionWindowAssociationClaimsForTest()
	ensureAlertSuppressionWindowAssociationRef("2411", "managed-test")
	ensureAlertSuppressionWindowAssociationRef("2411", "managed-test")
	if shouldKeepOldAlertSuppressionWindowTest("2411", "managed-test", "2411", "replacement-test") {
		t.Fatal("expected refresh not to raise the claim count")
	}
	ensureAlertSuppressionWindowAssociationRef("2411", "test-a")
	ensureAlertSuppressionWindowAssociationRef("2411", "test-b")
	if !shouldKeepOldAlertSuppressionWindowTest("2411", "test-a", "2411", "test-b") {
		t.Fatal("expected refresh of existing associations to keep an exchange")
	}
}

func TestAlertSuppressionWindowTestAssociationCreateIsAccountGroupScopedAndExpandsTests(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.put(newAlertSuppressionWindowState("2411", aswDefaultName, []string{"other-test"}))
	var gotExpand string
	transport := store.roundTrip(t)
	wrapped := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, aswWindowPathPrefix) {
			gotExpand = r.URL.Query().Get("expand")
		}
		if got := r.URL.Query().Get("aid"); got != aswTestAID {
			t.Errorf("expected aid %q, got %q", aswTestAID, got)
		}
		return transport.RoundTrip(r)
	})

	data := schema.TestResourceDataRaw(t, resourceAlertSuppressionWindowTestAssociation().Schema, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "managed-test",
	})
	require.NoError(t, resourceAlertSuppressionWindowTestAssociationCreate(data, newAlertSuppressionWindowTestClient(wrapped, aswTestAID)))
	if gotExpand != "test" {
		t.Fatalf("expected GET to expand tests, got expand=%q", gotExpand)
	}
}

func TestAlertSuppressionWindowTestAssociationCreateFailsClosedWhenTestsAreNotExpanded(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.omitTestsOnGet = true
	store.put(newAlertSuppressionWindowState("2411", aswDefaultName, []string{"other-test"}))
	data := schema.TestResourceDataRaw(t, resourceAlertSuppressionWindowTestAssociation().Schema, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "managed-test",
	})
	err := resourceAlertSuppressionWindowTestAssociationCreate(data, newAlertSuppressionWindowTestClient(store.roundTrip(t), aswTestAID))
	if err == nil || !strings.Contains(err.Error(), "did not include expanded tests") {
		t.Fatalf("expected fail-closed error, got %v", err)
	}
	require.Equal(t, []string{"other-test"}, store.mustGet("2411").TestIDs)
}

func TestAlertSuppressionWindowTestAssociationCreatePreservesSettingsWhenNoOtherTestsExist(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.put(newAlertSuppressionWindowState("2411", aswDefaultName, nil))
	data := schema.TestResourceDataRaw(t, resourceAlertSuppressionWindowTestAssociation().Schema, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "managed-test",
	})
	require.NoError(t, resourceAlertSuppressionWindowTestAssociationCreate(data, newAlertSuppressionWindowTestClient(store.roundTrip(t), aswTestAID)))
	require.Equal(t, []string{"managed-test"}, store.mustGet("2411").TestIDs)
	store.assertUnchangedSettings(t, "2411")
}

func TestAlertSuppressionWindowTestAssociationReadFailsClosedWhenTestsAreNotExpanded(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.omitTestsOnGet = true
	store.put(newAlertSuppressionWindowState("2411", aswDefaultName, []string{"other-test"}))
	apiClient := newAlertSuppressionWindowTestClient(store.roundTrip(t), aswTestAID)
	data := schema.TestResourceDataRaw(t, resourceAlertSuppressionWindowTestAssociation().Schema, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "managed-test",
	})
	data.SetId("2411:managed-test")

	err := resourceAlertSuppressionWindowTestAssociationRead(data, apiClient)
	if err == nil || !strings.Contains(err.Error(), "did not include expanded tests") {
		t.Fatalf("expected fail-closed error, got %v", err)
	}
	if data.Id() != "2411:managed-test" {
		t.Fatalf("expected state to be retained, got ID %q", data.Id())
	}
}

func TestAlertSuppressionWindowTestAssociationReadRemovesStateWhenAssociationIsGone(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.put(newAlertSuppressionWindowState("2411", aswDefaultName, []string{"other-test"}))
	apiClient := newAlertSuppressionWindowTestClient(store.roundTrip(t), aswTestAID)
	data := schema.TestResourceDataRaw(t, resourceAlertSuppressionWindowTestAssociation().Schema, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "managed-test",
	})
	data.SetId("2411:managed-test")

	require.NoError(t, resourceAlertSuppressionWindowTestAssociationRead(data, apiClient))
	if data.Id() != "" {
		t.Fatalf("expected missing association to leave state, got ID %q", data.Id())
	}
}

func TestAlertSuppressionWindowTestAssociationReadRemovesStateWhenWindowIsGone(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	apiClient := newAlertSuppressionWindowTestClient(store.roundTrip(t), aswTestAID)
	data := schema.TestResourceDataRaw(t, resourceAlertSuppressionWindowTestAssociation().Schema, map[string]interface{}{
		"window_id": "missing",
		"test_id":   "managed-test",
	})
	data.SetId("missing:managed-test")

	require.NoError(t, resourceAlertSuppressionWindowTestAssociationRead(data, apiClient))
	if data.Id() != "" {
		t.Fatalf("expected missing window to leave state, got ID %q", data.Id())
	}
}

func TestAlertSuppressionWindowTestAssociationUpdateMovesBetweenWindows(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.put(newAlertSuppressionWindowState("2411", "Window A", []string{"keep-a", "managed-test"}))
	store.put(newAlertSuppressionWindowState("2422", "Window B", []string{"keep-b"}))
	apiClient := newAlertSuppressionWindowTestClient(store.roundTrip(t), aswTestAID)

	data := schema.TestResourceDataRaw(t, resourceAlertSuppressionWindowTestAssociation().Schema, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "managed-test",
	})
	data.SetId("2411:managed-test")
	require.NoError(t, data.Set("window_id", "2422"))

	require.NoError(t, resourceAlertSuppressionWindowTestAssociationUpdate(data, apiClient))
	require.Equal(t, "2422:managed-test", data.Id())
	require.Equal(t, []string{"keep-a"}, store.mustGet("2411").TestIDs)
	require.Equal(t, []string{"keep-b", "managed-test"}, store.mustGet("2422").TestIDs)
	store.assertUnchangedSettings(t, "2411")
	store.assertUnchangedSettings(t, "2422")
}

func TestAlertSuppressionWindowTestAssociationUpdateRollsBackWhenSourceWindowUpdateFails(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.failPutIDs = map[string]bool{"2411": true}
	store.put(newAlertSuppressionWindowState("2411", "Window A", []string{"keep-a", "managed-test"}))
	store.put(newAlertSuppressionWindowState("2422", "Window B", []string{"keep-b"}))
	apiClient := newAlertSuppressionWindowTestClient(store.roundTrip(t), aswTestAID)

	data := schema.TestResourceDataRaw(t, resourceAlertSuppressionWindowTestAssociation().Schema, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "managed-test",
	})
	data.SetId("2411:managed-test")
	require.NoError(t, data.Set("window_id", "2422"))

	err := resourceAlertSuppressionWindowTestAssociationUpdate(data, apiClient)
	if err == nil {
		t.Fatal("expected update to fail when the source window cannot be updated")
	}
	require.Equal(t, "2411:managed-test", data.Id())
	require.Equal(t, "2411", data.Get("window_id"))
	require.Equal(t, "managed-test", data.Get("test_id"))
	require.Equal(t, []string{"keep-a", "managed-test"}, store.mustGet("2411").TestIDs)
	require.Equal(t, []string{"keep-b"}, store.mustGet("2422").TestIDs)

	r := resourceAlertSuppressionWindowTestAssociation()
	prior := data.State()
	refreshed, diags := r.RefreshWithoutUpgrade(context.Background(), prior, apiClient)
	require.False(t, diags.HasError(), "refresh failed: %v", diags)
	require.NotNil(t, refreshed)
	require.Equal(t, "2411:managed-test", refreshed.ID)
	require.Equal(t, "2411", refreshed.Attributes["window_id"])
	require.Equal(t, "managed-test", refreshed.Attributes["test_id"])
}

func TestAlertSuppressionWindowTestAssociationApplySurfacesRollbackFailureWhenSourceAndDestinationUpdatesFail(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.failPutIDs = map[string]bool{"2411": true}
	store.failPutAfter = map[string]int{"2422": 1}
	store.failPutBody = map[string]string{
		"2411": `{"error":"source window update failed"}`,
		"2422": `{"error":"destination window update failed"}`,
	}
	store.put(newAlertSuppressionWindowState("2411", "Window A", []string{"keep-a", "managed-test"}))
	store.put(newAlertSuppressionWindowState("2422", "Window B", []string{"keep-b"}))
	apiClient := newAlertSuppressionWindowTestClient(store.roundTrip(t), aswTestAID)
	r := resourceAlertSuppressionWindowTestAssociation()

	state, diags := applyAlertSuppressionWindowTestAssociationUpdate(t, r, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "managed-test",
	}, map[string]interface{}{
		"window_id": "2422",
		"test_id":   "managed-test",
	}, apiClient)
	require.True(t, diags.HasError(), "expected source removal and destination rollback to fail")
	errText := diagnosticsErrorText(diags)
	if !strings.Contains(errText, "source window update failed") {
		t.Fatalf("expected the source window error in the Terraform error, got %q", errText)
	}
	if !strings.Contains(errText, `window "2422"`) || !strings.Contains(errText, `test "managed-test"`) {
		t.Fatalf("expected destination window and test IDs in the Terraform error, got %q", errText)
	}
	if !strings.Contains(errText, "roll back") || !strings.Contains(errText, "destination window update failed") {
		t.Fatalf("expected the destination rollback failure in the Terraform error, got %q", errText)
	}
	require.NotNil(t, state)
	require.Equal(t, "2411:managed-test", state.ID)
	require.Equal(t, "2411", state.Attributes["window_id"])
	require.Equal(t, "managed-test", state.Attributes["test_id"])
	require.Equal(t, []string{"keep-a", "managed-test"}, store.mustGet("2411").TestIDs)
	require.Equal(t, []string{"keep-b", "managed-test"}, store.mustGet("2422").TestIDs)
}

func TestAlertSuppressionWindowTestAssociationApplyRestoresStateWhenDestinationAddFails(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.failPutIDs = map[string]bool{"2422": true}
	store.put(newAlertSuppressionWindowState("2411", "Window A", []string{"keep-a", "managed-test"}))
	store.put(newAlertSuppressionWindowState("2422", "Window B", []string{"keep-b"}))
	apiClient := newAlertSuppressionWindowTestClient(store.roundTrip(t), aswTestAID)
	r := resourceAlertSuppressionWindowTestAssociation()

	state, diags := applyAlertSuppressionWindowTestAssociationUpdate(t, r, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "managed-test",
	}, map[string]interface{}{
		"window_id": "2422",
		"test_id":   "managed-test",
	}, apiClient)
	require.True(t, diags.HasError(), "expected destination add failure")
	require.NotNil(t, state)
	require.Equal(t, "2411:managed-test", state.ID)
	require.Equal(t, "2411", state.Attributes["window_id"])
	require.Equal(t, "managed-test", state.Attributes["test_id"])
	require.Equal(t, []string{"keep-a", "managed-test"}, store.mustGet("2411").TestIDs)
	require.Equal(t, []string{"keep-b"}, store.mustGet("2422").TestIDs)
}

func TestAlertSuppressionWindowTestAssociationApplyRestoresStateWhenSameWindowReplacementFails(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.failPutIDs = map[string]bool{"2411": true}
	store.put(newAlertSuppressionWindowState("2411", aswDefaultName, []string{"keep-a", "managed-test"}))
	apiClient := newAlertSuppressionWindowTestClient(store.roundTrip(t), aswTestAID)
	r := resourceAlertSuppressionWindowTestAssociation()

	state, diags := applyAlertSuppressionWindowTestAssociationUpdate(t, r, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "managed-test",
	}, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "replacement-test",
	}, apiClient)
	require.True(t, diags.HasError(), "expected same-window replacement failure")
	require.NotNil(t, state)
	require.Equal(t, "2411:managed-test", state.ID)
	require.Equal(t, "2411", state.Attributes["window_id"])
	require.Equal(t, "managed-test", state.Attributes["test_id"])
	require.Equal(t, []string{"keep-a", "managed-test"}, store.mustGet("2411").TestIDs)
}

func TestAlertSuppressionWindowTestAssociationParallelAddsPreserveExistingAndNewAssociations(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.put(newAlertSuppressionWindowState("2411", aswDefaultName, []string{"existing-test"}))
	transport := store.roundTrip(t)
	wrapped := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodGet {
			time.Sleep(25 * time.Millisecond)
		}
		return transport.RoundTrip(r)
	})
	apiClient := newAlertSuppressionWindowTestClient(wrapped, aswTestAID)

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, testID := range []string{"managed-a", "managed-b"} {
		wg.Add(1)
		go func(testID string) {
			defer wg.Done()
			_, _, err := addTestToAlertSuppressionWindow(apiClient, "2411", testID)
			errs <- err
		}(testID)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	got := store.mustGet("2411").TestIDs
	if !stringSlicesEqualUnordered(got, []string{"existing-test", "managed-a", "managed-b"}) {
		t.Fatalf("expected existing and both new associations to remain, got %v", got)
	}
	store.assertUnchangedSettings(t, "2411")
}

func TestAlertSuppressionWindowTestAssociationParallelAddsShareLockWhenAidIsOmittedAndExplicit(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.ignoreAid = true
	store.put(newAlertSuppressionWindowState("2411", aswDefaultName, []string{"existing-test"}))
	transport := store.roundTrip(t)
	wrapped := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodGet {
			time.Sleep(25 * time.Millisecond)
		}
		return transport.RoundTrip(r)
	})
	defaultClient := newAlertSuppressionWindowTestClient(wrapped, "")
	explicitClient := newAlertSuppressionWindowTestClient(wrapped, aswTestAID)

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _, err := addTestToAlertSuppressionWindow(defaultClient, "2411", "managed-a")
		errs <- err
	}()
	go func() {
		defer wg.Done()
		_, _, err := addTestToAlertSuppressionWindow(explicitClient, "2411", "managed-b")
		errs <- err
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	got := store.mustGet("2411").TestIDs
	if !stringSlicesEqualUnordered(got, []string{"existing-test", "managed-a", "managed-b"}) {
		t.Fatalf("expected existing and both new associations to remain, got %v", got)
	}
	store.assertUnchangedSettings(t, "2411")
}

func TestAlertSuppressionWindowLockKeyUsesAPIEndpointAndWindowID(t *testing.T) {
	defaultClient := newAlertSuppressionWindowTestClient(nil, "")
	explicitClient := newAlertSuppressionWindowTestClient(nil, aswTestAID)
	defaultKey := alertSuppressionWindowLockKey(apiEndpointFromClient(defaultClient), "2411")
	explicitKey := alertSuppressionWindowLockKey(apiEndpointFromClient(explicitClient), "2411")
	if defaultKey != explicitKey {
		t.Fatalf("default and explicit account-group clients must share a lock, got %q and %q", defaultKey, explicitKey)
	}

	otherClient := newAlertSuppressionWindowTestClient(nil, aswTestAID)
	otherClient.GetConfig().ServerURL = "https://other.example.test/v7"
	otherKey := alertSuppressionWindowLockKey(apiEndpointFromClient(otherClient), "2411")
	if otherKey == defaultKey {
		t.Fatal("clients for different API endpoints must not share a lock")
	}
	if alertSuppressionWindowLockKey(apiEndpointFromClient(defaultClient), "2422") == defaultKey {
		t.Fatal("different windows must not share a lock")
	}
}

func TestAlertSuppressionWindowTestAssociationReadKeepsStateOnForbidden(t *testing.T) {
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return jsonResponse(http.StatusForbidden, `{"title":"Forbidden","detail":"account group not found"}`), nil
	})
	data := schema.TestResourceDataRaw(t, resourceAlertSuppressionWindowTestAssociation().Schema, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "managed-test",
	})
	data.SetId("2411:managed-test")

	err := resourceAlertSuppressionWindowTestAssociationRead(data, newAlertSuppressionWindowTestClient(transport, aswTestAID))
	if err == nil {
		t.Fatal("expected a 403 response to return an error")
	}
	if isAlertSuppressionWindowNotFound(err) {
		t.Fatalf("403 must not be treated as a missing window, got %v", err)
	}
	if data.Id() != "2411:managed-test" {
		t.Fatalf("expected state to be retained on 403, got ID %q", data.Id())
	}
}

func TestAlertSuppressionWindowTestAssociationReadKeepsStateOnEmptyWindow(t *testing.T) {
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return jsonResponse(http.StatusOK, "null"), nil
	})
	apiClient := newAlertSuppressionWindowTestClient(transport, aswTestAID)
	r := resourceAlertSuppressionWindowTestAssociation()
	data := schema.TestResourceDataRaw(t, r.Schema, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "managed-test",
	})
	data.SetId("2411:managed-test")

	err := resourceAlertSuppressionWindowTestAssociationRead(data, apiClient)
	if err == nil || !strings.Contains(err.Error(), "empty response") {
		t.Fatalf("expected empty window response to return an error, got %v", err)
	}
	if data.Id() != "2411:managed-test" {
		t.Fatalf("expected state to be retained on an empty window, got ID %q", data.Id())
	}
	require.Equal(t, "2411", data.Get("window_id"))
	require.Equal(t, "managed-test", data.Get("test_id"))

	prior := data.State()
	refreshed, diags := r.RefreshWithoutUpgrade(context.Background(), prior, apiClient)
	require.True(t, diags.HasError(), "expected refresh to fail when the window body is empty")
	require.NotNil(t, refreshed)
	require.Equal(t, "2411:managed-test", refreshed.ID)
	require.Equal(t, "2411", refreshed.Attributes["window_id"])
	require.Equal(t, "managed-test", refreshed.Attributes["test_id"])
}

func TestAlertSuppressionWindowTestAssociationPreservesDuplicateUnrelatedTests(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.put(newAlertSuppressionWindowState("2411", aswDefaultName, []string{"other-test", "other-test"}))
	data := schema.TestResourceDataRaw(t, resourceAlertSuppressionWindowTestAssociation().Schema, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "managed-test",
	})
	require.NoError(t, resourceAlertSuppressionWindowTestAssociationCreate(data, newAlertSuppressionWindowTestClient(store.roundTrip(t), aswTestAID)))
	require.Equal(t, []string{"other-test", "other-test", "managed-test"}, store.mustGet("2411").TestIDs)
	store.assertUnchangedSettings(t, "2411")
}

func TestAlertSuppressionWindowTestAssociationPreservesOutsideChangesOnUpdate(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.put(newAlertSuppressionWindowState("2411", aswDefaultName, []string{"managed-test"}))
	apiClient := newAlertSuppressionWindowTestClient(store.roundTrip(t), aswTestAID)
	r := resourceAlertSuppressionWindowTestAssociation()
	config := map[string]interface{}{
		"window_id": "2411",
		"test_id":   "managed-test",
	}
	data := schema.TestResourceDataRaw(t, r.Schema, config)
	require.NoError(t, r.Create(data, apiClient))

	store.mustGet("2411").TestIDs = []string{"managed-test", "outside-test"}
	store.mustGet("2411").Name = aswDefaultName

	updated := r.Data(data.State())
	require.NoError(t, updated.Set("test_id", "replacement-test"))
	require.NoError(t, r.Update(updated, apiClient))
	require.Equal(t, []string{"outside-test", "replacement-test"}, store.mustGet("2411").TestIDs)
	store.assertUnchangedSettings(t, "2411")
}

func TestAlertSuppressionWindowTestAssociationUnchangedPlanAfterRefresh(t *testing.T) {
	ctx := context.Background()
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.put(newAlertSuppressionWindowState("2411", aswDefaultName, []string{"other-test", "managed-test"}))
	apiClient := newAlertSuppressionWindowTestClient(store.roundTrip(t), aswTestAID)
	r := resourceAlertSuppressionWindowTestAssociation()
	config := map[string]interface{}{
		"window_id": "2411",
		"test_id":   "managed-test",
	}
	data := schema.TestResourceDataRaw(t, r.Schema, config)
	data.SetId("2411:managed-test")
	prior := data.State()

	refreshed, diags := r.RefreshWithoutUpgrade(ctx, prior, apiClient)
	require.False(t, diags.HasError(), "refresh failed: %v", diags)
	require.NotNil(t, refreshed)
	require.Equal(t, "2411:managed-test", refreshed.ID)
	require.Equal(t, "2411", refreshed.Attributes["window_id"])
	require.Equal(t, "managed-test", refreshed.Attributes["test_id"])

	diff, err := r.Diff(ctx, refreshed, terraform.NewResourceConfigRaw(config), apiClient)
	require.NoError(t, err)
	require.True(t, diff.Empty(), "expected an unchanged plan after refresh, got %#v", diff)
}

func TestAlertSuppressionWindowTestAssociationDeleteLastTestSendsEmptyTestIds(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.put(newAlertSuppressionWindowState("2411", aswDefaultName, []string{"managed-test"}))
	var putBody map[string]json.RawMessage
	transport := store.roundTrip(t)
	wrapped := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPut {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				return nil, err
			}
			r.Body = io.NopCloser(strings.NewReader(string(body)))
			if err := json.Unmarshal(body, &putBody); err != nil {
				return nil, err
			}
		}
		return transport.RoundTrip(r)
	})

	data := schema.TestResourceDataRaw(t, resourceAlertSuppressionWindowTestAssociation().Schema, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "managed-test",
	})
	data.SetId("2411:managed-test")
	require.NoError(t, resourceAlertSuppressionWindowTestAssociationDelete(data, newAlertSuppressionWindowTestClient(wrapped, aswTestAID)))

	raw, ok := putBody["testIds"]
	if !ok {
		t.Fatal("expected delete of the last test to send testIds")
	}
	var testIDs []string
	if err := json.Unmarshal(raw, &testIDs); err != nil {
		t.Fatalf("decode testIds: %v", err)
	}
	if len(testIDs) != 0 {
		t.Fatalf("expected empty testIds, got %#v", testIDs)
	}
	store.assertUnchangedSettings(t, "2411")
}

func TestAlertSuppressionWindowTestAssociationDeleteFailsClosedWhenTestsAreNotExpanded(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.omitTestsOnGet = true
	store.put(newAlertSuppressionWindowState("2411", aswDefaultName, []string{"managed-test", "other-test"}))
	data := schema.TestResourceDataRaw(t, resourceAlertSuppressionWindowTestAssociation().Schema, map[string]interface{}{
		"window_id": "2411",
		"test_id":   "managed-test",
	})
	data.SetId("2411:managed-test")
	err := resourceAlertSuppressionWindowTestAssociationDelete(data, newAlertSuppressionWindowTestClient(store.roundTrip(t), aswTestAID))
	if err == nil || !strings.Contains(err.Error(), "did not include expanded tests") {
		t.Fatalf("expected fail-closed error, got %v", err)
	}
	require.Equal(t, []string{"managed-test", "other-test"}, store.mustGet("2411").TestIDs)
}

func TestAlertSuppressionWindowTestAssociationImport(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.put(newAlertSuppressionWindowState("2411", aswDefaultName, []string{"managed-test"}))
	apiClient := newAlertSuppressionWindowTestClient(store.roundTrip(t), aswTestAID)
	d := schema.TestResourceDataRaw(t, resourceAlertSuppressionWindowTestAssociation().Schema, map[string]interface{}{})
	d.SetId("2411:managed-test")

	got, err := resourceAlertSuppressionWindowTestAssociationImport(context.Background(), d, apiClient)
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, "2411", got[0].Get("window_id"))
	require.Equal(t, "managed-test", got[0].Get("test_id"))
	require.Equal(t, "2411:managed-test", got[0].Id())
}

func TestAlertSuppressionWindowTestAssociationImportMissingAssociation(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	store.put(newAlertSuppressionWindowState("2411", aswDefaultName, []string{"other-test"}))
	apiClient := newAlertSuppressionWindowTestClient(store.roundTrip(t), aswTestAID)
	d := schema.TestResourceDataRaw(t, resourceAlertSuppressionWindowTestAssociation().Schema, map[string]interface{}{})
	d.SetId("2411:managed-test")

	_, err := resourceAlertSuppressionWindowTestAssociationImport(context.Background(), d, apiClient)
	if err == nil || !strings.Contains(err.Error(), "the test is not associated with the window") {
		t.Fatalf("expected import error for missing association, got %v", err)
	}
}

func TestAlertSuppressionWindowTestAssociationImportMissingWindow(t *testing.T) {
	store := newAlertSuppressionWindowStore(aswTestAID)
	apiClient := newAlertSuppressionWindowTestClient(store.roundTrip(t), aswTestAID)
	d := schema.TestResourceDataRaw(t, resourceAlertSuppressionWindowTestAssociation().Schema, map[string]interface{}{})
	d.SetId("missing:managed-test")

	_, err := resourceAlertSuppressionWindowTestAssociationImport(context.Background(), d, apiClient)
	if err == nil || !strings.Contains(err.Error(), `ID "missing"`) || !strings.Contains(err.Error(), "unable to locate") {
		t.Fatalf("expected import error for missing window, got %v", err)
	}
}

func TestAccThousandEyesAlertSuppressionWindowTestAssociation(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}

	testAccPreCheck(t)

	windowName := fmt.Sprintf("TF-ASW-Assoc-%d", time.Now().UnixNano())
	windowID, err := createAcceptanceAlertSuppressionWindow(testClient, windowName, nil)
	if err != nil {
		t.Fatalf("failed creating acceptance alert suppression window: %v", err)
	}
	defer deleteAcceptanceAlertSuppressionWindow(testClient, windowID)

	original, err := getAlertSuppressionWindow(testClient, windowID)
	if err != nil {
		t.Fatalf("failed reading acceptance alert suppression window: %v", err)
	}

	resourceName := "thousandeyes_alert_suppression_window_test_association.test"
	var managedTestID string
	var replacementTestID string
	var outsideTestID string

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: providerFactories,
		CheckDestroy: func(s *terraform.State) error {
			return checkAlertSuppressionWindowHasNoTests(windowID, managedTestID, replacementTestID)
		},
		Steps: []resource.TestStep{
			{
				Config: testAccAlertSuppressionWindowAssociationConfig(windowName, "managed", false, false),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckResourceExistsAndStoreID("thousandeyes_http_server.managed", &managedTestID),
					resource.TestCheckResourceAttr(resourceName, "window_id", windowID),
					resource.TestCheckResourceAttrPair(resourceName, "test_id", "thousandeyes_http_server.managed", "id"),
					resource.TestCheckResourceAttrPair("data.thousandeyes_alert_suppression_window.by_name", "id", resourceName, "window_id"),
					func(s *terraform.State) error {
						return checkAlertSuppressionWindowTests(windowID, []string{managedTestID}, original)
					},
				),
			},
			{
				Config: testAccAlertSuppressionWindowAssociationConfig(windowName, "managed", true, false),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckResourceExistsAndStoreID("thousandeyes_http_server.outside", &outsideTestID),
					resource.TestCheckResourceAttrPair(resourceName, "test_id", "thousandeyes_http_server.managed", "id"),
					func(s *terraform.State) error {
						return checkAlertSuppressionWindowTests(windowID, []string{managedTestID}, original)
					},
				),
			},
			{
				PreConfig: func() {
					if _, _, err := addTestToAlertSuppressionWindow(testClient, windowID, outsideTestID); err != nil {
						t.Fatalf("failed adding outside test association: %v", err)
					}
				},
				Config: testAccAlertSuppressionWindowAssociationConfig(windowName, "managed", true, false),
				Check: resource.ComposeTestCheckFunc(
					resource.TestCheckResourceAttrPair(resourceName, "test_id", "thousandeyes_http_server.managed", "id"),
					func(s *terraform.State) error {
						return checkAlertSuppressionWindowTests(windowID, []string{managedTestID, outsideTestID}, original)
					},
				),
			},
			{
				Config:             testAccAlertSuppressionWindowAssociationConfig(windowName, "managed", true, false),
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				Config: testAccAlertSuppressionWindowAssociationConfig(windowName, "replacement", true, true),
				Check: resource.ComposeTestCheckFunc(
					testAccCheckResourceExistsAndStoreID("thousandeyes_http_server.replacement", &replacementTestID),
					resource.TestCheckResourceAttrPair(resourceName, "test_id", "thousandeyes_http_server.replacement", "id"),
					func(s *terraform.State) error {
						return checkAlertSuppressionWindowTests(windowID, []string{outsideTestID, replacementTestID}, original)
					},
				),
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccThousandEyesAlertSuppressionWindowTestAssociation_DestroyLastTest(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}

	testAccPreCheck(t)

	windowName := fmt.Sprintf("TF-ASW-LastTest-%d", time.Now().UnixNano())
	windowID, err := createAcceptanceAlertSuppressionWindow(testClient, windowName, nil)
	if err != nil {
		t.Fatalf("failed creating acceptance alert suppression window: %v", err)
	}
	defer deleteAcceptanceAlertSuppressionWindow(testClient, windowID)

	original, err := getAlertSuppressionWindow(testClient, windowID)
	if err != nil {
		t.Fatalf("failed reading acceptance alert suppression window: %v", err)
	}

	resourceName := "thousandeyes_alert_suppression_window_test_association.test"
	var managedTestID string

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: providerFactories,
		CheckDestroy: func(s *terraform.State) error {
			if err := checkAlertSuppressionWindowHasNoTests(windowID, managedTestID); err != nil {
				return err
			}
			return checkAlertSuppressionWindowTests(windowID, []string{}, original)
		},
		Steps: []resource.TestStep{{
			Config: testAccAlertSuppressionWindowAssociationConfig(windowName, "managed", false, false),
			Check: resource.ComposeTestCheckFunc(
				testAccCheckResourceExistsAndStoreID("thousandeyes_http_server.managed", &managedTestID),
				resource.TestCheckResourceAttr(resourceName, "window_id", windowID),
				func(s *terraform.State) error {
					return checkAlertSuppressionWindowTests(windowID, []string{managedTestID}, original)
				},
			),
		}},
	})
}

func testAccAlertSuppressionWindowAssociationConfig(windowName, associated string, includeOutside, includeReplacement bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, `
data "thousandeyes_agent" "arg_frankfurt" {
  agent_name = "Frankfurt, Germany"
}

data "thousandeyes_alert_suppression_window" "by_name" {
  name = %q
}

resource "thousandeyes_http_server" "managed" {
  test_name      = "%s-managed"
  interval       = 120
  alerts_enabled = false
  url            = "https://www.thousandeyes.com"
  agents         = [data.thousandeyes_agent.arg_frankfurt.agent_id]
}
`, windowName, windowName)
	if includeOutside {
		fmt.Fprintf(&b, `
resource "thousandeyes_http_server" "outside" {
  test_name      = "%s-outside"
  interval       = 120
  alerts_enabled = false
  url            = "https://www.thousandeyes.com"
  agents         = [data.thousandeyes_agent.arg_frankfurt.agent_id]
}
`, windowName)
	}
	if includeReplacement {
		fmt.Fprintf(&b, `
resource "thousandeyes_http_server" "replacement" {
  test_name      = "%s-replacement"
  interval       = 120
  alerts_enabled = false
  url            = "https://www.thousandeyes.com"
  agents         = [data.thousandeyes_agent.arg_frankfurt.agent_id]
}
`, windowName)
	}
	fmt.Fprintf(&b, `
resource "thousandeyes_alert_suppression_window_test_association" "test" {
  window_id = data.thousandeyes_alert_suppression_window.by_name.id
  test_id   = thousandeyes_http_server.%s.id
}
`, associated)
	return b.String()
}

func checkAlertSuppressionWindowTests(windowID string, expectedTestIDs []string, original *alerts.AlertSuppressionWindowDetail) error {
	window, err := getAlertSuppressionWindow(testClient, windowID)
	if err != nil {
		return err
	}
	var got []string
	if window.HasTests() {
		got, err = alertSuppressionWindowTestIDs(window)
		if err != nil {
			return err
		}
	} else if len(expectedTestIDs) != 0 {
		return fmt.Errorf("alert suppression window %q did not include expanded tests", windowID)
	}
	if !stringSlicesEqualUnordered(got, expectedTestIDs) {
		return fmt.Errorf("window %s tests = %v, want %v", windowID, got, expectedTestIDs)
	}
	if original != nil {
		if window.GetName() != original.GetName() {
			return fmt.Errorf("window name changed: got %q want %q", window.GetName(), original.GetName())
		}
		if window.GetDuration() != original.GetDuration() {
			return fmt.Errorf("window duration changed: got %d want %d", window.GetDuration(), original.GetDuration())
		}
		if window.HasStartDate() && original.HasStartDate() && !window.GetStartDate().Equal(original.GetStartDate()) {
			return fmt.Errorf("window start date changed: got %v want %v", window.GetStartDate(), original.GetStartDate())
		}
		if window.GetIsEnabled() != original.GetIsEnabled() {
			return fmt.Errorf("window isEnabled changed: got %v want %v", window.GetIsEnabled(), original.GetIsEnabled())
		}
		if original.HasRepeat() {
			if !window.HasRepeat() {
				return fmt.Errorf("window repeat was dropped")
			}
			wantRepeat := original.GetRepeat()
			gotRepeat := window.GetRepeat()
			if gotRepeat.GetType() != wantRepeat.GetType() {
				return fmt.Errorf("window repeat type changed: got %q want %q", gotRepeat.GetType(), wantRepeat.GetType())
			}
			if gotRepeat.GetIntervalType() != wantRepeat.GetIntervalType() {
				return fmt.Errorf("window repeat intervalType changed: got %q want %q", gotRepeat.GetIntervalType(), wantRepeat.GetIntervalType())
			}
			if gotRepeat.GetIntervalLength() != wantRepeat.GetIntervalLength() {
				return fmt.Errorf("window repeat intervalLength changed: got %d want %d", gotRepeat.GetIntervalLength(), wantRepeat.GetIntervalLength())
			}
		}
		if original.HasEndRepeat() {
			if !window.HasEndRepeat() {
				return fmt.Errorf("window endRepeat was dropped")
			}
			wantEndRepeat := original.GetEndRepeat()
			gotEndRepeat := window.GetEndRepeat()
			if gotEndRepeat.GetType() != wantEndRepeat.GetType() {
				return fmt.Errorf("window endRepeat type changed: got %q want %q", gotEndRepeat.GetType(), wantEndRepeat.GetType())
			}
			if wantEndRepeat.HasCount() && gotEndRepeat.GetCount() != wantEndRepeat.GetCount() {
				return fmt.Errorf("window endRepeat count changed: got %d want %d", gotEndRepeat.GetCount(), wantEndRepeat.GetCount())
			}
		}
	}
	return nil
}

func checkAlertSuppressionWindowHasNoTests(windowID string, testIDs ...string) error {
	window, err := getAlertSuppressionWindow(testClient, windowID)
	if err != nil {
		if isAlertSuppressionWindowNotFound(err) {
			return nil
		}
		return err
	}
	if !window.HasTests() {
		return nil
	}
	remaining := map[string]struct{}{}
	ids, err := alertSuppressionWindowTestIDs(window)
	if err != nil {
		return err
	}
	for _, id := range ids {
		remaining[id] = struct{}{}
	}
	for _, id := range testIDs {
		if id == "" {
			continue
		}
		if _, ok := remaining[id]; ok {
			return fmt.Errorf("expected test %s to be unassigned from window %s", id, windowID)
		}
	}
	return nil
}

func diagnosticsErrorText(diags diag.Diagnostics) string {
	parts := make([]string, 0, len(diags)*2)
	for _, d := range diags {
		if d.Summary != "" {
			parts = append(parts, d.Summary)
		}
		if d.Detail != "" {
			parts = append(parts, d.Detail)
		}
	}
	return strings.Join(parts, "\n")
}

func applyAlertSuppressionWindowTestAssociationUpdate(t *testing.T, r *schema.Resource, priorConfig, nextConfig map[string]interface{}, meta interface{}) (*terraform.InstanceState, diag.Diagnostics) {
	t.Helper()
	ctx := context.Background()
	prior := schema.TestResourceDataRaw(t, r.Schema, priorConfig)
	prior.SetId(alertSuppressionWindowTestAssociationID(priorConfig["window_id"].(string), priorConfig["test_id"].(string)))
	diff, err := r.Diff(ctx, prior.State(), terraform.NewResourceConfigRaw(nextConfig), meta)
	require.NoError(t, err)
	require.NotNil(t, diff)
	require.False(t, diff.Empty(), "expected an update plan")
	return r.Apply(ctx, prior.State(), diff, meta)
}

func stringSlicesEqualUnordered(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	counts := map[string]int{}
	for _, value := range a {
		counts[value]++
	}
	for _, value := range b {
		counts[value]--
		if counts[value] < 0 {
			return false
		}
	}
	return true
}

type alertSuppressionWindowState struct {
	ID        string
	Name      string
	IsEnabled bool
	StartDate string
	Duration  int
	Repeat    json.RawMessage
	EndRepeat json.RawMessage
	TestIDs   []string
}

type alertSuppressionWindowStore struct {
	mu             sync.Mutex
	aid            string
	items          map[string]*alertSuppressionWindowState
	lastPuts       map[string]alertSuppressionWindowPutPayload
	omitTestsOnGet bool
	failPutIDs     map[string]bool
	failPutAfter   map[string]int
	failPutBody    map[string]string
	putAttempts    map[string]int
	ignoreAid      bool
}

func resetAlertSuppressionWindowAssociationClaimsForTest() {
	alertSuppressionWindowAssociationRefs.mu.Lock()
	defer alertSuppressionWindowAssociationRefs.mu.Unlock()
	alertSuppressionWindowAssociationRefs.n = map[string]int{}
}

func newAlertSuppressionWindowStore(aid string) *alertSuppressionWindowStore {
	resetAlertSuppressionWindowAssociationClaimsForTest()
	return &alertSuppressionWindowStore{
		aid:         aid,
		items:       map[string]*alertSuppressionWindowState{},
		lastPuts:    map[string]alertSuppressionWindowPutPayload{},
		putAttempts: map[string]int{},
	}
}

func newAlertSuppressionWindowState(id, name string, testIDs []string) *alertSuppressionWindowState {
	return &alertSuppressionWindowState{
		ID:        id,
		Name:      name,
		IsEnabled: true,
		StartDate: aswDefaultStartDate,
		Duration:  aswDefaultDuration,
		Repeat:    json.RawMessage(aswDefaultRepeatJSON),
		EndRepeat: json.RawMessage(aswDefaultEndRepeatJSON),
		TestIDs:   append([]string{}, testIDs...),
	}
}

func (s *alertSuppressionWindowStore) put(window *alertSuppressionWindowState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items[window.ID] = window
}

func (s *alertSuppressionWindowStore) mustGet(id string) *alertSuppressionWindowState {
	s.mu.Lock()
	defer s.mu.Unlock()
	window, ok := s.items[id]
	if !ok {
		panic("missing window " + id)
	}
	return window
}

func (s *alertSuppressionWindowStore) assertUnchangedSettings(t *testing.T, id string) {
	t.Helper()
	window := s.mustGet(id)
	if window.Name == "" {
		t.Fatalf("window %s name was cleared", id)
	}
	if window.StartDate != aswDefaultStartDate {
		t.Fatalf("window %s startDate changed: got %q", id, window.StartDate)
	}
	if window.Duration != aswDefaultDuration {
		t.Fatalf("window %s duration changed: got %d", id, window.Duration)
	}
	if window.IsEnabled != true {
		t.Fatalf("window %s isEnabled changed: got %v", id, window.IsEnabled)
	}
	s.mu.Lock()
	lastPut, ok := s.lastPuts[id]
	s.mu.Unlock()
	if !ok {
		t.Fatalf("window %s was not updated", id)
	}
	if lastPut.Name == nil || *lastPut.Name != window.Name {
		t.Fatalf("PUT did not preserve name, got %#v", lastPut.Name)
	}
	if lastPut.IsEnabled == nil || *lastPut.IsEnabled != window.IsEnabled {
		t.Fatalf("PUT did not preserve isEnabled, got %#v", lastPut.IsEnabled)
	}
	if lastPut.StartDate == nil || *lastPut.StartDate != window.StartDate {
		t.Fatalf("PUT did not preserve startDate, got %#v", lastPut.StartDate)
	}
	if lastPut.Duration == nil || *lastPut.Duration != window.Duration {
		t.Fatalf("PUT did not preserve duration, got %#v", lastPut.Duration)
	}
	if len(lastPut.Repeat) == 0 {
		t.Fatal("PUT omitted repeat")
	}
	if len(lastPut.EndRepeat) == 0 {
		t.Fatal("PUT omitted endRepeat")
	}
}

func (s *alertSuppressionWindowStore) roundTrip(t *testing.T) roundTripFunc {
	t.Helper()
	return func(r *http.Request) (*http.Response, error) {
		if !s.ignoreAid {
			if got := r.URL.Query().Get("aid"); got != s.aid {
				t.Errorf("expected account-group scoping aid=%q, got %q", s.aid, got)
			}
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == alertSuppressionWindowListPath:
			return jsonResponse(http.StatusOK, s.listJSON()), nil
		case strings.HasPrefix(r.URL.Path, aswWindowPathPrefix):
			id := strings.TrimPrefix(r.URL.Path, aswWindowPathPrefix)
			s.mu.Lock()
			window, ok := s.items[id]
			s.mu.Unlock()
			if !ok {
				return jsonResponse(http.StatusNotFound, `{"error":"not found"}`), nil
			}
			switch r.Method {
			case http.MethodGet:
				expandTests := r.URL.Query().Get("expand") == "test" && !s.omitTestsOnGet
				return jsonResponse(http.StatusOK, window.detailJSON(expandTests)), nil
			case http.MethodPut:
				s.mu.Lock()
				s.putAttempts[id]++
				attempt := s.putAttempts[id]
				failPut := s.failPutIDs[id]
				if !failPut && s.failPutAfter[id] > 0 && attempt > s.failPutAfter[id] {
					failPut = true
				}
				failBody := s.failPutBody[id]
				s.mu.Unlock()
				if failPut {
					if failBody == "" {
						failBody = `{"error":"temporary failure"}`
					}
					return jsonResponse(http.StatusBadRequest, failBody), nil
				}
				body, err := io.ReadAll(r.Body)
				if err != nil {
					return nil, err
				}
				var payload alertSuppressionWindowPutPayload
				if err := json.Unmarshal(body, &payload); err != nil {
					return nil, err
				}
				s.mu.Lock()
				s.lastPuts[id] = payload
				window.applyPut(payload)
				s.mu.Unlock()
				return jsonResponse(http.StatusOK, window.detailJSON(true)), nil
			default:
				return jsonResponse(http.StatusMethodNotAllowed, `{}`), nil
			}
		default:
			return jsonResponse(http.StatusNotFound, `{"error":"not found"}`), nil
		}
	}
}

type alertSuppressionWindowPutPayload struct {
	Name      *string         `json:"name"`
	IsEnabled *bool           `json:"isEnabled"`
	StartDate *string         `json:"startDate"`
	Duration  *int            `json:"duration"`
	Repeat    json.RawMessage `json:"repeat"`
	EndRepeat json.RawMessage `json:"endRepeat"`
	TestIDs   *[]string       `json:"testIds"`
}

func (w *alertSuppressionWindowState) applyPut(payload alertSuppressionWindowPutPayload) {
	if payload.Name != nil {
		w.Name = *payload.Name
	}
	if payload.IsEnabled != nil {
		w.IsEnabled = *payload.IsEnabled
	}
	if payload.StartDate != nil {
		w.StartDate = *payload.StartDate
	}
	if payload.Duration != nil {
		w.Duration = *payload.Duration
	}
	if len(payload.Repeat) > 0 {
		w.Repeat = payload.Repeat
	}
	if len(payload.EndRepeat) > 0 {
		w.EndRepeat = payload.EndRepeat
	}
	if payload.TestIDs != nil {
		w.TestIDs = append([]string{}, *payload.TestIDs...)
	}
}

func (s *alertSuppressionWindowStore) listJSON() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	items := make([]string, 0, len(s.items))
	for _, window := range s.items {
		items = append(items, fmt.Sprintf(`{"alertSuppressionWindowId":%q,"name":%q,"isEnabled":%t,"startDate":%q,"duration":%d}`, window.ID, window.Name, window.IsEnabled, window.StartDate, window.Duration))
	}
	return `{"alertSuppressionWindows":[` + strings.Join(items, ",") + `]}`
}

func (w *alertSuppressionWindowState) detailJSON(includeTests bool) string {
	fields := fmt.Sprintf(`
		"alertSuppressionWindowId": %q,
		"name": %q,
		"isEnabled": %t,
		"startDate": %q,
		"duration": %d,
		"repeat": %s,
		"endRepeat": %s`, w.ID, w.Name, w.IsEnabled, w.StartDate, w.Duration, w.Repeat, w.EndRepeat)
	if includeTests {
		parts := make([]string, 0, len(w.TestIDs))
		for _, id := range w.TestIDs {
			parts = append(parts, fmt.Sprintf(`{"testId":%q,"testName":"test-%s"}`, id, id))
		}
		fields += fmt.Sprintf(`,
		"tests": [%s]`, strings.Join(parts, ","))
	}
	return `{` + fields + `
	}`
}
