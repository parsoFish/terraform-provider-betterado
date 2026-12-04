//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// seServiceFabricValue builds a tftypes value of the resource schema: top holds the string
// attributes, blocks the authentication blocks (each element a map of string or bool values).
// Everything not named is null; an absent block is an empty list, as Terraform sends it.
func seServiceFabricValue(t *testing.T, top map[string]string, blocks map[string][]map[string]any) (resource.SchemaResponse, tftypes.Value) {
	t.Helper()
	sResp, typ := resourceSchemaAndType(t, NewServiceEndpointServiceFabricResource())
	obj, ok := typ.(tftypes.Object)
	require.True(t, ok)
	vals := make(map[string]tftypes.Value, len(obj.AttributeTypes))
	for name, at := range obj.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	for k, v := range top {
		vals[k] = tftypes.NewValue(tftypes.String, v)
	}
	for _, name := range seServiceFabricAuthBlocks {
		listType, ok := obj.AttributeTypes[name].(tftypes.List)
		require.True(t, ok, name)
		elemType, ok := listType.ElementType.(tftypes.Object)
		require.True(t, ok, name)
		elems := make([]tftypes.Value, 0, len(blocks[name]))
		for _, b := range blocks[name] {
			ev := make(map[string]tftypes.Value, len(elemType.AttributeTypes))
			for an, at := range elemType.AttributeTypes {
				ev[an] = tftypes.NewValue(at, nil)
			}
			for an, av := range b {
				ev[an] = tftypes.NewValue(elemType.AttributeTypes[an], av)
			}
			elems = append(elems, tftypes.NewValue(elemType, ev))
		}
		vals[name] = tftypes.NewValue(listType, elems)
	}
	return sResp, tftypes.NewValue(typ, vals)
}

func seServiceFabricValidate(t *testing.T, blocks map[string][]map[string]any) (failed bool, details string) {
	t.Helper()
	r := NewServiceEndpointServiceFabricResource().(*ServiceEndpointServiceFabricResource)
	sResp, raw := seServiceFabricValue(t, map[string]string{"project_id": "p", "service_endpoint_name": "n", "cluster_endpoint": "tcp://c"}, blocks)
	for _, v := range r.ConfigValidators(context.Background()) {
		resp := &resource.ValidateConfigResponse{}
		v.ValidateResource(context.Background(), resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: raw}}, resp)
		if resp.Diagnostics.HasError() {
			failed = true
			for _, e := range resp.Diagnostics.Errors() {
				details += e.Summary() + ": " + e.Detail() + "\n"
			}
		}
	}
	return failed, details
}

func TestServiceEndpointServiceFabric_AuthBlockValidator(t *testing.T) {
	thumb := map[string]any{"server_certificate_lookup": "Thumbprint", "server_certificate_thumbprint": "abc", "client_certificate": "cert"}
	cn := map[string]any{"server_certificate_lookup": "CommonName", "server_certificate_common_name": "cluster.example.com", "client_certificate": "cert"}
	aad := map[string]any{"server_certificate_lookup": "Thumbprint", "server_certificate_thumbprint": "abc", "username": "u", "password": "p"}
	none := map[string]any{"unsecured": true}

	cases := map[string]struct {
		blocks map[string][]map[string]any
		want   string // empty: accepted, otherwise a fragment of the error
	}{
		"certificate by thumbprint":     {blocks: map[string][]map[string]any{"certificate": {thumb}}},
		"certificate by common name":    {blocks: map[string][]map[string]any{"certificate": {cn}}},
		"azure active directory":        {blocks: map[string][]map[string]any{"azure_active_directory": {aad}}},
		"none":                          {blocks: map[string][]map[string]any{"none": {none}}},
		"no block":                      {blocks: nil, want: "Exactly one"},
		"two blocks":                    {blocks: map[string][]map[string]any{"certificate": {thumb}, "none": {none}}, want: "Exactly one"},
		"three blocks":                  {blocks: map[string][]map[string]any{"certificate": {thumb}, "azure_active_directory": {aad}, "none": {none}}, want: "Exactly one"},
		"thumbprint lookup, no value":   {blocks: map[string][]map[string]any{"certificate": {{"server_certificate_lookup": "Thumbprint", "client_certificate": "c"}}}, want: "server_certificate_thumbprint is required"},
		"thumbprint lookup, empty":      {blocks: map[string][]map[string]any{"certificate": {{"server_certificate_lookup": "Thumbprint", "server_certificate_thumbprint": "", "client_certificate": "c"}}}, want: "server_certificate_thumbprint is required"},
		"common name lookup, no value":  {blocks: map[string][]map[string]any{"azure_active_directory": {{"server_certificate_lookup": "CommonName", "username": "u", "password": "p"}}}, want: "server_certificate_common_name is required"},
		"thumbprint lookup, extra name": {blocks: map[string][]map[string]any{"certificate": {{"server_certificate_lookup": "Thumbprint", "server_certificate_thumbprint": "a", "server_certificate_common_name": "x", "client_certificate": "c"}}}, want: "server_certificate_common_name is not used"},
		"common name lookup, extra tp":  {blocks: map[string][]map[string]any{"certificate": {{"server_certificate_lookup": "CommonName", "server_certificate_common_name": "x", "server_certificate_thumbprint": "a", "client_certificate": "c"}}}, want: "server_certificate_thumbprint is not used"},
		"unknown lookup method":         {blocks: map[string][]map[string]any{"certificate": {{"server_certificate_lookup": "Serial", "client_certificate": "c"}}}, want: "must be"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			failed, details := seServiceFabricValidate(t, tc.blocks)
			if tc.want == "" {
				assert.False(t, failed, details)
				return
			}
			require.True(t, failed, "expected a rejection")
			assert.Contains(t, details, tc.want)
		})
	}
}

