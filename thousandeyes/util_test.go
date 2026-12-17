package thousandeyes

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/go-cty/cty"
	"github.com/thousandeyes/terraform-provider-thousandeyes/thousandeyes/schemas"

	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/acctest"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/resource"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/hashicorp/terraform-plugin-sdk/v2/terraform"
	"github.com/stretchr/testify/require"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/administrative"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/alerts"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/tags"
	"github.com/thousandeyes/thousandeyes-sdk-go/v4/tests"
)

func getReferenceData(schemaData map[string]*schema.Schema, attrs map[string]string) *schema.ResourceData {
	referenceResource := schema.Resource{
		Schema: schemaData,
	}
	referenceState := terraform.InstanceState{
		ID:         "testState",
		Attributes: attrs,
	}

	return referenceResource.Data(&referenceState)
}

func TestResourceBuildStruct(t *testing.T) {
	prefix := "8.19.2.2/19"
	cmpStruct := tests.BgpTestRequest{
		Prefix: prefix,
	}
	newStruct := tests.BgpTestRequest{}
	attrs := map[string]string{
		"prefix": "8.19.2.2/19",
	}
	d := getReferenceData(schemas.CommonSchema, attrs)
	ResourceBuildStruct(d, &newStruct)

	if newStruct.Prefix != cmpStruct.Prefix {
		t.Error("Building resource did not assign struct field correctly.")
	}

	t.Run("shared accounts", func(t *testing.T) {
		builders := []struct {
			name     string
			resource *schema.Resource
			create   func(*schema.ResourceData) interface{}
			update   func(*schema.ResourceData) interface{}
		}{
			{"API", resourceAPI(), sharingBuilder(buildAPITestStruct), sharingBuilder(buildAPITestStruct)},
			{"HTTP server", resourceHTTPServer(), sharingBuilder(buildHTTPServerStruct), sharingBuilder(buildHTTPServerStruct)},
			{"Agent to agent", resourceAgentToAgent(), sharingBuilder(buildAgentAgentStruct), sharingBuilder(buildAgentAgentStruct)},
			{"Agent to server", resourceAgentToServer(), sharingBuilder(buildAgentServerStruct), sharingBuilder(buildAgentServerUpdateStruct)},
			{"BGP", resourceBGP(), sharingBuilder(buildBGPStruct), sharingBuilder(buildUpdateBGPStruct)},
			{"DNS server", resourceDNSServer(), sharingBuilder(buildDNSServerStruct), sharingBuilder(buildDNSServerStruct)},
			{"DNS trace", resourceDNSTrace(), sharingBuilder(buildDNSTraceStruct), sharingBuilder(buildDNSTraceStruct)},
			{"DNSSEC", resourceDNSSec(), sharingBuilder(buildDNSSecStruct), sharingBuilder(buildDNSSecStruct)},
			{"FTP server", resourceFTPServer(), sharingBuilder(buildFTPServerStruct), sharingBuilder(buildFTPServerStruct)},
			{"Page load", resourcePageLoad(), sharingBuilder(buildPageLoadStruct), sharingBuilder(buildPageLoadStruct)},
			{"SIP server", resourceSIPServer(), sharingBuilder(buildSIPServerStruct), sharingBuilder(buildSIPServerStruct)},
			{"Voice", resourceRTPStream(), sharingBuilder(buildRTPStreamStruct), sharingBuilder(buildRTPStreamStruct)},
			{"Web transaction", resourceWebTransaction(), sharingBuilder(buildWebTransactionStruct), sharingBuilder(buildWebTransactionStruct)},
		}
		for _, builder := range builders {
			t.Run(builder.name, func(t *testing.T) {
				for _, tc := range []struct {
					name       string
					update     bool
					oldShares  []interface{}
					configured bool
					newShares  interface{}
					want       []string // nil means the JSON key must be absent, not null or [].
				}{
					{name: "create omitted"},
					{name: "create null", configured: true},
					{name: "create empty", configured: true, newShares: []interface{}{}},
					{name: "create shared", configured: true, newShares: []interface{}{"107980"}, want: []string{"107980"}},
					{name: "update omitted after empty refresh", update: true},
					{name: "update unchanged null", update: true, configured: true},
					{name: "update unchanged empty", update: true, configured: true, newShares: []interface{}{}},
					{name: "update unchanged shares", update: true, oldShares: []interface{}{"107980"}, configured: true, newShares: []interface{}{"107980"}},
					{name: "update reordered shares", update: true, oldShares: []interface{}{"107980", "107981"}, configured: true, newShares: []interface{}{"107981", "107980"}},
					{name: "update add shares", update: true, configured: true, newShares: []interface{}{"107980"}, want: []string{"107980"}},
					{name: "update replace shares", update: true, oldShares: []interface{}{"107980"}, configured: true, newShares: []interface{}{"107981"}, want: []string{"107981"}},
					{name: "update remove one share", update: true, oldShares: []interface{}{"107980", "107981"}, configured: true, newShares: []interface{}{"107981"}, want: []string{"107981"}},
					{name: "update clear shares", update: true, oldShares: []interface{}{"107980"}, configured: true, newShares: []interface{}{}, want: []string{}},
					{name: "update remove attribute", update: true, oldShares: []interface{}{"107980"}, want: []string{}},
					{name: "update null removes shares", update: true, oldShares: []interface{}{"107980"}, configured: true, want: []string{}},
				} {
					t.Run(tc.name, func(t *testing.T) {
						config := sharingTestConfig(builder.resource)
						var state *terraform.InstanceState
						build := builder.create
						if tc.update {
							prior := schema.TestResourceDataRaw(t, builder.resource.Schema, config)
							prior.SetId("test-id")
							// Refresh records even an empty set after filtering the owning account.
							require.NoError(t, prior.Set("shared_with_accounts", tc.oldShares))
							state = prior.State()
							config["test_name"] = "updated test"
							build = builder.update
						}
						if tc.configured {
							config["shared_with_accounts"] = tc.newShares
						}
						// A real SDK diff distinguishes a present empty state from a planned removal.
						diff, err := builder.resource.Diff(context.Background(), state, terraform.NewResourceConfigRaw(config), nil)
						require.NoError(t, err)
						d, err := schema.InternalMap(builder.resource.Schema).Data(state, diff)
						require.NoError(t, err)
						payload, err := json.Marshal(build(d))
						require.NoError(t, err)
						var object map[string]json.RawMessage
						require.NoError(t, json.Unmarshal(payload, &object))
						shares, present := object["sharedWithAccounts"]
						if tc.want == nil {
							require.False(t, present, "unexpected sharedWithAccounts: %s", shares)
							return
						}
						require.True(t, present, "expected sharing update in %s", payload)
						require.NotEqual(t, "null", string(shares))
						var got []string
						require.NoError(t, json.Unmarshal(shares, &got))
						require.ElementsMatch(t, tc.want, got)
					})
				}
			})
		}
	})
}

func TestResourceBuildersHandleAlertRules(t *testing.T) {
	builders := []struct {
		name     string
		resource *schema.Resource
		build    func(*schema.ResourceData) interface{}
	}{
		{"API", resourceAPI(), sharingBuilder(buildAPITestStruct)},
		{"Agent to agent", resourceAgentToAgent(), sharingBuilder(buildAgentAgentStruct)},
		{"Agent to server create", resourceAgentToServer(), sharingBuilder(buildAgentServerStruct)},
		{"Agent to server update", resourceAgentToServer(), sharingBuilder(buildAgentServerUpdateStruct)},
		{"BGP create", resourceBGP(), sharingBuilder(buildBGPStruct)},
		{"BGP update", resourceBGP(), sharingBuilder(buildUpdateBGPStruct)},
		{"DNS server", resourceDNSServer(), sharingBuilder(buildDNSServerStruct)},
		{"DNS trace", resourceDNSTrace(), sharingBuilder(buildDNSTraceStruct)},
		{"DNSSEC", resourceDNSSec(), sharingBuilder(buildDNSSecStruct)},
		{"FTP server", resourceFTPServer(), sharingBuilder(buildFTPServerStruct)},
		{"HTTP server", resourceHTTPServer(), sharingBuilder(buildHTTPServerStruct)},
		{"Page load", resourcePageLoad(), sharingBuilder(buildPageLoadStruct)},
		{"SIP server", resourceSIPServer(), sharingBuilder(buildSIPServerStruct)},
		{"Voice", resourceRTPStream(), sharingBuilder(buildRTPStreamStruct)},
		{"Web transaction", resourceWebTransaction(), sharingBuilder(buildWebTransactionStruct)},
	}

	testCases := []struct {
		name           string
		configured     bool
		alertRules     interface{}
		refreshedRules []interface{}
		rawConfig      cty.Value
		wantPresent    bool
		wantRules      []string
	}{
		{name: "omitted after empty refresh", rawConfig: cty.EmptyObjectVal},
		{name: "omitted after non-empty refresh", refreshedRules: []interface{}{"rule-1", "rule-2"}, rawConfig: cty.EmptyObjectVal},
		{
			name:       "null after empty refresh",
			configured: true,
			alertRules: nil,
			rawConfig: cty.ObjectVal(map[string]cty.Value{
				"alert_rules": cty.NullVal(cty.Set(cty.String)),
			}),
		},
		{
			name:        "configured empty rules",
			configured:  true,
			alertRules:  []interface{}{},
			rawConfig:   cty.ObjectVal(map[string]cty.Value{"alert_rules": cty.SetValEmpty(cty.String)}),
			wantPresent: true,
			wantRules:   []string{},
		},
		{
			name:        "configured rules",
			configured:  true,
			alertRules:  []interface{}{"rule-1", "rule-2"},
			rawConfig:   cty.ObjectVal(map[string]cty.Value{"alert_rules": cty.SetVal([]cty.Value{cty.StringVal("rule-1"), cty.StringVal("rule-2")})}),
			wantPresent: true,
			wantRules:   []string{"rule-1", "rule-2"},
		},
	}

	for _, builder := range builders {
		t.Run(builder.name, func(t *testing.T) {
			require.Contains(t, builder.resource.Schema, "alert_rules")
			for _, tc := range testCases {
				t.Run(tc.name, func(t *testing.T) {
					config := sharingTestConfig(builder.resource)
					if tc.configured {
						config["alert_rules"] = tc.alertRules
					}
					data := schema.TestResourceDataRaw(t, builder.resource.Schema, config)
					data.SetId("test-id")
					if tc.refreshedRules != nil {
						require.NoError(t, data.Set("alert_rules", tc.refreshedRules))
					} else if len(tc.wantRules) == 0 {
						require.NoError(t, data.Set("alert_rules", []interface{}{}))
					}
					state := data.State()
					state.RawConfig = tc.rawConfig
					d := builder.resource.Data(state)

					payload, err := json.Marshal(builder.build(d))
					require.NoError(t, err)
					var request map[string]json.RawMessage
					require.NoError(t, json.Unmarshal(payload, &request))

					alertRules, present := request["alertRules"]
					require.Equal(t, tc.wantPresent, present, "request payload: %s", payload)
					if !present {
						return
					}

					var gotRules []string
					require.NoError(t, json.Unmarshal(alertRules, &gotRules))
					require.ElementsMatch(t, tc.wantRules, gotRules)
				})
			}
		})
	}
}

