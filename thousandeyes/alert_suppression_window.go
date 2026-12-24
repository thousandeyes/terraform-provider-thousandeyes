package thousandeyes

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/thousandeyes/thousandeyes-sdk-go/v5/alerts"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/client"
)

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

func lockAlertSuppressionWindow(apiClient *client.APIClient, windowID string) func() {
	// Omit aid from the key: an implicit and explicit account group may
	// resolve to the same window and must still serialize their writes.
	key := strings.TrimRight(apiClient.GetConfig().ServerURL, "/") + "\x00" + windowID
	alertSuppressionWindowLocks.mu.Lock()
	entry := alertSuppressionWindowLocks.locks[key]
	if entry == nil {
		entry = &alertSuppressionWindowKeyedLock{}
		alertSuppressionWindowLocks.locks[key] = entry
	}
	entry.waiters++
	alertSuppressionWindowLocks.mu.Unlock()
	entry.mu.Lock()

	return func() {
		entry.mu.Unlock()
		alertSuppressionWindowLocks.mu.Lock()
		entry.waiters--
		if entry.waiters == 0 {
			delete(alertSuppressionWindowLocks.locks, key)
		}
		alertSuppressionWindowLocks.mu.Unlock()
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
	for i, test := range tests {
		id := test.GetTestId()
		if strings.TrimSpace(id) == "" {
			return nil, fmt.Errorf("alert suppression window %q expanded test at index %d is missing testId", window.GetAlertSuppressionWindowId(), i)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func alertSuppressionWindowRequestFromDetail(window *alerts.AlertSuppressionWindowDetail, testIDs []string) alerts.AlertSuppressionWindowRequest {
	request := alerts.AlertSuppressionWindowRequest{
		// The API distinguishes an explicit empty list from an omitted list.
		TestIds: append([]string{}, testIDs...),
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
