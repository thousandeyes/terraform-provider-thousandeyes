package thousandeyes

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/require"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/alerts"
)

const (
	aswWindowPathPrefix      = "/v7/alert-suppression-windows/"
	assignmentWindowID       = "2411"
	assignmentAccountGroupID = "account-group-456"
	assignmentWindowFields   = `"alertSuppressionWindowId":"2411","name":"Monthly maintenance","isEnabled":false,"startDate":"2027-01-01T05:00:00Z","duration":3600,"repeat":{"type":"day","intervalType":"day","intervalLength":1},"endRepeat":{"type":"count","count":1}`
)

func TestAlertSuppressionWindowAssignmentLifecycle(t *testing.T) {
	r := Provider().ResourcesMap["thousandeyes_alert_suppression_window_assignment"]
	require.NotNil(t, r)
	window := &assignmentTestWindow{tests: []string{"outside", "api"}}
	client := newAlertSuppressionWindowTestClient(window.transport(t), assignmentAccountGroupID)
	ctx := context.Background()

	// "api" was already associated; adding it to the configuration adopts
	// that association without duplicating it or taking over "outside".
	config := assignmentConfig("api", "website")
	state := applyAssignment(t, r, config, nil, client)
	require.Equal(t, assignmentWindowID, state.ID)
	require.ElementsMatch(t, []string{"outside", "api", "website"}, window.tests)
	require.Len(t, window.writes, 1)

	state, diags := r.RefreshWithoutUpgrade(ctx, state, client)
	require.False(t, diags.HasError(), "%v", diags)
	reordered, err := r.Diff(ctx, state, assignmentConfig("website", "api", "api"), client)
	require.NoError(t, err)
	require.True(t, reordered.Empty(), "ordering and duplicate IDs must not cause a diff")
	require.Len(t, window.writes, 1)

	moveConfig := terraform.NewResourceConfigRaw(map[string]interface{}{
		"window_id": "2422",
		"test_ids":  []interface{}{"api", "website"},
	})
	move, err := r.Diff(ctx, state, moveConfig, client)
	require.NoError(t, err)
	require.True(t, move.RequiresNew(), "an assignment to a different window must be a replacement")

	window.tests = []string{"outside", "added-outside"} // Both managed tests were detached.
	state, diags = r.RefreshWithoutUpgrade(ctx, state, client)
	require.False(t, diags.HasError(), "%v", diags)
	require.Equal(t, assignmentWindowID, state.ID, "drift must not remove the assignment from state")
	require.Equal(t, "0", state.Attributes["test_ids.#"])
	require.Equal(t, "2", state.Attributes["managed_test_ids.#"])

	state = applyAssignment(t, r, config, state, client)
	require.ElementsMatch(t, []string{"outside", "added-outside", "api", "website"}, window.tests)
	state = applyAssignment(t, r, assignmentConfig("website", "replacement"), state, client)
	require.ElementsMatch(t, []string{"outside", "added-outside", "website", "replacement"}, window.tests)
	require.Len(t, window.writes, 3, "update should add and remove tests in one PUT")

	state, diags = r.Apply(ctx, state, &terraform.InstanceDiff{Destroy: true}, client)
	require.False(t, diags.HasError(), "%v", diags)
	require.Nil(t, state)
	require.ElementsMatch(t, []string{"outside", "added-outside"}, window.tests)
	require.Len(t, window.writes, 4)
	for _, write := range window.writes {
		require.JSONEq(t, `{"name":"Monthly maintenance","isEnabled":false,"startDate":"2027-01-01T05:00:00Z","duration":3600,"repeat":{"type":"day","intervalType":"day","intervalLength":1},"endRepeat":{"type":"count","count":1}}`, write.settings)
	}
}

func TestAlertSuppressionWindowAssignmentDeletionAfterRefreshOnly(t *testing.T) {
	r := resourceAlertSuppressionWindowAssignment()
	window := &assignmentTestWindow{}
	client := newAlertSuppressionWindowTestClient(window.transport(t), assignmentAccountGroupID)
	ctx := context.Background()
	state := applyAssignment(t, r, assignmentConfig("api", "website"), nil, client)

	window.tests = nil
	state, diags := r.RefreshWithoutUpgrade(ctx, state, client)
	require.False(t, diags.HasError(), "%v", diags)
	require.Equal(t, "0", state.Attributes["test_ids.#"])
	// The tests reappeared after the saved refresh. The assignment still
	// owns them and Delete must send an explicit empty testIds array.
	window.tests = []string{"api", "website"}
	state, diags = r.Apply(ctx, state, &terraform.InstanceDiff{Destroy: true}, client)
	require.False(t, diags.HasError(), "%v", diags)
	require.Nil(t, state)
	require.Len(t, window.writes, 2)
	require.JSONEq(t, `[]`, window.writes[1].tests)
}

