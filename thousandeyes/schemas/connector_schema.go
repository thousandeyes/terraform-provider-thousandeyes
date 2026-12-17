package schemas

import (
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/validation"
)

const splunkHECDefaultSource = "ThousandEyesOTel"

func suppressOmittedSplunkDefault(_, old, new string, _ *schema.ResourceData) bool {
	return new == "" && old == splunkHECDefaultSource
}

var ConnectorSchema = map[string]*schema.Schema{
	"id": {
		Type:        schema.TypeString,
		Description: "The unique identifier of the connector.",
		Computed:    true,
	},
	"name": {
		Type:        schema.TypeString,
		Description: "The name of the connector.",
		Required:    true,
	},
	"target": {
		Type:        schema.TypeString,
		Description: "The URL where notifications or telemetry are sent.",
		Required:    true,
	},
	"type": {
		Type:        schema.TypeString,
		Description: "The connector type: generic, splunk-hec, or opentelemetry.",
		Optional:    true,
		Default:     "generic",
		ForceNew:    true,
		ValidateFunc: validation.StringInSlice([]string{
			"generic",
			"splunk-hec",
			"opentelemetry",
		}, false),
	},
	"transport": {
		Type:         schema.TypeString,
		Description:  "The OpenTelemetry transport: http or grpc. Required for OpenTelemetry connectors.",
		Optional:     true,
		ValidateFunc: validation.StringInSlice([]string{"http", "grpc"}, false),
	},
	"source": {
		Type:             schema.TypeString,
		Description:      "The event source for a Splunk HEC connector. Defaults to ThousandEyesOTel when omitted.",
		Optional:         true,
		DiffSuppressFunc: suppressOmittedSplunkDefault,
	},
	"source_type": {
		Type:             schema.TypeString,
		Description:      "The event source type for a Splunk HEC connector. Defaults to ThousandEyesOTel when omitted.",
		Optional:         true,
		DiffSuppressFunc: suppressOmittedSplunkDefault,
	},
	"index": {
		Type:        schema.TypeString,
		Description: "The destination index for a Splunk HEC connector. Omit to use the receiver default.",
		Optional:    true,
	},
	"headers": {
		Type:        schema.TypeList,
		Description: "Custom headers for generic and OpenTelemetry connectors.",
		Optional:    true,
		Sensitive:   true,
		Elem: &schema.Resource{
			Schema: map[string]*schema.Schema{
				"name": {
					Type:        schema.TypeString,
					Description: "The header name.",
					Required:    true,
				},
				"value": {
					Type:        schema.TypeString,
					Description: "The header value. Note: values are obfuscated in responses.",
					Required:    true,
					Sensitive:   true,
				},
			},
		},
	},
	"authentication": {
		Type:        schema.TypeList,
		Description: "Authentication configuration for the connector.",
		Optional:    true,
		MaxItems:    1,
		Elem: &schema.Resource{
			Schema: map[string]*schema.Schema{
				"type": {
					Type:        schema.TypeString,
					Description: "The authentication type. OpenTelemetry supports basic, bearer-token and oauth-client-credentials. Splunk HEC requires splunk-hec-token.",
					Required:    true,
					ValidateFunc: validation.StringInSlice([]string{
						"basic",
						"bearer-token",
						"oauth-client-credentials",
						"oauth-auth-code",
						"other-token",
						"splunk-hec-token",
					}, false),
				},
				"username": {
					Type:        schema.TypeString,
					Description: "Username for basic authentication.",
					Optional:    true,
				},
				"password": {
					Type:        schema.TypeString,
					Description: "Password for basic authentication.",
					Optional:    true,
					Sensitive:   true,
				},
				"token": {
					Type:        schema.TypeString,
					Description: "Token for bearer-token, other-token, OAuth, or Splunk HEC authentication.",
					Optional:    true,
					Sensitive:   true,
				},
				"oauth_client_id": {
					Type:        schema.TypeString,
					Description: "OAuth client ID for OAuth authentication.",
					Optional:    true,
				},
				"oauth_client_secret": {
					Type:        schema.TypeString,
					Description: "OAuth client secret for OAuth authentication.",
					Optional:    true,
					Sensitive:   true,
				},
				"oauth_token_url": {
					Type:        schema.TypeString,
					Description: "OAuth token URL for OAuth authentication. OpenTelemetry connectors require HTTPS without embedded credentials or a fragment.",
					Optional:    true,
				},
				"oauth_scope": {
					Type:        schema.TypeString,
					Description: "Space-separated scopes for OAuth client credentials authentication.",
					Optional:    true,
				},
				"oauth_auth_url": {
					Type:        schema.TypeString,
					Description: "OAuth authorization URL for OAuth auth-code authentication.",
					Optional:    true,
				},
				"code": {
					Type:        schema.TypeString,
					Description: "OAuth authorization code for OAuth auth-code authentication.",
					Optional:    true,
					Sensitive:   true,
				},
				"redirect_uri": {
					Type:        schema.TypeString,
					Description: "OAuth redirect URI for OAuth auth-code authentication.",
					Optional:    true,
				},
				"refresh_token": {
					Type:        schema.TypeString,
					Description: "OAuth refresh token for OAuth auth-code authentication.",
					Optional:    true,
					Sensitive:   true,
				},
			},
		},
	},
	"last_modified_date": {
		Type:        schema.TypeString,
		Description: "The date when the connector was last modified.",
		Computed:    true,
	},
}
