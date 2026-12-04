//go:build all || resource_agent || data_agent

package taskagent

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUnitAgentFlatten_EveryFieldOfAnAgent(t *testing.T) {
	agent := poolAgentAPI(9, "hosted")
	agent.AccessPoint = converter.String("https://pool.example.invalid/agent/9")
	agent.Authorization.AuthorizationUrl = converter.String("https://auth.example.invalid/token")
	agent.Authorization.PublicKey = &taskagent.TaskAgentPublicKey{Exponent: &[]byte{1, 0, 1}, Modulus: &[]byte{0xde, 0xad}}
	agent.Properties = map[string]interface{}{"$type": "x", "k": map[string]interface{}{"$type": "System.String", "$value": "v"}}
	requested := azuredevops.Time{Time: time.Date(2026, 12, 5, 8, 30, 0, 0, time.UTC)}
	agent.PendingUpdate = &taskagent.TaskAgentUpdate{
		CurrentState: converter.String("queued"),
		Reason:       &taskagent.TaskAgentUpdateReason{Code: converter.ToPtr(taskagent.TaskAgentUpdateReasonTypeValues.Manual)},
		RequestedBy:  &webapi.IdentityRef{DisplayName: converter.String("Operator"), Id: converter.String("abc")},
		RequestTime:  &requested,
		SourceVersion: &taskagent.PackageVersion{
			Major: converter.Int(3), Minor: converter.Int(225), Patch: converter.Int(0),
		},
		TargetVersion: &taskagent.PackageVersion{Major: converter.Int(4), Minor: converter.Int(0)},
	}

	got, diags := flattenPoolAgent(agent)
	require.False(t, diags.HasError(), "%v", diags)

	assert.Equal(t, int64(9), got.AgentID.ValueInt64())
	assert.Equal(t, "https://pool.example.invalid/agent/9", got.AccessPoint.ValueString())
	assert.Equal(t, "https://auth.example.invalid/token", got.AuthorizationURL.ValueString())
	assert.Equal(t, "2028e787-a9e8-4f7b-916e-99ec18dc93f2", got.ClientID.ValueString())
	assert.Equal(t, "AQAB", got.PublicKey.Attributes()["exponent"].(types.String).ValueString())
	assert.Equal(t, "3q0=", got.PublicKey.Attributes()["modulus"].(types.String).ValueString())
	assert.Equal(t, map[string]attr.Value{"k": types.StringValue("v")}, got.Properties.Elements())

	update := got.PendingUpdate.Attributes()
	assert.Equal(t, "queued", update["current_state"].(types.String).ValueString())
	assert.Equal(t, "manual", update["reason"].(types.String).ValueString())
	assert.Equal(t, "2026-12-05T08:30:00Z", update["request_time"].(types.String).ValueString())
	assert.Equal(t, "3.225.0", update["source_version"].(types.String).ValueString())
	assert.Equal(t, "4.0.0", update["target_version"].(types.String).ValueString(), "a missing part reads as zero")
	assert.Equal(t, "Operator", update["requested_by"].(types.Object).Attributes()["display_name"].(types.String).ValueString())
}

func TestUnitAgentFlatten_MissingPartsAreNullOrEmpty(t *testing.T) {
	got, diags := flattenPoolAgent(&taskagent.TaskAgent{Id: converter.Int(1)})
	require.False(t, diags.HasError(), "%v", diags)

	assert.True(t, got.PublicKey.IsNull())
	assert.True(t, got.PendingUpdate.IsNull())
	assert.True(t, got.Status.IsNull())
	assert.True(t, got.CreatedOn.IsNull())
	assert.True(t, got.ClientID.IsNull())
	assert.True(t, got.Enabled.IsNull())
	assert.False(t, got.UserCapabilities.IsNull(), "capabilities the service omits read as an empty map")
	assert.Empty(t, got.UserCapabilities.Elements())
	assert.False(t, got.Properties.IsNull())
}

func TestUnitAgentFlatten_PublicKeyWithoutModulusIsNotReturned(t *testing.T) {
	agent := poolAgentAPI(1, "a")
	agent.Authorization.PublicKey = &taskagent.TaskAgentPublicKey{Exponent: &[]byte{1}}
	got, diags := flattenPoolAgent(agent)
	require.False(t, diags.HasError())
	assert.True(t, got.PublicKey.IsNull())
}

func TestUnitAgentFlatten_DerivedCapabilitiesAreDropped(t *testing.T) {
	m := poolAgentStringMap(map[string]string{"Agent.Name": "n", "Agent.Version": "1", "Agent.OS": "Linux", "git": "2.40"})
	got, diags := poolAgentWithoutDerivedCapabilities(m)
	require.False(t, diags.HasError())
	assert.Equal(t, map[string]attr.Value{"Agent.OS": types.StringValue("Linux"), "git": types.StringValue("2.40")}, got.Elements())
	assert.Len(t, m.Elements(), 4, "the input map is not modified")
}