func TestAlertSuppressionWindowAssignmentEmptySet(t *testing.T) {
	r := resourceAlertSuppressionWindowAssignment()
	window := &assignmentTestWindow{tests: []string{"outside"}}
	client := newAlertSuppressionWindowTestClient(window.transport(t), assignmentAccountGroupID)
	state := applyAssignment(t, r, assignmentConfig("api", "website"), nil, client)
	state = applyAssignment(t, r, assignmentConfig(), state, client)
	require.Equal(t, "0", state.Attributes["managed_test_ids.#"])
	require.Equal(t, []string{"outside"}, window.tests)
}

func TestAlertSuppressionWindowAssignmentRejectsIncompleteTests(t *testing.T) {
	for _, tc := range []struct {
		name, fields, want string
	}{
		{"omitted tests", "", "did not include expanded tests"},
		{"missing test ID", `,"tests":[{"testName":"outside"}]`, "missing testId"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := newAlertSuppressionWindowTestClient(roundTripFunc(func(r *http.Request) (*http.Response, error) {
				require.Equal(t, http.MethodGet, r.Method)
				return jsonResponse(http.StatusOK, `{`+assignmentWindowFields+tc.fields+`}`), nil
			}), assignmentAccountGroupID)
			err := reconcileAlertSuppressionWindowAssignments(client, assignmentWindowID, nil, []string{"api", "website"})
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestAlertSuppressionWindowAssignmentReconcilesAmbiguousWrites(t *testing.T) {
	for _, tc := range []struct {
		name, response string
		ignored        []string
	}{
		{name: "committed but unreadable", response: `invalid-json`},
		{name: "committed but empty", response: `null`},
		{name: "removed ID retained", response: `invalid-json`, ignored: []string{"outside", "api", "website", "new-api"}},
		{name: "added ID missing", response: `invalid-json`, ignored: []string{"outside", "website"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := resourceAlertSuppressionWindowAssignment()
			window := &assignmentTestWindow{tests: []string{"outside"}}
			client := newAlertSuppressionWindowTestClient(window.transport(t), assignmentAccountGroupID)
			state := applyAssignment(t, r, assignmentConfig("api", "website"), nil, client)

			ctx := context.Background()
			plan, err := r.Diff(ctx, state, assignmentConfig("website", "new-api"), client)
			require.NoError(t, err)
			window.putResponse = tc.response
			window.overrideTests = tc.ignored
			after, diags := r.Apply(ctx, state, plan, client)
			require.Len(t, window.writes, 2, "verification should not issue a second PUT")
			if tc.ignored != nil {
				require.True(t, diags.HasError())
				require.Equal(t, state.Attributes, after.Attributes, "a failed apply must preserve prior ownership")
				return
			}
			require.False(t, diags.HasError(), "%v", diags)
			require.ElementsMatch(t, []string{"outside", "website", "new-api"}, window.tests)

			after, diags = r.Apply(ctx, after, &terraform.InstanceDiff{Destroy: true}, client)
			require.False(t, diags.HasError(), "%v", diags)
			require.Nil(t, after)
			require.Equal(t, []string{"outside"}, window.tests)
		})
	}
}

func TestAlertSuppressionWindowAssignmentMissingWindow(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusForbidden} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			r := resourceAlertSuppressionWindowAssignment()
			window := &assignmentTestWindow{}
			client := newAlertSuppressionWindowTestClient(window.transport(t), assignmentAccountGroupID)
			state := applyAssignment(t, r, assignmentConfig("api"), nil, client)
			window.getStatus = status
			refreshed, diags := r.RefreshWithoutUpgrade(context.Background(), state, client)
			if status == http.StatusNotFound {
				require.False(t, diags.HasError(), "%v", diags)
				require.Nil(t, refreshed)
			} else {
				require.True(t, diags.HasError())
			}
			deleted, diags := r.Apply(context.Background(), state, &terraform.InstanceDiff{Destroy: true}, client)
			if status == http.StatusNotFound {
				require.False(t, diags.HasError(), "%v", diags)
				require.Nil(t, deleted)
			} else {
				require.True(t, diags.HasError())
				require.Equal(t, state.ID, deleted.ID)
			}
			require.Len(t, window.writes, 1)
		})
	}
}

