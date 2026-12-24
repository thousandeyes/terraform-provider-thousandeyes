package thousandeyes

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/alerts"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/client"
)

const alertSuppressionWindowListPath = "/v7/alert-suppression-windows"

func TestDataSourceThousandEyesAlertSuppressionWindowRead_ByID(t *testing.T) {
	const (
		windowID = "2411"
		aid      = "account-group-456"
	)
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != aswWindowPathPrefix+windowID {
			t.Errorf("expected GET %q, got %s %q", aswWindowPathPrefix+windowID, r.Method, r.URL.Path)
		}
		if r.URL.Path == alertSuppressionWindowListPath {
			t.Error("ID lookup must not list alert suppression windows")
		}
		if got := r.URL.Query().Get("aid"); got != aid {
			t.Errorf("expected aid %q, got %q", aid, got)
		}
		if got := r.URL.Query().Get("expand"); got != "" {
			t.Errorf("ID lookup must not expand tests, got expand=%q", got)
		}
		return jsonResponse(http.StatusOK, `{
			"alertSuppressionWindowId":"2411",
			"name":"Monthly maintenance"
		}`), nil
	})

	d := schema.TestResourceDataRaw(t, dataSourceThousandEyesAlertSuppressionWindow().Schema, map[string]interface{}{
		"window_id": windowID,
	})
	if err := dataSourceThousandEyesAlertSuppressionWindowRead(d, newAlertSuppressionWindowTestClient(transport, aid)); err != nil {
		t.Fatalf("expected ID lookup to succeed, got %v", err)
	}
	if d.Id() != windowID {
		t.Errorf("expected Terraform ID %q, got %q", windowID, d.Id())
	}
	if got := d.Get("window_id").(string); got != windowID {
		t.Errorf("expected window_id %q, got %q", windowID, got)
	}
	if got := d.Get("name").(string); got != "Monthly maintenance" {
		t.Errorf("expected name from the matched window, got %q", got)
	}
}

func TestDataSourceThousandEyesAlertSuppressionWindowRead_ByIDAndMatchingName(t *testing.T) {
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != aswWindowPathPrefix+"2411" {
			t.Errorf("expected GET by ID, got %s %q", r.Method, r.URL.Path)
		}
		return jsonResponse(http.StatusOK, `{
			"alertSuppressionWindowId":"2411",
			"name":"Monthly maintenance"
		}`), nil
	})
	d := schema.TestResourceDataRaw(t, dataSourceThousandEyesAlertSuppressionWindow().Schema, map[string]interface{}{
		"window_id": "2411",
		"name":      "Monthly maintenance",
	})
	if err := dataSourceThousandEyesAlertSuppressionWindowRead(d, newAlertSuppressionWindowTestClient(transport, "account-group-456")); err != nil {
		t.Fatalf("expected matching name to succeed, got %v", err)
	}
}

func TestDataSourceThousandEyesAlertSuppressionWindowRead_ByIDAndDisagreeingName(t *testing.T) {
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return jsonResponse(http.StatusOK, `{
			"alertSuppressionWindowId":"2411",
			"name":"Monthly maintenance"
		}`), nil
	})
	d := schema.TestResourceDataRaw(t, dataSourceThousandEyesAlertSuppressionWindow().Schema, map[string]interface{}{
		"window_id": "2411",
		"name":      "Weekly maintenance",
	})
	err := dataSourceThousandEyesAlertSuppressionWindowRead(d, newAlertSuppressionWindowTestClient(transport, "account-group-456"))
	if err == nil || !strings.Contains(err.Error(), "does not match the configured name") {
		t.Fatalf("expected name mismatch error, got %v", err)
	}
}

func TestDataSourceThousandEyesAlertSuppressionWindowRead_ByNameExactMatch(t *testing.T) {
	const (
		name     = "Monthly maintenance"
		windowID = "2411"
		aid      = "account-group-456"
	)
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if got := r.URL.Query().Get("aid"); got != aid {
			t.Errorf("expected account-group scoping aid=%q, got %q", aid, got)
		}
		return jsonResponse(http.StatusOK, `{
			"alertSuppressionWindows": [
				{"alertSuppressionWindowId":"1000","name":"monthly maintenance"},
				{"alertSuppressionWindowId":"2411","name":"Monthly maintenance"},
				{"alertSuppressionWindowId":"3000","name":"Weekly maintenance"}
			]
		}`), nil
	})

	d := schema.TestResourceDataRaw(t, dataSourceThousandEyesAlertSuppressionWindow().Schema, map[string]interface{}{
		"name": name,
	})
	if err := dataSourceThousandEyesAlertSuppressionWindowRead(d, newAlertSuppressionWindowTestClient(transport, aid)); err != nil {
		t.Fatalf("expected name lookup to succeed, got %v", err)
	}
	if d.Id() != windowID {
		t.Errorf("expected window ID %q, got %q", windowID, d.Id())
	}
	if got := d.Get("window_id").(string); got != windowID {
		t.Errorf("expected computed window_id %q, got %q", windowID, got)
	}
}

