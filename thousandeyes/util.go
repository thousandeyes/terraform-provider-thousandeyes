package thousandeyes

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/hashicorp/go-cty/cty"
	"github.com/hashicorp/terraform-plugin-sdk/v2/helper/schema"
	"github.com/thousandeyes/thousandeyes-sdk-go/v3/client"
	"github.com/thousandeyes/thousandeyes-sdk-go/v3/tests"
)

type resourceKeyType string
type setInConfigKeyType string

const tagsKey resourceKeyType = "tags"
const setInConfigKey setInConfigKeyType = "is_set"

var sensitiveFields = []string{"password", "bearer_token", "client_id", "client_secret"}

// emptyStringToNilTypes contains type names that should be converted to nil when their value is an empty string.
// This handles cases where the Terraform SDK v2 converts null values to empty strings, but the API expects
// the field to be omitted (via omitempty) rather than sent as an empty string.
// Store the actual type names as they appear in the SDK (e.g., "ApiClientAuthentication")
var emptyStringToNilTypes = []string{
	"ApiClientAuthentication",
}

type ResourceReadFunc func(client *client.APIClient, id string) (interface{}, error)

type RequestWithAid[T any] interface {
	Aid(aid string) T
}

func IsNotFoundError(err error) bool {
	notFoundPatterns := []string{"404", "not found"}
	for _, pattern := range notFoundPatterns {
		if strings.Contains(strings.ToLower(err.Error()), pattern) {
			return true
		}
	}
	return false
}

func expandAgents(v interface{}) []tests.TestAgentWithSourceIpRequest {
	agents := make([]tests.TestAgentWithSourceIpRequest, 0)
	var agentsIDs []interface{}
	if rawAgents, ok := v.(*schema.Set); ok {
		agentsIDs = rawAgents.List()
	}
	for _, item := range agentsIDs {
		id := item.(string)
		if len(id) == 0 {
			continue
		}
		agents = append(agents, tests.TestAgentWithSourceIpRequest{
			AgentId: id,
		})
	}
	return agents
}

func applyAgentInterfaces(agents []tests.TestAgentWithSourceIpRequest, v interface{}) []tests.TestAgentWithSourceIpRequest {
	interfaces, ok := v.(*schema.Set)
	if !ok {
		return agents
	}

	sourceIPs := make(map[string]string, interfaces.Len())
	for _, item := range interfaces.List() {
		agentInterface, ok := item.(map[string]interface{})
		if !ok {
			continue
		}

		agentID, _ := agentInterface["agent_id"].(string)
		ipAddress, _ := agentInterface["ip_address"].(string)
		if agentID == "" || ipAddress == "" {
			continue
		}
		sourceIPs[agentID] = ipAddress
	}

	for i := range agents {
		if ipAddress, ok := sourceIPs[agents[i].AgentId]; ok {
			agents[i].SourceIpAddress = getPointer(ipAddress)
		}
	}

	return agents
}

// agentsForFieldType converts the provider's agent representation to the
// exact slice type used by the SDK request. The SDK uses
// TestAgentWithSourceIpRequest only for test types that support selecting a
// source interface; other request types still use TestAgentRequest.
func agentsForFieldType(agents []tests.TestAgentWithSourceIpRequest, fieldType reflect.Type) reflect.Value {
	result := reflect.MakeSlice(fieldType, 0, len(agents))
	for _, agent := range agents {
		item := reflect.New(fieldType.Elem()).Elem()

		agentID := item.FieldByName("AgentId")
		if agentID.IsValid() && agentID.CanSet() && agentID.Kind() == reflect.String {
			agentID.SetString(agent.AgentId)
		}

		if agent.SourceIpAddress != nil {
			sourceIP := item.FieldByName("SourceIpAddress")
			if sourceIP.IsValid() && sourceIP.CanSet() {
				switch {
				case sourceIP.Kind() == reflect.Pointer && sourceIP.Type().Elem().Kind() == reflect.String:
					value := reflect.New(sourceIP.Type().Elem())
					value.Elem().SetString(*agent.SourceIpAddress)
					sourceIP.Set(value)
				case sourceIP.Kind() == reflect.String:
					sourceIP.SetString(*agent.SourceIpAddress)
				}
			}
		}

		result = reflect.Append(result, item)
	}
	return result
}

func flattenAgentInterfaces(agents []tests.TestAgentResponse) []interface{} {
	interfaces := make([]interface{}, 0, len(agents))
	for _, agent := range agents {
		agentID, hasAgentID := agent.GetAgentIdOk()
		sourceIP, hasSourceIP := agent.GetSourceIpAddressOk()
		if !hasAgentID || !hasSourceIP || *agentID == "" || *sourceIP == "" {
			continue
		}

		interfaces = append(interfaces, map[string]interface{}{
			"agent_id":   *agentID,
			"ip_address": *sourceIP,
		})
	}

	return interfaces
}

func resourceDataHasField(d *schema.ResourceData, name string) bool {
	if stateType := d.GetRawState().Type(); stateType.IsObjectType() && stateType.HasAttribute(name) {
		return true
	}
	if configType := d.GetRawConfig().Type(); configType.IsObjectType() && configType.HasAttribute(name) {
		return true
	}
	return false
}

// ResourceBuildStruct fills the struct at a given address by querying a
// schema.ResourceData object for the matching field.  It discovers the
// matching value name by getting the JSON key from the struct field,
// and then fills in the value according to the struct field's type.
func ResourceBuildStruct[T any](d *schema.ResourceData, structPtr *T) *T {
	v := reflect.ValueOf(structPtr).Elem()
	t := reflect.TypeOf(v.Interface())
	for i := 0; i < v.NumField(); i++ {
		tag := GetJSONKey(t.Field(i))
		tfName := CamelCaseToUnderscore(tag)
		val, ok := resourceRequestFieldValue(d, tfName)
		if ok {
			newVal := FillValue(val, v.Field(i).Interface())
			setVal := reflect.ValueOf(newVal)
			v.Field(i).Set(setVal)
		}
	}
	return resourceFixups(d, structPtr)
}

