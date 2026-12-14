package thousandeyes

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/require"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/client"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/tests"
)

func TestBuildHTTPServerStructSetsExplicitRequestMethodAndPostBody(t *testing.T) {
	for _, tc := range []struct {
		name               string
		rawConfig          cty.Value
		stateRequestMethod string
		statePostBody      string
		wantRequestMethod  tests.RequestMethod
		wantPostBody       string
	}{
		{
			name:               "no request_method and omitted post_body defaults GET with empty body",
			rawConfig:          cty.EmptyObjectVal,
			stateRequestMethod: httpServerRequestMethodPOST,
			statePostBody:      "stale payload",
			wantRequestMethod:  tests.REQUESTMETHOD_GET,
			wantPostBody:       "",
		},
		{
			name: "no request_method and null post_body defaults GET with empty body",
			rawConfig: cty.ObjectVal(map[string]cty.Value{
				"post_body": cty.NullVal(cty.String),
			}),
			stateRequestMethod: httpServerRequestMethodPOST,
			statePostBody:      "stale payload",
			wantRequestMethod:  tests.REQUESTMETHOD_GET,
			wantPostBody:       "",
		},
		{
			name: "no request_method and empty post_body defaults GET with empty body",
			rawConfig: cty.ObjectVal(map[string]cty.Value{
				"post_body": cty.StringVal(""),
			}),
			stateRequestMethod: httpServerRequestMethodPOST,
			statePostBody:      "stale payload",
			wantRequestMethod:  tests.REQUESTMETHOD_GET,
			wantPostBody:       "",
		},
		{
			name: "no request_method and non-empty post_body defaults POST with configured body",
			rawConfig: cty.ObjectVal(map[string]cty.Value{
				"post_body": cty.StringVal("payload"),
			}),
			stateRequestMethod: httpServerRequestMethodGET,
			statePostBody:      "stale payload",
			wantRequestMethod:  tests.REQUESTMETHOD_POST,
			wantPostBody:       "payload",
		},
		{
			name: "GET request_method and omitted post_body sends empty body",
			rawConfig: cty.ObjectVal(map[string]cty.Value{
				"request_method": cty.StringVal(httpServerRequestMethodGET),
			}),
			stateRequestMethod: httpServerRequestMethodPOST,
			statePostBody:      "stale payload",
			wantRequestMethod:  tests.REQUESTMETHOD_GET,
			wantPostBody:       "",
		},
		{
			name: "POST request_method and omitted post_body sends empty body",
			rawConfig: cty.ObjectVal(map[string]cty.Value{
				"request_method": cty.StringVal(httpServerRequestMethodPOST),
			}),
			stateRequestMethod: httpServerRequestMethodGET,
			statePostBody:      "stale payload",
			wantRequestMethod:  tests.REQUESTMETHOD_POST,
			wantPostBody:       "",
		},
		{
			name: "GET request_method and explicit post_body preserve configured values",
			rawConfig: cty.ObjectVal(map[string]cty.Value{
				"request_method": cty.StringVal(httpServerRequestMethodGET),
				"post_body":      cty.StringVal("payload"),
			}),
			stateRequestMethod: httpServerRequestMethodPOST,
			statePostBody:      "stale payload",
			wantRequestMethod:  tests.REQUESTMETHOD_GET,
			wantPostBody:       "payload",
		},
		{
			name: "POST request_method and explicit post_body preserve configured values",
			rawConfig: cty.ObjectVal(map[string]cty.Value{
				"request_method": cty.StringVal(httpServerRequestMethodPOST),
				"post_body":      cty.StringVal("payload"),
			}),
			stateRequestMethod: httpServerRequestMethodGET,
			statePostBody:      "stale payload",
			wantRequestMethod:  tests.REQUESTMETHOD_POST,
			wantPostBody:       "payload",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := resourceHTTPServer().Data(&terraform.InstanceState{
				ID:        "test-id",
				RawConfig: tc.rawConfig,
				Attributes: map[string]string{
					"test_name":      "http server",
					"url":            "https://www.thousandeyes.com",
					"interval":       "120",
					"request_method": tc.stateRequestMethod,
					"post_body":      tc.statePostBody,
				},
			})

			req := buildHTTPServerStruct(d)

			assertHTTPServerRequestMethod(t, req, tc.wantRequestMethod)
			assertStringPointer(t, req.PostBody, getPointer(tc.wantPostBody))
		})
	}
}