func TestServiceEndpointServiceFabric_SchemaLimitsBlocksAndLookup(t *testing.T) {
	sResp, _ := resourceSchemaAndType(t, NewServiceEndpointServiceFabricResource())
	for _, name := range seServiceFabricAuthBlocks {
		block, ok := sResp.Schema.Blocks[name].(rschema.ListNestedBlock)
		require.True(t, ok, name)
		assert.Len(t, block.Validators, 1, "%s: at most one block", name)
	}
	for _, name := range []string{seServiceFabricBlockCertificate, seServiceFabricBlockAAD} {
		block := sResp.Schema.Blocks[name].(rschema.ListNestedBlock)
		lookup := block.NestedObject.Attributes["server_certificate_lookup"].(rschema.StringAttribute)
		assert.Len(t, lookup.Validators, 1, "%s: the lookup method is one of two", name)
	}
}

// ── import and read ──────────────────────────────────────────────────────────

func seServiceFabricEndpoint(scheme string, params map[string]string) *serviceendpoint.ServiceEndpoint {
	return &serviceendpoint.ServiceEndpoint{
		Id:          &importTestEndpointID,
		Name:        converter.String("ep-sf"),
		Description: converter.String("sf desc"),
		Type:        converter.String("servicefabric"),
		Url:         converter.String("tcp://cluster:19000"),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme:     converter.String(scheme),
			Parameters: &params,
		},
	}
}

func seServiceFabricImportAndRead(t *testing.T, ep *serviceendpoint.ServiceEndpoint) serviceEndpointServiceFabricModel {
	t.Helper()
	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
		EndpointId: &importTestEndpointID,
		Project:    converter.String(importTestProjectID.String()),
	}).Return(ep, nil)
	r := NewServiceEndpointServiceFabricResource()
	r.(*ServiceEndpointServiceFabricResource).client = agg

	imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
	require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
	read := runReadFrom(t, r, imp.State)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
	require.False(t, read.State.Raw.IsNull())

	var model serviceEndpointServiceFabricModel
	require.False(t, read.State.Get(context.Background(), &model).HasError())
	assert.Equal(t, importTestProjectID.String(), model.ProjectID.ValueString())
	assert.Equal(t, importTestEndpointID.String(), model.ID.ValueString())
	assert.Equal(t, "ep-sf", model.ServiceEndpointName.ValueString())
	assert.Equal(t, "sf desc", model.Description.ValueString())
	assert.Equal(t, "tcp://cluster:19000", model.ClusterEndpoint.ValueString())
	return model
}

func TestServiceEndpointServiceFabric_ImportCertificate(t *testing.T) {
	model := seServiceFabricImportAndRead(t, seServiceFabricEndpoint("Certificate", map[string]string{
		"certLookup": "Thumbprint", "servercertthumbprint": "abc123",
	}))
	require.Len(t, model.Certificate, 1)
	assert.Empty(t, model.AzureActiveDirectory)
	assert.Empty(t, model.None)
	cert := model.Certificate[0]
	assert.Equal(t, "Thumbprint", cert.ServerCertificateLookup.ValueString())
	assert.Equal(t, "abc123", cert.ServerCertificateThumbprint.ValueString())
	assert.True(t, cert.ServerCertificateCommonName.IsNull())
	assert.True(t, cert.ClientCertificate.IsNull(), "the certificate is write-only")
	assert.True(t, cert.ClientCertificatePassword.IsNull(), "the password is write-only")
}

