package thousandeyes

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	previewClient "github.com/thousandeyes/thousandeyes-sdk-go/v4/client"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/connectors"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/client"
)

const (
	connectorTypeGeneric       = "generic"
	connectorTypeSplunkHEC     = "splunk-hec"
	connectorTypeOpenTelemetry = "opentelemetry"
	splunkHECTokenAuth         = "splunk-hec-token"
)

func isStreamingConnector(connectorType string) bool {
	return connectorType == connectorTypeSplunkHEC || connectorType == connectorTypeOpenTelemetry
}

func parseConnectorImportID(value string) (connectorType, connectorID string, err error) {
	connectorType, connectorID, hasType := strings.Cut(value, "/")
	if !hasType {
		connectorType, connectorID = connectorTypeGeneric, value
	}
	if connectorID == "" || strings.Contains(connectorID, "/") {
		return "", "", fmt.Errorf("connector import requires an ID or a type/ID pair")
	}
	return connectorType, connectorID, nil
}

func resourceConnectorImport(_ context.Context, d *schema.ResourceData, _ interface{}) ([]*schema.ResourceData, error) {
	connectorType, connectorID, err := parseConnectorImportID(d.Id())
	if err != nil {
		return nil, err
	}
	if connectorType != connectorTypeGeneric && !isStreamingConnector(connectorType) {
		return nil, fmt.Errorf("unsupported connector import type %q", connectorType)
	}
	if err := d.Set("type", connectorType); err != nil {
		return nil, err
	}
	d.SetId(connectorID)
	return []*schema.ResourceData{d}, nil
}

type connectorSDKTransport struct {
	client *client.APIClient
}

func (transport connectorSDKTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport.client.CallAPI(req)
}

