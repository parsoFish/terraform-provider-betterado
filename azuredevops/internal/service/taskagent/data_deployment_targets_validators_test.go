//go:build all || data_deployment_targets

package taskagent

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func deploymentTargetsStringRejected(vs []validator.String, value string) bool {
	failed := false
	for _, v := range vs {
		resp := &validator.StringResponse{}
		v.ValidateString(context.Background(), validator.StringRequest{
			Path: path.Root("x"), ConfigValue: types.StringValue(value),
		}, resp)
		if resp.Diagnostics.HasError() {
			failed = true
		}
	}
	return failed
}

func TestUnitDeploymentTargetsSchema_StringValidators(t *testing.T) {
	s := deploymentTargetsDataSourceSchema()
	cases := map[string]struct {
		accepted []string
		rejected []string
	}{
		"agent_status":     {[]string{"online", "offline", "all"}, []string{"Online", "up", ""}},
		"agent_job_result": {[]string{"failed", "passed", "neverDeployed", "all"}, []string{"succeeded", "never_deployed"}},
		"expand":           {[]string{"none", "capabilities", "assignedRequest", "lastCompletedRequest"}, []string{"all", "Capabilities"}},
		"name":             {[]string{"web-01"}, []string{"", "   "}},
		"project_id":       {[]string{"Fabrikam"}, []string{" "}},
	}
	for attrName, tc := range cases {
		strAttr, ok := s.Attributes[attrName].(interface {
			StringValidators() []validator.String
		})
		require.True(t, ok, "%s is a string attribute", attrName)
		for _, v := range tc.accepted {
			assert.False(t, deploymentTargetsStringRejected(strAttr.StringValidators(), v), "%s accepts %q", attrName, v)
		}
		for _, v := range tc.rejected {
			assert.True(t, deploymentTargetsStringRejected(strAttr.StringValidators(), v), "%s rejects %q", attrName, v)
		}
	}
}

func TestUnitDeploymentTargetsSchema_PartialNameMatchRequiresName(t *testing.T) {
	s := deploymentTargetsDataSourceSchema()
	check := func(name types.String) bool {
		cfgModel := deploymentTargetsTestConfig(t, func(m *deploymentTargetsDataModel) {
			m.Name = name
			m.PartialNameMatch = types.BoolValue(true)
		})
		st := tfsdk.State{Schema: s}
		require.False(t, st.Set(context.Background(), cfgModel).HasError())
		resp := &validator.BoolResponse{}
		deploymentTargetsRequiresName().ValidateBool(context.Background(), validator.BoolRequest{
			Path:        path.Root("partial_name_match"),
			Config:      tfsdk.Config{Schema: s, Raw: st.Raw},
			ConfigValue: types.BoolValue(true),
		}, resp)
		return resp.Diagnostics.HasError()
	}
	assert.True(t, check(types.StringNull()), "name unset is rejected")
	assert.False(t, check(types.StringValue("web-*")), "name set is accepted")
}