func TestTestResourceBuildersApplyAgentInterfacesToAgents(t *testing.T) {
	type buildResult struct {
		agents  []tests.TestAgentWithSourceIpRequest
		payload []byte
	}

	testCases := []struct {
		name     string
		resource *schema.Resource
		build    func(*schema.ResourceData) buildResult
	}{
		{
			name:     "HTTP server",
			resource: resourceHTTPServer(),
			build: func(d *schema.ResourceData) buildResult {
				req := buildHTTPServerStruct(d)
				payload, err := json.Marshal(req)
				if err != nil {
					t.Fatalf("failed to marshal HTTP server request: %v", err)
				}
				return buildResult{req.Agents, payload}
			},
		},
		{
			name:     "agent to agent",
			resource: resourceAgentToAgent(),
			build: func(d *schema.ResourceData) buildResult {
				req := buildAgentAgentStruct(d)
				payload, err := json.Marshal(req)
				if err != nil {
					t.Fatalf("failed to marshal agent-to-agent request: %v", err)
				}
				return buildResult{req.Agents, payload}
			},
		},
		{
			name:     "agent to server",
			resource: resourceAgentToServer(),
			build: func(d *schema.ResourceData) buildResult {
				req := buildAgentServerStruct(d)
				payload, err := json.Marshal(req)
				if err != nil {
					t.Fatalf("failed to marshal agent-to-server request: %v", err)
				}
				return buildResult{req.Agents, payload}
			},
		},
		{
			name:     "FTP server",
			resource: resourceFTPServer(),
			build: func(d *schema.ResourceData) buildResult {
				req := buildFTPServerStruct(d)
				payload, err := json.Marshal(req)
				if err != nil {
					t.Fatalf("failed to marshal FTP server request: %v", err)
				}
				return buildResult{req.Agents, payload}
			},
		},
		{
			name:     "SIP server",
			resource: resourceSIPServer(),
			build: func(d *schema.ResourceData) buildResult {
				req := buildSIPServerStruct(d)
				payload, err := json.Marshal(req)
				if err != nil {
					t.Fatalf("failed to marshal SIP server request: %v", err)
				}
				return buildResult{req.Agents, payload}
			},
		},
		{
			name:     "voice",
			resource: resourceRTPStream(),
			build: func(d *schema.ResourceData) buildResult {
				req := buildRTPStreamStruct(d)
				payload, err := json.Marshal(req)
				if err != nil {
					t.Fatalf("failed to marshal voice request: %v", err)
				}
				return buildResult{req.Agents, payload}
			},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			d := schema.TestResourceDataRaw(t, tc.resource.Schema, map[string]interface{}{
				"agents": []interface{}{"agent-1", "agent-2", "agent-with-default-interface"},
				"agent_interfaces": []interface{}{
					map[string]interface{}{"agent_id": "agent-1", "ip_address": "192.0.2.1"},
					map[string]interface{}{"agent_id": "agent-2", "ip_address": "192.0.2.2"},
					map[string]interface{}{"agent_id": "unassigned-agent", "ip_address": "192.0.2.3"},
					map[string]interface{}{"agent_id": "incomplete-agent"},
				},
			})

			result := tc.build(d)

			var payload map[string]interface{}
			if err := json.Unmarshal(result.payload, &payload); err != nil {
				t.Fatalf("failed to unmarshal request payload: %v", err)
			}
			if _, ok := payload["agentInterfaces"]; ok {
				t.Fatalf("request contains legacy top-level agentInterfaces: %s", result.payload)
			}

			agentsByID := make(map[string]tests.TestAgentWithSourceIpRequest, len(result.agents))
			for _, agent := range result.agents {
				agentsByID[agent.AgentId] = agent
			}
			if len(agentsByID) != 3 {
				t.Fatalf("expected 3 assigned agents, got %#v", result.agents)
			}
			assertStringPointer(t, agentsByID["agent-1"].SourceIpAddress, getPointer("192.0.2.1"))
			assertStringPointer(t, agentsByID["agent-2"].SourceIpAddress, getPointer("192.0.2.2"))
			if got := agentsByID["agent-with-default-interface"].SourceIpAddress; got != nil {
				t.Fatalf("expected unmatched agent source IP to be nil, got %q", *got)
			}
			if _, ok := agentsByID["unassigned-agent"]; ok {
				t.Fatal("agent_interfaces must not add agents that are not assigned through agents")
			}
		})
	}
}

func TestResourceReadBuildsAgentInterfacesFromResponseAgents(t *testing.T) {
	d := schema.TestResourceDataRaw(t, resourceHTTPServer().Schema, map[string]interface{}{})
	remote := tests.NewHttpServerTestResponse(tests.TESTINTERVAL__60, "https://example.com")
	remote.Agents = []tests.TestAgentResponse{
		{
			AgentType:       tests.CLOUDENTERPRISEAGENTTYPE_ENTERPRISE,
			AgentId:         getPointer("agent-1"),
			SourceIpAddress: getPointer("192.0.2.1"),
		},
		{
			AgentType: tests.CLOUDENTERPRISEAGENTTYPE_ENTERPRISE,
			AgentId:   getPointer("agent-with-default-interface"),
		},
	}

	if err := ResourceRead(context.Background(), d, remote); err != nil {
		t.Fatalf("ResourceRead returned error: %v", err)
	}

	agents := d.Get("agents").(*schema.Set)
	agentIDs := make(map[string]bool, agents.Len())
	for _, agentID := range agents.List() {
		agentIDs[agentID.(string)] = true
	}
	if !reflect.DeepEqual(agentIDs, map[string]bool{"agent-1": true, "agent-with-default-interface": true}) {
		t.Fatalf("unexpected agents state: %#v", agents.List())
	}

	interfaces := d.Get("agent_interfaces").(*schema.Set)
	if interfaces.Len() != 1 {
		t.Fatalf("expected one agent interface, got %#v", interfaces.List())
	}
	got := interfaces.List()[0].(map[string]interface{})
	if got["agent_id"] != "agent-1" || got["ip_address"] != "192.0.2.1" {
		t.Fatalf("unexpected agent interface state: %#v", got)
	}
}

func TestAgentInterfacesRemainScopedToExistingResources(t *testing.T) {
	supported := map[string]*schema.Resource{
		"HTTP server":     resourceHTTPServer(),
		"agent to agent":  resourceAgentToAgent(),
		"agent to server": resourceAgentToServer(),
		"FTP server":      resourceFTPServer(),
		"SIP server":      resourceSIPServer(),
		"voice":           resourceRTPStream(),
	}
	unsupported := map[string]*schema.Resource{
		"page load":       resourcePageLoad(),
		"web transaction": resourceWebTransaction(),
		"API":             resourceAPI(),
		"DNS server":      resourceDNSServer(),
		"DNS trace":       resourceDNSTrace(),
		"DNSSEC":          resourceDNSSec(),
	}

	for name, resource := range supported {
		t.Run(name+" supports agent interfaces", func(t *testing.T) {
			if _, ok := resource.Schema["agent_interfaces"]; !ok {
				t.Fatal("resource should expose agent_interfaces")
			}
		})
	}
	for name, resource := range unsupported {
		t.Run(name+" does not expose agent interfaces", func(t *testing.T) {
			if _, ok := resource.Schema["agent_interfaces"]; ok {
				t.Fatal("resource should not expose agent_interfaces")
			}
		})
	}
}

func TestResourceReadPageLoadChromiumTrack(t *testing.T) {
	d := schema.TestResourceDataRaw(t, resourcePageLoad().Schema, map[string]interface{}{})
	remote := &tests.PageLoadTestResponse{}
	remote.SetChromiumTrack(tests.TESTCHROMIUMTRACK_LATEST)

	if err := ResourceRead(context.Background(), d, remote); err != nil {
		t.Fatalf("ResourceRead returned error: %v", err)
	}

	if got := d.Get("chromium_track"); got != "latest" {
		t.Fatalf("unexpected chromium_track state: got %q want %q", got, "latest")
	}
}

func TestResourceBuildPageLoadChromiumTrack(t *testing.T) {
	d := schema.TestResourceDataRaw(t, resourcePageLoad().Schema, map[string]interface{}{
		"chromium_track": "latest",
	})
	request := buildPageLoadStruct(d)

	if request.ChromiumTrack == nil || *request.ChromiumTrack != tests.TESTCHROMIUMTRACK_LATEST {
		t.Fatalf("unexpected ChromiumTrack request value: %#v", request.ChromiumTrack)
	}
}

func TestChromiumTrackIsScopedToBrowserTests(t *testing.T) {
	supported := map[string]*schema.Resource{
		"page load":       resourcePageLoad(),
		"web transaction": resourceWebTransaction(),
	}
	for name, resource := range supported {
		t.Run(name, func(t *testing.T) {
			if _, ok := resource.Schema["chromium_track"]; !ok {
				t.Fatal("resource should expose chromium_track")
			}
		})
	}

	if _, ok := resourceHTTPServer().Schema["chromium_track"]; ok {
		t.Fatal("HTTP server resource should not expose chromium_track")
	}
}

