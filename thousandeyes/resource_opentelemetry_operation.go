package thousandeyes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
	previewClient "github.com/thousandeyes/thousandeyes-sdk-go/v4/client"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/connectors"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/client"
)

func resourceOpenTelemetryOperation() *schema.Resource {
	return &schema.Resource{
		Description: "Manages the sources, selectors, and filters for an OpenTelemetry operation. Use a connector assignment to attach a destination.",
		Create:      resourceOpenTelemetryOperationCreate,
		Read:        resourceOpenTelemetryOperationRead,
		Update:      resourceOpenTelemetryOperationUpdate,
		Delete:      resourceOpenTelemetryOperationDelete,
		CustomizeDiff: func(_ context.Context, d *schema.ResourceDiff, _ interface{}) error {
			_, err := openTelemetrySettingsFromConfig(d, func(key string) bool {
				return telemetryPlanValueKnown(d, key)
			})
			return err
		},
		Importer: &schema.ResourceImporter{
			StateContext: schema.ImportStatePassthroughContext,
		},
		Schema: map[string]*schema.Schema{
			"name": {
				Type:      schema.TypeString,
				Required:  true,
				StateFunc: func(value interface{}) string { return strings.TrimSpace(value.(string)) },
				ValidateFunc: func(value interface{}, key string) ([]string, []error) {
					length := utf8.RuneCountInString(strings.TrimSpace(value.(string)))
					if length < 1 || length > 255 {
						return nil, []error{fmt.Errorf("%s must be 1 to 255 characters after trimming whitespace", key)}
					}
					return nil, nil
				},
				Description: "Name of the operation.",
			},
			"enabled": {
				Type:        schema.TypeBool,
				Required:    true,
				Description: "Whether the operation is enabled. An unassigned operation does not export data.",
			},
			"signal": {
				Type:         schema.TypeString,
				Required:     true,
				ForceNew:     true,
				ValidateFunc: validation.StringInSlice([]string{"metric", "log", "trace"}, false),
				Description:  "OpenTelemetry signal: `metric`, `log`, or `trace`.",
			},
			"data_model_version": {
				Type:         schema.TypeString,
				Optional:     true,
				Default:      "v2",
				ForceNew:     true,
				ValidateFunc: validation.StringInSlice([]string{"v1", "v2"}, false),
				Description:  "OpenTelemetry data model version. Only metrics support `v1`.",
			},
			"sources": {
				Type:        schema.TypeSet,
				Required:    true,
				MinItems:    1,
				Elem:        &schema.Schema{Type: schema.TypeString},
				Description: "Sources to export. Available sources depend on the signal and data model version.",
			},
			"network_app_synthetics_tests": openTelemetrySelectorSchema("Network and App Synthetics tests selected by test ID or tag ID. Applies to `test-result`, `har`, and `netpath`.", true),
			"endpoint_experience_tests":    openTelemetrySelectorSchema("Endpoint Experience tests selected by test ID or tag ID. Applies to `test-result`.", true),
			"endpoint_agents":              openTelemetrySelectorSchema("Endpoint Agents selected by tag ID. Applies to `local-network`.", false),
			"test_types":                   openTelemetryStringSet("Test types to include for metric and trace operations."),
			"excluded_metrics":             openTelemetryStringSet("Metric names to exclude for the chosen data model version."),
			"excluded_attributes":          openTelemetryStringSet("Attribute names to exclude for the chosen signal and data model version."),
			"status": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "Delivery status of the operation.",
			},
			"last_modified_date": {
				Type:        schema.TypeInt,
				Computed:    true,
				Description: "Last modification time as a Unix timestamp in milliseconds.",
			},
			"link": {
				Type:        schema.TypeString,
				Computed:    true,
				Description: "Self link for the operation.",
			},
		},
	}
}

func openTelemetryStringSet(description string) *schema.Schema {
	return &schema.Schema{
		Type:        schema.TypeSet,
		Optional:    true,
		Elem:        &schema.Schema{Type: schema.TypeString},
		Description: description,
	}
}

func openTelemetrySelectorSchema(description string, allowTestIDs bool) *schema.Schema {
	fields := map[string]*schema.Schema{
		"tag_ids": openTelemetryStringSet("IDs of tags to match."),
	}
	if allowTestIDs {
		fields["test_ids"] = openTelemetryStringSet("IDs of tests to select.")
	}
	return &schema.Schema{
		Type:        schema.TypeList,
		Optional:    true,
		MaxItems:    1,
		Elem:        &schema.Resource{Schema: fields},
		Description: description,
	}
}