// The v4 preview supplies the streaming API models. The v5 provider client
// owns the HTTP transport, including redirects, timeouts, and retries.
func connectorSDKClient(apiClient *client.APIClient) *previewClient.APIClient {
	config := apiClient.GetConfig()
	return previewClient.NewAPIClient(&previewClient.Configuration{
		UserAgent: config.UserAgent,
		ServerURL: config.ServerURL,
		AuthToken: config.AuthToken,
		Context:   config.Context,
		Retry:     &previewClient.RetryConfig{Disabled: true},
		HTTPClient: &http.Client{
			Transport: connectorSDKTransport{client: apiClient},
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	})
}

func telemetryCreateClient(apiClient *client.APIClient) *client.APIClient {
	// The server may have saved the resource before a POST failed. Replaying
	// the request could create a second resource that Terraform cannot track.
	config := *apiClient.GetConfig()
	config.Retry = &client.RetryConfig{Disabled: true}
	return client.NewAPIClient(&config)
}

func writeStreamingConnector(d *schema.ResourceData, apiClient *client.APIClient, create bool) error {
	ctx := apiClient.GetConfig().Context
	connectorType := d.Get("type").(string)
	target := d.Get("target").(string)
	transport := d.Get("transport").(string)
	auth := firstAuthMap(d.Get("authentication").([]interface{}))
	headers := d.Get("headers").([]interface{})
	if err := validateStreamingConnector(d, func(string) bool { return true }, create); err != nil {
		return err
	}
	name := d.Get("name").(string)
	action := "update"
	if create {
		action = "create"
		apiClient = telemetryCreateClient(apiClient)
	}
	sdkClient := connectorSDKClient(apiClient)

	switch connectorType {
	case connectorTypeSplunkHEC:
		request := connectors.SplunkHecConnector{
			Type:   connectors.SPLUNKHECCONNECTORTYPE_SPLUNK_HEC,
			Name:   name,
			Target: target,
			Authentication: connectors.SplunkHecTokenAuthentication{
				Type:  splunkHECTokenAuth,
				Token: getAuthString(auth, "token"),
			},
			Source:     optionalConnectorString(d, "source"),
			SourceType: optionalConnectorString(d, "source_type"),
			Index:      optionalConnectorString(d, "index"),
		}
		api := (*connectors.SplunkHECConnectorsAPIService)(&sdkClient.Common)
		var resp *connectors.SplunkHecConnector
		var response *http.Response
		var err error
		if create {
			req := api.CreateSplunkHecConnector().SplunkHecConnector(request)
			resp, response, err = SetAidFromContext(ctx, req).Execute()
		} else {
			req := api.UpdateSplunkHecConnector(d.Id()).SplunkHecConnector(request)
			resp, response, err = SetAidFromContext(ctx, req).Execute()
		}
		if err != nil {
			return connectorRequestError(action, response, err)
		}
		if err := recordStreamingConnectorID(d, resp.GetId(), create); err != nil {
			return err
		}
		return setSplunkHECConnectorData(d, resp)
	case connectorTypeOpenTelemetry:
		request := connectors.OpenTelemetryConnector{
			Type:           connectors.OPENTELEMETRYCONNECTORTYPE_OPENTELEMETRY,
			Name:           name,
			Target:         target,
			Transport:      connectors.OpenTelemetryTransport(transport),
			Authentication: expandOpenTelemetryAuthentication(auth),
			Headers:        expandHeaders(headers),
		}
		api := (*connectors.OpenTelemetryConnectorsAPIService)(&sdkClient.Common)
		var resp *connectors.OpenTelemetryConnector
		var response *http.Response
		var err error
		if create {
			req := api.CreateOpenTelemetryConnector().OpenTelemetryConnector(request)
			resp, response, err = SetAidFromContext(ctx, req).Execute()
		} else {
			req := api.UpdateOpenTelemetryConnector(d.Id()).OpenTelemetryConnector(request)
			resp, response, err = SetAidFromContext(ctx, req).Execute()
		}
		if err != nil {
			return connectorRequestError(action, response, err)
		}
		if err := recordStreamingConnectorID(d, resp.GetId(), create); err != nil {
			return err
		}
		return setOpenTelemetryConnectorData(d, resp)
	default:
		return fmt.Errorf("unsupported streaming connector type %q", connectorType)
	}
}

// Use the write response so that a lagging GET cannot discard a successful create.
func recordStreamingConnectorID(d *schema.ResourceData, id string, create bool) error {
	if !create {
		return nil
	}
	if id == "" {
		return fmt.Errorf("create connector response missing ID")
	}
	d.SetId(id)
	return nil
}

func telemetryPlanValueKnown(d *schema.ResourceDiff, key string) bool {
	raw := d.GetRawConfig()
	if !raw.IsKnown() || !d.NewValueKnown(key) {
		return false
	}
	return raw.IsNull() || !raw.Type().HasAttribute(key) || raw.GetAttr(key).IsWhollyKnown()
}

func validateStreamingConnector(d interface{ Get(string) interface{} }, known func(string) bool, create bool) error {
	connectorType := d.Get("type").(string)
	transport := ""
	transportKnown := known("transport")
	if transportKnown {
		transport = d.Get("transport").(string)
	}
	if known("target") {
		if err := validateStreamingConnectorTarget(d.Get("target").(string), transport); err != nil {
			return err
		}
	}
	switch connectorType {
	case connectorTypeSplunkHEC:
		if transport != "" || (known("headers") && len(d.Get("headers").([]interface{})) != 0) {
			return fmt.Errorf("connectors of type splunk-hec do not accept transport or headers")
		}
		if !known("authentication") {
			return nil
		}
		auth := firstAuthMap(d.Get("authentication").([]interface{}))
		token := getAuthString(auth, "token")
		if getAuthString(auth, "type") != splunkHECTokenAuth || token == "" {
			return fmt.Errorf("connectors of type splunk-hec require splunk-hec-token authentication with a token")
		}
		if create && shouldFallbackAuthField(token) {
			return fmt.Errorf("creating a Splunk HEC connector requires an unmasked token")
		}
		return nil
	case connectorTypeOpenTelemetry:
		if transportKnown && transport != "http" && transport != "grpc" {
			return fmt.Errorf("OpenTelemetry connectors require transport http or grpc")
		}
		if known("headers") {
			for index, header := range d.Get("headers").([]interface{}) {
				if header.(map[string]interface{})["value"].(string) == "" {
					return fmt.Errorf("OpenTelemetry headers[%d].value must not be empty", index)
				}
			}
		}
		if known("authentication") {
			return validateOpenTelemetryAuthentication(firstAuthMap(d.Get("authentication").([]interface{})))
		}
		return nil
	default:
		return fmt.Errorf("unsupported streaming connector type %q", connectorType)
	}
}

func optionalConnectorString(d *schema.ResourceData, field string) *string {
	value, ok := d.GetOk(field)
	if !ok {
		return nil
	}
	return getPointer(value.(string))
}

func validateStreamingConnectorTarget(target, transport string) error {
	parsed, ok := parseConnectorHTTPSURL(target)
	if !ok {
		return fmt.Errorf("streaming connector target must be an HTTPS URL without credentials or a fragment")
	}
	if transport == "grpc" && (parsed.Path != "" || parsed.RawQuery != "" || parsed.ForceQuery) {
		return fmt.Errorf("gRPC connector target must contain only a host and optional port")
	}
	return nil
}

func parseConnectorHTTPSURL(raw string) (*url.URL, bool) {
	parsed, err := url.Parse(raw)
	return parsed, err == nil && parsed.Scheme == "https" && parsed.Hostname() != "" && parsed.User == nil && !strings.Contains(raw, "#")
}

func validateKnownOpenTelemetryHeaderValues(d *schema.ResourceDiff) error {
	raw := d.GetRawConfig()
	if !raw.IsKnown() || raw.IsNull() || !raw.Type().HasAttribute("headers") {
		return nil
	}
	headers := raw.GetAttr("headers")
	if !headers.IsKnown() || headers.IsNull() {
		return nil
	}
	for index := range headers.LengthInt() {
		header := headers.Index(cty.NumberIntVal(int64(index)))
		if !header.IsKnown() || header.IsNull() {
			continue
		}
		value := header.GetAttr("value")
		if value.IsKnown() && (value.IsNull() || value.AsString() == "") {
			return fmt.Errorf("OpenTelemetry headers[%d].value must not be empty", index)
		}
	}
	return nil
}

func validateKnownOpenTelemetryAuthentication(d *schema.ResourceDiff) error {
	raw := d.GetRawConfig()
	if !raw.IsKnown() || raw.IsNull() || !raw.Type().HasAttribute("authentication") {
		return nil
	}
	auth := raw.GetAttr("authentication")
	if !auth.IsKnown() || auth.IsNull() || auth.LengthInt() == 0 {
		return nil
	}
	block := auth.Index(cty.NumberIntVal(0))
	if !block.IsKnown() || block.IsNull() {
		return nil
	}
	kind := block.GetAttr("type")
	if !kind.IsKnown() || kind.IsNull() {
		return nil
	}
	return validateOpenTelemetryAuthenticationFields(kind.AsString(), func(key string) (string, bool) {
		value := block.GetAttr(key)
		if !value.IsKnown() {
			return "", false
		}
		if value.IsNull() {
			return "", true
		}
		return value.AsString(), true
	})
}

func validateOpenTelemetryTokenURL(tokenURL string) error {
	if _, ok := parseConnectorHTTPSURL(tokenURL); !ok {
		return fmt.Errorf("oauth_token_url must be an HTTPS URL without embedded credentials or a fragment")
	}
	return nil
}

func validateOpenTelemetryAuthentication(auth map[string]interface{}) error {
	if auth == nil {
		return nil
	}
	return validateOpenTelemetryAuthenticationFields(getAuthString(auth, "type"), func(key string) (string, bool) {
		return getAuthString(auth, key), true
	})
}

func validateOpenTelemetryAuthenticationFields(authType string, field func(string) (string, bool)) error {
	var required []string
	switch authType {
	case "basic":
		required = []string{"username", "password"}
	case "bearer-token":
		required = []string{"token"}
	case "oauth-client-credentials":
		required = []string{"oauth_client_id", "oauth_client_secret", "oauth_token_url"}
	default:
		return fmt.Errorf("OpenTelemetry authentication must use basic, bearer-token, or oauth-client-credentials")
	}
	for _, key := range required {
		if value, known := field(key); known && value == "" {
			return fmt.Errorf("authentication.type %q requires %s", authType, key)
		}
	}
	if authType == "oauth-client-credentials" {
		if value, known := field("oauth_token_url"); known {
			return validateOpenTelemetryTokenURL(value)
		}
	}
	return nil
}

func expandOpenTelemetryAuthentication(auth map[string]interface{}) *connectors.OpenTelemetryConnectorAuthentication {
	generic := expandAuthentication(auth)
	if generic == nil {
		return nil
	}
	return &connectors.OpenTelemetryConnectorAuthentication{
		BasicAuthentication:                  generic.BasicAuthentication,
		BearerTokenAuthentication:            generic.BearerTokenAuthentication,
		OauthClientCredentialsAuthentication: generic.OauthClientCredentialsAuthentication,
	}
}

func readStreamingConnector(d *schema.ResourceData, apiClient *previewClient.APIClient) error {
	ctx := apiClient.GetConfig().Context
	connectorType := d.Get("type").(string)
	var httpResp *http.Response
	var err error

	switch connectorType {
	case connectorTypeSplunkHEC:
		api := (*connectors.SplunkHECConnectorsAPIService)(&apiClient.Common)
		var resp *connectors.SplunkHecConnector
		resp, httpResp, err = SetAidFromContext(ctx, api.GetSplunkHecConnector(d.Id())).Execute()
		if err == nil {
			return setSplunkHECConnectorData(d, resp)
		}
	case connectorTypeOpenTelemetry:
		api := (*connectors.OpenTelemetryConnectorsAPIService)(&apiClient.Common)
		var resp *connectors.OpenTelemetryConnector
		resp, httpResp, err = SetAidFromContext(ctx, api.GetOpenTelemetryConnector(d.Id())).Execute()
		if err == nil {
			return setOpenTelemetryConnectorData(d, resp)
		}
	default:
		return fmt.Errorf("unsupported streaming connector type %q", connectorType)
	}
	if httpResp != nil && httpResp.StatusCode == http.StatusNotFound {
		d.SetId("")
		return nil
	}
	return connectorRequestError("read", httpResp, err)
}

func setSplunkHECConnectorData(d *schema.ResourceData, resp *connectors.SplunkHecConnector) error {
	if resp == nil {
		return fmt.Errorf("received nil response for Splunk HEC connector")
	}
	token := resp.Authentication.Token
	prior := firstAuthMap(d.Get("authentication").([]interface{}))
	if configuredToken := getAuthString(prior, "token"); shouldFallbackAuthField(token) && configuredToken != "" {
		token = configuredToken
	}
	if err := setConnectorResourceData(d, &connectors.GenericConnector{
		Name: resp.Name, Target: resp.Target, Type: connectors.ConnectorType(resp.Type),
		LastModifiedDate: resp.LastModifiedDate,
	}); err != nil {
		return err
	}
	for name, value := range map[string]interface{}{
		"source":      resp.GetSource(),
		"source_type": resp.GetSourceType(),
		"index":       resp.GetIndex(),
		"authentication": []interface{}{map[string]interface{}{
			"type": splunkHECTokenAuth, "token": token,
		}},
	} {
		if err := d.Set(name, value); err != nil {
			return err
		}
	}
	return nil
}

func setOpenTelemetryConnectorData(d *schema.ResourceData, resp *connectors.OpenTelemetryConnector) error {
	if resp == nil {
		return fmt.Errorf("OpenTelemetry connector response is nil")
	}
	var auth *connectors.GenericConnectorAuth
	if a := resp.Authentication; a != nil {
		auth = &connectors.GenericConnectorAuth{
			BasicAuthentication:                  a.BasicAuthentication,
			BearerTokenAuthentication:            a.BearerTokenAuthentication,
			OauthClientCredentialsAuthentication: a.OauthClientCredentialsAuthentication,
		}
	}
	if err := setConnectorResourceData(d, &connectors.GenericConnector{
		Name: resp.Name, Target: resp.Target, Type: connectors.ConnectorType(resp.Type),
		LastModifiedDate: resp.LastModifiedDate, Headers: resp.Headers, Authentication: auth,
	}); err != nil {
		return err
	}
	return d.Set("transport", string(resp.Transport))
}

func flattenOpenTelemetryConnectorHeaders(headers []connectors.Header, prior []interface{}) []interface{} {
	priorByName := make(map[string][]string)
	for _, raw := range prior {
		header, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		name, _ := header["name"].(string)
		value, _ := header["value"].(string)
		priorByName[name] = append(priorByName[name], value)
	}

	counts := make(map[string]int)
	for _, header := range headers {
		counts[header.Name]++
	}
	for name, previous := range priorByName {
		if len(previous) != counts[name] {
			// A changed count makes it ambiguous which stored value belongs to which occurrence.
			delete(priorByName, name)
		}
	}

	out := make([]interface{}, 0, len(headers))
	for _, header := range headers {
		if previous := priorByName[header.Name]; len(previous) > 0 {
			priorByName[header.Name] = previous[1:]
			if header.Value != "" && shouldFallbackAuthField(header.Value) {
				header.Value = previous[0]
			}
		}
		out = append(out, map[string]interface{}{"name": header.Name, "value": header.Value})
	}
	return out
}

func deleteStreamingConnector(d *schema.ResourceData, apiClient *previewClient.APIClient) error {
	ctx := apiClient.GetConfig().Context
	var resp *http.Response
	var err error
	switch connectorType := d.Get("type").(string); connectorType {
	case connectorTypeSplunkHEC:
		api := (*connectors.SplunkHECConnectorsAPIService)(&apiClient.Common)
		resp, err = SetAidFromContext(ctx, api.DeleteSplunkHecConnector(d.Id())).Execute()
	case connectorTypeOpenTelemetry:
		api := (*connectors.OpenTelemetryConnectorsAPIService)(&apiClient.Common)
		resp, err = SetAidFromContext(ctx, api.DeleteOpenTelemetryConnector(d.Id())).Execute()
	default:
		return fmt.Errorf("unsupported streaming connector type %q", connectorType)
	}
	if err != nil && (resp == nil || resp.StatusCode != http.StatusNotFound) {
		return connectorRequestError("delete", resp, err)
	}
	d.SetId("")
	return nil
}