func TestUnitAgentPublicKey_Decoding(t *testing.T) {
	obj := func(exponent, modulus string) types.Object {
		o, diags := types.ObjectValue(poolAgentPublicKeyAttrTypes, map[string]attr.Value{
			"exponent": types.StringValue(exponent), "modulus": types.StringValue(modulus),
		})
		require.False(t, diags.HasError())
		return o
	}
	key, err := poolAgentPublicKeyFromObject(obj("AQAB", "3q0="))
	require.NoError(t, err)
	assert.Equal(t, []byte{1, 0, 1}, *key.Exponent)
	assert.Equal(t, []byte{0xde, 0xad}, *key.Modulus)

	for name, o := range map[string]types.Object{"exponent": obj("!!", "AQAB"), "modulus": obj("AQAB", "not base64")} {
		_, err := poolAgentPublicKeyFromObject(o)
		require.Error(t, err, name)
		assert.Contains(t, err.Error(), name)
	}
	for _, o := range []types.Object{types.ObjectNull(poolAgentPublicKeyAttrTypes), types.ObjectUnknown(poolAgentPublicKeyAttrTypes)} {
		key, err := poolAgentPublicKeyFromObject(o)
		require.NoError(t, err)
		assert.Nil(t, key)
	}
}

func TestUnitAgentID_Parse(t *testing.T) {
	poolID, agentID, err := parsePoolAgentID("12/34")
	require.NoError(t, err)
	assert.Equal(t, 12, poolID)
	assert.Equal(t, 34, agentID)
	assert.Equal(t, "12/34", poolAgentID(12, 34))

	for _, bad := range []string{"", "1", "1/2/3", "a/2", "1/b", "-1/2", "1/-2", "1/"} {
		_, _, err := parsePoolAgentID(bad)
		assert.Error(t, err, bad)
	}
}

func TestUnitAgentSchema_BaseAttributes(t *testing.T) {
	resp := resource.SchemaResponse{}
	NewAgentResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError())
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())

	for _, name := range []string{"pool_id", "name", "version"} {
		assert.True(t, resp.Schema.Attributes[name].IsRequired(), name)
	}
	for _, name := range []string{"enabled", "max_parallelism", "user_capabilities", "system_capabilities", "os_description"} {
		a := resp.Schema.Attributes[name]
		assert.True(t, a.IsOptional() && a.IsComputed(), "%s is optional and computed: the service defaults it", name)
	}
	assert.True(t, resp.Schema.Attributes["authorization_public_key"].IsOptional())
	for _, name := range []string{
		"id", "agent_id", "authorization_client_id", "authorization_url", "access_point", "provisioning_state",
		"status", "status_changed_on", "created_on", "pending_update", "properties",
	} {
		a := resp.Schema.Attributes[name]
		assert.True(t, a.IsComputed() && !a.IsOptional() && !a.IsRequired(), "%s is computed only", name)
	}
}

// What the service cannot change on an existing agent forces a new one.
func TestUnitAgentSchema_ImmutableAttributesRequireReplace(t *testing.T) {
	resp := resource.SchemaResponse{}
	NewAgentResource().Schema(context.Background(), resource.SchemaRequest{}, &resp)

	replaces := func(a schema.Attribute) bool {
		var descriptions []string
		switch v := a.(type) {
		case schema.Int64Attribute:
			for _, m := range v.PlanModifiers {
				descriptions = append(descriptions, m.Description(context.Background()))
			}
		case schema.MapAttribute:
			for _, m := range v.PlanModifiers {
				descriptions = append(descriptions, m.Description(context.Background()))
			}
		case schema.SingleNestedAttribute:
			for _, m := range v.PlanModifiers {
				descriptions = append(descriptions, m.Description(context.Background()))
			}
		}
		return strings.Contains(strings.ToLower(strings.Join(descriptions, " ")), "destroy and recreate")
	}
	for _, name := range []string{"pool_id", "system_capabilities", "authorization_public_key"} {
		assert.True(t, replaces(resp.Schema.Attributes[name]), "%s forces a new agent", name)
	}
	for _, name := range []string{"enabled", "max_parallelism", "user_capabilities"} {
		assert.False(t, replaces(resp.Schema.Attributes[name]), "%s updates in place", name)
	}
}

func TestUnitAgentValidators(t *testing.T) {
	check := func(v validator.String, in string) bool {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(in)}, resp)
		return resp.Diagnostics.HasError()
	}
	for _, key := range []string{"Agent.Name", "Agent.Version"} {
		assert.True(t, check(poolAgentNotDerivedKey{}, key), key)
	}
	for _, key := range []string{"Agent.OS", "agent.name", "git"} {
		assert.False(t, check(poolAgentNotDerivedKey{}, key), key)
	}

	for _, ok := range []string{"AQAB", "3q0=", "abc+/9=="} {
		assert.True(t, poolAgentBase64.MatchString(ok), ok)
	}
	for _, bad := range []string{"", "!!", "a b", "=AQAB", "AQAB===", "ab_cd"} {
		assert.False(t, poolAgentBase64.MatchString(bad), bad)
	}
}

func TestUnitAgentMinVersion(t *testing.T) {
	check := func(in string) bool {
		resp := &validator.StringResponse{}
		poolAgentMinVersion{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(in)}, resp)
		return resp.Diagnostics.HasError()
	}
	for _, rejected := range []string{"1.0.0", "2.101.9", "2.0", "0.9.9.9", "2"} {
		assert.True(t, check(rejected), rejected)
	}
	for _, accepted := range []string{"2.102.0", "2.102", "2.102.0.1", "2.103.0", "3.225.0", "10.0.0"} {
		assert.False(t, check(accepted), accepted)
	}
	// not dotted numbers: left for the service to judge
	for _, unknown := range []string{"", "latest", "3.x.0", "3.225.0-preview", "-1.0.0"} {
		assert.False(t, check(unknown), unknown)
	}
	// null and unknown values are not judged
	for _, v := range []types.String{types.StringNull(), types.StringUnknown()} {
		resp := &validator.StringResponse{}
		poolAgentMinVersion{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: v}, resp)
		assert.False(t, resp.Diagnostics.HasError())
	}
}