func resourceOpenTelemetryOperationCreate(d *schema.ResourceData, m interface{}) error {
	operation, err := buildOpenTelemetryOperation(d)
	if err != nil {
		return err
	}
	apiClient := openTelemetryOperationSDKClient(telemetryCreateClient(m.(*client.APIClient)))
	api := (*connectors.OpenTelemetryOperationsAPIService)(&apiClient.Common)
	req := api.CreateOpenTelemetryOperation().OpenTelemetryOperation(operation)
	result, response, err := SetAidFromContext(apiClient.GetConfig().Context, req).Execute()
	if err != nil {
		return openTelemetryOperationRequestError("create", apiClient.GetConfig().AuthToken, response, err)
	}
	return setOpenTelemetryOperation(d, result)
}

func resourceOpenTelemetryOperationRead(d *schema.ResourceData, m interface{}) error {
	apiClient := openTelemetryOperationSDKClient(m.(*client.APIClient))
	api := (*connectors.OpenTelemetryOperationsAPIService)(&apiClient.Common)
	req := api.GetOpenTelemetryOperation(d.Id())
	result, response, err := SetAidFromContext(apiClient.GetConfig().Context, req).Execute()
	if response != nil && response.StatusCode == http.StatusNotFound {
		d.SetId("")
		return nil
	}
	if err != nil {
		return openTelemetryOperationRequestError("read", apiClient.GetConfig().AuthToken, response, err)
	}
	return setOpenTelemetryOperation(d, result)
}

func resourceOpenTelemetryOperationUpdate(d *schema.ResourceData, m interface{}) error {
	operation, err := buildOpenTelemetryOperation(d)
	if err != nil {
		return err
	}
	apiClient := openTelemetryOperationSDKClient(m.(*client.APIClient))
	api := (*connectors.OpenTelemetryOperationsAPIService)(&apiClient.Common)
	req := api.UpdateOpenTelemetryOperation(d.Id()).OpenTelemetryOperation(operation)
	result, response, err := SetAidFromContext(apiClient.GetConfig().Context, req).Execute()
	if err != nil {
		return openTelemetryOperationRequestError("update", apiClient.GetConfig().AuthToken, response, err)
	}
	return setOpenTelemetryOperation(d, result)
}

func resourceOpenTelemetryOperationDelete(d *schema.ResourceData, m interface{}) error {
	apiClient := openTelemetryOperationSDKClient(m.(*client.APIClient))
	api := (*connectors.OpenTelemetryOperationsAPIService)(&apiClient.Common)
	req := api.DeleteOpenTelemetryOperation(d.Id())
	response, err := SetAidFromContext(apiClient.GetConfig().Context, req).Execute()
	if err != nil && (response == nil || response.StatusCode != http.StatusNotFound) {
		return openTelemetryOperationRequestError("delete", apiClient.GetConfig().AuthToken, response, err)
	}
	d.SetId("")
	return nil
}

