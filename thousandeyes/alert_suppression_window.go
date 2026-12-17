package thousandeyes

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"

	"github.com/thousandeyes/thousandeyes-sdk-go/v4/alerts"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/client"
)

const alertSuppressionWindowTestAssociationIDSeparator = ":"

type alertSuppressionWindowAPIError struct {
	status int
	err    error
}

func (e *alertSuppressionWindowAPIError) Error() string {
	if e == nil || e.err == nil {
		return ""
	}
	return e.err.Error()
}

func (e *alertSuppressionWindowAPIError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.err
}

func wrapAlertSuppressionWindowAPIError(resp *http.Response, err error) error {
	if err == nil {
		return nil
	}
	status := 0
	if resp != nil {
		status = resp.StatusCode
	}
	return &alertSuppressionWindowAPIError{status: status, err: err}
}

func isAlertSuppressionWindowNotFound(err error) bool {
	var apiErr *alertSuppressionWindowAPIError
	if errors.As(err, &apiErr) {
		return apiErr.status == http.StatusNotFound
	}
	return false
}

type alertSuppressionWindowKeyedLock struct {
	mu      sync.Mutex
	waiters int
}

type alertSuppressionWindowLockSet struct {
	mu    sync.Mutex
	locks map[string]*alertSuppressionWindowKeyedLock
}

var alertSuppressionWindowLocks = alertSuppressionWindowLockSet{
	locks: map[string]*alertSuppressionWindowKeyedLock{},
}

func apiEndpointFromClient(apiClient *client.APIClient) string {
	if apiClient == nil || apiClient.GetConfig() == nil {
		return ""
	}
	return strings.TrimRight(apiClient.GetConfig().ServerURL, "/")
}

func alertSuppressionWindowLockKey(endpoint, windowID string) string {
	return endpoint + "\x00" + windowID
}

func lockAlertSuppressionWindows(apiClient *client.APIClient, windowIDs ...string) func() {
	endpoint := apiEndpointFromClient(apiClient)
	unique := make([]string, 0, len(windowIDs))
	seen := make(map[string]struct{}, len(windowIDs))
	for _, windowID := range windowIDs {
		if windowID == "" {
			continue
		}
		if _, ok := seen[windowID]; ok {
			continue
		}
		seen[windowID] = struct{}{}
		unique = append(unique, windowID)
	}
	sort.Strings(unique)

	held := make([]*alertSuppressionWindowKeyedLock, 0, len(unique))
	keys := make([]string, 0, len(unique))
	for _, windowID := range unique {
		key := alertSuppressionWindowLockKey(endpoint, windowID)
		alertSuppressionWindowLocks.mu.Lock()
		entry := alertSuppressionWindowLocks.locks[key]
		if entry == nil {
			entry = &alertSuppressionWindowKeyedLock{}
			alertSuppressionWindowLocks.locks[key] = entry
		}
		entry.waiters++
		alertSuppressionWindowLocks.mu.Unlock()
		entry.mu.Lock()
		held = append(held, entry)
		keys = append(keys, key)
	}

	return func() {
		for i := len(held) - 1; i >= 0; i-- {
			held[i].mu.Unlock()
			alertSuppressionWindowLocks.mu.Lock()
			held[i].waiters--
			if held[i].waiters == 0 {
				delete(alertSuppressionWindowLocks.locks, keys[i])
			}
			alertSuppressionWindowLocks.mu.Unlock()
		}
	}
}

func alertSuppressionWindowsAPI(apiClient *client.APIClient) *alerts.AlertSuppressionWindowsAPIService {
	return (*alerts.AlertSuppressionWindowsAPIService)(&apiClient.Common)
}

func listAlertSuppressionWindows(apiClient *client.APIClient) (*alerts.AlertSuppressionWindows, error) {
	req := alertSuppressionWindowsAPI(apiClient).GetAlertSuppressionWindows()
	req = SetAidFromContext(apiClient.GetConfig().Context, req)
	resp, httpResp, err := req.Execute()
	if err != nil {
		return nil, wrapAlertSuppressionWindowAPIError(httpResp, err)
	}
	return resp, nil
}

func listConfiguredAlertSuppressionWindows(apiClient *client.APIClient) ([]alerts.AlertSuppressionWindow, error) {
	windows, err := listAlertSuppressionWindows(apiClient)
	if err != nil {
		return nil, err
	}
	if windows == nil {
		return nil, fmt.Errorf("received an empty response while looking up an alert suppression window")
	}
	return windows.GetAlertSuppressionWindows(), nil
}