func TestResourceReadWebTransactionFlagCollectConsoleLogs(t *testing.T) {
	d := schema.TestResourceDataRaw(t, resourceWebTransaction().Schema, map[string]interface{}{})
	remote := &tests.WebTransactionTestResponse{}
	remote.SetFlagCollectConsoleLogs(true)

	if err := ResourceRead(context.Background(), d, remote); err != nil {
		t.Fatalf("ResourceRead returned error: %v", err)
	}

	if got := d.Get("flag_collect_console_logs"); got != true {
		t.Fatalf("unexpected flag_collect_console_logs state: got %#v want true", got)
	}
}

func TestResourceBuildWebTransactionFlagCollectConsoleLogs(t *testing.T) {
	d := schema.TestResourceDataRaw(t, resourceWebTransaction().Schema, map[string]interface{}{
		"flag_collect_console_logs": true,
	})
	request := buildWebTransactionStruct(d)

	if request.FlagCollectConsoleLogs == nil || !*request.FlagCollectConsoleLogs {
		t.Fatalf("unexpected FlagCollectConsoleLogs request value: %#v", request.FlagCollectConsoleLogs)
	}
}

func TestFlagCollectConsoleLogsIsScopedToWebTransaction(t *testing.T) {
	if _, ok := resourceWebTransaction().Schema["flag_collect_console_logs"]; !ok {
		t.Fatal("Web Transaction resource should expose flag_collect_console_logs")
	}

	unsupported := map[string]*schema.Resource{
		"page load":   resourcePageLoad(),
		"HTTP server": resourceHTTPServer(),
	}
	for name, resource := range unsupported {
		t.Run(name, func(t *testing.T) {
			if _, ok := resource.Schema["flag_collect_console_logs"]; ok {
				t.Fatal("resource should not expose flag_collect_console_logs")
			}
		})
	}
}

func TestResourceRead(t *testing.T) {
	prefix := "8.19.2.2/19"
	attrs := map[string]string{}
	d := getReferenceData(schemas.CommonSchema, attrs)
	remoteResource := tests.BgpTestResponse{
		Prefix: prefix,
	}
	err := ResourceRead(context.TODO(), d, &remoteResource)
	if err != nil {
		t.Errorf("Setting resource data returned error: %+v", err.Error())
	}
	if d.Get("prefix") != remoteResource.Prefix {
		t.Errorf("Reading resource did not assign resource data correctly.\nStruct is %+v\nResource is %+v", remoteResource, d.State().Attributes)
	}
}

func TestResourceReadIgnoresAdditiveSDKFieldsOnRefresh(t *testing.T) {
	type testReference struct {
		TestID string `json:"testId"`
	}
	remote := struct {
		Name          string          `json:"name"`
		FutureSetting string          `json:"futureSetting"`
		DownloadLimit string          `json:"downloadLimit"`
		ID            string          `json:"id"`
		Tests         []testReference `json:"tests"`
	}{
		Name:          "retained name",
		FutureSetting: "new SDK field",
		DownloadLimit: "unlimited",
		ID:            "sdk-id",
		Tests:         []testReference{{TestID: "test-1"}},
	}
	r := &schema.Resource{
		Schema: map[string]*schema.Schema{
			"name": {Type: schema.TypeString, Required: true},
			"test_ids": {
				Type:     schema.TypeSet,
				Computed: true,
				Elem:     &schema.Schema{Type: schema.TypeString},
			},
		},
		Read: func(d *schema.ResourceData, _ interface{}) error {
			return ResourceRead(context.Background(), d, &remote)
		},
	}
	configuredName := remote.Name
	config := map[string]interface{}{"name": configuredName}
	prior := schema.TestResourceDataRaw(t, r.Schema, config)
	prior.SetId("resource-1")
	state := prior.State()
	// Terraform Core includes its implicit ID in the raw state type.
	state.RawState = cty.ObjectVal(map[string]cty.Value{
		"id":       cty.StringVal(state.ID),
		"name":     cty.StringVal(remote.Name),
		"test_ids": cty.NullVal(cty.Set(cty.String)),
	})

	refreshed, diags := r.RefreshWithoutUpgrade(context.Background(), state, nil)
	require.False(t, diags.HasError(), "refresh failed: %v", diags)
	require.NotNil(t, refreshed)
	require.Equal(t, "resource-1", refreshed.ID)
	require.Equal(t, remote.Name, refreshed.Attributes["name"])
	require.NotContains(t, refreshed.Attributes, "future_setting")
	require.NotContains(t, refreshed.Attributes, "download_limit")
	require.Equal(t, []interface{}{"test-1"}, r.Data(refreshed).Get("test_ids").(*schema.Set).List())

	diff, err := r.Diff(context.Background(), refreshed, terraform.NewResourceConfigRaw(config), nil)
	require.NoError(t, err)
	require.True(t, diff == nil || diff.Empty(), "expected an unchanged plan, got %v", diff)

	remote.Name = "name changed outside Terraform"
	remote.FutureSetting = "changed extra SDK field"
	drifted, diags := r.RefreshWithoutUpgrade(context.Background(), refreshed, nil)
	require.False(t, diags.HasError(), "refresh with drift failed: %v", diags)
	require.NotNil(t, drifted)
	require.Equal(t, remote.Name, drifted.Attributes["name"])
	require.NotContains(t, drifted.Attributes, "future_setting")

	diff, err = r.Diff(context.Background(), drifted, terraform.NewResourceConfigRaw(config), nil)
	require.NoError(t, err)
	require.NotNil(t, diff)
	require.Len(t, diff.Attributes, 1)
	require.Contains(t, diff.Attributes, "name")
	require.Equal(t, remote.Name, diff.Attributes["name"].Old)
	require.Equal(t, configuredName, diff.Attributes["name"].New)
}

func TestResourceReadIgnoresAdditiveSDKNestedFields(t *testing.T) {
	type option struct {
		Enabled       bool      `json:"enabled"`
		FutureSetting string    `json:"futureSetting"`
		FutureValues  []*string `json:"futureValues"`
	}
	type settings struct {
		Options    []option          `json:"options"`
		Headers    map[string]string `json:"headers"`
		FutureFlag bool              `json:"futureFlag"`
	}
	remote := struct {
		Settings []settings `json:"settings"`
	}{
		Settings: []settings{{
			Options: []option{{
				FutureSetting: "new nested field",
				FutureValues:  []*string{nil},
			}},
			Headers:    map[string]string{"X-Custom": "keep this map entry"},
			FutureFlag: true,
		}},
	}
	r := &schema.Resource{
		Schema: map[string]*schema.Schema{
			"settings": {
				Type:     schema.TypeList,
				Computed: true,
				Elem: &schema.Resource{Schema: map[string]*schema.Schema{
					"options": {
						Type:     schema.TypeSet,
						Required: true,
						Elem: &schema.Resource{Schema: map[string]*schema.Schema{
							"enabled": {Type: schema.TypeBool, Required: true},
						}},
					},
					"headers": {Type: schema.TypeMap, Required: true, Elem: &schema.Schema{Type: schema.TypeString}},
				}},
			},
		},
	}
	d := r.Data(&terraform.InstanceState{ID: "resource-1"})

	require.NoError(t, ResourceRead(context.Background(), d, &remote))
	got := d.Get("settings").([]interface{})[0].(map[string]interface{})
	require.NotContains(t, got, "future_flag")
	require.Equal(t, map[string]interface{}{"X-Custom": "keep this map entry"}, got["headers"])
	require.Equal(t, []interface{}{map[string]interface{}{"enabled": false}}, got["options"].(*schema.Set).List())
}

func TestResourceReadStillRejectsInvalidManagedField(t *testing.T) {
	resourceSchema := map[string]*schema.Schema{
		"download_limit": {Type: schema.TypeInt, Computed: true},
	}
	remote := struct {
		DownloadLimit string `json:"downloadLimit"`
	}{DownloadLimit: "unlimited"}

	d := getReferenceData(resourceSchema, nil)
	require.ErrorContains(t, ResourceRead(context.Background(), d, &remote), "invalid syntax")
}

func TestResourceReadPreservesSIPCredentialMappings(t *testing.T) {
	d := getReferenceData(resourceSIPServer().Schema, nil)
	remote := tests.NewSipServerTestResponse(tests.TESTINTERVAL__60, 5060)
	remote.AuthUser = getPointer("auth-user")
	remote.SipRegistrar = getPointer("sip.example.com")

	require.NoError(t, ResourceRead(context.Background(), d, remote))
	block := d.Get("target_sip_credentials").(*schema.Set).List()[0].(map[string]interface{})
	require.Equal(t, "auth-user", block["auth_user"])
	require.Equal(t, "sip.example.com", block["sip_registrar"])
	require.Equal(t, 5060, block["port"])
}

func TestResourceReadIgnoresResponseTagsWithoutSchemaField(t *testing.T) {
	type tagResponse struct {
		Id string `json:"id,omitempty"`
	}
	type testResponse struct {
		Prefix string        `json:"prefix,omitempty"`
		Tags   []tagResponse `json:"tags,omitempty"`
	}

	prefix := "8.19.2.2/19"
	d := getReferenceData(schemas.CommonSchema, map[string]string{})
	remoteResource := testResponse{
		Prefix: prefix,
		Tags: []tagResponse{
			{Id: "tag-1"},
		},
	}

	if err := ResourceRead(context.TODO(), d, &remoteResource); err != nil {
		t.Fatalf("ResourceRead returned error: %v", err)
	}
	if d.Get("prefix") != prefix {
		t.Fatalf("expected prefix %q in state, got %#v", prefix, d.Get("prefix"))
	}
}