// resourceRequestFieldValue returns a field's value and whether to include it in
// the API request, applying field-specific handling before the default lookup.
func resourceRequestFieldValue(d *schema.ResourceData, name string) (interface{}, bool) {
	switch name {
	case "alert_rules":
		raw, diags := d.GetRawConfigAt(cty.Path{cty.GetAttrStep{Name: name}})
		if diags.HasError() || (raw.IsKnown() && raw.IsNull()) {
			// An omitted value leaves default-rule selection to the API, even when
			// refresh has populated the computed field with default rule IDs.
			return d.Get(name), false
		}
		//nolint:staticcheck // GetOk would omit explicitly set false, zero, and empty values.
		return d.GetOkExists(name)
	case "shared_with_accounts":
		// Refresh can populate an empty share set even when sharing was never
		// configured. Sending it on an unrelated update requires share permissions.
		val := d.Get(name)
		if d.Id() == "" {
			shares, exists := val.(*schema.Set)
			return val, exists && shares.Len() > 0
		}
		// Read the planned value even when clearing the collection so the
		// SDK receives a non-nil empty slice for intentional share removal.
		return val, d.HasChange(name)
	default:
		//nolint:staticcheck // GetOk would omit explicitly set false, zero, and empty values.
		return d.GetOkExists(name)
	}
}

// GetResource is a generic function for reading resources.
func GetResource(ctx context.Context, d *schema.ResourceData, m interface{}, readFunc ResourceReadFunc) error {
	apiClient := m.(*client.APIClient)
	if aid, ok := apiClient.GetConfig().Context.Value(accountGroupIdKey).(string); ok {
		ctx = context.WithValue(ctx, accountGroupIdKey, aid)
	}

	log.Printf("[INFO] Reading Thousandeyes Resource %s", d.Id())
	remote, err := readFunc(apiClient, d.Id())

	// Check if the resource no longer exists
	if err != nil && IsNotFoundError(err) {
		log.Printf("[INFO] Resource was deleted - will recreate it")
		d.SetId("") // Set ID to empty to mark the resource as non-existent
		return nil
	} else if err != nil {
		return err
	}

	// Continue with updating the state
	err = ResourceRead(ctx, d, remote)
	if err != nil {
		return err
	}

	return nil
}

// ResourceRead sets values for a schema.ResourceData object by names derived
// from the fields of the struct at the provided pointer.
func ResourceRead(ctx context.Context, d *schema.ResourceData, structPtr interface{}) error {
	v := reflect.ValueOf(structPtr).Elem()
	t := reflect.TypeOf(v.Interface())

	targetMaps := getTargetFieldsMaps(d, structPtr)
	// Even an empty raw state carries the type of the resource schema.
	stateFields := d.GetRawState().Type().AttributeTypes()
	rawConfig := d.GetRawConfig()

	for i := 0; i < v.NumField(); i++ {
		tag := GetJSONKey(t.Field(i))
		tfName := CamelCaseToUnderscore(tag)

		if slices.Contains(sensitiveFields, tfName) {
			continue
		}

		if v.Field(i).Kind() == reflect.Ptr && v.Field(i).IsNil() {
			continue
		}

		if _, hasAgentInterfaces := stateFields["agent_interfaces"]; tfName == "agents" && hasAgentInterfaces {
			agents, ok := v.Field(i).Interface().([]tests.TestAgentResponse)
			if ok {
				if err := d.Set("agent_interfaces", flattenAgentInterfaces(agents)); err != nil {
					return err
				}
			}
		}

		// Some API fields are renamed or collected into a nested Terraform block.
		destination := terraformReadFieldName(tfName)
		for target, fields := range targetMaps {
			if _, ok := fields[tfName]; ok {
				destination = target
				break
			}
		}
		fieldType, managed := stateFields[destination]
		if !managed {
			continue
		}
		// Raw state also carries Terraform's implicit ID. GetOk returns nil
		// for an attribute that is absent from the provider's writable schema.
		current, isConfigured := d.GetOk(destination)
		if current == nil {
			continue
		}
		if destination != tfName {
			_, isConfigured = d.GetOk(tfName)
		}

		val, err := ReadValue(v.Field(i).Interface())
		if err != nil {
			return err
		}
		if !rawConfig.IsNull() && rawConfig.IsKnown() {
			if ty := rawConfig.Type(); ty.IsObjectType() && ty.HasAttribute(tfName) {
				v := rawConfig.GetAttr(tfName)
				isConfigured = v.IsKnown() && !v.IsNull()
			}
		}
		ctx = context.WithValue(ctx, setInConfigKey, isConfigured)
		val, err = FixReadValues(ctx, targetMaps, val, &tfName)
		if err != nil {
			return err
		}
		if len(tfName) == 0 {
			continue
		}

		val = filterReadValueBySchema(val, fieldType)
		val = preserveNestedSensitiveFields(d, tfName, val)

		err = d.Set(tfName, val)
		if err != nil {
			return err
		}
	}

	for k, v := range targetMaps {
		fieldType, managed := stateFields[k]
		if !managed {
			continue
		}
		val := filterReadValueBySchema([]interface{}{v}, fieldType)
		if err := d.Set(k, val); err != nil {
			return err
		}
	}

	return nil
}

