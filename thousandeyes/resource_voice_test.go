package thousandeyes

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"testing"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/require"
	"github.com/thousandeyes/thousandeyes-sdk-go/v3/client"
	"github.com/thousandeyes/thousandeyes-sdk-go/v3/tests"
)

func TestVoicePortCreateUpdateAndRead(t *testing.T) {
	r := resourceRTPStream()
	config := map[string]interface{}{
		"test_name":       "voice test",
		"interval":        120,
		"target_agent_id": "target",
		"agents":          []interface{}{"source"},
	}

	// With no configured port, allow the API to assign one.
	data := schema.TestResourceDataRaw(t, r.Schema, config)
	require.Nil(t, buildRTPStreamStruct(data).Port)

	var requests []int32
	var apiPort int32
	transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method == http.MethodPost || req.Method == http.MethodPut {
			var body tests.VoiceTestRequest
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				return nil, err
			}
			apiPort = body.GetPort()
			requests = append(requests, apiPort)
		}
		body, err := json.Marshal(map[string]interface{}{
			"testId": "voice-id", "testName": "voice test", "interval": 120,
			"targetAgentId": "target", "agents": []map[string]string{{"agentId": "source", "agentType": "Enterprise"}},
			"port": apiPort,
		})
		if err != nil {
			return nil, err
		}
		return jsonResponse(http.StatusOK, string(body)), nil
	})
	apiClient := client.NewAPIClient(&client.Configuration{
		AuthToken: "test-token", ServerURL: "https://api.invalid",
		HTTPClient: &http.Client{Transport: transport}, Context: context.Background(),
	})

	config["port"] = 49153
	data = schema.TestResourceDataRaw(t, r.Schema, config)
	require.NoError(t, r.Create(data, apiClient))
	require.Equal(t, "voice-id", data.Id())
	require.Equal(t, "49153", data.State().Attributes["port"])

	// Start with the prior state plus the newly planned port.
	updated := r.Data(data.State())
	require.NoError(t, updated.Set("port", 49154))
	require.NoError(t, r.Update(updated, apiClient))
	require.Equal(t, []int32{49153, 49154}, requests)
	require.Equal(t, "49154", updated.State().Attributes["port"])

	// A fresh read should also recover the port with no prior port in state.
	refreshed := r.Data(&terraform.InstanceState{ID: "voice-id"})
	require.NoError(t, r.Read(refreshed, apiClient))
	require.Equal(t, "49154", refreshed.State().Attributes["port"])
}

func TestVoiceOmittedPortStablePlanAfterRefresh(t *testing.T) {
	ctx := context.Background()
	r := resourceRTPStream()
	config := map[string]interface{}{
		"test_name":       "voice test",
		"interval":        120,
		"target_agent_id": "target",
		"agents":          []interface{}{"source"},
	}
	data := schema.TestResourceDataRaw(t, r.Schema, config)
	data.SetId("voice-id")
	prior := data.State()
	require.NotContains(t, prior.Attributes, "port")

	transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, http.MethodGet, req.Method)
		require.Equal(t, "/tests/voice/voice-id", req.URL.Path)
		return jsonResponse(http.StatusOK, `{
			"testId": "voice-id",
			"testName": "voice test",
			"interval": 120,
			"targetAgentId": "target",
			"agents": [{"agentId": "source", "agentType": "Enterprise"}],
			"port": 49153
		}`), nil
	})
	apiClient := client.NewAPIClient(&client.Configuration{
		AuthToken:  "test-token",
		ServerURL:  "https://api.invalid",
		HTTPClient: &http.Client{Transport: transport},
		Context:    ctx,
	})

	refreshed, diags := r.RefreshWithoutUpgrade(ctx, prior, apiClient)
	require.False(t, diags.HasError(), "refresh failed: %v", diags)
	require.NotNil(t, refreshed)
	require.Equal(t, "49153", refreshed.Attributes["port"])

	diff, err := r.Diff(ctx, refreshed, terraform.NewResourceConfigRaw(config), apiClient)
	require.NoError(t, err)
	require.True(t, diff.Empty(), "expected an unchanged plan after refresh, got %#v", diff)
}

func TestAccThousandEyesVoice(t *testing.T) {
	var resourceName = "thousandeyes_voice.test"
	var testCases = []struct {
		name                 string
		createResourceFile   string
		updateResourceFile   string
		resourceName         string
		checkDestroyFunction func(*terraform.State) error
		checkCreateFunc      []resource.TestCheckFunc
		checkUpdateFunc      []resource.TestCheckFunc
	}{
		{
			name:                 "create_update_delete_voice_test",
			createResourceFile:   "acceptance_resources/voice/basic.tf",
			updateResourceFile:   "acceptance_resources/voice/update.tf",
			resourceName:         resourceName,
			checkDestroyFunction: testAccCheckVoiceResourceDestroy,
			checkCreateFunc: []resource.TestCheckFunc{
				resource.TestCheckResourceAttr(resourceName, "test_name", "User Acceptance Test - Voice"),
				resource.TestCheckResourceAttr(resourceName, "interval", "120"),
				resource.TestCheckResourceAttr(resourceName, "port", "49153"),
				resource.TestCheckResourceAttr(resourceName, "alerts_enabled", "true"),
				resource.TestCheckResourceAttr(resourceName, "alert_rules.#", "2"),
			},
			checkUpdateFunc: []resource.TestCheckFunc{
				resource.TestCheckResourceAttr(resourceName, "test_name", "User Acceptance Test - Voice (Updated)"),
				resource.TestCheckResourceAttr(resourceName, "interval", "300"),
				resource.TestCheckResourceAttr(resourceName, "port", "49154"),
				resource.TestCheckResourceAttr(resourceName, "alerts_enabled", "true"),
				resource.TestCheckResourceAttr(resourceName, "alert_rules.#", "2"),
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				PreCheck:          func() { testAccPreCheck(t) },
				ProviderFactories: providerFactories,
				CheckDestroy:      tc.checkDestroyFunction,
				Steps: []resource.TestStep{
					{
						Config: testAccThousandEyesVoiceConfig(tc.createResourceFile),
						Check:  resource.ComposeTestCheckFunc(tc.checkCreateFunc...),
					},
					{
						Config: testAccThousandEyesVoiceConfig(tc.updateResourceFile),
						Check:  resource.ComposeTestCheckFunc(tc.checkUpdateFunc...),
					},
				},
			})
		})
	}
	t.Run("update_without_alert_rules", func(t *testing.T) {
		testAccAlertRulesOmitted(t, "thousandeyes_voice.test", "thousandeyes_voice", "voice", getRTPStream)
	})
}

func testAccCheckVoiceResourceDestroy(s *terraform.State) error {
	resourceList := []ResourceType{
		{
			ResourceName: "thousandeyes_voice",
			GetResource: func(id string) (interface{}, error) {
				return getRTPStream(id)
			}},
	}
	return testAccCheckResourceDestroy(resourceList, s)
}

func testAccThousandEyesVoiceConfig(testResource string) string {
	content, err := os.ReadFile(testResource)
	if err != nil {
		panic(err)
	}
	return string(content)
}

func getRTPStream(id string) (interface{}, error) {
	api := (*tests.VoiceTestsAPIService)(&testClient.Common)
	req := api.GetVoiceTest(id).Expand(knownExpandTestOptions())
	req = SetAidFromContext(testClient.GetConfig().Context, req)
	resp, _, err := req.Execute()
	return resp, err
}