func TestResourceReadIgnoresResponseVaultCredentialsWithoutSchemaField(t *testing.T) {
	type vaultCredentialResponse struct {
		Id string `json:"id,omitempty"`
	}
	type testResponse struct {
		Prefix           string                    `json:"prefix,omitempty"`
		VaultCredentials []vaultCredentialResponse `json:"vaultCredentials,omitempty"`
	}

	prefix := "8.19.2.2/19"
	d := getReferenceData(schemas.CommonSchema, map[string]string{})
	remoteResource := testResponse{
		Prefix: prefix,
		VaultCredentials: []vaultCredentialResponse{
			{Id: "vault-credential-1"},
		},
	}

	if err := ResourceRead(context.TODO(), d, &remoteResource); err != nil {
		t.Fatalf("ResourceRead returned error: %v", err)
	}
	if d.Get("prefix") != prefix {
		t.Fatalf("expected prefix %q in state, got %#v", prefix, d.Get("prefix"))
	}
	if _, ok := d.State().Attributes["vault_credentials"]; ok {
		t.Fatalf("vault_credentials should not be written to state: %#v", d.State().Attributes)
	}
}

func TestResourceReadHTTPServerOAuthState(t *testing.T) {
	d := getReferenceData(resourceHTTPServer().Schema, map[string]string{})

	remoteResource := tests.NewHttpServerTestResponse(tests.TESTINTERVAL__60, "https://www.thousandeyes.com")
	testURL := "https://auth.example.com/oauth/token"
	header := "Authorization: Basic test-client"
	username := "oauth-user"
	oauth := tests.NewOAuth()
	oauth.TestUrl = &testURL
	oauth.Headers = &header
	oauth.Username = &username
	setOAuthNamedStringField(t, oauth, "RequestMethod", "get")
	setOAuthNamedStringField(t, oauth, "AuthType", "basic")
	remoteResource.OAuth = oauth

	if err := ResourceRead(context.TODO(), d, remoteResource); err != nil {
		t.Fatalf("ResourceRead returned error: %v", err)
	}

	oauthSet, ok := d.Get("oauth").(*schema.Set)
	if !ok {
		t.Fatalf("expected oauth state to be stored as *schema.Set, got %#v", d.Get("oauth"))
	}
	if oauthSet.Len() != 1 {
		t.Fatalf("expected a single oauth block, got %d", oauthSet.Len())
	}

	oauthState := oauthSet.List()[0].(map[string]interface{})
	if oauthState["test_url"] != testURL {
		t.Fatalf("unexpected oauth test_url: got %#v want %q", oauthState["test_url"], testURL)
	}
	if oauthState["headers"] != header {
		t.Fatalf("unexpected oauth headers: got %#v want %q", oauthState["headers"], header)
	}
	if oauthState["username"] != username {
		t.Fatalf("unexpected oauth username: got %#v want %q", oauthState["username"], username)
	}
	if oauthState["auth_type"] != "basic" {
		t.Fatalf("unexpected oauth auth_type: got %#v want %q", oauthState["auth_type"], "basic")
	}
}

func TestResourceReadHTTPServerEmptyOAuth(t *testing.T) {
	d := getReferenceData(resourceHTTPServer().Schema, map[string]string{})

	remoteResource := tests.NewHttpServerTestResponse(tests.TESTINTERVAL__60, "https://www.thousandeyes.com")
	remoteResource.OAuth = &tests.OAuth{}

	if err := ResourceRead(context.TODO(), d, remoteResource); err != nil {
		t.Fatalf("ResourceRead returned error: %v", err)
	}

	oauthSet, ok := d.Get("oauth").(*schema.Set)
	if !ok {
		t.Fatalf("expected oauth state to be *schema.Set, got %#v", d.Get("oauth"))
	}
	if oauthSet.Len() != 0 {
		t.Fatalf("expected empty oauth set for empty API response, got %d elements", oauthSet.Len())
	}
}

func TestResourceReadAlertRuleNotifications(t *testing.T) {
	d := getReferenceData(schemas.AlertRuleSchema, map[string]string{})

	integrationType := alerts.THIRDPARTYINTEGRATIONTYPE_SLACK
	integrationID := "123456"
	recipient := "user@example.com"

	remoteResource := alerts.RuleDetail{
		Notifications: &alerts.AlertNotification{
			Email: &alerts.NotificationEmail{
				Recipients: []string{recipient},
			},
			ThirdParty: []alerts.NotificationThirdParty{
				{
					IntegrationId:   &integrationID,
					IntegrationType: &integrationType,
				},
			},
		},
	}

	if err := ResourceRead(context.TODO(), d, &remoteResource); err != nil {
		t.Fatalf("ResourceRead returned error: %v", err)
	}

	notifSet, ok := d.Get("notifications").(*schema.Set)
	if !ok {
		t.Fatalf("expected notifications to be *schema.Set, got %T", d.Get("notifications"))
	}
	if notifSet.Len() != 1 {
		t.Fatalf("expected 1 notifications element, got %d", notifSet.Len())
	}

	notif := notifSet.List()[0].(map[string]interface{})

	emailSet, ok := notif["email"].(*schema.Set)
	if !ok {
		t.Fatalf("expected email to be *schema.Set, got %T", notif["email"])
	}
	if emailSet.Len() != 1 {
		t.Fatalf("expected 1 email element, got %d", emailSet.Len())
	}

	email := emailSet.List()[0].(map[string]interface{})
	recipientSet, ok := email["recipients"].(*schema.Set)
	if !ok {
		t.Fatalf("expected recipients to be *schema.Set, got %T", email["recipients"])
	}
	if recipientSet.Len() != 1 {
		t.Fatalf("expected 1 recipient, got %d", recipientSet.Len())
	}
	if recipientSet.List()[0] != recipient {
		t.Fatalf("expected recipient %q, got %q", recipient, recipientSet.List()[0])
	}

	tpSet, ok := notif["third_party"].(*schema.Set)
	if !ok {
		t.Fatalf("expected third_party to be *schema.Set, got %T", notif["third_party"])
	}
	if tpSet.Len() != 1 {
		t.Fatalf("expected 1 third_party element, got %d", tpSet.Len())
	}
	tp := tpSet.List()[0].(map[string]interface{})
	if tp["integration_type"] != string(integrationType) {
		t.Fatalf("expected integration_type %q, got %q", integrationType, tp["integration_type"])
	}
}

func TestResourceReadValue(t *testing.T) {
	testStruct := administrative.RoleDetail{
		Name:      getPointer("TestRole"),
		RoleId:    getPointer("1"),
		IsBuiltin: getPointer(false),
		Permissions: []administrative.Permission{
			{
				IsManagementPermission: getPointer(false),
				Label:                  getPointer("foo"),
				PermissionId:           getPointer("27"),
			},
			{
				IsManagementPermission: getPointer(true),
				Label:                  getPointer("bar"),
				PermissionId:           getPointer("28"),
			},
		},
	}
	resultMap := map[string]interface{}{
		"name":       getPointer("TestRole"),
		"role_id":    getPointer("1"),
		"is_builtin": getPointer(false),
		"permissions": []map[string]interface{}{
			{
				"is_management_permission": getPointer(false),
				"label":                    getPointer("foo"),
				"permission_id":            getPointer("27"),
			},
			{
				"is_management_permission": getPointer(true),
				"label":                    getPointer("bar"),
				"permission_id":            getPointer("28"),
			},
		},
	}

	result, err := ReadValue(&testStruct)
	if err != nil {
		t.Errorf("Error running ReadValue: %+v", err)
	}

	// We need to inform Go of the type of the "permissions" field in the result,
	// in order for reflect.DeepEqual to identify them as equivalent.
	// Since it's a list of maps we can't do that in one step.
	typedResult := result.(map[string]interface{})
	permissions := typedResult["permissions"].([]interface{})
	var typedPermissions []map[string]interface{}
	for _, v := range permissions {
		typedPermissions = append(typedPermissions, v.(map[string]interface{}))
	}
	typedResult["permissions"] = typedPermissions

	if reflect.DeepEqual(typedResult, resultMap) != true {
		t.Errorf("Struct processing and test map do not match: \n\n%+v\n\n%+v\n", result, resultMap)
	}

}

