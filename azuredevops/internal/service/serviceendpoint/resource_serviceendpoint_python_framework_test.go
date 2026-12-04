//go:build all || serviceendpoint

package serviceendpoint

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func pythonFeedResources() map[string]func() resource.Resource {
	return map[string]func() resource.Resource{
		"python_download": NewServiceEndpointPythonDownloadResource,
		"python_upload":   NewServiceEndpointPythonUploadResource,
	}
}

// pythonFeedValidate runs the resource's config validators on a config with the given string values.
func pythonFeedValidate(t *testing.T, r resource.Resource, values map[string]string) bool {
	t.Helper()
	sResp, raw := feedRepoObject(t, r, values)
	req := resource.ValidateConfigRequest{Config: tfsdk.Config{Schema: sResp.Schema, Raw: raw}}
	hasErr := false
	for _, v := range r.(resource.ResourceWithConfigValidators).ConfigValidators(context.Background()) {
		// The framework gives each validator a response of its own.
		resp := &resource.ValidateConfigResponse{}
		v.ValidateResource(context.Background(), req, resp)
		hasErr = hasErr || resp.Diagnostics.HasError()
	}
	return hasErr
}

func TestPythonFeedConfigValidators_OneCredentialForm(t *testing.T) {
	cases := map[string]struct {
		values  map[string]string
		wantErr bool
	}{
		"username and password":        {values: map[string]string{"username": "u", "password": "p"}},
		"personal access token":        {values: map[string]string{"personal_access_token": "t"}},
		"no credentials":               {values: map[string]string{}, wantErr: true},
		"username without password":    {values: map[string]string{"username": "u"}, wantErr: true},
		"password without username":    {values: map[string]string{"password": "p"}, wantErr: true},
		"username and token":           {values: map[string]string{"username": "u", "personal_access_token": "t"}, wantErr: true},
		"password and token":           {values: map[string]string{"password": "p", "personal_access_token": "t"}, wantErr: true},
		"every credential":             {values: map[string]string{"username": "u", "password": "p", "personal_access_token": "t"}, wantErr: true},
		"token and unrelated settings": {values: map[string]string{"personal_access_token": "t", "url": "https://x"}},
	}
	for name, newResource := range pythonFeedResources() {
		for caseName, tc := range cases {
			t.Run(name+"/"+caseName, func(t *testing.T) {
				assert.Equal(t, tc.wantErr, pythonFeedValidate(t, newResource(), tc.values))
			})
		}
	}
}

func TestPythonFeedCreate_TokenSchemeSendsOnlyTheToken(t *testing.T) {
	for name, newResource := range pythonFeedResources() {
		t.Run(name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			r := newResource()
			switch typed := r.(type) {
			case *ServiceEndpointPythonDownloadResource:
				typed.client = agg
			case *ServiceEndpointPythonUploadResource:
				typed.client = agg
			}
			se.EXPECT().CreateServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args serviceendpoint.CreateServiceEndpointArgs) (*serviceendpoint.ServiceEndpoint, error) {
					assert.Equal(t, "Token", *args.Endpoint.Authorization.Scheme)
					assert.Equal(t, map[string]string{"apitoken": "pat-value"}, *args.Endpoint.Authorization.Parameters)
					return &serviceendpoint.ServiceEndpoint{Id: &importTestEndpointID, Authorization: &serviceendpoint.EndpointAuthorization{Scheme: converter.String("Token")}}, nil
				},
			)

			values := map[string]string{"service_endpoint_name": "ep", "description": "d", "url": "https://x", "personal_access_token": "pat-value", "repository_name": "repo"}
			if name == "python_download" {
				delete(values, "repository_name")
			}
			resp := &resource.CreateResponse{State: feedRepoEmptyState(t, r)}
			r.Create(context.Background(), resource.CreateRequest{Plan: feedRepoPlan(t, r, values)}, resp)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			var auth types.Map
			require.False(t, resp.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
			assert.Equal(t, "Token", auth.Elements()["scheme"].(types.String).ValueString())
		})
	}
}

func TestPythonFeedRead_TokenSchemeHasNoUsername(t *testing.T) {
	se, _, agg := newImportMocks(t)
	r := NewServiceEndpointPythonDownloadResource().(*ServiceEndpointPythonDownloadResource)
	r.client = agg
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(&serviceendpoint.ServiceEndpoint{
		Id: &importTestEndpointID, Name: converter.String("ep"), Url: converter.String("https://x"),
		Authorization: &serviceendpoint.EndpointAuthorization{Scheme: converter.String("Token")},
	}, nil)

	imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
	read := runReadFrom(t, r, imp.State)
	require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
	assert.True(t, stringAttr(t, read.State, "username").IsNull())
	var auth types.Map
	require.False(t, read.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
	assert.Equal(t, "Token", auth.Elements()["scheme"].(types.String).ValueString())
}

func TestPythonUploadRepositoryName_Validator(t *testing.T) {
	sResp, _ := resourceSchemaAndType(t, NewServiceEndpointPythonUploadResource())
	attr, ok := sResp.Schema.Attributes["repository_name"].(schema.StringAttribute)
	require.True(t, ok)
	cases := map[string]bool{
		"myrepo":                      true,
		"my-repo_1.0":                 true,
		"my repo":                     false,
		"tab\tname":                   false,
		"":                            false,
		strings.Repeat("a", 50):       true,
		strings.Repeat("a", 51):       false,
		"line\nbreak":                 false,
		strings.Repeat("a", 49) + " ": false,
	}
	for value, valid := range cases {
		hasErr := false
		for _, v := range attr.Validators {
			resp := &validator.StringResponse{}
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, resp)
			hasErr = hasErr || resp.Diagnostics.HasError()
		}
		assert.Equal(t, valid, !hasErr, "repository_name %q", value)
	}
}