// filterReadValueBySchema removes extra keys from nested blocks. Map attributes
// can have arbitrary keys, so only object fields are filtered.
func filterReadValueBySchema(value interface{}, fieldType cty.Type) interface{} {
	switch value := value.(type) {
	case []interface{}:
		if fieldType.IsListType() || fieldType.IsSetType() {
			elementType := fieldType.ElementType()
			if !elementType.IsPrimitiveType() && len(value) != 0 {
				filtered := make([]interface{}, len(value))
				for i, element := range value {
					filtered[i] = filterReadValueBySchema(element, elementType)
				}
				return filtered
			}
		}
	case map[string]interface{}:
		if fieldType.IsObjectType() {
			fields := fieldType.AttributeTypes()
			filtered := make(map[string]interface{}, len(value))
			for name, element := range value {
				if elementType, ok := fields[name]; ok {
					filtered[name] = filterReadValueBySchema(element, elementType)
				}
			}
			return filtered
		}
	}
	return value
}

// preserveNestedSensitiveFields injects current state values for sensitive
// sub-fields into nested block values before they are written back via d.Set.
// The API never returns sensitive field values, so ReadValue produces maps
// that lack them. Without this, d.Set would overwrite the parent block and
// reset the sensitive sub-fields to empty strings.
func preserveNestedSensitiveFields(d *schema.ResourceData, tfName string, val interface{}) interface{} {
	valSlice, ok := val.([]interface{})
	if !ok {
		return val
	}

	current := d.Get(tfName)
	var currentList []interface{}
	switch c := current.(type) {
	case *schema.Set:
		currentList = c.List()
	case []interface{}:
		currentList = c
	default:
		return val
	}

	for i, elem := range valSlice {
		elemMap, ok := elem.(map[string]interface{})
		if !ok {
			continue
		}
		if i >= len(currentList) {
			continue
		}
		currentMap, ok := currentList[i].(map[string]interface{})
		if !ok {
			continue
		}
		for _, sf := range sensitiveFields {
			if _, exists := elemMap[sf]; !exists {
				if stateVal, exists := currentMap[sf]; exists && stateVal != "" {
					elemMap[sf] = stateVal
				}
			}
		}
	}

	return val
}

// getTargetFieldsMaps builds a map of target fields for resources where
// multiple flat API response fields map to a single nested Terraform block.
// Fields are pre-populated from the current state so that values the API
// doesn't return (nil pointers) keep their existing values instead of
// becoming empty strings, which would change the TypeSet hash and cause
// Terraform to silently drop config values during planning.
func getTargetFieldsMaps(d *schema.ResourceData, structPtr interface{}) map[string]map[string]interface{} {
	var res map[string]map[string]interface{}

	switch structPtr.(type) {
	case (*tests.SipServerTestResponse):
		res = map[string]map[string]interface{}{
			"target_sip_credentials": {
				"auth_user":     nil,
				"port":          nil,
				"protocol":      nil,
				"sip_registrar": nil,
				"user":          nil,
			},
		}
		if existing, ok := d.GetOk("target_sip_credentials"); ok {
			for _, item := range existing.(*schema.Set).List() {
				old := item.(map[string]interface{})
				for field := range res["target_sip_credentials"] {
					if val, exists := old[field]; exists {
						res["target_sip_credentials"][field] = val
					}
				}
			}
		}
	}

	return res
}

// serverHost removes an explicit port while preserving addresses without one.
func serverHost(server string) string {
	if host, _, err := net.SplitHostPort(server); err == nil {
		return host
	}
	return server
}

func terraformReadFieldName(name string) string {
	switch name {
	case "login_account_group":
		return "login_account_group_id"
	case "all_account_group_roles":
		return "all_account_group_role_ids"
	case "tests":
		return "test_ids"
	case "_links":
		return "link"
	case "o_auth":
		return "oauth"
	default:
		return name
	}
}

