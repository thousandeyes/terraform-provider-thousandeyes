package thousandeyes

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thousandeyes/thousandeyes-sdk-go/v5/alerts"
)

func TestAlertSuppressionWindowRequestFromDetailPreservesScheduleAndSettings(t *testing.T) {
	name := "Monthly maintenance"
	enabled := true
	start := time.Date(2026, 7, 1, 5, 0, 0, 0, time.UTC)
	var duration int32 = 3600
	repeatType := alerts.REPEATTYPE_WEEK
	intervalType := alerts.INTERVALTYPE_WEEK
	var intervalLength int32 = 1
	endType := alerts.ENDREPEATTYPE_NEVER
	window := &alerts.AlertSuppressionWindowDetail{
		Name:      &name,
		IsEnabled: &enabled,
		StartDate: &start,
		Duration:  &duration,
		Repeat: &alerts.Repeat{
			Type:           &repeatType,
			IntervalType:   &intervalType,
			IntervalLength: &intervalLength,
			DaysOfWeek:     []alerts.DaysOfWeek{alerts.DAYSOFWEEK_SUN},
		},
		EndRepeat: &alerts.EndRepeat{
			Type: &endType,
		},
		Tests: []alerts.SimpleTest{
			{TestId: getPointer("other-test")},
			{TestId: getPointer("managed-test")},
			{TestId: getPointer("other-test")},
		},
	}

	request := alertSuppressionWindowRequestFromDetail(window, []string{"other-test", "new-test"})
	if request.GetName() != name {
		t.Fatalf("expected name %q, got %q", name, request.GetName())
	}
	if request.GetIsEnabled() != enabled {
		t.Fatalf("expected isEnabled %v, got %v", enabled, request.GetIsEnabled())
	}
	if !request.GetStartDate().Equal(start) {
		t.Fatalf("expected startDate %v, got %v", start, request.GetStartDate())
	}
	if request.GetDuration() != duration {
		t.Fatalf("expected duration %d, got %d", duration, request.GetDuration())
	}
	repeat := request.GetRepeat()
	if repeat.GetType() != repeatType {
		t.Fatalf("expected repeat type %q, got %q", repeatType, repeat.GetType())
	}
	endRepeat := request.GetEndRepeat()
	if endRepeat.GetType() != endType {
		t.Fatalf("expected endRepeat type %q, got %q", endType, endRepeat.GetType())
	}
	if got, want := request.GetTestIds(), []string{"other-test", "new-test"}; !slices.Equal(got, want) {
		t.Fatalf("expected test IDs %v, got %v", want, got)
	}

	ids, err := alertSuppressionWindowTestIDs(window)
	if err != nil {
		t.Fatalf("expected expanded tests, got %v", err)
	}
	if got, want := ids, []string{"other-test", "managed-test", "other-test"}; !slices.Equal(got, want) {
		t.Fatalf("expected test IDs to preserve duplicates, got %v want %v", got, want)
	}

	empty := &alerts.AlertSuppressionWindowDetail{
		AlertSuppressionWindowId: getPointer("2411"),
		Tests:                    []alerts.SimpleTest{},
	}
	emptyIDs, err := alertSuppressionWindowTestIDs(empty)
	if err != nil {
		t.Fatalf("expected an empty tests list to be valid, got %v", err)
	}
	if len(emptyIDs) != 0 {
		t.Fatalf("expected no test IDs, got %#v", emptyIDs)
	}

	omitted := &alerts.AlertSuppressionWindowDetail{
		AlertSuppressionWindowId: getPointer("2411"),
	}
	if _, err := alertSuppressionWindowTestIDs(omitted); err == nil || !strings.Contains(err.Error(), "did not include expanded tests") {
		t.Fatalf("expected omitted tests to fail closed, got %v", err)
	}

	incomplete := &alerts.AlertSuppressionWindowDetail{
		AlertSuppressionWindowId: getPointer("2411"),
		Tests:                    []alerts.SimpleTest{{TestId: getPointer("other-test")}, {}},
	}
	if ids, err := alertSuppressionWindowTestIDs(incomplete); ids != nil || err == nil || !strings.Contains(err.Error(), "missing testId") {
		t.Fatalf("expected incomplete tests to fail closed, got %v, %v", ids, err)
	}
}

func TestIsAlertSuppressionWindowNotFoundUsesHTTPStatus(t *testing.T) {
	notFound := wrapAlertSuppressionWindowAPIError(&http.Response{StatusCode: http.StatusNotFound}, fmt.Errorf("404 not found"))
	if !isAlertSuppressionWindowNotFound(notFound) {
		t.Fatal("expected 404 to be treated as a missing window")
	}

	forbidden := wrapAlertSuppressionWindowAPIError(&http.Response{StatusCode: http.StatusForbidden}, fmt.Errorf("403 Forbidden account group not found"))
	if isAlertSuppressionWindowNotFound(forbidden) {
		t.Fatal("expected 403 not to be treated as a missing window")
	}

	if isAlertSuppressionWindowNotFound(fmt.Errorf("account group not found")) {
		t.Fatal("expected a message without HTTP status not to be treated as a missing window")
	}
}