func TestDataSourceThousandEyesAlertSuppressionWindowRead_AmbiguousName(t *testing.T) {
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if got := r.URL.Query().Get("aid"); got != "account-group-456" {
			t.Errorf("expected account-group scoping, got aid=%q", got)
		}
		return jsonResponse(http.StatusOK, `{
			"alertSuppressionWindows": [
				{"alertSuppressionWindowId":"2411","name":"Monthly maintenance"},
				{"alertSuppressionWindowId":"2412","name":"Monthly maintenance"}
			]
		}`), nil
	})
	d := schema.TestResourceDataRaw(t, dataSourceThousandEyesAlertSuppressionWindow().Schema, map[string]interface{}{
		"name": "Monthly maintenance",
	})

	err := dataSourceThousandEyesAlertSuppressionWindowRead(d, newAlertSuppressionWindowTestClient(transport, "account-group-456"))
	if err == nil || !strings.Contains(err.Error(), "multiple alert suppression windows named") || !strings.Contains(err.Error(), "2411") || !strings.Contains(err.Error(), "2412") {
		t.Fatalf("expected ambiguous-name error listing window IDs, got %v", err)
	}
}

func TestDataSourceThousandEyesAlertSuppressionWindowRead_NotFoundByID(t *testing.T) {
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != aswWindowPathPrefix+"missing-window" {
			t.Errorf("expected GET %q, got %s %q", aswWindowPathPrefix+"missing-window", r.Method, r.URL.Path)
		}
		return jsonResponse(http.StatusNotFound, `{"error":"not found"}`), nil
	})
	d := schema.TestResourceDataRaw(t, dataSourceThousandEyesAlertSuppressionWindow().Schema, map[string]interface{}{
		"window_id": "missing-window",
	})

	err := dataSourceThousandEyesAlertSuppressionWindowRead(d, newAlertSuppressionWindowTestClient(transport, "account-group-456"))
	if err == nil || !strings.Contains(err.Error(), `ID "missing-window"`) {
		t.Fatalf("expected not-found error for window ID, got %v", err)
	}
}

func TestDataSourceThousandEyesAlertSuppressionWindowRead_ForbiddenByID(t *testing.T) {
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return jsonResponse(http.StatusForbidden, `{"title":"Forbidden","detail":"account group not found"}`), nil
	})
	d := schema.TestResourceDataRaw(t, dataSourceThousandEyesAlertSuppressionWindow().Schema, map[string]interface{}{
		"window_id": "2411",
	})

	err := dataSourceThousandEyesAlertSuppressionWindowRead(d, newAlertSuppressionWindowTestClient(transport, "account-group-456"))
	if err == nil {
		t.Fatal("expected a 403 response to return an error")
	}
	if isAlertSuppressionWindowNotFound(err) {
		t.Fatalf("403 must not be treated as a missing window, got %v", err)
	}
	if strings.Contains(err.Error(), `unable to locate an alert suppression window with ID "2411"`) {
		t.Fatalf("403 must not be rewritten as a missing-window lookup, got %v", err)
	}
}

func TestDataSourceThousandEyesAlertSuppressionWindowSchemaRequiresSelector(t *testing.T) {
	r := dataSourceThousandEyesAlertSuppressionWindow()
	if err := r.InternalValidate(r.Schema, false); err != nil {
		t.Fatalf("schema validation failed: %v", err)
	}
	if got := r.Schema["window_id"].AtLeastOneOf; len(got) == 0 {
		t.Fatal("expected AtLeastOneOf on window_id")
	}
	if got := r.Schema["name"].AtLeastOneOf; len(got) == 0 {
		t.Fatal("expected AtLeastOneOf on name")
	}
}

func TestDataSourceThousandEyesAlertSuppressionWindowRead_NotFoundByName(t *testing.T) {
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return jsonResponse(http.StatusOK, `{"alertSuppressionWindows":[{"alertSuppressionWindowId":"2411","name":"Weekly maintenance"}]}`), nil
	})
	d := schema.TestResourceDataRaw(t, dataSourceThousandEyesAlertSuppressionWindow().Schema, map[string]interface{}{
		"name": "Monthly maintenance",
	})

	err := dataSourceThousandEyesAlertSuppressionWindowRead(d, newAlertSuppressionWindowTestClient(transport, "account-group-456"))
	if err == nil || !strings.Contains(err.Error(), `name "Monthly maintenance"`) {
		t.Fatalf("expected not-found error for window name, got %v", err)
	}
}

func TestDataSourceThousandEyesAlertSuppressionWindowRead_RejectsIncompleteSelector(t *testing.T) {
	requests := 0
	d := schema.TestResourceDataRaw(t, dataSourceThousandEyesAlertSuppressionWindow().Schema, map[string]interface{}{})
	err := dataSourceThousandEyesAlertSuppressionWindowRead(d, newAlertSuppressionWindowTestClient(roundTripFunc(func(*http.Request) (*http.Response, error) {
		requests++
		return jsonResponse(http.StatusOK, `{"alertSuppressionWindows":[]}`), nil
	}), "account-group-456"))
	if err == nil || !strings.Contains(err.Error(), "provide window_id or name") {
		t.Fatalf("expected selector validation error, got %v", err)
	}
	if requests != 0 {
		t.Fatalf("expected invalid selector to fail before the API call, got %d request(s)", requests)
	}
}