// FixReadValues adjusts certain values returned from ThousandEyes to make them
// processable by this Terraform plugin.  This includes removing extraneous
// information that ThousandEyes returns when querying certain resources (ie,
// when querying a group it may return a list of associated tests with details)
// and transforms certain values to match the expected schema.
// We need to account for this data on so that it does not get saved to state and
// cause conflict with configuration.
func FixReadValues(ctx context.Context, targetMaps map[string]map[string]interface{}, m interface{}, name *string) (interface{}, error) {
	aid, _ := ctx.Value(accountGroupIdKey).(string)

	// Set fields into map to match schema
	for targetField := range targetMaps {
		if _, ok := targetMaps[targetField][*name]; ok {
			targetMaps[targetField][*name] = m
			*name = ""
			return nil, nil
		}
	}

	apiField := *name
	*name = terraformReadFieldName(apiField)
	switch apiField {
	// Remove all fields from user definitions except for user ID.
	case "users":
		for i, v := range m.([]interface{}) {
			user := v.(map[string]interface{})
			m.([]interface{})[i] = user["uid"]
		}

	// Remove all fields from permission definitions except for permission ID.
	case "permissions":
		for i, v := range m.([]interface{}) {
			perm := v.(map[string]interface{})
			m.([]interface{})[i] = perm["permission_id"]
		}

	// Get login account group ID
	case "login_account_group":
		if lag, ok := m.(map[string]interface{}); ok {
			m = lag["aid"]
		}

	// Remove all fields from all account group roles definitions except for ID.
	case "all_account_group_roles":
		for i, v := range m.([]interface{}) {
			role := v.(map[string]interface{})
			m.([]interface{})[i] = role["role_id"]
		}

	// Parse account group roles to schema.
	case "account_group_roles":
		for i, v := range m.([]interface{}) {
			agr := v.(map[string]interface{})
			roles := agr["roles"].([]interface{})
			ag := agr["account_group"].(map[string]interface{})

			roleIds := make([]string, 0, len(roles))
			for _, r := range roles {
				role := r.(map[string]interface{})
				roleIds = append(roleIds, *role["role_id"].(*string))
			}

			m.([]interface{})[i] = map[string]interface{}{
				"account_group_id": ag["aid"],
				"role_ids":         roleIds,
			}
		}

	// Remove all fields from agent definitions except for agent ID.
	case "agents":
		for i, v := range m.([]interface{}) {
			agent := v.(map[string]interface{})
			m.([]interface{})[i] = agent["agent_id"]
		}

	// Ignore emulated device ID if it wasn't set
	case "emulated_device_id":
		if isSet, _ := ctx.Value(setInConfigKey).(bool); !isSet {
			*name = ""
			return nil, nil
		}

	// Normalize header order so API reordering does not cause drift.
	case "headers":
		if headers, ok := normalizeStringInterfaceSlice(m); ok {
			m = headers
		}

	// Return only host when host:port pattern obtained
	case "server":
		switch server := m.(type) {
		case string:
			m = serverHost(server)
		case *string:
			if server != nil {
				m = serverHost(*server)
			}
		}

	// Keep the IDs of all assigned rules, including API-selected defaults.
	case "alert_rules":
		for i, v := range m.([]interface{}) {
			rule := v.(map[string]interface{})
			m.([]interface{})[i] = rule["rule_id"]
		}

	// Remove all public BGP monitors. (ThousandEyes does not allow
	// specifying individual public BGP monitors, and all available
	// public BGP monitors are returned if public BGP monitors are enabled.)
	case "monitors":
		monitors := m.([]interface{})
		// Edit the monitors slice in place, to return the same type.
		i := 0
		for i < len(monitors) {
			monitor := monitors[i].(map[string]interface{})
			if *monitor["monitor_type"].(*tests.MonitorType) == tests.MONITORTYPE_PUBLIC {
				// Remove this item from the slice
				monitors = append(monitors[:i], monitors[i+1:]...)
			} else {
				monitors[i] = monitor["monitor_id"]
				i = i + 1
			}
		}
		m = monitors

	// Remove all dns_server fields except for the server name.
	case "dns_servers":
		for i, v := range m.([]interface{}) {
			servers := v.(map[string]interface{})
			m.([]interface{})[i] = servers["server_name"]
		}

	// Remove all label fields except for the label ID.
	// This is required because some customers are still using the old provider v1
	// In v1 it was possible to assign labels to tests by ID, but in v2+ it is not.
	// Eventually this can be removed
	case "labels":
		for i, v := range m.([]interface{}) {
			label := v.(map[string]interface{})
			m.([]interface{})[i] = label["label_id"]
		}

	// Endpoint selectors are mapped separately to top-level Terraform attributes.
	case "agent_selector_config":
		*name = ""
		return nil, nil

	// Tags are managed through separate tag and tag assignment resources.
	case "tags":
		*name = ""
		return nil, nil

	// Vault credentials are not managed by the provider yet.
	case "vault_credentials":
		*name = ""
		return nil, nil

	// custom_headers is represented as a single nested block in schema, so wrap
	// the decoded object into a one-item slice before writing state.
	case "custom_headers":
		if m == nil {
			return nil, nil
		}
		if customHeaders, ok := m.(map[string]interface{}); ok {
			customHeaders["root"] = normalizeStringMap(customHeaders["root"])
			customHeaders["all"] = normalizeStringMap(customHeaders["all"])
			customHeaders["domains"] = normalizeNestedStringMap(customHeaders["domains"])
			m = customHeaders
		}
		if _, ok := m.([]interface{}); !ok {
			m = []interface{}{m}
		}

	// download_limit may appear as a string instead of an integer.
	case "download_limit":
		var err error
		if reflect.TypeOf(m) == reflect.TypeOf("") {
			if m.(string) == "" {
				m = 0
			} else {
				m, err = strconv.Atoi(m.(string))
				if err != nil {
					return nil, err
				}
			}
		}

	// Remove the owning account from the list of shared accounts.
	case "shared_with_accounts":
		accounts := m.([]interface{})
		if len(aid) == 0 {
			if len(accounts) > 1 {
				return nil, errors.New("Resources are shared between account groups, but account_group_id is not set.")
			}
			// A single listed account should be the owning account group.
			if len(accounts) == 1 {
				return nil, nil
			}
		}
		i := 0
		for i < len(accounts) {
			account := accounts[i].(map[string]interface{})
			//  Compare to account group ID stored in global variable.
			shared_aid := account["aid"].(*string)
			if *shared_aid == aid {
				// Remove this item from the slice
				accounts = append(accounts[:i], accounts[i+1:]...)
			} else {
				accounts[i] = shared_aid
				i = i + 1
			}
		}
		m = accounts

	case "notifications":
		var e interface{}
		var err error

		notifications := m.(map[string]interface{})

		// this is a special case to handle internal email structure inside the notifications block
		e, err = FixReadValues(ctx, nil, notifications["email"].(map[string]interface{}), getPointer("email"))
		if err != nil {
			return nil, err
		}

		// third party notifications
		var tp interface{}
		if _, ok := notifications["third_party"]; ok {
			tp, err = FixReadValues(ctx, nil, notifications["third_party"].([]interface{}), getPointer("third_party"))
			if err != nil {
				return nil, err
			}
		} else {
			tp = nil
		}

		// webhook notifications
		var w interface{}
		if _, ok := notifications["webhook"]; ok {
			w, err = FixReadValues(ctx, nil, notifications["webhook"].([]interface{}), getPointer("webhook"))
			if err != nil {
				return nil, err
			}
		} else {
			w = nil
		}

		// custom webhook notifications
		var cw interface{}
		if _, ok := notifications["custom_webhook"]; ok {
			cw, err = FixReadValues(ctx, nil, notifications["custom_webhook"].([]interface{}), getPointer("custom_webhook"))
			if err != nil {
				return nil, err
			}
		} else {
			cw = nil
		}

		// update the notifications block if the email block is present and contains recipients, or
		// the third party notifications are present, or webhook notifications are present.
		// Otherwise set the whole notifications block to nil
		if (e == nil || len(e.([]interface{})) == 0) &&
			(tp == nil || len(tp.([]interface{})) == 0) &&
			(w == nil || len(w.([]interface{})) == 0) &&
			(cw == nil || len(cw.([]interface{})) == 0) {
			// *name = ""
			m = nil
		} else {
			// Add the third party map and or webhook map to the notifications map if they are present
			// if they're not configured, then the API doesn't return them at all
			if tp != nil {
				notifications["third_party"] = tp
			}

			if w != nil {
				notifications["webhook"] = w
			}

			if cw != nil {
				notifications["custom_webhook"] = cw
			}

			notifications["email"] = e
			m = []interface{}{
				notifications,
			}
		}

	case "email":
		if _, ok := m.(*string); !ok {
			if len(m.(map[string]interface{})["recipients"].([]interface{})) == 0 {
				m = nil
			} else {
				m = []interface{}{
					m.(map[string]interface{}),
				}
			}
		}

	// remove all fields except the integration ID and type to
	// mimick the behavior of the example in our docs for a
	// regular create API request for alert rules, where only
	// these two fields are passed
	case "third_party":
		for i, v := range m.([]interface{}) {
			tpn := v.(map[string]interface{})
			m.([]interface{})[i] = map[string]interface{}{
				"integration_id":   tpn["integration_id"],
				"integration_type": tpn["integration_type"],
			}
		}

	case "webhook":
		for i, v := range m.([]interface{}) {
			webhookNotifications := v.(map[string]interface{})
			m.([]interface{})[i] = map[string]interface{}{
				"integration_id":   webhookNotifications["integration_id"],
				"integration_type": webhookNotifications["integration_type"],
			}
		}

	case "custom_webhook":
		for i, v := range m.([]interface{}) {
			webhookNotifications := v.(map[string]interface{})
			m.([]interface{})[i] = map[string]interface{}{
				"integration_id":   webhookNotifications["integration_id"],
				"integration_type": webhookNotifications["integration_type"],
			}
		}

	case "tests":
		for i, v := range m.([]interface{}) {
			test := v.(map[string]interface{})
			m.([]interface{})[i] = test["test_id"]
		}

	case "_links":
		if self, ok := m.(map[string]interface{})["self"].(map[string]interface{}); ok {
			m = self["href"]
		}

	case "created_date", "modified_date", "date_registered", "last_login":
		{
			// Tags expose modified_date through explicit handling in resource_tag read.
			// Skip generic processing for this field to avoid wrapper type drift issues.
			if *name == "modified_date" && ctx.Value(tagsKey) != nil {
				*name = ""
				return nil, nil
			}

			switch v := m.(type) {
			case *time.Time:
				m = v.Format(time.RFC3339)
			case time.Time:
				m = v.Format(time.RFC3339)
			case *string:
				if v == nil {
					*name = ""
					return nil, nil
				}
				m = *v
			case string:
				m = v
			default:
				*name = ""
				return nil, nil
			}
		}

	// Ignore nullable fields (already set); skip assignments for Tags (used in Tags Assignments).
	case "icon", "description", "legacy_id", "assignments":
		isTags := ctx.Value(tagsKey)
		if isTags != nil {
			*name = ""
			return nil, nil
		}

	case "aid":
		isTags := ctx.Value(tagsKey)
		if isTags != nil {
			switch v := m.(type) {
			case *int32:
				if v == nil {
					*name = ""
					return nil, nil
				}
				m = fmt.Sprintf("%v", *v)
			case *int64:
				if v == nil {
					*name = ""
					return nil, nil
				}
				m = fmt.Sprintf("%v", *v)
			case int32, int64, float32, float64, string:
				m = fmt.Sprintf("%v", v)
			default:
				*name = ""
				return nil, nil
			}
		}

	case "o_auth":
		if m == nil {
			return nil, nil
		}
		if oauthMap, ok := m.(map[string]interface{}); ok && len(oauthMap) == 0 {
			return nil, nil
		}
		if _, ok := m.([]interface{}); !ok {
			m = []interface{}{m}
		}

	}

	return m, nil
}

