//go:build all || resource_serviceendpoint_jfrog_artifactory_v2 || resource_serviceendpoint_jfrog_distribution_v2 || resource_serviceendpoint_jfrog_platform_v2 || resource_serviceendpoint_jfrog_xray_v2
// +build all resource_serviceendpoint_jfrog_artifactory_v2 resource_serviceendpoint_jfrog_distribution_v2 resource_serviceendpoint_jfrog_platform_v2 resource_serviceendpoint_jfrog_xray_v2

package serviceendpoint

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func jfrogV2Specs() map[string]struct {
	spec         endpointSpec
	endpointType string
} {
	return map[string]struct {
		spec         endpointSpec
		endpointType string
	}{
		"artifactory":  {serviceEndpointJFrogArtifactoryV2Spec(), "jfrogArtifactoryService"},
		"distribution": {serviceEndpointJFrogDistributionV2Spec(), "jfrogDistributionService"},
		"platform":     {serviceEndpointJFrogPlatformV2Spec(), "jfrogPlatformService"},
		"xray":         {serviceEndpointJFrogXRayV2Spec(), "jfrogXrayService"},
	}
}

func jfrogV2Plan(name string, auth ...endpointValues) endpointValues {
	plan := endpointValues{
		"service_endpoint_name": types.StringValue("test-" + name),
		"description":           types.StringValue("desc"),
		"url":                   types.StringValue("https://my" + name + ".example.com"),
	}
	for _, a := range auth {
		for k, v := range a {
			plan[k] = v
		}
	}
	return plan
}

func TestServiceEndpointJFrogV2Resource_BuildEndpoint_Token(t *testing.T) {
	for name, tc := range jfrogV2Specs() {
		t.Run(name, func(t *testing.T) {
			plan := jfrogV2Plan(name, endpointValues{
				"authentication_token": endpointBlockForTest(tc.spec, "authentication_token", map[string]attr.Value{"token": types.StringValue(name + "token")}),
			})
			ep, scheme, err := buildEndpointForTest(tc.spec, plan)
			require.NoError(t, err)
			require.NotNil(t, ep)
			assert.Equal(t, "Token", scheme)
			assert.Equal(t, tc.endpointType, *ep.Type)
			require.NotNil(t, ep.Authorization)
			require.NotNil(t, ep.Authorization.Parameters)
			assert.Equal(t, name+"token", (*ep.Authorization.Parameters)["apitoken"])
		})
	}
}

func TestServiceEndpointJFrogV2Resource_BuildEndpoint_BasicAuth(t *testing.T) {
	for name, tc := range jfrogV2Specs() {
		t.Run(name, func(t *testing.T) {
			plan := jfrogV2Plan(name, endpointValues{
				"authentication_basic": endpointBlockForTest(tc.spec, "authentication_basic", map[string]attr.Value{
					"username": types.StringValue(name + "user"), "password": types.StringValue(name + "pass"),
				}),
			})
			ep, scheme, err := buildEndpointForTest(tc.spec, plan)
			require.NoError(t, err)
			require.NotNil(t, ep)
			assert.Equal(t, "UsernamePassword", scheme)
			assert.Equal(t, tc.endpointType, *ep.Type)
			require.NotNil(t, ep.Authorization)
			require.NotNil(t, ep.Authorization.Parameters)
			assert.Equal(t, name+"user", (*ep.Authorization.Parameters)["username"])
			assert.Equal(t, name+"pass", (*ep.Authorization.Parameters)["password"])
		})
	}
}

func TestServiceEndpointJFrogV2Resource_BuildEndpoint_NoAuth(t *testing.T) {
	for name, tc := range jfrogV2Specs() {
		t.Run(name, func(t *testing.T) {
			_, _, err := buildEndpointForTest(tc.spec, jfrogV2Plan(name))
			require.Error(t, err, "building the request must fail when no auth block is provided")
		})
	}
}