func TestFixReadValues(t *testing.T) {
	var output interface{}
	var err error

	// non-map, non-list
	normalInput := 4
	normalTarget := 4
	output, err = FixReadValues(context.TODO(), nil, normalInput, getPointer("normal"))
	if err != nil {
		t.Errorf("normal input returned error: %s", err.Error())
	}
	if output.(int) != 4 {
		t.Errorf("Returned wrong value for int input. Received  %#v, expected %#v", output, normalTarget)
	}

	// agents
	agentsInput := []interface{}{
		map[string]interface{}{
			"agent_name": "foo",
			"agent_id":   "1",
		},
		map[string]interface{}{
			"agent_name": "bar",
			"agent_id":   "2",
		},
	}
	agentsTarget := []interface{}{
		"1", "2",
	}
	output, err = FixReadValues(context.TODO(), nil, agentsInput, getPointer("agents"))
	if err != nil {
		t.Errorf("agents input returned error: %s", err.Error())
	}
	if reflect.DeepEqual(output, agentsTarget) != true {
		t.Errorf("Values not stripped correctly from agents input: Received %#v Expected %#v", output, agentsTarget)
	}

	// dns_servers
	dnsServersInput := []interface{}{
		map[string]interface{}{
			"server_name": "foo.com",
			"server_id":   "1",
		},
		map[string]interface{}{
			"server_name": "bar.com",
			"server_id":   "2",
		},
	}
	dnsServersTarget := []interface{}{
		"foo.com", "bar.com",
	}
	output, err = FixReadValues(context.TODO(), nil, dnsServersInput, getPointer("dns_servers"))
	if err != nil {
		t.Errorf("dns_servers input returned error: %s", err.Error())
	}
	if reflect.DeepEqual(output, dnsServersTarget) != true {
		t.Errorf("Values not stripped correctly from dns_servers input: Received %#v Expected %#v", output, agentsTarget)
	}

	// _links
	fieldName := getPointer("_links")
	linksInput := map[string]interface{}{
		"self": map[string]interface{}{
			"href": "foo.com",
		},
	}
	linksTarget := "foo.com"
	output, err = FixReadValues(context.TODO(), nil, linksInput, fieldName)
	if err != nil {
		t.Errorf("links input returned error: %s", err.Error())
	}
	if *fieldName != "link" {
		t.Errorf("link name returned error: %s", err.Error())
	}
	if reflect.DeepEqual(output, linksTarget) != true {
		t.Errorf("Values not stripped correctly from links input: Received %#v Expected %#v", output, agentsTarget)
	}

	// alert_rules
	alertRulesInput := []interface{}{
		map[string]interface{}{
			"rule_name": getPointer("foo"),
			"rule_id":   getPointer("1"),
			"default":   getPointer(false),
		},
		map[string]interface{}{
			"rule_name": getPointer("bar"),
			"rule_id":   getPointer("2"),
			"default":   getPointer(false),
		},
		map[string]interface{}{
			"rule_name": getPointer("bar"),
			"rule_id":   getPointer("3"),
			"default":   getPointer(true),
		},
	}
	alertRulesTarget := []interface{}{
		getPointer("1"), getPointer("2"), getPointer("3"),
	}
	output, err = FixReadValues(context.TODO(), nil, alertRulesInput, getPointer("alert_rules"))
	if err != nil {
		t.Errorf("alert_rules input returned error: %s", err.Error())
	}
	if reflect.DeepEqual(output, alertRulesTarget) != true {
		t.Errorf("Values not stripped correctly from alert_rules input: Received %#v Expected %#v", output, alertRulesTarget)
	}

	// bgp_monitors
	monitorsInput := []interface{}{
		map[string]interface{}{
			"monitor_name": getPointer("foo"),
			"monitor_id":   getPointer("1"),
			"monitor_type": getPointer(tests.MonitorType("public")),
		},
		map[string]interface{}{
			"monitor_name": getPointer("bar"),
			"monitor_id":   getPointer("2"),
			"monitor_type": getPointer(tests.MonitorType("private")),
		},
	}
	monitorsTarget := []interface{}{
		getPointer("2"),
	}
	output, err = FixReadValues(context.TODO(), nil, monitorsInput, getPointer("monitors"))
	if err != nil {
		t.Errorf("bgp_monitors input returned error: %s", err.Error())
	}
	if reflect.DeepEqual(output, monitorsTarget) != true {
		t.Errorf("Values not stripped correctly from bgp_monitors input: Received %#v Expected %#v", output, monitorsTarget)
	}

	//	shared_with_accounts
	accountsInput := []interface{}{
		map[string]interface{}{
			"name": getPointer("foo"),
			"aid":  getPointer("1"),
		},
		map[string]interface{}{
			"name": getPointer("bar"),
			"aid":  getPointer("2"),
		},
	}
	accountsTarget := []interface{}{
		getPointer("1"),
	}

	output, err = FixReadValues(context.WithValue(context.TODO(), accountGroupIdKey, "2"), nil, accountsInput, getPointer("shared_with_accounts"))
	if err != nil {
		t.Errorf("shared_with_accounts input returned error: %s", err.Error())
	}
	if reflect.DeepEqual(output, accountsTarget) != true {
		t.Errorf("Values not stripped correctly from shared_with_accounts input: Received %#v Expected %#v", output, accountsTarget)
	}
	//  We should fail if account_group_id isn't set and the list of account groups is > 1
	output, err = FixReadValues(context.TODO(), nil, accountsInput, getPointer("shared_with_accounts"))
	if err == nil {
		t.Errorf("Error was not returned when shared_with_accounts length was > 1 and account_group_id  was not set")
	}
	// We should not fail if account_group_id isn't set and the list of account groups is < 2
	accountsInput = []interface{}{
		map[string]interface{}{
			"name": "bar",
			"aid":  "2",
		},
	}
	output, err = FixReadValues(context.TODO(), nil, accountsInput, getPointer("shared_with_accounts"))
	if err != nil {
		t.Errorf("shared_with_accounts input returned error when shared_with_accounts wasn't set despite list of account groups being < 2: %s", err.Error())
	}
	if output != nil {
		t.Errorf("Values not stripped correctly from shared_with_accounts input: Received %#v Expected %#v", output, accountsTarget)
	}

	// use target map
	targetMapInput := map[string]map[string]interface{}{
		"target": {
			"source_1": nil,
			"source_2": nil,
			"source_3": nil,
		},
	}
	targetMapOutput := map[string]map[string]interface{}{
		"target": {
			"source_1": 1,
			"source_2": 2,
			"source_3": 3,
		},
	}
	nameSource1 := getPointer("source_1")
	FixReadValues(context.TODO(), targetMapInput, 1, nameSource1)
	FixReadValues(context.TODO(), targetMapInput, 2, getPointer("source_2"))
	FixReadValues(context.TODO(), targetMapInput, 3, getPointer("source_3"))
	if len(*nameSource1) != 0 {
		t.Errorf("Name wasn't cleared when target map was set")
	}
	if reflect.DeepEqual(targetMapOutput, targetMapInput) != true {
		t.Errorf("Target Map didn't set correctly: Received %#v Expected %#v", targetMapInput, targetMapOutput)
	}

	//	tests
	testsInput := []interface{}{
		map[string]interface{}{
			"test_name": "foo",
			"test_id":   "1",
		},
		map[string]interface{}{
			"test_name": "bar",
			"test_id":   "2",
		},
	}
	testsTarget := []interface{}{
		"1", "2",
	}
	fieldName = getPointer("tests")
	output, err = FixReadValues(context.TODO(), nil, testsInput, fieldName)
	if err != nil {
		t.Errorf("tests input returned error: %s", err.Error())
	}
	if *fieldName != "test_ids" {
		t.Errorf("tests name returned error: %s", err.Error())
	}
	if reflect.DeepEqual(output, testsTarget) != true {
		t.Errorf("Values not stripped correctly from tests input: Received %#v Expected %#v", output, nil)
	}

	// thirdParty notifications
	thirdPartyNotificationsInput := []interface{}{
		map[string]interface{}{
			"integration_id":   "sl-0000",
			"integration_type": "SLACK",
			"integration_name": "bitconnect",
			"target":           "https://slack.com/waso",
			"channel":          "#terraform",
		},
		map[string]interface{}{
			"integration_id":   "pgd-0000",
			"integration_type": "PAGER_DUTY",
			"integration_name": "PagerDuty notification",
			"auth_method":      "Auth Token",
		},
	}
	thirdPartyNotificationsTarget := []interface{}{
		map[string]interface{}{
			"integration_id":   "sl-0000",
			"integration_type": "SLACK",
		},
		map[string]interface{}{
			"integration_id":   "pgd-0000",
			"integration_type": "PAGER_DUTY",
		},
	}

	output, err = FixReadValues(context.TODO(), nil, thirdPartyNotificationsInput, getPointer("third_party"))
	if err != nil {
		t.Errorf("third party notifications input returned error: %s", err.Error())
	}
	if reflect.DeepEqual(output, thirdPartyNotificationsTarget) != true {
		t.Errorf("Values not stripped correctly from third party notifications input: Received %#v Expected %#v", output, thirdPartyNotificationsTarget)
	}

	// webhook notifications
	webhookNotificationsInput := []interface{}{
		map[string]interface{}{
			"integration_id":   "wb-0000",
			"integration_type": "WEBHOOK",
			"integration_name": "TEAMS CHANNEL",
			"target":           "https://webhook.office.com",
		},
	}
	webhookNotificationsTarget := []interface{}{
		map[string]interface{}{
			"integration_id":   "wb-0000",
			"integration_type": "WEBHOOK",
		},
	}

	output, err = FixReadValues(context.TODO(), nil, webhookNotificationsInput, getPointer("webhook"))
	if err != nil {
		t.Errorf("webhook notifications input returned error: %s", err.Error())
	}
	if reflect.DeepEqual(output, webhookNotificationsTarget) != true {
		t.Errorf("Values not stripped correctly from webhook notifications input: Received %#v Expected %#v", output, webhookNotificationsTarget)
	}

	// emulated device id
	ctx := context.WithValue(context.Background(), setInConfigKey, true)
	targetEdId := "3000"
	output, err = FixReadValues(ctx, nil, getPointer("3000"), getPointer("emulated_device_id"))
	if err != nil {
		t.Errorf("emulated device id input returned error: %s", err.Error())
	}
	if output == nil {
		t.Errorf("emulated device id was set incorrectly: Received nil Expected %s", targetEdId)
	}
	if str := output.(*string); *str != targetEdId {
		t.Errorf("emulated device id was set incorrectly: Received %s Expected %s", *str, targetEdId)
	}
	output, err = FixReadValues(context.Background(), nil, getPointer("3000"), getPointer("emulated_device_id"))
	if err != nil {
		t.Errorf("emulated device id input returned error: %s", err.Error())
	}
	if output != nil {
		t.Errorf("emulated device id was set incorrectly: Received %s Expected nil", *output.(*string))
	}
}

func TestResourceUpdate(t *testing.T) {

}

func TestResourceSchemaBuild(t *testing.T) {
	type refStruct struct {
		FieldName string `json:"fieldName"`
		Port      int    `json:"port"`
	}

	refSchema := map[string]*schema.Schema{
		"field_name": {
			Type: schema.TypeString,
		},
		"port": {
			Type:     schema.TypeInt,
			Default:  41953,
			Optional: true,
		},
	}

	// test with no schema override
	schm := ResourceSchemaBuild(refStruct{}, refSchema, nil)

	for k, v := range refSchema {
		if _, ok := schm[k]; !ok {
			t.Errorf("Key %s missing from generated schema", k)
		}
		if reflect.DeepEqual(*v, *schm[k]) != true {
			t.Errorf("Schemas not equal: Reference schema is %+v\nNew Schema is %+v", refSchema, schm)
		}
	}

	// test with a schema override
	schemaOverride := map[string]*schema.Schema{
		"port": {
			Type:     schema.TypeInt,
			Optional: true,
		},
	}

	expectedSchemaWithOverride := map[string]*schema.Schema{
		"field_name": {
			Type: schema.TypeString,
		},
		"port": {
			Type:     schema.TypeInt,
			Optional: true,
		},
	}

	ovrSchm := ResourceSchemaBuild(refStruct{}, refSchema, schemaOverride)

	for k, v := range expectedSchemaWithOverride {
		if _, ok := ovrSchm[k]; !ok {
			t.Errorf("Key %s missing from generated schema", k)
		}
		if reflect.DeepEqual(*v, *ovrSchm[k]) != true {
			t.Errorf("Schemas not equal: Expected schema is %+v\nNew Schema is %+v", expectedSchemaWithOverride, ovrSchm)
		}
	}
}