func TestAlertSuppressionWindowAssignmentConcurrentWrites(t *testing.T) {
	window := &assignmentTestWindow{tests: []string{"outside"}}
	client := newAlertSuppressionWindowTestClient(window.transport(t), assignmentAccountGroupID)
	var workers sync.WaitGroup
	want := []string{"outside"}
	for i := range 12 {
		id := fmt.Sprintf("test-%d", i)
		want = append(want, id)
		workers.Go(func() {
			if err := reconcileAlertSuppressionWindowAssignments(client, assignmentWindowID, nil, []string{id}); err != nil {
				t.Error(err)
			}
		})
	}
	workers.Wait()
	require.ElementsMatch(t, want, window.tests)
}

func assignmentConfig(testIDs ...string) *terraform.ResourceConfig {
	values := make([]interface{}, len(testIDs))
	for i, id := range testIDs {
		values[i] = id
	}
	return terraform.NewResourceConfigRaw(map[string]interface{}{
		"window_id": assignmentWindowID,
		"test_ids":  values,
	})
}

func applyAssignment(t *testing.T, r *schema.Resource, config *terraform.ResourceConfig, state *terraform.InstanceState, client interface{}) *terraform.InstanceState {
	t.Helper()
	ctx := context.Background()
	diff, err := r.Diff(ctx, state, config, client)
	require.NoError(t, err)
	require.False(t, diff.Empty(), "expected an assignment change")
	after, diags := r.Apply(ctx, state, diff, client)
	require.False(t, diags.HasError(), "%v", diags)
	require.NotNil(t, after)
	return after
}

type assignmentTestWindow struct {
	mu            sync.Mutex
	tests         []string
	getStatus     int
	putResponse   string
	overrideTests []string
	writes        []struct{ settings, tests string }
}

func (w *assignmentTestWindow) transport(t *testing.T) roundTripFunc {
	t.Helper()
	return func(req *http.Request) (*http.Response, error) {
		w.mu.Lock()
		defer w.mu.Unlock()
		if req.URL.Path != aswWindowPathPrefix+assignmentWindowID || req.URL.Query().Get("aid") != assignmentAccountGroupID || req.URL.Query().Get("expand") != "test" {
			return nil, fmt.Errorf("unexpected unscoped window request: %s %s", req.Method, req.URL)
		}
		switch req.Method {
		case http.MethodGet:
			if w.getStatus != 0 {
				return jsonResponse(w.getStatus, `{"error":"unavailable"}`), nil
			}
		case http.MethodPut:
			var body map[string]json.RawMessage
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				return nil, err
			}
			tests := body["testIds"]
			delete(body, "testIds")
			settings, err := json.Marshal(body)
			if err != nil {
				return nil, err
			}
			w.writes = append(w.writes, struct{ settings, tests string }{string(settings), string(tests)})
			if err := json.Unmarshal(tests, &w.tests); err != nil {
				return nil, err
			}
			if w.overrideTests != nil {
				w.tests = w.overrideTests
			}
			if w.putResponse != "" {
				return jsonResponse(http.StatusOK, w.putResponse), nil
			}
		default:
			return nil, fmt.Errorf("assignment must not send %s requests", req.Method)
		}
		tests := make([]string, 0, len(w.tests))
		for _, id := range w.tests {
			tests = append(tests, fmt.Sprintf(`{"testId":%q}`, id))
		}
		return jsonResponse(http.StatusOK, `{`+assignmentWindowFields+`,"tests":[`+strings.Join(tests, ",")+`]}`), nil
	}
}