func TestHTTPServerPlannedRequestMethodFromRawConfig(t *testing.T) {
	for _, tc := range []struct {
		name    string
		raw     map[string]cty.Value
		want    string
		wantSet bool
	}{
		{
			name:    "omitted request_method and omitted post_body defaults GET",
			raw:     map[string]cty.Value{},
			want:    httpServerRequestMethodGET,
			wantSet: true,
		},
		{
			name: "omitted request_method and null post_body defaults GET",
			raw: map[string]cty.Value{
				"post_body": cty.NullVal(cty.String),
			},
			want:    httpServerRequestMethodGET,
			wantSet: true,
		},
		{
			name: "omitted request_method and empty post_body defaults GET",
			raw: map[string]cty.Value{
				"post_body": cty.StringVal(""),
			},
			want:    httpServerRequestMethodGET,
			wantSet: true,
		},
		{
			name: "omitted request_method and unknown post_body defaults GET",
			raw: map[string]cty.Value{
				"post_body": cty.UnknownVal(cty.String),
			},
			want:    httpServerRequestMethodGET,
			wantSet: true,
		},
		{
			name: "omitted request_method and non-empty post_body defaults POST",
			raw: map[string]cty.Value{
				"post_body": cty.StringVal("payload"),
			},
			want:    httpServerRequestMethodPOST,
			wantSet: true,
		},
		{
			name: "null request_method and non-empty post_body defaults POST",
			raw: map[string]cty.Value{
				"request_method": cty.NullVal(cty.String),
				"post_body":      cty.StringVal("payload"),
			},
			want:    httpServerRequestMethodPOST,
			wantSet: true,
		},
		{
			name: "explicit GET request_method is not overridden",
			raw: map[string]cty.Value{
				"request_method": cty.StringVal(httpServerRequestMethodGET),
				"post_body":      cty.StringVal("payload"),
			},
			wantSet: false,
		},
		{
			name: "explicit POST request_method is not overridden",
			raw: map[string]cty.Value{
				"request_method": cty.StringVal(httpServerRequestMethodPOST),
			},
			wantSet: false,
		},
		{
			name: "explicit unknown request_method is not defaulted",
			raw: map[string]cty.Value{
				"request_method": cty.UnknownVal(cty.String),
				"post_body":      cty.StringVal("payload"),
			},
			wantSet: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, gotSet := plannedHTTPServerRequestMethod(&ctyRawConfigReader{values: tc.raw})

			if gotSet != tc.wantSet {
				t.Fatalf("expected set=%v, got %v with value %q", tc.wantSet, gotSet, got)
			}
			if got != tc.want {
				t.Fatalf("expected request method %q, got %q", tc.want, got)
			}
		})
	}
}

func TestHTTPServerTestRequestSDKMarshalJSONIncludesExplicitMethodAndPostBody(t *testing.T) {
	d := resourceHTTPServer().Data(&terraform.InstanceState{
		ID:        "test-id",
		RawConfig: cty.EmptyObjectVal,
		Attributes: map[string]string{
			"test_name":      "http server",
			"url":            "https://www.thousandeyes.com",
			"interval":       "120",
			"request_method": "post",
			"post_body":      "stale payload",
		},
	})

	req := buildHTTPServerStruct(d)
	body, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("failed to marshal HTTP server request: %v", err)
	}

	var payload map[string]interface{}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("failed to unmarshal HTTP server request: %v", err)
	}

	if got := payload["requestMethod"]; got != httpServerRequestMethodGET {
		t.Fatalf("expected request method %q, got %q", httpServerRequestMethodGET, got)
	}
	if got := payload["postBody"]; got != "" {
		t.Fatalf("expected postBody %q, got %q", "", got)
	}
}