func TestFillValue(t *testing.T) {
	type refStruct struct {
		FieldName string `json:"fieldName"`
	}
	attrs := map[string]string{}
	testSchemas := map[string]*schema.Schema{
		"testInt": {
			Type: schema.TypeInt,
		},
		"testIntAsString": {
			Type: schema.TypeString,
		},
		"testString": {
			Type: schema.TypeString,
		},
		"testSlice": {
			Type: schema.TypeList,
			Elem: schema.TypeInt,
		},
		"testStruct": {
			Type: schema.TypeMap,
		},
		"testStructSlice": {
			Type: schema.TypeList,
			Elem: schema.TypeMap,
		},
	}
	d := getReferenceData(testSchemas, attrs)

	var err error

	// Integer test
	err = d.Set("testInt", 42)
	if err != nil {
		t.Errorf("Error setting resourceData for 'testInt': %+v", err.Error())
	}
	testInt := FillValue(d.Get("testInt"), 1).(int)
	if testInt != 42 {
		t.Errorf("Expected int '42' for testInt, but received '%+v' of type %+v", reflect.ValueOf(testInt), reflect.TypeOf(testInt))
	}
	err = d.Set("testIntAsString", "27")
	if err != nil {
		t.Errorf("Error setting resourceData for 'testInt': %+v", err.Error())
	}
	testIntAsString := FillValue(d.Get("testIntAsString"), 1).(int)
	if testIntAsString != 27 {
		t.Errorf("Expected int '27' for testIntAsString, but received '%+v' of type %+v", reflect.ValueOf(testIntAsString), reflect.TypeOf(testIntAsString))
	}

	// String test - should test default return path
	err = d.Set("testString", "foo")
	if err != nil {
		t.Errorf("Error setting resourceData for 'testString': %+v", err.Error())
	}
	testString := FillValue(d.Get("testString"), "bar").(string)
	if testString != "foo" {
		t.Errorf("Expected string 'foo', but received %+v of type %+v", reflect.ValueOf(testString), reflect.TypeOf(testString))
	}

	// Slice test
	err = d.Set("testSlice", []int{0, 1})
	if err != nil {
		t.Errorf("Error setting resourceData for 'testSlice': %+v", err.Error())
	}
	testSlice := FillValue(d.Get("testSlice"), []int{}).([]int)
	if reflect.DeepEqual(testSlice, []int{0, 1}) != true {
		t.Errorf("Expected []int{0,1} for testSlice, but received '%+v' of type %+v", reflect.ValueOf(testSlice), reflect.TypeOf(testSlice))
	}

	// Map test
	sourceMap := map[string]interface{}{
		"alpha": "one",
		"beta":  "two",
	}
	expectedMap := map[string]string{
		"alpha": "one",
		"beta":  "two",
	}
	testMap := FillValue(sourceMap, map[string]string{}).(map[string]string)
	if reflect.DeepEqual(testMap, expectedMap) != true {
		t.Errorf("Expected map[string]string for testMap, but received '%+v' of type %+v", reflect.ValueOf(testMap), reflect.TypeOf(testMap))
	}

	// Struct test
	refMap := map[string]string{
		"field_name": "value foo",
	}
	cmpStruct := refStruct{
		FieldName: "value foo",
	}
	err = d.Set("testStruct", refMap)
	if err != nil {
		t.Errorf("Error setting resourceData for 'testStruct': %+v", err.Error())
	}
	testStruct := FillValue(d.Get("testStruct"), refStruct{}).(refStruct)
	if reflect.DeepEqual(testStruct, cmpStruct) != true {
		t.Errorf("testStruct doesn't match cmpStruct\ntestStruct: %+v\ncmpStruct: %+v", testStruct, cmpStruct)
	}

	// Struct from slice test
	refSlice := []map[string]string{
		refMap,
	}
	err = d.Set("testStructSlice", refSlice)
	if err != nil {
		t.Errorf("Error setting resourceData for 'testStruct': %+v", err.Error())
	}
	testStruct = FillValue(d.Get("testStruct"), refStruct{}).(refStruct)
	if reflect.DeepEqual(testStruct, cmpStruct) != true {
		t.Errorf("testStruct doesn't match cmpStruct\ntestStruct: %+v\ncmpStruct: %+v", testStruct, cmpStruct)
	}

}

func TestUnderscoreToLowerCamelCase(t *testing.T) {
	s1 := UnderscoreToLowerCamelCase("a_test")
	if s1 != "aTest" {
		t.Errorf("String 'a_test' was not transformed to 'aTest', but instead '%s'", s1)
	}
	s2 := UnderscoreToLowerCamelCase("ateSt")
	if s2 != "atest" {
		t.Errorf("String 'aeSt' was not transformed to 'atest', but instead '%s'", s2)
	}
	s3 := UnderscoreToLowerCamelCase("_a_test")
	if s3 != "aTest" {
		t.Errorf("String '_atest' was not transformed to 'atest', but instead '%s'", s3)
	}
}

func TestCamelCaseToUnderscore(t *testing.T) {
	s1 := CamelCaseToUnderscore("CamelCase")
	if s1 != "camel_case" {
		t.Errorf("String 'CamelCase' was not transformed to 'camel_case', but instead '%s'", s1)
	}
	s2 := CamelCaseToUnderscore("camelCase")
	if s2 != "camel_case" {
		t.Errorf("String 'camelCase' was not transformed to 'camel_case', but instead '%s'", s2)
	}
	s3 := CamelCaseToUnderscore("camelCase")
	if s3 != "camel_case" {
		t.Errorf("String '_camelCase' was not transformed to 'camel_case', but instead '%s'", s3)
	}
}

func TestGetJSONKey(t *testing.T) {
	type testStruct struct {
		TestField int `json:"testField"`
	}
	ts := testStruct{}
	v := reflect.ValueOf(&ts).Elem()
	vt := reflect.TypeOf(v.Interface())
	tag := GetJSONKey(vt.Field(0))
	if tag != "testField" {
		t.Errorf("Field name should be 'testField', but received '%s'", tag)
	}
}

// TestFillValueEmptyStringToNilForSpecificTypes tests that empty strings are converted to nil
// only for types listed in emptyStringToNilTypes (e.g., ApiClientAuthentication)
func TestFillValueEmptyStringToNilForSpecificTypes(t *testing.T) {
	// Test ApiClientAuthentication type - should convert empty string to nil
	var targetEnum *tests.ApiClientAuthentication
	sourceEmpty := ""

	result := FillValue(sourceEmpty, targetEnum)
	// Result is an interface{} containing a typed nil pointer, need to check properly
	resultPtr, ok := result.(*tests.ApiClientAuthentication)
	if !ok {
		t.Errorf("Result should be *ApiClientAuthentication type, got: %T", result)
	}
	if resultPtr != nil {
		t.Errorf("Empty string for *ApiClientAuthentication should become nil, got: %v", resultPtr)
	}

	// Test with valid enum value - should work normally
	sourceValid := "in-body"
	result = FillValue(sourceValid, targetEnum)
	resultPtrValid, ok := result.(*tests.ApiClientAuthentication)
	if !ok {
		t.Errorf("Result should be *ApiClientAuthentication type, got: %T", result)
	}
	if resultPtrValid == nil {
		t.Error("Valid value 'in-body' for *ApiClientAuthentication should not be nil")
	} else {
		expected := tests.APICLIENTAUTHENTICATION_IN_BODY
		if *resultPtrValid != expected {
			t.Errorf("Expected %v for ApiClientAuthentication, got: %v", expected, *resultPtrValid)
		}
	}
}

// TestFillValueEmptyStringForRegularPointerTypes tests that empty strings are NOT converted
// to nil for regular pointer types like *string that are not in emptyStringToNilTypes
func TestFillValueEmptyStringForRegularPointerTypes(t *testing.T) {
	// Test regular *string - should NOT convert empty string to nil
	var targetString *string
	sourceEmpty := ""

	result := FillValue(sourceEmpty, targetString)
	resultPtr, ok := result.(*string)
	if !ok {
		t.Errorf("Result should be *string type, got: %T", result)
	}
	if resultPtr == nil {
		t.Error("Empty string for *string should be pointer to empty string, got nil")
	} else if *resultPtr != "" {
		t.Errorf("Empty string for *string should remain empty string, got: %v", *resultPtr)
	}

	// Test with non-empty value to ensure normal operation
	var targetString2 *string
	sourceValue := "test value"
	result2 := FillValue(sourceValue, targetString2)
	resultPtr2, ok := result2.(*string)
	if !ok {
		t.Errorf("Result should be *string type, got: %T", result2)
	}
	if resultPtr2 == nil {
		t.Error("Non-empty string for *string should not be nil")
	} else if *resultPtr2 != "test value" {
		t.Errorf("Expected 'test value', got: %v", *resultPtr2)
	}
}