func TestServiceEndpointServiceFabric_ImportActiveDirectory(t *testing.T) {
	model := seServiceFabricImportAndRead(t, seServiceFabricEndpoint("UsernamePassword", map[string]string{
		"certLookup": "CommonName", "servercertcommonname": "cluster.example.com", "username": "alice",
	}))
	require.Len(t, model.AzureActiveDirectory, 1)
	assert.Empty(t, model.Certificate)
	assert.Empty(t, model.None)
	aad := model.AzureActiveDirectory[0]
	assert.Equal(t, "CommonName", aad.ServerCertificateLookup.ValueString())
	assert.Equal(t, "cluster.example.com", aad.ServerCertificateCommonName.ValueString())
	assert.True(t, aad.ServerCertificateThumbprint.IsNull())
	assert.Equal(t, "alice", aad.Username.ValueString())
	assert.True(t, aad.Password.IsNull(), "the password is write-only")
}

func TestServiceEndpointServiceFabric_ImportNone(t *testing.T) {
	model := seServiceFabricImportAndRead(t, seServiceFabricEndpoint("None", map[string]string{
		"Unsecured": "true", "ClusterSpn": "spn/cluster",
	}))
	require.Len(t, model.None, 1)
	assert.Empty(t, model.Certificate)
	assert.Empty(t, model.AzureActiveDirectory)
	assert.True(t, model.None[0].Unsecured.ValueBool())
	assert.Equal(t, "spn/cluster", model.None[0].ClusterSPN.ValueString())
}

func TestServiceEndpointServiceFabric_ImportNoneWithoutParameters(t *testing.T) {
	model := seServiceFabricImportAndRead(t, seServiceFabricEndpoint("None", map[string]string{"Unsecured": "False", "ClusterSpn": ""}))
	require.Len(t, model.None, 1)
	assert.False(t, model.None[0].Unsecured.ValueBool())
	assert.True(t, model.None[0].ClusterSPN.IsNull(), "an unset SPN stays null")
}

func TestServiceEndpointServiceFabric_ImportResolvesProjectName(t *testing.T) {
	_, co, agg := newImportMocks(t)
	co.EXPECT().GetProject(gomock.Any(), gomock.Any()).Return(&core.TeamProject{Id: &importTestProjectID}, nil)
	r := NewServiceEndpointServiceFabricResource()
	r.(*ServiceEndpointServiceFabricResource).client = agg
	imp := runImport(t, r, "my project/"+importTestEndpointID.String())
	require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
	assert.Equal(t, importTestProjectID.String(), stringAttr(t, imp.State, "project_id").ValueString())
}

func TestServiceEndpointServiceFabric_ImportRejectsBadID(t *testing.T) {
	_, _, agg := newImportMocks(t)
	r := NewServiceEndpointServiceFabricResource()
	r.(*ServiceEndpointServiceFabricResource).client = agg
	for _, bad := range []string{"", importTestEndpointID.String(), "p/not-a-uuid"} {
		assert.True(t, runImport(t, r, bad).Diagnostics.HasError(), "id %q", bad)
	}
}

func TestServiceEndpointServiceFabric_ReadKeepsSecretsAndDetectsDrift(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(
		seServiceFabricEndpoint("Certificate", map[string]string{"certLookup": "Thumbprint", "servercertthumbprint": "changed-outside"}), nil,
	)
	r := NewServiceEndpointServiceFabricResource()
	r.(*ServiceEndpointServiceFabricResource).client = agg

	sResp, raw := seServiceFabricValue(t, map[string]string{
		"id": importTestEndpointID.String(), "project_id": importTestProjectID.String(),
		"service_endpoint_name": "ep-sf", "cluster_endpoint": "tcp://cluster:19000",
	}, map[string][]map[string]any{"certificate": {{
		"server_certificate_lookup": "Thumbprint", "server_certificate_thumbprint": "configured",
		"client_certificate": "secret-cert", "client_certificate_password": "secret-pw",
	}}})
	read := runReadFrom(t, r, tfsdk.State{Schema: sResp.Schema, Raw: raw})
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)

	var model serviceEndpointServiceFabricModel
	require.False(t, read.State.Get(context.Background(), &model).HasError())
	require.Len(t, model.Certificate, 1)
	assert.Equal(t, "changed-outside", model.Certificate[0].ServerCertificateThumbprint.ValueString(), "drift of a non-secret value is reported")
	assert.Equal(t, "secret-cert", model.Certificate[0].ClientCertificate.ValueString(), "the write-only secret is kept")
	assert.Equal(t, "secret-pw", model.Certificate[0].ClientCertificatePassword.ValueString())
}