func TestDataSourceThousandEyesAlertSuppressionWindowRead_PropagatesAPIError(t *testing.T) {
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return jsonResponse(http.StatusInternalServerError, `{"error":"temporary failure"}`), nil
	})
	d := schema.TestResourceDataRaw(t, dataSourceThousandEyesAlertSuppressionWindow().Schema, map[string]interface{}{
		"window_id": "2411",
	})
	if err := dataSourceThousandEyesAlertSuppressionWindowRead(d, newAlertSuppressionWindowTestClient(transport, "account-group-456")); err == nil {
		t.Fatal("expected API error to be returned")
	}
}

func TestDataSourceThousandEyesAlertSuppressionWindowRegistered(t *testing.T) {
	if Provider().DataSourcesMap["thousandeyes_alert_suppression_window"] == nil {
		t.Fatal("thousandeyes_alert_suppression_window data source is not registered")
	}
}

func TestAccThousandEyesAlertSuppressionWindowDataSource(t *testing.T) {
	if os.Getenv("TF_ACC") == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}

	testAccPreCheck(t)

	name := fmt.Sprintf("TF-ASW-Lookup-%d", time.Now().UnixNano())
	windowID, err := createAcceptanceAlertSuppressionWindow(testClient, name, nil)
	if err != nil {
		t.Fatalf("failed creating acceptance alert suppression window: %v", err)
	}
	defer deleteAcceptanceAlertSuppressionWindow(testClient, windowID)

	config := fmt.Sprintf(`
data "thousandeyes_alert_suppression_window" "by_id" {
  window_id = %q
}

data "thousandeyes_alert_suppression_window" "by_name" {
  name = %q
}
`, windowID, name)

	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: providerFactories,
		Steps: []resource.TestStep{{
			Config: config,
			Check: resource.ComposeTestCheckFunc(
				resource.TestCheckResourceAttr("data.thousandeyes_alert_suppression_window.by_id", "id", windowID),
				resource.TestCheckResourceAttr("data.thousandeyes_alert_suppression_window.by_id", "window_id", windowID),
				resource.TestCheckResourceAttr("data.thousandeyes_alert_suppression_window.by_id", "name", name),
				resource.TestCheckResourceAttr("data.thousandeyes_alert_suppression_window.by_name", "id", windowID),
				resource.TestCheckResourceAttr("data.thousandeyes_alert_suppression_window.by_name", "window_id", windowID),
				resource.TestCheckResourceAttr("data.thousandeyes_alert_suppression_window.by_name", "name", name),
			),
		}},
	})
}

func newAlertSuppressionWindowTestClient(transport http.RoundTripper, aid string) *client.APIClient {
	cfg := &client.Configuration{
		ServerURL: "https://api.example.test/v7",
		HTTPClient: &http.Client{
			Transport: transport,
		},
		Context: context.WithValue(context.Background(), accountGroupIdKey, aid),
	}
	return client.NewAPIClient(cfg)
}

func createAcceptanceAlertSuppressionWindow(apiClient *client.APIClient, name string, testIDs []string) (string, error) {
	start := time.Now().UTC().Add(24 * time.Hour).Truncate(time.Second)
	var duration int32 = 3600
	enabled := true
	repeatType := alerts.REPEATTYPE_DAY
	intervalType := alerts.INTERVALTYPE_DAY
	var intervalLength int32 = 1
	endRepeatType := alerts.ENDREPEATTYPE_COUNT
	var endCount int32 = 1
	request := alerts.AlertSuppressionWindowRequest{
		Name:      &name,
		IsEnabled: &enabled,
		StartDate: &start,
		Duration:  &duration,
		Repeat: &alerts.Repeat{
			Type:           &repeatType,
			IntervalType:   &intervalType,
			IntervalLength: &intervalLength,
		},
		EndRepeat: &alerts.EndRepeat{
			Type:  &endRepeatType,
			Count: &endCount,
		},
	}
	if len(testIDs) > 0 {
		request.TestIds = append([]string{}, testIDs...)
	}

	req := alertSuppressionWindowsAPI(apiClient).CreateAlertSuppressionWindow().AlertSuppressionWindowRequest(request)
	req = SetAidFromContext(apiClient.GetConfig().Context, req)
	resp, _, err := req.Execute()
	if err != nil {
		return "", err
	}
	if resp == nil || resp.GetAlertSuppressionWindowId() == "" {
		return "", fmt.Errorf("alert suppression window creation returned empty id")
	}
	return resp.GetAlertSuppressionWindowId(), nil
}

func deleteAcceptanceAlertSuppressionWindow(apiClient *client.APIClient, windowID string) {
	if windowID == "" {
		return
	}
	req := alertSuppressionWindowsAPI(apiClient).DeleteAlertSuppressionWindow(windowID)
	req = SetAidFromContext(apiClient.GetConfig().Context, req)
	if _, err := req.Execute(); err != nil {
		log.Printf("[WARN] failed deleting acceptance alert suppression window %s: %v", windowID, err)
	}
}