func TestBuildHTTPServerStructOmitsEmptyAlertRulesWhenUnsetOrNull(t *testing.T) {
	for _, tc := range []struct {
		name      string
		rawConfig cty.Value
		wantRules bool
	}{
		{
			name:      "unset alert_rules",
			rawConfig: cty.EmptyObjectVal,
		},
		{
			name: "null alert_rules",
			rawConfig: cty.ObjectVal(map[string]cty.Value{
				"alert_rules": cty.NullVal(cty.Set(cty.String)),
			}),
		},
		{
			name: "explicitly empty alert_rules",
			rawConfig: cty.ObjectVal(map[string]cty.Value{
				"alert_rules": cty.SetValEmpty(cty.String),
			}),
			wantRules: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := resourceHTTPServer().Data(&terraform.InstanceState{
				ID:        "test-id",
				RawConfig: tc.rawConfig,
				Attributes: map[string]string{
					"test_name":      "http server",
					"url":            "https://www.thousandeyes.com",
					"interval":       "120",
					"alerts_enabled": "true",
					"alert_rules.#":  "0",
				},
			})

			body, err := json.Marshal(buildHTTPServerStruct(d))
			if err != nil {
				t.Fatalf("failed to marshal HTTP server request: %v", err)
			}

			var payload map[string]interface{}
			if err := json.Unmarshal(body, &payload); err != nil {
				t.Fatalf("failed to unmarshal HTTP server request: %v", err)
			}
			got, exists := payload["alertRules"]
			if exists != tc.wantRules {
				t.Fatalf("expected alertRules included=%v, got %#v", tc.wantRules, got)
			}
			if tc.wantRules {
				gotRules, ok := got.([]interface{})
				if !ok || len(gotRules) != 0 {
					t.Fatalf("expected explicit empty alertRules array, got %#v", got)
				}
			}
		})
	}
}

func TestBuildHTTPServerStructPreservesConfiguredAlertRules(t *testing.T) {
	rawConfig := cty.ObjectVal(map[string]cty.Value{
		"alert_rules": cty.SetVal([]cty.Value{cty.StringVal("rule-1"), cty.StringVal("rule-2")}),
	})
	d := resourceHTTPServer().Data(&terraform.InstanceState{
		ID:        "test-id",
		RawConfig: rawConfig,
		Attributes: map[string]string{
			"test_name":      "http server",
			"url":            "https://www.thousandeyes.com",
			"interval":       "120",
			"alerts_enabled": "true",
			"alert_rules.#":  "2",
			"alert_rules.0":  "rule-1",
			"alert_rules.1":  "rule-2",
		},
	})

	body, err := json.Marshal(buildHTTPServerStruct(d))
	if err != nil {
		t.Fatalf("failed to marshal HTTP server request: %v", err)
	}

	var payload map[string]interface{}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("failed to unmarshal HTTP server request: %v", err)
	}
	got, exists := payload["alertRules"]
	if !exists {
		t.Fatal("expected configured alertRules to be included")
	}
	gotRules, ok := got.([]interface{})
	if !ok || len(gotRules) != 2 {
		t.Fatalf("expected both configured alert rules, got %#v", got)
	}
	wantRules := map[string]bool{"rule-1": true, "rule-2": true}
	for _, rule := range gotRules {
		if !wantRules[rule.(string)] {
			t.Fatalf("unexpected configured alert rule %q in %#v", rule, gotRules)
		}
		delete(wantRules, rule.(string))
	}
	if len(wantRules) != 0 {
		t.Fatalf("missing configured alert rules: %#v", wantRules)
	}
}

type ctyRawConfigReader struct {
	values map[string]cty.Value
}