// unwrapSDKNullable recognizes the IsSet/Get method pair used by generated SDK
// nullable values. The boolean result reports whether value is such a wrapper;
// a recognized wrapper may still unwrap to nil when it is unset or explicitly null.
func unwrapSDKNullable(value interface{}) (interface{}, bool) {
	original := reflect.ValueOf(value)
	if !original.IsValid() {
		return nil, false
	}

	isSetMethod := original.MethodByName("IsSet")
	getMethod := original.MethodByName("Get")
	if !isSetMethod.IsValid() || !getMethod.IsValid() ||
		isSetMethod.Type().NumIn() != 0 || isSetMethod.Type().NumOut() != 1 ||
		isSetMethod.Type().Out(0).Kind() != reflect.Bool ||
		getMethod.Type().NumIn() != 0 || getMethod.Type().NumOut() != 1 {
		return nil, false
	}

	if !isSetMethod.Call(nil)[0].Bool() {
		return nil, true
	}
	unwrapped := getMethod.Call(nil)[0]
	if unwrapped.Kind() == reflect.Pointer && unwrapped.IsNil() {
		return nil, true
	}
	return unwrapped.Interface(), true
}

// ReadValue returns a value with key names for which Terraform will be able to
// identify in the Schema.  This is required because calling the Set function on
// a struct results in the JSON tag name (instead of the Terraform config key)
// being used for schema lookups.
func ReadValue(structPtr interface{}) (interface{}, error) {
	v := reflect.Indirect(reflect.ValueOf(structPtr))
	if !v.IsValid() {
		return nil, nil
	}
	if value, ok := unwrapSDKNullable(structPtr); ok {
		return value, nil
	}

	var err error
	t := v.Type()
	switch t.Kind() {
	case reflect.Struct:
		// For structs, return a map with key names set to be translations of
		// the JSON key names.
		if t == reflect.TypeOf(time.Time{}) {
			return structPtr, nil
		}
		newMap := make(map[string]interface{})
		for i := 0; i < v.NumField(); i++ {
			tag := GetJSONKey(t.Field(i))
			tfName := CamelCaseToUnderscore(tag)

			if slices.Contains(sensitiveFields, tfName) {
				continue
			}
			if v.Field(i).Kind() == reflect.Ptr && v.Field(i).IsNil() {
				continue
			}
			// check for unexported fields
			if v.Field(i).CanInterface() {
				newMap[tfName], err = ReadValue(v.Field(i).Interface())
			}
		}
		if err != nil {
			return nil, err
		}
		return newMap, nil
	case reflect.Slice:
		// If it's a list, create an empty version of
		// that collection type, and then recurse for each child value (passing the
		// extended key name).
		var newSlice []interface{}
		for i := 0; i < v.Len(); i++ {
			newVal, err := ReadValue(v.Index(i).Interface())
			if err != nil {
				return nil, err
			}
			newSlice = append(newSlice, newVal)
		}
		return newSlice, nil

	default:
		return structPtr, nil
	}
}