func getAlertSuppressionWindow(apiClient *client.APIClient, windowID string) (*alerts.AlertSuppressionWindowDetail, error) {
	return getAlertSuppressionWindowDetail(apiClient, windowID, true)
}

func getAlertSuppressionWindowIdentity(apiClient *client.APIClient, windowID string) (*alerts.AlertSuppressionWindowDetail, error) {
	return getAlertSuppressionWindowDetail(apiClient, windowID, false)
}

func getAlertSuppressionWindowDetail(apiClient *client.APIClient, windowID string, expandTests bool) (*alerts.AlertSuppressionWindowDetail, error) {
	req := alertSuppressionWindowsAPI(apiClient).GetAlertSuppressionWindow(windowID)
	if expandTests {
		req = req.Expand(knownExpandAlertTestOptions())
	}
	req = SetAidFromContext(apiClient.GetConfig().Context, req)
	resp, httpResp, err := req.Execute()
	if err != nil {
		return nil, wrapAlertSuppressionWindowAPIError(httpResp, err)
	}
	if resp == nil {
		return nil, fmt.Errorf("received an empty response while reading alert suppression window %q", windowID)
	}
	return resp, nil
}

func updateAlertSuppressionWindow(apiClient *client.APIClient, windowID string, request alerts.AlertSuppressionWindowRequest) (*alerts.AlertSuppressionWindowDetail, error) {
	req := alertSuppressionWindowsAPI(apiClient).UpdateAlertSuppressionWindow(windowID).AlertSuppressionWindowRequest(request).Expand(knownExpandAlertTestOptions())
	req = SetAidFromContext(apiClient.GetConfig().Context, req)
	resp, httpResp, err := req.Execute()
	if err != nil {
		return nil, wrapAlertSuppressionWindowAPIError(httpResp, err)
	}
	return resp, nil
}