func (r *ctyRawConfigReader) GetRawConfigAt(path cty.Path) (cty.Value, diag.Diagnostics) {
	if len(path) != 1 {
		return cty.NullVal(cty.DynamicPseudoType), nil
	}

	attr, ok := path[0].(cty.GetAttrStep)
	if !ok {
		return cty.NullVal(cty.DynamicPseudoType), nil
	}

	value, ok := r.values[attr.Name]
	if !ok {
		return cty.NullVal(cty.DynamicPseudoType), nil
	}
	return value, nil
}

func TestResourceHTTPServerReadRequestMethodStoresAPIValue(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
  "interval": 120,
  "url": "https://www.thousandeyes.com",
  "testId": "test-id",
  "testName": "http server",
  "requestMethod": "post",
  "postBody": ""
}`))
	}))
	defer server.Close()

	d := resourceHTTPServer().Data(&terraform.InstanceState{
		ID: "test-id",
	})
	apiClient := client.NewAPIClient(&client.Configuration{
		AuthToken:  "test-token",
		ServerURL:  server.URL,
		HTTPClient: server.Client(),
		Context:    context.Background(),
	})

	if err := resourceHTTPServerRead(d, apiClient); err != nil {
		t.Fatalf("resourceHTTPServerRead returned error: %v", err)
	}

	if got := d.Get(httpServerRequestMethodField); got != "post" {
		t.Fatalf("expected request_method post, got %v", got)
	}
}

func TestHTTPServerDefaultAlertRulesStablePlanAfterApplyAndRefresh(t *testing.T) {
	const response = `{
        "testId": "http-test-id",
        "testName": "http server",
        "interval": 120,
        "url": "https://www.thousandeyes.com",
        "alertsEnabled": true,
        "requestMethod": "get",
        "agents": [{"agentId": "agent-1", "agentType": "Enterprise"}],
        "alertRules": [{"ruleId": "default-rule-id"}]
    }`
	var creates, reads int
	transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch req.Method {
		case http.MethodPost:
			creates++
			var payload map[string]json.RawMessage
			if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
				return nil, err
			}
			if ruleIDs, exists := payload["alertRules"]; exists {
				return nil, fmt.Errorf("expected omitted alertRules on create, got %s", ruleIDs)
			}
		case http.MethodGet:
			reads++
		default:
			return nil, fmt.Errorf("unexpected method %s", req.Method)
		}
		return jsonResponse(http.StatusOK, response), nil
	})
	apiClient := client.NewAPIClient(&client.Configuration{
		AuthToken: "test-token", ServerURL: "https://api.invalid",
		HTTPClient: &http.Client{Transport: transport}, Context: context.Background(),
	})

	r := resourceHTTPServer()
	config := map[string]interface{}{
		"test_name":      "http server",
		"interval":       120,
		"url":            "https://www.thousandeyes.com",
		"alerts_enabled": true,
		"agents":         []interface{}{"agent-1"},
	}
	data := schema.TestResourceDataRaw(t, r.Schema, config)
	require.NoError(t, r.Create(data, apiClient))
	refreshed := r.Data(data.State())
	require.NoError(t, r.Read(refreshed, apiClient))
	require.Equal(t, 1, creates)
	require.Equal(t, 2, reads)
	require.Equal(t, []interface{}{"default-rule-id"}, refreshed.Get("alert_rules").(*schema.Set).List())

	state := refreshed.State()
	diff, err := r.Diff(context.Background(), state, terraform.NewResourceConfigRaw(config), apiClient)
	require.NoError(t, err)
	if diff != nil {
		for attr := range diff.Attributes {
			require.False(t, strings.HasPrefix(attr, "alert_rules."), "unexpected plan change for %s", attr)
		}
	}

	// An explicitly configured empty set must still plan to clear the rule.
	config["alert_rules"] = []interface{}{}
	diff, err = r.Diff(context.Background(), state, terraform.NewResourceConfigRaw(config), apiClient)
	require.NoError(t, err)
	require.NotNil(t, diff)
	require.Contains(t, diff.Attributes, "alert_rules.#")
	require.Equal(t, "0", diff.Attributes["alert_rules.#"].New)
}

func TestHTTPServerUpdateOmitsAlertRulesAfterEmptyRefresh(t *testing.T) {
	const responseBody = `{
  "interval": 120,
  "url": "https://www.thousandeyes.com",
  "testId": "test-id",
  "testName": "http server",
  "description": "before",
  "alertsEnabled": true,
  "alertRules": []
}`
	const updatedResponseBody = `{
  "interval": 120,
  "url": "https://www.thousandeyes.com",
  "testId": "test-id",
  "testName": "http server",
  "description": "updated",
  "alertsEnabled": true,
  "alertRules": []
}`

	var updatePayload map[string]json.RawMessage
	var updateRequests int
	getResponseBody := responseBody
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.Method {
		case http.MethodGet:
			return jsonResponse(http.StatusOK, getResponseBody), nil
		case http.MethodPut:
			updateRequests++
			if err := json.NewDecoder(r.Body).Decode(&updatePayload); err != nil {
				return nil, fmt.Errorf("failed to decode update request: %w", err)
			}
			getResponseBody = updatedResponseBody
			return jsonResponse(http.StatusOK, updatedResponseBody), nil
		default:
			return jsonResponse(http.StatusMethodNotAllowed, `{}`), nil
		}
	})

	d := resourceHTTPServer().Data(&terraform.InstanceState{
		ID:        "test-id",
		RawConfig: cty.EmptyObjectVal,
		Attributes: map[string]string{
			"test_name":      "http server",
			"description":    "before",
			"url":            "https://www.thousandeyes.com",
			"interval":       "120",
			"alerts_enabled": "true",
			"alert_rules.#":  "0",
		},
	})
	apiClient := client.NewAPIClient(&client.Configuration{
		AuthToken:  "test-token",
		ServerURL:  "https://api.thousandeyes.com",
		HTTPClient: &http.Client{Transport: transport},
		Context:    context.Background(),
	})

	if err := resourceHTTPServerRead(d, apiClient); err != nil {
		t.Fatalf("resourceHTTPServerRead returned error: %v", err)
	}
	alertRules, ok := d.Get("alert_rules").(*schema.Set)
	if !ok {
		t.Fatalf("expected alert_rules to be a set, got %T", d.Get("alert_rules"))
	}
	if alertRules.Len() != 0 {
		t.Fatalf("expected refresh to store no alert rules, got %#v", alertRules.List())
	}

	if err := d.Set("description", "updated"); err != nil {
		t.Fatalf("failed to set unrelated update: %v", err)
	}
	if err := resourceHTTPServerUpdate(d, apiClient); err != nil {
		t.Fatalf("resourceHTTPServerUpdate returned error: %v", err)
	}
	if updateRequests != 1 {
		t.Fatalf("expected one update request, got %d", updateRequests)
	}
	if _, exists := updatePayload["alertRules"]; exists {
		t.Fatalf("expected update request to omit alertRules, got %s", updatePayload["alertRules"])
	}
	var gotDescription string
	if err := json.Unmarshal(updatePayload["description"], &gotDescription); err != nil {
		t.Fatalf("failed to decode update description: %v", err)
	}
	if gotDescription != "updated" {
		t.Fatalf("expected unrelated description update, got %q", gotDescription)
	}
}

func TestHTTPServerGeneratedUpdateSendsRequestMethod(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			t.Fatalf("expected PUT request, got %s", r.Method)
		}
		if r.URL.EscapedPath() != "/tests/http-server/test%2Fid" {
			t.Fatalf("expected escaped update path, got %s", r.URL.EscapedPath())
		}
		if got := r.URL.Query().Get("aid"); got != "aid-123" {
			t.Fatalf("expected aid query param %q, got %q", "aid-123", got)
		}
		if got := r.URL.Query().Get("expand"); got != "agent,monitor" {
			t.Fatalf("expected expand query param %q, got %q", "agent,monitor", got)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Fatalf("expected Content-Type application/json, got %q", got)
		}
		if got := r.Header.Get("Accept"); got != "application/hal+json,application/json,application/problem+json" {
			t.Fatalf("unexpected Accept header %q", got)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Fatalf("unexpected Authorization header %q", got)
		}

		var payload map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatalf("failed to decode request body: %v", err)
		}
		if got := payload["requestMethod"]; got != httpServerRequestMethodPOST {
			t.Fatalf("expected requestMethod %q, got %q", httpServerRequestMethodPOST, got)
		}
		if got := payload["postBody"]; got != "payload" {
			t.Fatalf("expected postBody %q, got %q", "payload", got)
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"testId":"test-id","testName":"http server","url":"https://www.thousandeyes.com","interval":120}`))
	}))
	defer server.Close()

	apiClient := client.NewAPIClient(&client.Configuration{
		AuthToken:  "test-token",
		ServerURL:  server.URL,
		HTTPClient: server.Client(),
		Context:    context.Background(),
	})
	api := (*tests.HTTPServerTestsAPIService)(&apiClient.Common)
	req := api.UpdateHttpServerTest("test/id").HttpServerTestRequest(tests.HttpServerTestRequest{
		PostBody:      getPointer("payload"),
		RequestMethod: tests.REQUESTMETHOD_POST.Ptr(),
	}).Aid("aid-123").Expand([]tests.ExpandTestOptions{
		tests.EXPANDTESTOPTIONS_AGENT,
		tests.EXPANDTESTOPTIONS_MONITOR,
	})

	resp, httpResp, err := req.Execute()
	if err != nil {
		t.Fatalf("generated update request returned error: %v", err)
	}
	if httpResp == nil || httpResp.StatusCode != http.StatusOK {
		t.Fatalf("expected HTTP 200 response, got %#v", httpResp)
	}
	if resp == nil || resp.TestId == nil || *resp.TestId != "test-id" {
		t.Fatalf("expected decoded test response, got %#v", resp)
	}
}

