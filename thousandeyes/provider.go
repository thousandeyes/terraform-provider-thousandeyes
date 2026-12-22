package thousandeyes

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/hashicorp/terraform-plugin-sdk/v2/diag"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/thousandeyes/thousandeyes-sdk-go/v5/client"
)

type accountGroupIdKeyType string

const accountGroupIdKey accountGroupIdKeyType = "aid"

func New() func() *schema.Provider {
	return func() *schema.Provider {
		return Provider()
	}
}

// Provider for module
func Provider() *schema.Provider {
	return &schema.Provider{
		Schema: map[string]*schema.Schema{
			"token": {
				Type:        schema.TypeString,
				Required:    true,
				DefaultFunc: schema.EnvDefaultFunc("TE_TOKEN", nil),
				Description: "The ThousandEyes organization's authentication token.",
			},
			"account_group_id": {
				Type:        schema.TypeString,
				Optional:    true,
				DefaultFunc: schema.EnvDefaultFunc("TE_AID", nil),
				Description: "The ThousandEyes account group's unique ID.",
			},
			"timeout": {
				Type:        schema.TypeInt,
				Optional:    true,
				DefaultFunc: schema.EnvDefaultFunc("TE_TIMEOUT", 0),
				Description: "The timeout value.",
			},
			"api_endpoint": {
				Type:        schema.TypeString,
				Optional:    true,
				DefaultFunc: schema.EnvDefaultFunc("TE_API_ENDPOINT", "https://api.thousandeyes.com/v7"),
				Description: "The ThousandEyes API Endpoint's URL. Defaults to: https://api.thousandeyes.com/v7 . This is the only API version supported by this provider.",
			},
			"api_sdk_logs_enabled": {
				Type:        schema.TypeBool,
				Optional:    true,
				DefaultFunc: schema.EnvDefaultFunc("TE_API_SDK_LOGS", false),
				Description: "Enable the API SDK logs.",
			},
		},
		ResourcesMap: map[string]*schema.Resource{
			"thousandeyes_alert_rule":                                resourceAlertRule(),
			"thousandeyes_alert_suppression_window_test_association": resourceAlertSuppressionWindowTestAssociation(),
			"thousandeyes_endpoint_http_server":                      resourceEndpointHTTPServer(),
			"thousandeyes_endpoint_agent_to_server_dynamic":          resourceEndpointAgentToServerDynamic(),
			"thousandeyes_http_server":                               resourceHTTPServer(),
			"thousandeyes_page_load":                                 resourcePageLoad(),
			"thousandeyes_agent_to_server":                           resourceAgentToServer(),
			"thousandeyes_web_transaction":                           resourceWebTransaction(),
			"thousandeyes_agent_to_agent":                            resourceAgentToAgent(),
			"thousandeyes_dns_server":                                resourceDNSServer(),
			"thousandeyes_bgp":                                       resourceBGP(),
			"thousandeyes_dnssec":                                    resourceDNSSec(),
			"thousandeyes_dns_trace":                                 resourceDNSTrace(),
			"thousandeyes_ftp_server":                                resourceFTPServer(),
			"thousandeyes_sip_server":                                resourceSIPServer(),
			"thousandeyes_voice":                                     resourceRTPStream(),
			"thousandeyes_api":                                       resourceAPI(),
			"thousandeyes_tag":                                       resourceTag(),
			"thousandeyes_tag_assignment":                            resourceTagAssignment(),
			"thousandeyes_account_group":                             resourceAccountGroup(),
			"thousandeyes_user":                                      resourceUser(),
			"thousandeyes_role":                                      resourceRole(),
			"thousandeyes_connector":                                 resourceConnector(),
			"thousandeyes_connector_assignment":                      resourceConnectorAssignment(),
			"thousandeyes_panorama_connector":                        resourcePanoramaConnector(),
			"thousandeyes_conjur_connector":                          resourceConjurConnector(),
			"thousandeyes_credential_vault_operation":                resourceCredentialVaultOperation(),
			"thousandeyes_operation_connector_assignment":            resourceOperationConnectorAssignment(),
			"thousandeyes_webhook_operation":                         resourceWebhookOperation(),
			"thousandeyes_dashboard":                                 resourceDashboard(),
			"thousandeyes_endpoint_agent":                            resourceEndpointAgent(),
			"thousandeyes_endpoint_agent_to_server":                  resourceEndpointAgentToServer(),
		},
		DataSourcesMap: map[string]*schema.Resource{
			"thousandeyes_account_group":            dataSourceThousandeyesAccountGroup(),
			"thousandeyes_agent":                    dataSourceThousandeyesAgent(),
			"thousandeyes_bgp_monitor":              dataSourceThousandeyesBGPMonitor(),
			"thousandeyes_alert_rule":               dataSourceThousandeyesAlertRule(),
			"thousandeyes_alert_suppression_window": dataSourceThousandEyesAlertSuppressionWindow(),
			"thousandeyes_permission":               dataSourceThousandeyesPermission(),
			"thousandeyes_dashboard_filter":         dataSourceThousandeyesDashboardFilter(),
			"thousandeyes_endpoint_agent":           dataSourceThousandeyesEndpointAgent(),
			"thousandeyes_test":                     dataSourceThousandeyesCeaTest(),
			"thousandeyes_endpoint_scheduled_test":  dataSourceThousandeyesEndpointScheduledTest(),
			"thousandeyes_endpoint_dynamic_test":    dataSourceThousandeyesEndpointDynamicTest(),
			"thousandeyes_tag":                      dataSourceThousandEyesTag(),
		},
		ConfigureContextFunc: providerConfigureWithContext,
	}
}

func providerConfigureWithContext(_ context.Context, d *schema.ResourceData) (interface{}, diag.Diagnostics) {
	log.Println("[INFO] Initializing ThousandEyes client")

	// set AID to context
	ctx := context.WithValue(context.Background(), accountGroupIdKey, d.Get("account_group_id").(string))

	configuration := &client.Configuration{
		AuthToken: d.Get("token").(string),
		Debug:     d.Get("api_sdk_logs_enabled").(bool),
		UserAgent: "ThousandEyes Terraform Provider",
		ServerURL: d.Get("api_endpoint").(string),
		HTTPClient: &http.Client{
			Timeout:   time.Second * time.Duration(d.Get("timeout").(int)),
			Transport: panoramaConnectorAuthResponseTransport{base: http.DefaultTransport},
		},
		Context: ctx,
	}

	apiClient := client.NewAPIClient(configuration)
	return apiClient, nil
}