func TestServiceEndpointServiceFabric_ReadRemovesDeletedEndpoint(t *testing.T) {
	for name, tc := range map[string]struct {
		ep  *serviceendpoint.ServiceEndpoint
		err error
	}{
		"404":        {err: azuredevops.WrappedError{StatusCode: converter.Int(404)}},
		"empty body": {},
	} {
		t.Run(name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(tc.ep, tc.err)
			r := NewServiceEndpointServiceFabricResource()
			r.(*ServiceEndpointServiceFabricResource).client = agg
			imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
			read := runReadFrom(t, r, imp.State)
			require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
			assert.True(t, read.State.Raw.IsNull())
		})
	}
}

func TestServiceEndpointServiceFabric_ReadReturnsOtherErrors(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).
		Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500), Message: converter.String("server error")})
	r := NewServiceEndpointServiceFabricResource()
	r.(*ServiceEndpointServiceFabricResource).client = agg
	imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
	read := runReadFrom(t, r, imp.State)
	assert.True(t, read.Diagnostics.HasError(), "a 500 must be a diagnostic, never treated as gone")
}

// ── write path ───────────────────────────────────────────────────────────────

// The service is eventually consistent after a write, so Create and Update build state from the
// plan and the write's own response and never read the endpoint back: the mock has no
// GetServiceEndpointDetails expectation, and an unexpected call fails the test.
func TestServiceEndpointServiceFabric_WritesDoNotReadBack(t *testing.T) {
	se, _, agg := newImportMocks(t)
	created := uuid.MustParse("33333333-3333-3333-3333-333333333333")
	var sent *serviceendpoint.ServiceEndpoint
	se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args serviceendpoint.CreateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
			sent = args.Endpoint
			return &serviceendpoint.ServiceEndpoint{Id: &created}, nil
		},
	)
	se.EXPECT().UpdateServiceEndpoint(gomock.Any(), gomock.Any()).Return(&serviceendpoint.ServiceEndpoint{Id: &created}, nil)

	r := NewServiceEndpointServiceFabricResource().(*ServiceEndpointServiceFabricResource)
	r.client = agg
	sResp, raw := seServiceFabricValue(t, map[string]string{
		"project_id": importTestProjectID.String(), "service_endpoint_name": "renamed",
		"cluster_endpoint": "tcp://cluster:19000", "description": "d",
	}, map[string][]map[string]any{"certificate": {{
		"server_certificate_lookup": "CommonName", "server_certificate_common_name": "cluster.example.com", "client_certificate": "c",
	}}})
	plan := tfsdk.Plan{Schema: sResp.Schema, Raw: raw}

	createResp := &resource.CreateResponse{State: tfsdk.State{Schema: sResp.Schema, Raw: tftypes.NewValue(sResp.Schema.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, createResp)
	require.False(t, createResp.Diagnostics.HasError(), "%v", createResp.Diagnostics)
	assert.Equal(t, created.String(), stringAttr(t, createResp.State, "id").ValueString())
	assert.Equal(t, "renamed", stringAttr(t, createResp.State, "service_endpoint_name").ValueString())
	require.NotNil(t, sent)
	params := *sent.Authorization.Parameters
	assert.Equal(t, "CommonName", params["certLookup"])
	assert.Equal(t, "cluster.example.com", params["servercertcommonname"])
	assert.NotContains(t, params, "servercertthumbprint")

	updateResp := &resource.UpdateResponse{State: createResp.State}
	r.Update(context.Background(), resource.UpdateRequest{Plan: plan, State: createResp.State}, updateResp)
	require.False(t, updateResp.Diagnostics.HasError(), "%v", updateResp.Diagnostics)
	assert.Equal(t, "renamed", stringAttr(t, updateResp.State, "service_endpoint_name").ValueString())
	var auth types.Map
	require.False(t, updateResp.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
	assert.Equal(t, "Certificate", auth.Elements()["scheme"].(types.String).ValueString())
}