func TestAccThousandEyesAlertSuppressionWindowAssignment(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}
	testAccPreCheck(t)
	windowName := fmt.Sprintf("TF-ASW-Assignment-%d", time.Now().UnixNano())
	windowID, err := createAcceptanceAlertSuppressionWindow(testClient, windowName, nil)
	require.NoError(t, err)
	defer deleteAcceptanceAlertSuppressionWindow(testClient, windowID)

	original, err := getAlertSuppressionWindow(testClient, windowID)
	require.NoError(t, err)
	full := testAccAlertSuppressionWindowAssignmentConfig(windowName, "api", "website")
	const assignment = "thousandeyes_alert_suppression_window_assignment.maintenance"
	var apiID, websiteID, outsideID string

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: providerFactories,
		Steps: []resource.TestStep{
			{
				Config: full,
				Check: resource.ComposeTestCheckFunc(
					testAccCheckResourceExistsAndStoreID("thousandeyes_http_server.api", &apiID),
					testAccCheckResourceExistsAndStoreID("thousandeyes_http_server.website", &websiteID),
					testAccCheckResourceExistsAndStoreID("thousandeyes_http_server.outside", &outsideID),
					resource.TestCheckResourceAttr(assignment, "window_id", windowID),
					resource.TestCheckResourceAttr(assignment, "test_ids.#", "2"),
					func(*terraform.State) error {
						return checkAcceptanceAlertSuppressionWindow(windowID, original, apiID, websiteID)
					},
				),
			},
			{
				PreConfig: func() {
					require.NoError(t, reconcileAlertSuppressionWindowAssignments(testClient, windowID, []string{apiID}, []string{outsideID}))
				},
				Config: full,
				Check: func(*terraform.State) error {
					return checkAcceptanceAlertSuppressionWindow(windowID, original, apiID, websiteID, outsideID)
				},
			},
			{
				Config:   testAccAlertSuppressionWindowAssignmentConfig(windowName, "website", "api"),
				PlanOnly: true,
			},
			{
				Config: testAccAlertSuppressionWindowAssignmentConfig(windowName, "website"),
				Check: func(*terraform.State) error {
					return checkAcceptanceAlertSuppressionWindow(windowID, original, websiteID, outsideID)
				},
			},
			{
				Config: testAccAlertSuppressionWindowAssignmentConfig(windowName),
				Check: func(*terraform.State) error {
					return checkAcceptanceAlertSuppressionWindow(windowID, original, outsideID)
				},
			},
		},
	})
}

func testAccAlertSuppressionWindowAssignmentConfig(windowName string, assigned ...string) string {
	var config strings.Builder
	fmt.Fprintf(&config, `
data "thousandeyes_agent" "frankfurt" {
  agent_name = "Frankfurt, Germany"
}

data "thousandeyes_alert_suppression_window" "maintenance" {
  name = %q
}
`, windowName)
	for _, label := range []string{"api", "website", "outside"} {
		fmt.Fprintf(&config, `
resource "thousandeyes_http_server" %q {
  test_name      = %q
  interval       = 120
  alerts_enabled = false
  url            = "https://www.thousandeyes.com"
  agents         = [data.thousandeyes_agent.frankfurt.agent_id]
}
`, label, windowName+"-"+label)
	}
	if len(assigned) > 0 {
		config.WriteString(`
resource "thousandeyes_alert_suppression_window_assignment" "maintenance" {
  window_id = data.thousandeyes_alert_suppression_window.maintenance.id
  test_ids  = [
`)
		for _, label := range assigned {
			fmt.Fprintf(&config, "    thousandeyes_http_server.%s.id,\n", label)
		}
		config.WriteString("  ]\n}\n")
	}
	return config.String()
}

func checkAcceptanceAlertSuppressionWindow(windowID string, original *alerts.AlertSuppressionWindowDetail, expected ...string) error {
	window, err := getAlertSuppressionWindow(testClient, windowID)
	if err != nil {
		return err
	}
	ids, err := alertSuppressionWindowTestIDs(window)
	if err != nil {
		return err
	}
	if len(ids) != len(expected) {
		return fmt.Errorf("window tests = %v, want %v", ids, expected)
	}
	found := alertSuppressionWindowIDSet(ids)
	for _, id := range expected {
		if _, ok := found[id]; !ok {
			return fmt.Errorf("window tests = %v, want %v", ids, expected)
		}
	}
	before, err := json.Marshal(alertSuppressionWindowRequestFromDetail(original, nil))
	if err != nil {
		return err
	}
	after, err := json.Marshal(alertSuppressionWindowRequestFromDetail(window, nil))
	if err != nil {
		return err
	}
	if string(before) != string(after) {
		return fmt.Errorf("window settings changed: got %s, want %s", after, before)
	}
	return nil
}