func alertSuppressionWindowTestIDs(window *alerts.AlertSuppressionWindowDetail) ([]string, error) {
	if window == nil {
		return nil, fmt.Errorf("received an empty alert suppression window")
	}
	if !window.HasTests() {
		return nil, fmt.Errorf("alert suppression window %q did not include expanded tests", window.GetAlertSuppressionWindowId())
	}
	tests := window.GetTests()
	ids := make([]string, 0, len(tests))
	for _, test := range tests {
		id := test.GetTestId()
		if id == "" {
			continue
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func alertSuppressionWindowContainsTest(window *alerts.AlertSuppressionWindowDetail, testID string) (bool, error) {
	ids, err := alertSuppressionWindowTestIDs(window)
	if err != nil {
		return false, err
	}
	for _, id := range ids {
		if id == testID {
			return true, nil
		}
	}
	return false, nil
}

func addAlertSuppressionWindowTestID(testIDs []string, testID string) []string {
	if testID == "" {
		return copyStringSlice(testIDs)
	}
	for _, id := range testIDs {
		if id == testID {
			return copyStringSlice(testIDs)
		}
	}
	return append(copyStringSlice(testIDs), testID)
}

func removeAlertSuppressionWindowTestID(testIDs []string, testID string) []string {
	out := make([]string, 0, len(testIDs))
	for _, id := range testIDs {
		if id == testID {
			continue
		}
		out = append(out, id)
	}
	return out
}

func copyStringSlice(values []string) []string {
	if values == nil {
		return []string{}
	}
	out := make([]string, len(values))
	copy(out, values)
	return out
}

func alertSuppressionWindowRequestFromDetail(window *alerts.AlertSuppressionWindowDetail, testIDs []string) alerts.AlertSuppressionWindowRequest {
	request := alerts.AlertSuppressionWindowRequest{
		TestIds: copyStringSlice(testIDs),
	}
	if window == nil {
		return request
	}
	if name, ok := window.GetNameOk(); ok && name != nil {
		request.SetName(*name)
	}
	if isEnabled, ok := window.GetIsEnabledOk(); ok && isEnabled != nil {
		request.SetIsEnabled(*isEnabled)
	}
	if startDate, ok := window.GetStartDateOk(); ok && startDate != nil {
		request.SetStartDate(*startDate)
	}
	if duration, ok := window.GetDurationOk(); ok && duration != nil {
		request.SetDuration(*duration)
	}
	if repeat, ok := window.GetRepeatOk(); ok && repeat != nil {
		request.SetRepeat(*repeat)
	}
	if endRepeat, ok := window.GetEndRepeatOk(); ok && endRepeat != nil {
		request.SetEndRepeat(*endRepeat)
	}
	return request
}

func addTestToAlertSuppressionWindow(apiClient *client.APIClient, windowID, testID string) (*alerts.AlertSuppressionWindowDetail, bool, error) {
	unlock := lockAlertSuppressionWindows(apiClient, windowID)
	defer unlock()
	return addTestToAlertSuppressionWindowLocked(apiClient, windowID, testID)
}

func addTestToAlertSuppressionWindowLocked(apiClient *client.APIClient, windowID, testID string) (*alerts.AlertSuppressionWindowDetail, bool, error) {
	window, err := getAlertSuppressionWindow(apiClient, windowID)
	if err != nil {
		return nil, false, err
	}
	if window == nil {
		return nil, false, fmt.Errorf("received an empty response while reading alert suppression window %q", windowID)
	}
	current, err := alertSuppressionWindowTestIDs(window)
	if err != nil {
		return nil, false, err
	}
	if stringSliceContains(current, testID) {
		return window, false, nil
	}
	testIDs := addAlertSuppressionWindowTestID(current, testID)
	updated, err := updateAlertSuppressionWindow(apiClient, windowID, alertSuppressionWindowRequestFromDetail(window, testIDs))
	return updated, err == nil, err
}

func removeTestFromAlertSuppressionWindow(apiClient *client.APIClient, windowID, testID string) (*alerts.AlertSuppressionWindowDetail, error) {
	unlock := lockAlertSuppressionWindows(apiClient, windowID)
	defer unlock()
	return removeTestFromAlertSuppressionWindowLocked(apiClient, windowID, testID)
}

func removeTestFromAlertSuppressionWindowLocked(apiClient *client.APIClient, windowID, testID string) (*alerts.AlertSuppressionWindowDetail, error) {
	window, err := getAlertSuppressionWindow(apiClient, windowID)
	if err != nil {
		return nil, err
	}
	if window == nil {
		return nil, fmt.Errorf("received an empty response while reading alert suppression window %q", windowID)
	}
	current, err := alertSuppressionWindowTestIDs(window)
	if err != nil {
		return nil, err
	}
	if !stringSliceContains(current, testID) {
		return window, nil
	}
	testIDs := removeAlertSuppressionWindowTestID(current, testID)
	return updateAlertSuppressionWindow(apiClient, windowID, alertSuppressionWindowRequestFromDetail(window, testIDs))
}

func replaceTestOnAlertSuppressionWindow(apiClient *client.APIClient, windowID, oldTestID, newTestID string, keepOld bool) (*alerts.AlertSuppressionWindowDetail, error) {
	unlock := lockAlertSuppressionWindows(apiClient, windowID)
	defer unlock()
	return replaceTestOnAlertSuppressionWindowLocked(apiClient, windowID, oldTestID, newTestID, keepOld)
}

func replaceTestOnAlertSuppressionWindowLocked(apiClient *client.APIClient, windowID, oldTestID, newTestID string, keepOld bool) (*alerts.AlertSuppressionWindowDetail, error) {
	window, err := getAlertSuppressionWindow(apiClient, windowID)
	if err != nil {
		return nil, err
	}
	if window == nil {
		return nil, fmt.Errorf("received an empty response while reading alert suppression window %q", windowID)
	}
	current, err := alertSuppressionWindowTestIDs(window)
	if err != nil {
		return nil, err
	}
	testIDs := addAlertSuppressionWindowTestID(current, newTestID)
	if !keepOld {
		testIDs = removeAlertSuppressionWindowTestID(testIDs, oldTestID)
	}
	if stringSlicesEqual(current, testIDs) {
		return window, nil
	}
	return updateAlertSuppressionWindow(apiClient, windowID, alertSuppressionWindowRequestFromDetail(window, testIDs))
}

func stringSliceContains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func stringSlicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func alertSuppressionWindowTestAssociationID(windowID, testID string) string {
	return windowID + alertSuppressionWindowTestAssociationIDSeparator + testID
}

func parseAlertSuppressionWindowTestAssociationID(id string) (string, string, error) {
	windowID, testID, ok := strings.Cut(id, alertSuppressionWindowTestAssociationIDSeparator)
	if !ok || windowID == "" || testID == "" {
		return "", "", fmt.Errorf("unexpected ID %q; expected format window_id:test_id", id)
	}
	return windowID, testID, nil
}