// resourceFixups sanitizes values to ensure that the ThousandEyes API
// behavior does not surprise Terraform's state.
func resourceFixups[T any](d *schema.ResourceData, structPtr *T) *T {
	v := reflect.ValueOf(structPtr).Elem()
	t := reflect.TypeOf(v.Interface())

	// When changing networkMeasurements, the ThousandEyes API
	// modifies other flags as well.
	if d.HasChange("network_measurements") {
		// TE API automatically sets bandwidthMeasurements to
		// true. This is not ideal when using cloud agents, as it's
		// not supported. Better to let users explicitly set it to
		// true.
		_, bandwidthMeasurementsSet := d.GetOk("bandwidth_measurements")
		_, hasBandwidthMeasurementsField := t.FieldByName("BandwidthMeasurements")
		if hasBandwidthMeasurementsField && !bandwidthMeasurementsSet {
			setVal := reflect.ValueOf(getPointer(false))
			v.FieldByName("BandwidthMeasurements").Set(setVal)
			d.Set("bandwidth_measurements", false)
		}

		// TE API automatically sets bgpMeasurements to
		// true. This is not ideal when using cloud agents, as it's
		// not supported. Better to let users explicitly set it to
		// true.
		_, bgpMeasurementsSet := d.GetOk("bgp_measurements")
		_, hasBgpMeasurements := t.FieldByName("BgpMeasurements")
		if hasBgpMeasurements && !bgpMeasurementsSet {
			setVal := reflect.ValueOf(getPointer(false))
			v.FieldByName("BgpMeasurements").Set(setVal)
			d.Set("bgp_measurements", false)
		}
	}

	agentsFieldType, hasAgents := t.FieldByName("Agents")
	// Cloud and Enterprise tests use agent objects. Endpoint tests use string
	// IDs, which ResourceBuildStruct already maps without these fixups.
	if hasAgents && t.Name() != "AccountGroupRequest" &&
		agentsFieldType.Type.Kind() == reflect.Slice && agentsFieldType.Type.Elem().Kind() == reflect.Struct {
		scrappedAgents := expandAgents(d.Get("agents"))
		if resourceDataHasField(d, "agent_interfaces") {
			scrappedAgents = applyAgentInterfaces(scrappedAgents, d.Get("agent_interfaces"))
		}
		if _, hasAgentInterfaces := t.FieldByName("AgentInterfaces"); hasAgentInterfaces {
			v.FieldByName("AgentInterfaces").Set(reflect.Zero(v.FieldByName("AgentInterfaces").Type()))
		}
		agentsField := v.FieldByName("Agents")
		agentsField.Set(agentsForFieldType(scrappedAgents, agentsField.Type()))
	}

	_, hasOAuth := t.FieldByName("OAuth")
	if hasOAuth {
		val, ok := d.GetOk("oauth")
		if ok {
			newVal := FillValue(val, v.FieldByName("OAuth").Interface())
			setVal := reflect.ValueOf(newVal)
			v.FieldByName("OAuth").Set(setVal)
		}
	}

	// When protocol is ICMP, ensure port is explicitly set to nil
	// This is required when updating from TCP/UDP to ICMP
	_, hasProtocol := t.FieldByName("Protocol")
	_, hasPort := t.FieldByName("Port")
	if hasProtocol && hasPort {
		protocol, ok := d.GetOk("protocol")
		if ok && protocol == "icmp" {
			// Explicitly set port to nil for ICMP tests
			v.FieldByName("Port").Set(reflect.Zero(v.FieldByName("Port").Type()))
		}
	}

	return structPtr
}

// ResourceUpdate updates values of a struct for the provided pointer if
// matching changes for those values are found in a provided
// schema.ResourceData object.
func ResourceUpdate[T any](d *schema.ResourceData, structPtr *T) *T {
	d.Partial(true)
	v := reflect.ValueOf(structPtr).Elem()
	t := reflect.TypeOf(v.Interface())
	for i := 0; i < v.NumField(); i++ {
		tag := GetJSONKey(t.Field(i))
		tfName := CamelCaseToUnderscore(tag)
		if d.HasChange(tfName) {
			newVal := FillValue(d.Get(tfName), v.Field(i).Interface())
			setVal := reflect.ValueOf(newVal)
			v.Field(i).Set(setVal)
		}
	}
	d.Partial(false)
	return resourceFixups(d, structPtr)
}

