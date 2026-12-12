//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestEndpointValues_AccessorsNeverMutateAndTolerateMissingAttributes(t *testing.T) {
	v := endpointValues{"name": types.StringValue("a")}
	w := v.with("name", types.StringValue("b"))
	assert.Equal(t, "a", v.str("name").ValueString(), "with returns a copy")
	assert.Equal(t, "b", w.str("name").ValueString())
	assert.True(t, v.str("missing").IsNull())
	assert.True(t, v.boolean("missing").IsNull())
	assert.True(t, v.int64("missing").IsNull())
	assert.Empty(t, v.elements("missing"))
	_, ok := v.first("missing")
	assert.False(t, ok)
}

func TestEndpointValues_FirstTakesTheFirstElementOfABlock(t *testing.T) {
	spec := serviceEndpointJFrogArtifactoryV2Spec()
	v := endpointValues{"authentication_token": endpointBlockForTest(spec, "authentication_token",
		map[string]attr.Value{"token": types.StringValue("one")},
		map[string]attr.Value{"token": types.StringValue("two")})}
	first, ok := v.first("authentication_token")
	require.True(t, ok)
	assert.Equal(t, "one", first.str("token").ValueString())
}

func TestEndpointSpec_BuildSendsOnlyWhatTheKindAsksFor(t *testing.T) {
	spec := endpointSpec{EndpointType: "kind"}
	project := uuid.New()
	plan := endpointValues{
		attrEndpointName: types.StringValue("n"),
		attrEndpointDesc: types.StringValue("d"),
	}

	bare := spec.build(plan, endpointWire{NoAuthorization: true}, project, nil)
	assert.Nil(t, bare.Authorization)
	assert.Nil(t, bare.Url)
	assert.Nil(t, bare.Data)
	assert.Equal(t, "kind", *bare.Type)
	assert.Equal(t, endpointOwner, *bare.Owner)
	require.Len(t, *bare.ServiceEndpointProjectReferences, 1)
	assert.Equal(t, project, *(*bare.ServiceEndpointProjectReferences)[0].ProjectReference.Id)

	id := uuid.New()
	full := spec.build(plan, endpointWire{
		Type: "other", URL: converter.String("https://x"), Scheme: "Token",
		Params: map[string]string{}, Data: map[string]string{"k": "v"},
	}, project, &id)
	assert.Equal(t, id, *full.Id)
	assert.Equal(t, "other", *full.Type)
	assert.Equal(t, "https://x", *full.Url)
	assert.Equal(t, "Token", *full.Authorization.Scheme)
	require.NotNil(t, full.Authorization.Parameters, "empty parameters are sent as an empty object")
	assert.Equal(t, map[string]string{"k": "v"}, *full.Data)
}

func TestModernWire_LeavesEmptyValuesOutButAlwaysSendsParametersAndData(t *testing.T) {
	wire := modernWire("", "Token", map[string]string{"a": "1", "b": ""}, nil)
	assert.Nil(t, wire.URL)
	assert.Equal(t, map[string]string{"a": "1"}, wire.Params)
	assert.NotNil(t, wire.Data)
	assert.Empty(t, wire.Data)
	assert.Equal(t, "https://x", *modernWire("https://x", "s", nil, nil).URL)
}

func TestExpandTokenOrBasic_NeedsOneOfTheBlocks(t *testing.T) {
	spec := serviceEndpointArtifactorySpec()
	_, diags := expandTokenOrBasic(context.Background(), endpointValues{attrEndpointURL: types.StringValue("https://x")})
	require.True(t, diags.HasError())
	assert.Equal(t, "Error building service endpoint", diags.Errors()[0].Summary())
	assert.Contains(t, diags.Errors()[0].Detail(), "authentication_token or authentication_basic")

	wire, diags := expandTokenOrBasic(context.Background(), endpointValues{
		attrEndpointURL: types.StringValue("https://x"),
		"authentication_basic": endpointBlockForTest(spec, "authentication_basic",
			map[string]attr.Value{"username": types.StringValue("u"), "password": types.StringValue("p")}),
	})
	require.False(t, diags.HasError())
	assert.Equal(t, "UsernamePassword", wire.Scheme)
	assert.Equal(t, map[string]string{"username": "u", "password": "p"}, wire.Params)
}