func TestHTTPServerGeneratedCreateSendsRequestMethod(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("expected POST request, got %s", r.Method)
		}
		if r.URL.EscapedPath() != "/tests/http-server" {
			t.Fatalf("expected create path, got %s", r.URL.EscapedPath())
		}
		if got := r.URL.Query().Get("aid"); got != "aid-123" {
			t.Fatalf("expected aid query param %q, got %q", "aid-123", got)
		}
		if got := r.URL.Query().Get("expand"); got != "agent,monitor" {
			t.Fatalf("expected expand query param %q, got %q", "agent,monitor", got)
		}

		var payload map[string]interface{}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatalf("failed to decode request body: %v", err)
		}
		if got := payload["requestMethod"]; got != httpServerRequestMethodGET {
			t.Fatalf("expected requestMethod %q, got %q", httpServerRequestMethodGET, got)
		}
		if got := payload["postBody"]; got != "" {
			t.Fatalf("expected postBody %q, got %q", "", got)
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"testId":"test-id","testName":"http server","url":"https://www.thousandeyes.com","interval":120}`))
	}))
	defer server.Close()

	apiClient := client.NewAPIClient(&client.Configuration{
		AuthToken:  "test-token",
		ServerURL:  server.URL,
		HTTPClient: server.Client(),
		Context:    context.Background(),
	})
	api := (*tests.HTTPServerTestsAPIService)(&apiClient.Common)
	req := api.CreateHttpServerTest().HttpServerTestRequest(tests.HttpServerTestRequest{
		PostBody:      getPointer(""),
		RequestMethod: tests.REQUESTMETHOD_GET.Ptr(),
	}).Aid("aid-123").Expand([]tests.ExpandTestOptions{
		tests.EXPANDTESTOPTIONS_AGENT,
		tests.EXPANDTESTOPTIONS_MONITOR,
	})

	resp, httpResp, err := req.Execute()
	if err != nil {
		t.Fatalf("generated create request returned error: %v", err)
	}
	if httpResp == nil || httpResp.StatusCode != http.StatusOK {
		t.Fatalf("expected HTTP 200 response, got %#v", httpResp)
	}
	if resp == nil || resp.TestId == nil || *resp.TestId != "test-id" {
		t.Fatalf("expected decoded test response, got %#v", resp)
	}
}

func assertHTTPServerRequestMethod(t *testing.T, req *tests.HttpServerTestRequest, want tests.RequestMethod) {
	t.Helper()

	if req.RequestMethod == nil {
		t.Fatalf("expected SDK RequestMethod %q, got nil", want)
	}
	if got := *req.RequestMethod; got != want {
		t.Fatalf("expected SDK RequestMethod %q, got %q", want, got)
	}
}

func assertStringPointer(t *testing.T, got, want *string) {
	t.Helper()

	if want == nil {
		if got != nil {
			t.Fatalf("expected nil string pointer, got %q", *got)
		}
		return
	}
	if got == nil {
		t.Fatalf("expected string pointer %q, got nil", *want)
	}
	if *got != *want {
		t.Fatalf("expected string pointer %q, got %q", *want, *got)
	}
}

func TestAccThousandEyesHTTPServer(t *testing.T) {
	var httpResourceName = "thousandeyes_http_server.test"
	var testCases = []struct {
		name                 string
		createResourceFile   string
		updateResourceFile   string
		resourceName         string
		checkDestroyFunction func(*terraform.State) error
		checkCreateFunc      []resource.TestCheckFunc
		checkUpdateFunc      []resource.TestCheckFunc
		compareAlertRules    bool
	}{
		{
			name:                 "remove_shared_accounts_from_http_server_test",
			createResourceFile:   "acceptance_resources/http_server/shared_with_accounts.tf",
			updateResourceFile:   "acceptance_resources/http_server/shared_with_accounts_removed.tf",
			resourceName:         httpResourceName,
			checkDestroyFunction: testAccCheckDefaultHTTPResourceDestroy,
			checkCreateFunc: []resource.TestCheckFunc{
				resource.TestCheckResourceAttr(httpResourceName, "shared_with_accounts.#", "1"),
			},
			checkUpdateFunc: []resource.TestCheckFunc{
				resource.TestCheckResourceAttr(httpResourceName, "shared_with_accounts.#", "0"),
			},
		},
		{
			name:                 "create_update_delete_http_server_test",
			createResourceFile:   "acceptance_resources/http_server/basic.tf",
			updateResourceFile:   "acceptance_resources/http_server/update.tf",
			resourceName:         httpResourceName,
			checkDestroyFunction: testAccCheckDefaultHTTPResourceDestroy,
			checkCreateFunc: []resource.TestCheckFunc{
				resource.TestCheckResourceAttr(httpResourceName, "url", "https://www.thousandeyes.com"),
				resource.TestCheckResourceAttr(httpResourceName, "test_name", "User Acceptance Test - HTTP"),
				resource.TestCheckResourceAttr(httpResourceName, "interval", "120"),
				resource.TestCheckResourceAttr(httpResourceName, "alerts_enabled", "true"),
				resource.TestCheckResourceAttr(httpResourceName, "alert_rules.#", "2"),
			},
			checkUpdateFunc: []resource.TestCheckFunc{
				resource.TestCheckResourceAttr(httpResourceName, "url", "https://www.thousandeyes.com"),
				resource.TestCheckResourceAttr(httpResourceName, "test_name", "User Acceptance Test - HTTP (Updated)"),
				resource.TestCheckResourceAttr(httpResourceName, "interval", "300"),
				resource.TestCheckResourceAttr(httpResourceName, "alerts_enabled", "true"),
				resource.TestCheckResourceAttr(httpResourceName, "alert_rules.#", "2"),
			},
		},
		{
			name:                 "update_http_server_test_with_omitted_alert_rules",
			createResourceFile:   "acceptance_resources/http_server/alert_rules_omitted.tf",
			updateResourceFile:   "acceptance_resources/http_server/alert_rules_omitted_update.tf",
			resourceName:         httpResourceName,
			checkDestroyFunction: testAccCheckDefaultHTTPResourceDestroy,
			checkCreateFunc: []resource.TestCheckFunc{
				resource.TestCheckResourceAttr(httpResourceName, "alerts_enabled", "true"),
			},
			checkUpdateFunc: []resource.TestCheckFunc{
				resource.TestCheckResourceAttr(httpResourceName, "description", "Updated without explicit alert rules"),
			},
			compareAlertRules: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			createChecks := append([]resource.TestCheckFunc(nil), tc.checkCreateFunc...)
			updateChecks := append([]resource.TestCheckFunc(nil), tc.checkUpdateFunc...)
			if tc.compareAlertRules {
				var createdAlertRules []string
				createChecks = append(createChecks, func(s *terraform.State) error {
					var err error
					createdAlertRules, err = httpServerAlertRuleIDs(s, httpResourceName)
					return err
				})
				updateChecks = append(updateChecks, func(s *terraform.State) error {
					updatedAlertRules, err := httpServerAlertRuleIDs(s, httpResourceName)
					if err != nil {
						return err
					}
					if len(updatedAlertRules) != len(createdAlertRules) {
						return fmt.Errorf("alert rule count changed after update: before=%v after=%v", createdAlertRules, updatedAlertRules)
					}
					for i, ruleID := range createdAlertRules {
						if updatedAlertRules[i] != ruleID {
							return fmt.Errorf("alert rules changed after update: before=%v after=%v", createdAlertRules, updatedAlertRules)
						}
					}
					return nil
				})
			}

			resource.Test(t, resource.TestCase{
				PreCheck:          func() { testAccPreCheck(t) },
				ProviderFactories: providerFactories,
				CheckDestroy:      tc.checkDestroyFunction,
				Steps: []resource.TestStep{
					{
						Config: testAccThousandEyesHTTPServerConfig(tc.createResourceFile),
						Check:  resource.ComposeTestCheckFunc(createChecks...),
					},
					{
						Config: testAccThousandEyesHTTPServerConfig(tc.updateResourceFile),
						Check:  resource.ComposeTestCheckFunc(updateChecks...),
					},
				},
			})
		})
	}
}

func httpServerAlertRuleIDs(s *terraform.State, resourceName string) ([]string, error) {
	resourceState, ok := s.RootModule().Resources[resourceName]
	if !ok || resourceState.Primary == nil {
		return nil, fmt.Errorf("resource %s was not found in Terraform state", resourceName)
	}
	response, err := getHttpServer(resourceState.Primary.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to read HTTP Server test %s: %w", resourceState.Primary.ID, err)
	}
	httpServer, ok := response.(*tests.HttpServerTestResponse)
	if !ok {
		return nil, fmt.Errorf("unexpected response type for HTTP Server test %s: %T", resourceState.Primary.ID, response)
	}

	var ruleIDs []string
	for _, rule := range httpServer.GetAlertRules() {
		if ruleID, ok := rule.GetRuleIdOk(); ok && ruleID != nil && *ruleID != "" {
			ruleIDs = append(ruleIDs, *ruleID)
		}
	}
	sort.Strings(ruleIDs)
	return ruleIDs, nil
}

func testAccCheckDefaultHTTPResourceDestroy(s *terraform.State) error {
	resourceList := []ResourceType{
		{
			ResourceName: "thousandeyes_http_server",
			GetResource: func(id string) (interface{}, error) {
				return getHttpServer(id)
			}},
	}
	return testAccCheckResourceDestroy(resourceList, s)
}

func testAccThousandEyesHTTPServerConfig(testResource string) string {
	content, err := os.ReadFile(testResource)
	if err != nil {
		panic(err)
	}
	return string(content)
}

func getHttpServer(id string) (interface{}, error) {
	api := (*tests.HTTPServerTestsAPIService)(&testClient.Common)
	req := api.GetHttpServerTest(id).Expand(knownExpandTestOptions())
	req = SetAidFromContext(testClient.GetConfig().Context, req)
	resp, _, err := req.Execute()
	return resp, err
}