// TestFillValueEmptyStringToNilIntegration tests the complete integration of the empty string to nil
// conversion in a realistic ApiRequest struct, ensuring ApiClientAuthentication becomes nil while
// regular *string fields remain as pointers to empty strings
func TestFillValueEmptyStringToNilIntegration(t *testing.T) {
	// Test in full ApiRequest struct to verify behavior in context
	sourceMap := map[string]interface{}{
		"name":                  "Test Request",
		"url":                   "https://example.com",
		"client_authentication": "", // ApiClientAuthentication type - should become nil
		"body":                  "", // *string type - should stay as pointer to empty string
		"bearer_token":          "", // *string type - should stay as pointer to empty string
		"scope":                 "", // *string type - should stay as pointer to empty string
		"username":              "", // *string type - should stay as pointer to empty string
	}

	// Wrap in slice like Terraform does for nested blocks
	source := []interface{}{sourceMap}
	target := tests.ApiRequest{}

	result := FillValue(source, target)
	resultStruct := result.(tests.ApiRequest)

	// Verify ApiClientAuthentication field with empty string became nil
	if resultStruct.ClientAuthentication != nil {
		t.Errorf("ClientAuthentication should be nil for empty string, got: %v", *resultStruct.ClientAuthentication)
	}

	// Verify all *string fields with empty strings became pointers to empty strings
	if resultStruct.Body == nil {
		t.Error("Body (*string) should be pointer to empty string, got nil")
	} else if *resultStruct.Body != "" {
		t.Errorf("Body should be empty string, got: %v", *resultStruct.Body)
	}

	if resultStruct.BearerToken == nil {
		t.Error("BearerToken (*string) should be pointer to empty string, got nil")
	} else if *resultStruct.BearerToken != "" {
		t.Errorf("BearerToken should be empty string, got: %v", *resultStruct.BearerToken)
	}

	if resultStruct.Scope == nil {
		t.Error("Scope (*string) should be pointer to empty string, got nil")
	} else if *resultStruct.Scope != "" {
		t.Errorf("Scope should be empty string, got: %v", *resultStruct.Scope)
	}

	if resultStruct.Username == nil {
		t.Error("Username (*string) should be pointer to empty string, got nil")
	} else if *resultStruct.Username != "" {
		t.Errorf("Username should be empty string, got: %v", *resultStruct.Username)
	}

	// Test with valid values to ensure normal operation
	sourceMapValid := map[string]interface{}{
		"name":                  "Test Request",
		"url":                   "https://example.com",
		"client_authentication": "basic-auth-header",
		"body":                  "test body",
	}
	sourceValid := []interface{}{sourceMapValid}
	resultValid := FillValue(sourceValid, tests.ApiRequest{})
	resultStructValid := resultValid.(tests.ApiRequest)

	if resultStructValid.ClientAuthentication == nil {
		t.Error("ClientAuthentication should not be nil for valid value")
	} else {
		expected := tests.APICLIENTAUTHENTICATION_BASIC_AUTH_HEADER
		if *resultStructValid.ClientAuthentication != expected {
			t.Errorf("ClientAuthentication should be %v, got: %v", expected, *resultStructValid.ClientAuthentication)
		}
	}

	if resultStructValid.Body == nil {
		t.Error("Body should not be nil for valid value")
	} else if *resultStructValid.Body != "test body" {
		t.Errorf("Body should be 'test body', got: %v", *resultStructValid.Body)
	}
}

func TestFixReadValuesBgpFieldsAlwaysPassthrough(t *testing.T) {
	fields := []struct {
		name  string
		value interface{}
	}{
		{"bgp_measurements", getPointer(false)},
		{"bgp_measurements", getPointer(true)},
		{"use_public_bgp", getPointer(true)},
		{"use_public_bgp", getPointer(false)},
		{"mtu_measurements", getPointer(true)},
		{"mtu_measurements", getPointer(false)},
		{"num_path_traces", getPointer("3")},
	}

	for _, tc := range fields {
		t.Run(tc.name, func(t *testing.T) {
			fieldName := tc.name

			// Without setInConfigKey (field NOT in HCL) — should still pass through.
			out, err := FixReadValues(context.Background(), nil, tc.value, &fieldName)
			if err != nil {
				t.Fatalf("FixReadValues(%q) returned error: %v", tc.name, err)
			}
			if fieldName == "" {
				t.Fatalf("FixReadValues(%q) cleared the field name; value would be lost from state", tc.name)
			}
			if out == nil {
				t.Fatalf("FixReadValues(%q) returned nil; value would be lost from state", tc.name)
			}

			// With setInConfigKey (field IS in HCL) — should also pass through.
			fieldName2 := tc.name
			ctx := context.WithValue(context.Background(), setInConfigKey, true)
			out2, err2 := FixReadValues(ctx, nil, tc.value, &fieldName2)
			if err2 != nil {
				t.Fatalf("FixReadValues(%q, setInConfig) returned error: %v", tc.name, err2)
			}
			if fieldName2 == "" {
				t.Fatalf("FixReadValues(%q, setInConfig) cleared the field name", tc.name)
			}
			if out2 == nil {
				t.Fatalf("FixReadValues(%q, setInConfig) returned nil", tc.name)
			}
		})
	}
}

func TestResourceReadBgpFieldsStoredInState(t *testing.T) {
	d := getReferenceData(resourceHTTPServer().Schema, map[string]string{})

	bgp := false
	publicBgp := false
	mtu := true
	numPaths := int32(3)
	network := true

	remoteResource := tests.NewHttpServerTestResponse(tests.TESTINTERVAL__300, "https://example.com")
	remoteResource.BgpMeasurements = &bgp
	remoteResource.UsePublicBgp = &publicBgp
	remoteResource.MtuMeasurements = &mtu
	remoteResource.NumPathTraces = &numPaths
	remoteResource.NetworkMeasurements = &network

	if err := ResourceRead(context.TODO(), d, remoteResource); err != nil {
		t.Fatalf("ResourceRead returned error: %v", err)
	}

	checks := []struct {
		field    string
		expected interface{}
	}{
		{"bgp_measurements", false},
		{"use_public_bgp", false},
		{"mtu_measurements", true},
		{"num_path_traces", 3},
		{"network_measurements", true},
	}

	for _, c := range checks {
		got := d.Get(c.field)
		if got != c.expected {
			t.Errorf("state[%q] = %v (%T), want %v (%T)", c.field, got, got, c.expected, c.expected)
		}
	}
}

func TestResourceBuildStructBgpFieldsIncludedInRequest(t *testing.T) {
	attrs := map[string]string{
		"bgp_measurements":     "false",
		"use_public_bgp":       "false",
		"mtu_measurements":     "true",
		"num_path_traces":      "3",
		"network_measurements": "true",
	}
	d := getReferenceData(schemas.CommonSchema, attrs)
	req := tests.HttpServerTestRequest{}
	ResourceBuildStruct(d, &req)

	if req.BgpMeasurements == nil {
		t.Fatal("BgpMeasurements nil in request struct; would be omitted from API payload")
	}
	if *req.BgpMeasurements != false {
		t.Errorf("BgpMeasurements = %v, want false", *req.BgpMeasurements)
	}

	if req.UsePublicBgp == nil {
		t.Fatal("UsePublicBgp nil in request struct; would be omitted from API payload")
	}

	if req.MtuMeasurements == nil {
		t.Fatal("MtuMeasurements nil in request struct; would be omitted from API payload")
	}
	if *req.MtuMeasurements != true {
		t.Errorf("MtuMeasurements = %v, want true", *req.MtuMeasurements)
	}

	if req.NumPathTraces == nil {
		t.Fatal("NumPathTraces nil in request struct; would be omitted from API payload")
	}
	if *req.NumPathTraces != 3 {
		t.Errorf("NumPathTraces = %v, want 3", *req.NumPathTraces)
	}
}

func TestFixReadValuesTagBuiltInSupported(t *testing.T) {
	ctx := context.WithValue(context.Background(), tagsKey, struct{}{})
	name := "built_in"

	out, err := FixReadValues(ctx, nil, true, &name)
	if err != nil {
		t.Fatalf("FixReadValues returned error: %v", err)
	}
	if out != true {
		t.Fatalf("expected passthrough bool output, got %#v", out)
	}
	if name != "built_in" {
		t.Fatalf("expected name unchanged, got %q", name)
	}
}

func TestFixReadValuesTagAidInt64(t *testing.T) {
	ctx := context.WithValue(context.Background(), tagsKey, struct{}{})
	name := "aid"
	aid := int64(109108)

	out, err := FixReadValues(ctx, nil, &aid, &name)
	if err != nil {
		t.Fatalf("FixReadValues returned error: %v", err)
	}
	if out != "109108" {
		t.Fatalf("expected converted aid string, got %#v", out)
	}
	if name != "aid" {
		t.Fatalf("expected name unchanged, got %q", name)
	}
}

func TestFixReadValuesTagAidNilPointer(t *testing.T) {
	ctx := context.WithValue(context.Background(), tagsKey, struct{}{})
	name := "aid"
	var aid *int64

	out, err := FixReadValues(ctx, nil, aid, &name)
	if err != nil {
		t.Fatalf("FixReadValues returned error: %v", err)
	}
	if out != nil {
		t.Fatalf("expected nil output for nil aid pointer, got %#v", out)
	}
	if name != "" {
		t.Fatalf("expected name to be cleared for nil aid pointer, got %q", name)
	}
}

func TestUnwrapSDKNullable(t *testing.T) {
	var tag tags.Tag

	value, recognized := unwrapSDKNullable(tag.Aid)
	if !recognized || value != nil {
		t.Fatalf("expected unset SDK nullable to be recognized as nil, got %#v, %v", value, recognized)
	}

	tag.SetAid(109108)
	value, recognized = unwrapSDKNullable(tag.Aid)
	if !recognized {
		t.Fatal("expected SDK nullable to be recognized")
	}
	aid, ok := value.(*int64)
	if !ok || aid == nil || *aid != 109108 {
		t.Fatalf("expected SDK nullable to unwrap to 109108, got %#v", value)
	}

	if value, recognized = unwrapSDKNullable("not nullable"); recognized || value != nil {
		t.Fatalf("expected ordinary value not to be recognized, got %#v, %v", value, recognized)
	}
}