// A service that answers a create without an id must produce a diagnostic, never a panic.
func TestEndpointResource_CreateWithoutAnIDIsADiagnostic(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(&serviceendpoint.ServiceEndpoint{}, nil)
	r := endpointResourceWithClient(serviceEndpointJenkinsSpec(), agg)
	resp := &resource.CreateResponse{State: se27EmptyState(t, r)}
	r.Create(context.Background(), resource.CreateRequest{Plan: se27Plan(t, r, map[string]any{
		"project_id": importTestProjectID.String(), "service_endpoint_name": "n", "description": "d",
		"url": "https://j", "username": "u", "password": "p", "accept_untrusted_certs": false,
		"id": se27Unknown{}, "authorization": se27Unknown{},
	})}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Equal(t, "Error creating service endpoint", resp.Diagnostics.Errors()[0].Summary())
}

func TestEndpointSpec_SchemaHasTheSharedAttributesAndTheKindsOwn(t *testing.T) {
	spec := endpointSpec{
		Attributes: map[string]rschema.Attribute{"url": requiredString("The URL.")},
	}
	schema := spec.resourceSchema()
	for _, name := range []string{attrEndpointID, attrEndpointProj, attrEndpointName, attrEndpointDesc, attrEndpointAuth, "url"} {
		assert.Contains(t, schema.Attributes, name)
	}
	assert.NotEmpty(t, schema.Attributes[attrEndpointID].GetDescription())
	assert.Equal(t, "The URL.", schema.Attributes["url"].GetDescription())
}

// A kind whose url is fixed by its endpoint type must not leave it unknown after a create: Terraform
// rejects a state that holds an unknown value.
func TestEndpointResource_CreateLeavesNoComputedURLUnknown(t *testing.T) {
	for name, tc := range map[string]struct {
		spec   endpointSpec
		plan   map[string]any
		wanted string
	}{
		"oci_terraform": {
			spec: serviceEndpointOCITerraformSpec(),
			plan: map[string]any{
				"user": "u", "tenancy": "t", "region": "r", "fingerprint": "f", "private_key": "k",
			},
			wanted: serviceEndpointOCITerraformFixedURL,
		},
		"aws_terraform": {
			spec: serviceEndpointAwsTerraformSpec(),
			plan: map[string]any{
				"access_key_id": "a", "secret_access_key": "s", "region": "r",
			},
			wanted: serviceEndpointAwsTerraformURL,
		},
	} {
		t.Run(name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).Return(&serviceendpoint.ServiceEndpoint{Id: &importTestEndpointID}, nil)
			r := endpointResourceWithClient(tc.spec, agg)
			values := map[string]any{
				"project_id": importTestProjectID.String(), "service_endpoint_name": "n", "description": "d",
				"id": se27Unknown{}, "authorization": se27Unknown{}, "url": se27Unknown{},
			}
			for k, v := range tc.plan {
				values[k] = v
			}
			resp := &resource.CreateResponse{State: se27EmptyState(t, r)}
			r.Create(context.Background(), resource.CreateRequest{Plan: se27Plan(t, r, values)}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, tc.wanted, stringAttr(t, resp.State, "url").ValueString())
		})
	}
}

func TestEndpointSpec_AnIdThatIsNotAUUIDIsAnInvalidAttribute(t *testing.T) {
	var d diag.Diagnostics
	_, ok := parseAsAttribute(attrEndpointID, &d, "not-a-uuid")
	require.False(t, ok)
	require.Len(t, d.Errors(), 1)
	assert.Equal(t, "Invalid UUID", d.Errors()[0].Summary())
	good := uuid.New()
	parsed, ok := parseAsAttribute(attrEndpointProj, &d, good.String())
	assert.True(t, ok)
	assert.Equal(t, good, parsed)
}