// ResourceSchemaBuild creates a map of schemas based on the fields
// of the provided struct.
func ResourceSchemaBuild(referenceStruct interface{}, schemas map[string]*schema.Schema, schemasOverride map[string]*schema.Schema) map[string]*schema.Schema {
	newSchema := map[string]*schema.Schema{}
	v := reflect.ValueOf(referenceStruct)
	t := reflect.TypeOf(referenceStruct)

	for i := 0; i < v.NumField(); i++ {
		tag := GetJSONKey(t.Field(i))
		tfName := CamelCaseToUnderscore(tag)

		// use the override if there is one
		if len(schemasOverride) > 0 {
			if val, ok := schemasOverride[tfName]; ok {
				newSchema[tfName] = val
			} else if val, ok := schemas[tfName]; ok {
				newSchema[tfName] = val
			}
		} else {
			if val, ok := schemas[tfName]; ok {
				newSchema[tfName] = val
			}
		}
	}

	// Newer SDK models represent a source interface as sourceIpAddress on
	// each agent instead of exposing the legacy top-level agentInterfaces
	// field. Keep the provider's agent_interfaces abstraction for any request
	// whose agent element supports that field.
	if agentsField, ok := t.FieldByName("Agents"); ok && agentsField.Type.Kind() == reflect.Slice {
		agentType := agentsField.Type.Elem()
		if agentType.Kind() == reflect.Struct {
			if _, supportsSourceIP := agentType.FieldByName("SourceIpAddress"); supportsSourceIP {
				if agentInterfacesSchema, exists := schemas["agent_interfaces"]; exists {
					newSchema["agent_interfaces"] = agentInterfacesSchema
				}
			}
		}
	}

	// instead of "_links"
	if _, ok := schemas["link"]; ok {
		newSchema["link"] = schemas["link"]
	}

	return newSchema
}

// FillValue takes a value from the Terraform resource data and translates it
// to the correct type, based on the type of the target parameter.
func FillValue(source interface{}, target interface{}) interface{} {
	// We determine how to interpret the supplied value based on
	// the type of the target argument.
	vt := reflect.ValueOf(target)
	sourceType := reflect.TypeOf(source)
	sourceValue := reflect.ValueOf(source)
	switch vt.Kind() {
	case reflect.Ptr:
		// Check if this is an empty string that should be converted to nil for specific types
		// This is determined by checking if the target type name is in our emptyStringToNilTypes list
		if str, isString := source.(string); isString && str == "" {
			targetType := reflect.TypeOf(target)
			if targetType.Elem().Kind() == reflect.String {
				// For string-based types (including enums), check the type name
				typeName := targetType.Elem().Name()
				if slices.Contains(emptyStringToNilTypes, typeName) {
					// Return nil pointer for this type
					return reflect.Zero(targetType).Interface()
				}
			}
		}
		p := reflect.New(reflect.TypeOf(target).Elem())
		newVal := FillValue(source, p.Elem().Interface())
		p.Elem().Set(reflect.ValueOf(newVal))
		return p.Interface()
	case reflect.Slice:
		// When the target is a slice, we create a new slice of the same type,
		// then recurse with the value of each element.
		tt := reflect.TypeOf(target)
		tte := reflect.TypeOf(target).Elem() // The type of items in the slice
		ntte := reflect.New(tte).Elem()
		// Preserve an explicitly empty Terraform collection as a non-nil empty
		// slice. Several API request models use `omitempty`, where nil means
		// "leave unchanged" and an empty slice means "clear this collection".
		newSlice := reflect.MakeSlice(tt, 0, 0)

		vs := reflect.ValueOf(source)
		// If source is a *Set, we dereference it and convert it to a
		// List so we can iterate over its elements.
		if vs.Type() == reflect.TypeOf(&schema.Set{}) {
			vs = reflect.ValueOf(source.(*schema.Set).List())
		}

		for i := 0; i < vs.Len(); i++ {
			toAppend := FillValue(vs.Index(i).Interface(), ntte.Interface())
			appendVal := reflect.ValueOf(toAppend)
			newSlice = reflect.Append(newSlice, appendVal)
		}
		return newSlice.Interface()
	case reflect.Map:
		// When the target is a map, convert source map entries to the target key/value types.
		tt := reflect.TypeOf(target)
		if source == nil {
			return reflect.Zero(tt).Interface()
		}
		if sourceType.ConvertibleTo(tt) {
			return sourceValue.Convert(tt).Interface()
		}
		if sourceValue.Kind() != reflect.Map {
			return reflect.Zero(tt).Interface()
		}
		newMap := reflect.MakeMapWithSize(tt, sourceValue.Len())
		keyTarget := reflect.New(tt.Key()).Elem().Interface()
		valTarget := reflect.New(tt.Elem()).Elem().Interface()
		iter := sourceValue.MapRange()
		for iter.Next() {
			newKey := FillValue(iter.Key().Interface(), keyTarget)
			newVal := FillValue(iter.Value().Interface(), valTarget)
			newMap.SetMapIndex(reflect.ValueOf(newKey), reflect.ValueOf(newVal))
		}
		return newMap.Interface()
	case reflect.Struct:
		// When the target is a struct, we assume that the source is a map
		// containing values corresponding to the struct's fields, then
		// recurse on each value looked up to get the value to be set.

		// Due to limitations of Terraform's schema handling, some maps may
		// be delivered inside single-item slices.  This occurs when maps
		// must be declared as lists of terraform resources, whether to
		// define specific key names or to have values of mixed types,
		// neither of which is supported by Terraform's implementation of
		// maps.
		vs := reflect.ValueOf(source)
		structSource := source
		if vs.Kind() == reflect.Slice {
			if vs.Len() == 0 {
				source = nil
			} else {
				structSource = source.([]interface{})[0]
			}
		} else if vs.Kind() == reflect.Ptr {
			structSource = source.(*schema.Set).List()
			if len(structSource.([]interface{})) != 0 {
				structSource = structSource.([]interface{})[0]
			} else {
				source = nil
			}
		}
		t := reflect.TypeOf(vt.Interface())
		newStruct := reflect.New(t).Interface()
		setStruct := reflect.ValueOf(newStruct).Elem()
		if source != nil {
			m, ok := structSource.(map[string]interface{})
			if !ok {
				return setStruct.Interface()
			}
			for i := 0; i < vt.NumField(); i++ {
				tag := GetJSONKey(t.Field(i))
				tfName := CamelCaseToUnderscore(tag)
				if mv, ok := m[tfName]; ok {
					newVal := FillValue(mv, vt.Field(i).Interface())
					setStruct.Field(i).Set(reflect.ValueOf(newVal))
				}
			}
		}
		return setStruct.Interface()
	case reflect.Int:
		// Values destined to be ints may come to us as strings.
		if reflect.TypeOf(source).Kind() == reflect.String {
			i, _ := strconv.ParseInt(source.(string), 10, 32)
			return int(i)
		}

		return source

	case reflect.Int64:
		// Values destined to be int64 may come to us as strings.
		if sourceType.ConvertibleTo(vt.Type()) {
			return sourceValue.Convert(vt.Type()).Interface()
		}
		if reflect.TypeOf(source).Kind() == reflect.String {
			i, _ := strconv.ParseInt(source.(string), 10, 64)
			return i
		}

		return int64(source.(int))

	case reflect.Int32:
		// Values destined to be int32 may come to us as strings.
		if sourceType.ConvertibleTo(vt.Type()) {
			return sourceValue.Convert(vt.Type()).Interface()
		}
		if reflect.TypeOf(source).Kind() == reflect.String {
			i, _ := strconv.ParseInt(source.(string), 10, 32)
			return int32(i)
		}

		return int32(source.(int))

	default:
		// If we haven't matched one of the above cases, then there
		// is likely no reason to translate.
		if sourceType.ConvertibleTo(vt.Type()) {
			return sourceValue.Convert(vt.Type()).Interface()
		}
		return source
	}
}