func TestResourceReadTagExtendedFieldsArePersisted(t *testing.T) {
	resourceSchema := ResourceSchemaBuild(tags.Tag{}, schemas.TagSchema, nil)
	d := getReferenceData(resourceSchema, map[string]string{})

	id := "04a89b56-1467-4d73-96ee-051f93fd3a22"
	key := "CodexTmpKey"
	value := "CodexTmpValue"
	aid := int64(109108)
	builtIn := false
	typeVal := tags.TYPE_STATIC

	remoteTag := tags.Tag{
		Id:      &id,
		Key:     &key,
		Value:   &value,
		BuiltIn: &builtIn,
		Type:    &typeVal,
	}
	remoteTag.SetAid(aid)

	ctx := context.WithValue(context.Background(), tagsKey, struct{}{})
	if err := ResourceRead(ctx, d, &remoteTag); err != nil {
		t.Fatalf("ResourceRead returned error: %v", err)
	}

	if got := d.Get("id").(string); got != id {
		t.Fatalf("unexpected id in state: got %q want %q", got, id)
	}
	if got := d.Get("key").(string); got != key {
		t.Fatalf("unexpected key in state: got %q want %q", got, key)
	}
	if got := d.Get("aid").(string); got != "109108" {
		t.Fatalf("unexpected aid in state: got %q want %q", got, "109108")
	}
	if got := d.Get("built_in").(bool); got != builtIn {
		t.Fatalf("unexpected built_in in state: got %v want %v", got, builtIn)
	}
	if got := d.Get("type").(string); got != string(typeVal) {
		t.Fatalf("unexpected type in state: got %q want %q", got, typeVal)
	}
}

func TestResourceReadAPINestedSensitiveFields(t *testing.T) {
	apiSchema := ResourceSchemaBuild(tests.ApiTestRequest{}, schemas.CommonSchema, nil)
	d := getReferenceData(apiSchema, map[string]string{
		"requests.#":              "1",
		"requests.0.name":         "step1",
		"requests.0.url":          "https://example.com",
		"requests.0.password":     "test_password",
		"requests.0.auth_type":    "basic",
		"requests.0.client_id":    "test_client",
		"requests.0.bearer_token": "test_bearer",
	})

	authType := tests.APIREQUESTAUTHTYPE_BASIC
	remoteResource := tests.NewApiTestResponse(
		tests.TESTINTERVAL__60,
		[]tests.ApiRequest{
			{
				Name:     "step1",
				Url:      "https://example.com",
				AuthType: &authType,
			},
		},
		"https://example.com",
	)

	if err := ResourceRead(context.TODO(), d, remoteResource); err != nil {
		t.Fatalf("ResourceRead returned error: %v", err)
	}

	requests := d.Get("requests").([]interface{})
	if len(requests) != 1 {
		t.Fatalf("expected 1 request, got %d", len(requests))
	}

	req := requests[0].(map[string]interface{})
	if got := req["password"]; got != "test_password" {
		t.Fatalf("expected password %q preserved in state, got %q", "test_password", got)
	}
	if got := req["client_id"]; got != "test_client" {
		t.Fatalf("expected client_id %q preserved in state, got %q", "test_client", got)
	}
	if got := req["bearer_token"]; got != "test_bearer" {
		t.Fatalf("expected bearer_token %q preserved in state, got %q", "test_bearer", got)
	}
}

func sharingBuilder[T any](build func(*schema.ResourceData) *T) func(*schema.ResourceData) interface{} {
	return func(d *schema.ResourceData) interface{} { return build(d) }
}

// Supply the resource-specific inputs needed to exercise each real builder.
func sharingTestConfig(resource *schema.Resource) map[string]interface{} {
	candidates := map[string]interface{}{
		"test_name":          "sharing test",
		"interval":           300,
		"agents":             []interface{}{"19"},
		"alerts_enabled":     false,
		"url":                "https://example.com",
		"server":             "example.com",
		"domain":             "example.com",
		"dns_servers":        []interface{}{"8.8.8.8"},
		"prefix":             "192.0.2.0/24",
		"target_agent_id":    "20",
		"direction":          "to-target",
		"transaction_script": "await driver.get('https://example.com');",
		"requests": []interface{}{map[string]interface{}{
			"name": "step1", "url": "https://example.com", "method": "get",
		}},
		"target_sip_credentials": []interface{}{map[string]interface{}{
			"auth_user": "", "protocol": "tcp", "port": 5060, "sip_registrar": "example.com",
		}},
	}
	config := make(map[string]interface{})
	for key, value := range candidates {
		if _, exists := resource.Schema[key]; exists {
			config[key] = value
		}
	}
	return config
}

var alertRulesConfigLine = regexp.MustCompile(`(?m)^\s*alert_rules\s*=.*\n`)
var acceptanceTestNameLine = regexp.MustCompile(`(?m)^([ \t]*test_name[ \t]*=[ \t]*")([^"\r\n]+)"`)

func testAccTestNameSuffix() string {
	return " " + acctest.RandStringFromCharSet(10, acctest.CharSetAlphaNum)
}

func testAccConfigWithTestNameSuffix(t *testing.T, config, suffix string) (string, string) {
	t.Helper()
	match := acceptanceTestNameLine.FindStringSubmatch(config)
	if match == nil {
		t.Fatal("acceptance fixture must specify a literal test_name")
	}
	name := match[2] + suffix
	return strings.Replace(config, match[0], match[1]+name+`"`, 1), name
}

func TestAcceptanceFixtureTestNameSuffix(t *testing.T) {
	const config = `resource "thousandeyes_agent_to_agent" "test" {
  test_name = "User Acceptance Test - Agent To Agent"
  description = "User Acceptance Test - Agent To Agent"
}`
	updated, name := testAccConfigWithTestNameSuffix(t, config, " abc123")
	require.Equal(t, "User Acceptance Test - Agent To Agent abc123", name)
	require.Equal(t, strings.Replace(config, `test_name = "User Acceptance Test - Agent To Agent"`, `test_name = "User Acceptance Test - Agent To Agent abc123"`, 1), updated)
}

func testAccAlertRulesOmitted(
	t *testing.T,
	resourceName string,
	resourceType string,
	configDir string,
	getResource func(string) (interface{}, error),
) {
	t.Helper()
	suffix := testAccTestNameSuffix()
	createConfig, _ := testAccConfigWithTestNameSuffix(t, testAccConfigWithoutAlertRules(t, "acceptance_resources/"+configDir+"/basic.tf"), suffix)
	updateConfig, _ := testAccConfigWithTestNameSuffix(t, testAccConfigWithoutAlertRules(t, "acceptance_resources/"+configDir+"/update.tf"), suffix)
	checkDestroy := func(s *terraform.State) error {
		return testAccCheckResourceDestroy([]ResourceType{{
			ResourceName: resourceType,
			GetResource:  getResource,
		}}, s)
	}

	var createdAlertRules []string
	resource.Test(t, resource.TestCase{
		PreCheck:          func() { testAccPreCheck(t) },
		ProviderFactories: providerFactories,
		CheckDestroy:      checkDestroy,
		Steps: []resource.TestStep{
			{
				Config: createConfig,
				Check: resource.ComposeTestCheckFunc(func(s *terraform.State) error {
					ids, err := testAccAlertRuleIDs(resourceName, getResource, s)
					if err != nil {
						return err
					}
					if len(ids) == 0 {
						return fmt.Errorf("created test %s returned no alert rules", resourceName)
					}
					var stateIDs []string
					for attr, id := range s.RootModule().Resources[resourceName].Primary.Attributes {
						if strings.HasPrefix(attr, "alert_rules.") && attr != "alert_rules.#" {
							stateIDs = append(stateIDs, id)
						}
					}
					sort.Strings(stateIDs)
					if !equalStringSlices(ids, stateIDs) {
						return fmt.Errorf("expected alert-rule IDs %v in %s state, got %v", ids, resourceName, stateIDs)
					}
					createdAlertRules = ids
					return nil
				}),
			},
			{
				Config: updateConfig,
				Check: resource.ComposeTestCheckFunc(func(s *terraform.State) error {
					updatedAlertRules, err := testAccAlertRuleIDs(resourceName, getResource, s)
					if err != nil {
						return err
					}
					if !equalStringSlices(createdAlertRules, updatedAlertRules) {
						return fmt.Errorf("alert rules changed after update: before=%v after=%v", createdAlertRules, updatedAlertRules)
					}
					return nil
				}),
			},
		},
	})
}

func testAccConfigWithoutAlertRules(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("failed to read acceptance config %s: %v", path, err)
	}
	updated := alertRulesConfigLine.ReplaceAll(content, nil)
	if len(updated) == len(content) {
		t.Fatalf("acceptance config %s did not contain an alert_rules assignment", path)
	}
	return string(updated)
}

func testAccAlertRuleIDs(resourceName string, getResource func(string) (interface{}, error), s *terraform.State) ([]string, error) {
	resourceState, ok := s.RootModule().Resources[resourceName]
	if !ok || resourceState.Primary == nil {
		return nil, fmt.Errorf("resource %s was not found in Terraform state", resourceName)
	}
	response, err := getResource(resourceState.Primary.ID)
	if err != nil {
		return nil, fmt.Errorf("failed to read %s test %s: %w", resourceName, resourceState.Primary.ID, err)
	}
	alertRulesResponse, ok := response.(interface{ GetAlertRules() []tests.AlertRule })
	if !ok {
		return nil, fmt.Errorf("unexpected response type for %s test %s: %T", resourceName, resourceState.Primary.ID, response)
	}

	var ruleIDs []string
	for _, rule := range alertRulesResponse.GetAlertRules() {
		if ruleID, ok := rule.GetRuleIdOk(); ok && ruleID != nil && *ruleID != "" {
			ruleIDs = append(ruleIDs, *ruleID)
		}
	}
	sort.Strings(ruleIDs)
	return ruleIDs, nil
}

func equalStringSlices(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func TestFixReadValuesServerHost(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{"example.com", "example.com"}, {"example.com:443", "example.com"},
		{"192.0.2.1", "192.0.2.1"}, {"192.0.2.1:443", "192.0.2.1"},
		{"2001:db8::1", "2001:db8::1"}, {"2001:db8::1:443", "2001:db8::1:443"},
		{"[2001:db8::1]:443", "2001:db8::1"}, {"[2001:db8::1]", "[2001:db8::1]"},
		{"[fe80::1%en0]:443", "fe80::1%en0"}, {"fe80::1%en0", "fe80::1%en0"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			for _, value := range []interface{}{tc.input, getPointer(tc.input)} {
				name := "server"
				got, err := FixReadValues(context.Background(), nil, value, &name)
				if err != nil {
					t.Fatal(err)
				}
				if got != tc.want {
					t.Errorf("server %v (%T): got %q, want %q", tc.input, value, got, tc.want)
				}
			}
		})
	}
}