func openTelemetryOperationRequestError(action, token string, response *http.Response, err error) error {
	if response == nil || response.StatusCode < http.StatusMultipleChoices {
		if message := redactOpenTelemetryToken(err.Error(), token); message != err.Error() {
			return errors.New(message)
		}
		return err
	}

	message := fmt.Sprintf("could not %s OpenTelemetry operation (HTTP %d %s)", action, response.StatusCode, http.StatusText(response.StatusCode))
	if response.StatusCode != http.StatusBadRequest || response.Body == nil {
		return errors.New(message)
	}

	// The generated SDK restores the response body after decoding. Staging
	// may return either strings or structured validation items in errors.
	defer func() { _ = response.Body.Close() }()
	var problem struct {
		Errors  []json.RawMessage `json:"errors"`
		Detail  string            `json:"detail"`
		Message string            `json:"message"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 64*1024)).Decode(&problem); err != nil {
		return errors.New(message)
	}

	var details []string
	for _, item := range problem.Errors {
		var detail string
		if err := json.Unmarshal(item, &detail); err != nil {
			var fieldError connectors.ValidationErrorItem
			if err := json.Unmarshal(item, &fieldError); err != nil {
				continue
			}
			detail = strings.TrimSpace(strings.Join([]string{fieldError.GetField(), fieldError.GetMessage()}, " "))
		}
		if detail = strings.TrimSpace(detail); detail != "" {
			details = append(details, detail)
		}
	}
	if len(details) == 0 {
		if detail := strings.TrimSpace(problem.Detail); detail != "" {
			details = append(details, detail)
		} else if detail := strings.TrimSpace(problem.Message); detail != "" {
			details = append(details, detail)
		}
	}
	if len(details) > 0 {
		message += ": " + strings.Join(details, "\n")
	}
	return errors.New(redactOpenTelemetryToken(message, token))
}

func redactOpenTelemetryToken(message, token string) string {
	if token == "" {
		return message
	}
	for _, value := range []string{url.QueryEscape(token), url.PathEscape(token), token} {
		message = strings.ReplaceAll(message, value, "[REDACTED]")
	}
	return message
}

// The operation API and the alpha SDK use different names for filter fields.
// Translate at the SDK boundary so the generated client still handles operation
// requests and responses for all supported signal and data model versions.
func openTelemetryOperationSDKClient(apiClient *client.APIClient) *previewClient.APIClient {
	sdkClient := connectorSDKClient(connectorClientWithoutDebug(apiClient))
	httpClient := sdkClient.GetConfig().HTTPClient
	httpClient.Transport = openTelemetryOperationTransport{base: httpClient.Transport}
	return sdkClient
}

type openTelemetryOperationTransport struct {
	base http.RoundTripper
}

func (t openTelemetryOperationTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if (req.Method == http.MethodPost || req.Method == http.MethodPut) && req.Body != nil {
		body, err := readOpenTelemetryOperationBody(req.Body, false)
		if err != nil {
			return nil, err
		}
		req = req.Clone(req.Context())
		req.ContentLength = int64(len(body))
		req.Header.Del("Content-Length")
		req.GetBody = func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(body)), nil
		}
		req.Body = io.NopCloser(bytes.NewReader(body))
	}

	resp, err := t.base.RoundTrip(req)
	if err != nil || resp == nil || resp.Body == nil || req.Method == http.MethodDelete ||
		resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return resp, err
	}

	body, err := readOpenTelemetryOperationBody(resp.Body, true)
	if err != nil {
		return nil, err
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	resp.Header.Del("Content-Length")
	return resp, nil
}

func readOpenTelemetryOperationBody(body io.ReadCloser, toSDK bool) ([]byte, error) {
	payload, err := io.ReadAll(body)
	closeErr := body.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	var operation map[string]json.RawMessage
	if err := json.Unmarshal(payload, &operation); err != nil {
		return payload, nil
	}

	var processors map[string]json.RawMessage
	if err := json.Unmarshal(operation["processors"], &processors); err != nil {
		return payload, nil
	}
	var filter map[string]json.RawMessage
	if err := json.Unmarshal(processors["filter"], &filter); err != nil {
		return payload, nil
	}
	changed := false
	for _, field := range [...]struct{ api, sdk string }{
		{"attributes", "attributesFilter"},
		{"metrics", "metricsFilter"},
		{"testTypes", "testTypesFilter"},
	} {
		from, to := field.sdk, field.api
		if toSDK {
			from, to = to, from
		}
		if value, ok := filter[from]; ok {
			filter[to] = value
			delete(filter, from)
			changed = true
		}
	}
	if !changed {
		return payload, nil
	}
	processors["filter"], err = json.Marshal(filter)
	if err != nil {
		return nil, err
	}
	operation["processors"], err = json.Marshal(processors)
	if err != nil {
		return nil, err
	}
	return json.Marshal(operation)
}

// The SDK wraps the four signal/version models in discriminated unions. These
// fields are shared across the variants and let Terraform use one schema.
type openTelemetryOperationSettings struct {
	Name             string                   `json:"name"`
	Enabled          bool                     `json:"enabled"`
	Signal           string                   `json:"signal"`
	DataModelVersion string                   `json:"dataModelVersion"`
	Input            openTelemetryInput       `json:"input"`
	Processors       *openTelemetryProcessors `json:"processors,omitempty"`
}

type openTelemetryInput struct {
	Sources   []string                `json:"sources"`
	Selectors *openTelemetrySelectors `json:"selectors,omitempty"`
}

type openTelemetrySelectors struct {
	NetworkAppSyntheticsTests *openTelemetrySelector `json:"networkAppSyntheticsTests,omitempty"`
	EndpointExperienceTests   *openTelemetrySelector `json:"endpointExperienceTests,omitempty"`
	EndpointAgents            *openTelemetrySelector `json:"endpointAgents,omitempty"`
}

type openTelemetrySelector struct {
	TestIDs []string `json:"testIds,omitempty"`
	TagIDs  []string `json:"tagIds,omitempty"`
}

type openTelemetryProcessors struct {
	Filter openTelemetryFilter `json:"filter"`
}

type openTelemetryFilter struct {
	TestTypes  *openTelemetryInclusions `json:"testTypesFilter,omitempty"`
	Metrics    *openTelemetryExclusions `json:"metricsFilter,omitempty"`
	Attributes *openTelemetryExclusions `json:"attributesFilter,omitempty"`
}

type openTelemetryInclusions struct {
	Include []string `json:"include"`
}

type openTelemetryExclusions struct {
	Exclude []string `json:"exclude"`
}

func buildOpenTelemetryOperation(d *schema.ResourceData) (connectors.OpenTelemetryOperation, error) {
	var operation connectors.OpenTelemetryOperation
	settings, err := openTelemetrySettingsFromConfig(d, func(string) bool { return true })
	if err != nil {
		return operation, err
	}
	payload, err := json.Marshal(settings)
	if err != nil {
		return operation, err
	}
	// Let the SDK select the native API model using signal and dataModelVersion.
	if err := json.Unmarshal(payload, &operation); err != nil {
		return operation, fmt.Errorf("build OpenTelemetry operation: %w", err)
	}
	return operation, nil
}

func openTelemetrySettingsFromConfig(d interface{ Get(string) interface{} }, known func(string) bool) (openTelemetryOperationSettings, error) {
	stringsFor := func(key string) []string {
		if !known(key) {
			return nil
		}
		return resourceDataStringSet(d.Get(key).(*schema.Set))
	}
	selectorFor := func(key string) *openTelemetrySelector {
		if !known(key) {
			if diff, ok := d.(*schema.ResourceDiff); ok {
				raw := diff.GetRawConfig()
				if raw.IsKnown() && !raw.IsNull() && raw.Type().HasAttribute(key) {
					block := raw.GetAttr(key)
					if block.IsKnown() && !block.IsNull() && block.LengthInt() > 0 {
						// Validate that this selector is applicable even when its IDs are unresolved.
						return &openTelemetrySelector{}
					}
				}
			}
			return nil
		}
		return expandOpenTelemetrySelector(d.Get(key))
	}
	settings := openTelemetryOperationSettings{
		Name:             d.Get("name").(string),
		Enabled:          d.Get("enabled").(bool),
		Signal:           d.Get("signal").(string),
		DataModelVersion: d.Get("data_model_version").(string),
		Input: openTelemetryInput{
			Sources: stringsFor("sources"),
		},
	}

	selectors := openTelemetrySelectors{
		NetworkAppSyntheticsTests: selectorFor("network_app_synthetics_tests"),
		EndpointExperienceTests:   selectorFor("endpoint_experience_tests"),
		EndpointAgents:            selectorFor("endpoint_agents"),
	}
	if selectors != (openTelemetrySelectors{}) {
		settings.Input.Selectors = &selectors
	}
	testTypes := stringsFor("test_types")
	metrics := stringsFor("excluded_metrics")
	attributes := stringsFor("excluded_attributes")
	if err := validateOpenTelemetryOperation(settings, selectors, testTypes, metrics, attributes, known); err != nil {
		return settings, err
	}

	if len(testTypes)+len(metrics)+len(attributes) > 0 {
		var filter openTelemetryFilter
		if len(testTypes) > 0 {
			filter.TestTypes = &openTelemetryInclusions{Include: testTypes}
		}
		if len(metrics) > 0 {
			filter.Metrics = &openTelemetryExclusions{Exclude: metrics}
		}
		if len(attributes) > 0 {
			filter.Attributes = &openTelemetryExclusions{Exclude: attributes}
		}
		settings.Processors = &openTelemetryProcessors{Filter: filter}
	}

	return settings, nil
}

func expandOpenTelemetrySelector(raw interface{}) *openTelemetrySelector {
	blocks := raw.([]interface{})
	if len(blocks) == 0 || blocks[0] == nil {
		return nil
	}
	fields := blocks[0].(map[string]interface{})
	selector := openTelemetrySelector{TagIDs: resourceDataStringSet(fields["tag_ids"].(*schema.Set))}
	if tests, ok := fields["test_ids"].(*schema.Set); ok {
		selector.TestIDs = resourceDataStringSet(tests)
	}
	return &selector
}

func validateOpenTelemetryOperation(settings openTelemetryOperationSettings, selectors openTelemetrySelectors, testTypes, metrics, attributes []string, known func(string) bool) error {
	signalKnown, versionKnown := known("signal"), known("data_model_version")
	variantKnown := signalKnown && versionKnown
	var allowedSources, allowedMetrics, allowedAttributes []string
	switch {
	case !variantKnown:
		// Wait to validate catalog names until both parts of the variant are known.
	case settings.Signal == "metric" && settings.DataModelVersion == "v1":
		allowedSources = enumStrings(connectors.AllowedOpenTelemetryMetricV1SourceEnumValues)
		allowedMetrics = enumStrings(connectors.AllowedV1MetricFilterNameEnumValues)
		allowedAttributes = enumStrings(connectors.AllowedV1MetricAttributeFilterNameEnumValues)
	case settings.Signal == "metric" && settings.DataModelVersion == "v2":
		allowedSources = enumStrings(connectors.AllowedOpenTelemetryMetricV2SourceEnumValues)
		allowedMetrics = enumStrings(connectors.AllowedV2MetricFilterNameEnumValues)
		allowedAttributes = enumStrings(connectors.AllowedV2MetricAttributeFilterNameEnumValues)
	case settings.Signal == "log" && settings.DataModelVersion == "v2":
		allowedSources = enumStrings(connectors.AllowedOpenTelemetryLogV2SourceEnumValues)
		allowedAttributes = enumStrings(connectors.AllowedV2LogAttributeFilterNameEnumValues)
	case settings.Signal == "trace" && settings.DataModelVersion == "v2":
		allowedSources = enumStrings(connectors.AllowedOpenTelemetryTraceV2SourceEnumValues)
		allowedAttributes = enumStrings(connectors.AllowedV2TraceAttributeFilterNameEnumValues)
	default:
		return fmt.Errorf("unsupported OpenTelemetry signal %q and data_model_version %q", settings.Signal, settings.DataModelVersion)
	}
	sourcesKnown := known("sources")
	if sourcesKnown && len(settings.Input.Sources) == 0 {
		return fmt.Errorf("at least one OpenTelemetry source is required")
	}
	var allowedTestTypes []string
	if settings.Signal != "log" {
		allowedTestTypes = enumStrings(connectors.AllowedTestTypeEnumValues)
	}
	for _, field := range []struct {
		name    string
		values  []string
		allowed []string
	}{
		{"sources", settings.Input.Sources, allowedSources},
		{"test_types", testTypes, allowedTestTypes},
		{"excluded_metrics", metrics, allowedMetrics},
		{"excluded_attributes", attributes, allowedAttributes},
	} {
		if !variantKnown && (field.name != "test_types" || !signalKnown) {
			continue
		}
		for _, value := range field.values {
			if value == "unknown" || !slices.Contains(field.allowed, value) {
				return fmt.Errorf("%s value %q is unsupported for OpenTelemetry %s %s", field.name, value, settings.Signal, settings.DataModelVersion)
			}
		}
	}

	for _, group := range []struct {
		field    string
		selector *openTelemetrySelector
	}{
		{"network_app_synthetics_tests", selectors.NetworkAppSyntheticsTests},
		{"endpoint_experience_tests", selectors.EndpointExperienceTests},
		{"endpoint_agents", selectors.EndpointAgents},
	} {
		if group.selector == nil || !known(group.field) {
			continue
		}
		if len(group.selector.TestIDs)+len(group.selector.TagIDs) == 0 {
			return fmt.Errorf("%s must contain at least one ID, or be omitted", group.field)
		}
		blankID := func(id string) bool { return strings.TrimSpace(id) == "" }
		if slices.ContainsFunc(group.selector.TestIDs, blankID) || slices.ContainsFunc(group.selector.TagIDs, blankID) {
			return fmt.Errorf("%s must not contain empty test or tag IDs", group.field)
		}
	}
	if selectors.NetworkAppSyntheticsTests != nil && signalKnown && settings.Signal == "log" {
		return fmt.Errorf("network_app_synthetics_tests is not supported for OpenTelemetry log operations")
	}
	if selectors.EndpointExperienceTests != nil && signalKnown && settings.Signal != "metric" {
		return fmt.Errorf("endpoint_experience_tests is only supported for OpenTelemetry metric operations")
	}
	if selectors.EndpointAgents != nil && ((signalKnown && settings.Signal != "metric") || (versionKnown && settings.DataModelVersion != "v2")) {
		return fmt.Errorf("endpoint_agents is only supported for OpenTelemetry metric v2 operations")
	}

	if !sourcesKnown {
		return nil
	}
	sources := settings.Input.Sources
	hasTestResults := slices.Contains(sources, "test-result")
	if selectors.NetworkAppSyntheticsTests != nil && !hasTestResults && !slices.Contains(sources, "har") && !slices.Contains(sources, "netpath") {
		return fmt.Errorf("network_app_synthetics_tests requires a test-result, har, or netpath source")
	}
	if selectors.EndpointExperienceTests != nil && !hasTestResults {
		return fmt.Errorf("endpoint_experience_tests requires the test-result source")
	}
	if selectors.EndpointAgents != nil && !slices.Contains(sources, "local-network") {
		return fmt.Errorf("endpoint_agents requires the local-network source")
	}
	if hasTestResults && known("network_app_synthetics_tests") && known("endpoint_experience_tests") &&
		selectors.NetworkAppSyntheticsTests == nil && selectors.EndpointExperienceTests == nil {
		return fmt.Errorf("the test-result source requires a test ID or tag ID selector in network_app_synthetics_tests or endpoint_experience_tests")
	}
	return nil
}

func enumStrings[T ~string](values []T) []string {
	result := make([]string, len(values))
	for i, value := range values {
		result[i] = string(value)
	}
	return result
}

func setOpenTelemetryOperation(d *schema.ResourceData, operation *connectors.OpenTelemetryOperation) error {
	if operation == nil || operation.GetActualInstance() == nil {
		return fmt.Errorf("OpenTelemetry operation response did not contain an operation")
	}
	payload, err := json.Marshal(operation)
	if err != nil {
		return err
	}
	var result struct {
		openTelemetryOperationSettings
		ID               string                `json:"id"`
		LastModifiedDate int64                 `json:"lastModifiedDate"`
		Links            *connectors.SelfLinks `json:"_links"`
		Status           string                `json:"status"`
	}
	if err := json.Unmarshal(payload, &result); err != nil {
		return err
	}
	if result.ID == "" {
		return fmt.Errorf("OpenTelemetry operation response did not contain an ID")
	}
	d.SetId(result.ID)

	var selectors openTelemetrySelectors
	if result.Input.Selectors != nil {
		selectors = *result.Input.Selectors
	}
	var filter openTelemetryFilter
	if result.Processors != nil {
		filter = result.Processors.Filter
	}
	var testTypes, metrics, attributes []string
	if filter.TestTypes != nil {
		testTypes = filter.TestTypes.Include
	}
	if filter.Metrics != nil {
		metrics = filter.Metrics.Exclude
	}
	if filter.Attributes != nil {
		attributes = filter.Attributes.Exclude
	}
	var link string
	if result.Links != nil && result.Links.Self != nil {
		link = result.Links.Self.Href
	}

	for key, value := range map[string]interface{}{
		"name":                         result.Name,
		"enabled":                      result.Enabled,
		"signal":                       result.Signal,
		"data_model_version":           result.DataModelVersion,
		"sources":                      result.Input.Sources,
		"network_app_synthetics_tests": flattenOpenTelemetrySelector(selectors.NetworkAppSyntheticsTests),
		"endpoint_experience_tests":    flattenOpenTelemetrySelector(selectors.EndpointExperienceTests),
		"endpoint_agents":              flattenOpenTelemetrySelector(selectors.EndpointAgents),
		"test_types":                   testTypes,
		"excluded_metrics":             metrics,
		"excluded_attributes":          attributes,
		"status":                       result.Status,
		"last_modified_date":           result.LastModifiedDate,
		"link":                         link,
	} {
		if err := d.Set(key, value); err != nil {
			return fmt.Errorf("set OpenTelemetry operation attribute %s: %w", key, err)
		}
	}
	return nil
}

func flattenOpenTelemetrySelector(selector *openTelemetrySelector) []interface{} {
	if selector == nil || len(selector.TestIDs)+len(selector.TagIDs) == 0 {
		return nil
	}
	fields := map[string]interface{}{"tag_ids": selector.TagIDs}
	if len(selector.TestIDs) > 0 {
		fields["test_ids"] = selector.TestIDs
	}
	return []interface{}{fields}
}