// UnderscoreToLowerCamelCase translates from words separated by
// underscores to camel case with initial lowercase.
// ie, a_string would become aString
func UnderscoreToLowerCamelCase(s string) string {
	// We have a map of exceptions to the usual conversion logic.
	exceptions := map[string]string{
		"ip_addresses": "IPAddresses",
	}
	if val, ok := exceptions[s]; ok {
		return val
	}
	s = strings.ToLower(s)
	s = strings.Replace(s, "_", " ", -1)
	s = strings.Title(s)
	s = strings.Replace(s, " ", "", -1)
	firstChar := string(s[0])
	s = strings.Replace(s, firstChar, strings.ToLower(firstChar), 1)
	return s
}

// CamelCaseToUnderscore translates from camel case (with any leading case)
// to underscore separated words.
// ie, either aString and AString would become a_string
func CamelCaseToUnderscore(s string) string {
	input := []rune(s)
	output := []rune{}
	for i, r := range input {
		if unicode.IsUpper(r) {
			if i != 0 && i < len(input)-1 {
				if unicode.IsLower(input[i+1]) {
					output = append(output, []rune("_")[0])
				}
			}
			output = append(output, unicode.ToLower(r))
		} else {
			output = append(output, r)
		}
	}
	return string(output)
}

// GetJSONKey returns the JSON object key for the struct which is represented
// by the passed reflect.StructField instance.
func GetJSONKey(v reflect.StructField) string {
	s := v.Tag.Get("json")
	return strings.Split(s, ",")[0]
}

func SetAidFromContext[T RequestWithAid[T]](ctx context.Context, req T) T {
	aid, ok := ctx.Value(accountGroupIdKey).(string)
	if ok && len(aid) > 0 {
		return req.Aid(aid)
	}
	return req
}

func getPointer[T any](v T) *T {
	return &v
}

func normalizeStringInterfaceSlice(v interface{}) ([]interface{}, bool) {
	switch headers := v.(type) {
	case []interface{}:
		out := make([]string, 0, len(headers))
		for _, item := range headers {
			s, ok := item.(string)
			if !ok {
				return nil, false
			}
			out = append(out, s)
		}
		sort.Strings(out)
		normalized := make([]interface{}, 0, len(out))
		for _, item := range out {
			normalized = append(normalized, item)
		}
		return normalized, true
	case []string:
		out := append([]string(nil), headers...)
		sort.Strings(out)
		normalized := make([]interface{}, 0, len(out))
		for _, item := range out {
			normalized = append(normalized, item)
		}
		return normalized, true
	default:
		return nil, false
	}
}

func normalizeStringMap(v interface{}) map[string]interface{} {
	switch m := v.(type) {
	case nil:
		return map[string]interface{}{}
	case map[string]interface{}:
		return m
	case map[string]string:
		out := make(map[string]interface{}, len(m))
		for k, val := range m {
			out[k] = val
		}
		return out
	case *map[string]string:
		if m == nil {
			return map[string]interface{}{}
		}
		out := make(map[string]interface{}, len(*m))
		for k, val := range *m {
			out[k] = val
		}
		return out
	case *map[string]interface{}:
		if m == nil {
			return map[string]interface{}{}
		}
		return *m
	default:
		return map[string]interface{}{}
	}
}

func normalizeNestedStringMap(v interface{}) map[string]interface{} {
	switch m := v.(type) {
	case nil:
		return map[string]interface{}{}
	case map[string]interface{}:
		out := make(map[string]interface{}, len(m))
		for k, val := range m {
			out[k] = normalizeStringMap(val)
		}
		return out
	case map[string]map[string]string:
		out := make(map[string]interface{}, len(m))
		for k, val := range m {
			out[k] = normalizeStringMap(val)
		}
		return out
	case *map[string]map[string]string:
		if m == nil {
			return map[string]interface{}{}
		}
		out := make(map[string]interface{}, len(*m))
		for k, val := range *m {
			out[k] = normalizeStringMap(val)
		}
		return out
	case *map[string]interface{}:
		if m == nil {
			return map[string]interface{}{}
		}
		out := make(map[string]interface{}, len(*m))
		for k, val := range *m {
			out[k] = normalizeStringMap(val)
		}
		return out
	default:
		return map[string]interface{}{}
	}
}

func checkDomainRecordTypeExists(domain string) bool {
	matched, _ := regexp.MatchString(`^.+ ([A-Z]+)$`, domain)
	return matched
}
