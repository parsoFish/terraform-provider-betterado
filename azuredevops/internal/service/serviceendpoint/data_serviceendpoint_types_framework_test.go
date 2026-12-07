//go:build all || serviceendpoint

package serviceendpoint

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/forminput"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func serviceEndpointTypesTestCatalogue() *[]serviceendpoint.ServiceEndpointType {
	textBox, passwordBox := forminput.InputMode("textBox"), forminput.InputMode("passwordBox")
	stringType := forminput.InputDataType("string")
	maxLength := 300
	return &[]serviceendpoint.ServiceEndpointType{
		{
			Name: converter.String("zeta"), DisplayName: converter.String("Zeta"),
			AuthenticationSchemes: &[]serviceendpoint.ServiceEndpointAuthenticationScheme{{
				Scheme: converter.String("Token"), DisplayName: converter.String("Token"),
			}},
		},
		{
			Name: converter.String("subversion"), DisplayName: converter.String("Subversion"), Description: converter.String("svn"),
			HelpMarkDown: converter.String("help"),
			HelpLink:     &serviceendpoint.HelpLink{Text: converter.String("docs"), Url: converter.String("https://docs.example.com")},
			EndpointUrl:  &serviceendpoint.EndpointUrl{DisplayName: converter.String("URL"), HelpText: converter.String("the url")},
			TrustedHosts: &[]string{"svn.example.com"},
			InputDescriptors: &[]forminput.InputDescriptor{{
				Id: converter.String("realmName"), Name: converter.String("Realm"), InputMode: &textBox,
				Validation: &forminput.InputValidation{DataType: &stringType},
			}},
			AuthenticationSchemes: &[]serviceendpoint.ServiceEndpointAuthenticationScheme{{
				Scheme: converter.String("UsernamePassword"), DisplayName: converter.String("Basic"), RequiresOAuth2Configuration: converter.Bool(true),
				InputDescriptors: &[]forminput.InputDescriptor{
					{
						Id: converter.String("username"), InputMode: &textBox, IsConfidential: converter.Bool(false),
						Validation: &forminput.InputValidation{DataType: &stringType, IsRequired: converter.Bool(true), MaxLength: &maxLength},
					},
					{Id: converter.String("password"), InputMode: &passwordBox, IsConfidential: converter.Bool(true)},
				},
			}},
			DataSources: &[]serviceendpoint.DataSource{{
				Name: converter.String("ds"), EndpointUrl: converter.String("https://x/api"), RequestVerb: converter.String("GET"),
			}},
		},
		{
			Name: converter.String("alpha"),
			AuthenticationSchemes: &[]serviceendpoint.ServiceEndpointAuthenticationScheme{{
				Scheme: converter.String("None"),
			}},
		},
	}
}

func serviceEndpointTypesRead(t *testing.T, cfg map[string]string, catalogue *[]serviceendpoint.ServiceEndpointType, want serviceendpoint.GetServiceEndpointTypesArgs) *datasource.ReadResponse {
	t.Helper()
	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpointTypes(gomock.Any(), want).Return(catalogue, nil)
	ds := NewServiceEndpointTypesDataSource().(*ServiceEndpointTypesDataSource)
	ds.client = agg
	resp := readDS(t, ds, cfg)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp
}

func serviceEndpointTypesNames(t *testing.T, state tfsdk.State) []string {
	t.Helper()
	var entries []serviceEndpointTypesEntry
	require.False(t, state.GetAttribute(context.Background(), path.Root("types"), &entries).HasError())
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name.ValueString())
	}
	return names
}

func TestServiceEndpointTypesDataSource_ListsTheCatalogueOrderedByName(t *testing.T) {
	resp := serviceEndpointTypesRead(t, map[string]string{}, serviceEndpointTypesTestCatalogue(), serviceendpoint.GetServiceEndpointTypesArgs{})
	assert.Equal(t, []string{"alpha", "subversion", "zeta"}, serviceEndpointTypesNames(t, resp.State))

	var entries []serviceEndpointTypesEntry
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("types"), &entries).HasError())
	svn := entries[1]
	assert.Equal(t, "Subversion", svn.DisplayName.ValueString())
	assert.Equal(t, "help", svn.HelpMarkdown.ValueString())
	require.NotNil(t, svn.HelpLink)
	assert.Equal(t, "https://docs.example.com", svn.HelpLink.URL.ValueString())
	require.NotNil(t, svn.EndpointURL)
	assert.Equal(t, "the url", svn.EndpointURL.HelpText.ValueString())
	require.Len(t, svn.TrustedHosts, 1)
	assert.Equal(t, "svn.example.com", svn.TrustedHosts[0].ValueString())
	require.Len(t, svn.InputDescriptors, 1)
	assert.Equal(t, "realmName", svn.InputDescriptors[0].ID.ValueString())
	assert.Equal(t, "string", svn.InputDescriptors[0].DataType.ValueString())
	assert.True(t, svn.InputDescriptors[0].MaxLength.IsNull())
	require.Len(t, svn.DataSources, 1)
	assert.Equal(t, "GET", svn.DataSources[0].RequestVerb.ValueString())

	require.Len(t, svn.AuthenticationSchemes, 1)
	basic := svn.AuthenticationSchemes[0]
	assert.Equal(t, "UsernamePassword", basic.Scheme.ValueString())
	assert.True(t, basic.RequiresOAuth2Configuration.ValueBool())
	require.Len(t, basic.InputDescriptors, 2)
	assert.True(t, basic.InputDescriptors[0].IsRequired.ValueBool())
	assert.Equal(t, int64(300), basic.InputDescriptors[0].MaxLength.ValueInt64())
	assert.True(t, basic.InputDescriptors[1].IsConfidential.ValueBool())
	assert.Equal(t, "passwordBox", basic.InputDescriptors[1].InputMode.ValueString())

	// A type without a help link or a URL description has them null, not empty objects.
	assert.Nil(t, entries[0].HelpLink)
	assert.Nil(t, entries[0].EndpointURL)
	assert.Empty(t, entries[0].TrustedHosts)
}

func TestServiceEndpointTypesDataSource_FiltersAreSentAndEnforced(t *testing.T) {
	// The service is asked to filter and the data source filters again: a service that
	// ignores the query parameters must not change the result.
	resp := serviceEndpointTypesRead(t, map[string]string{"type": "Subversion"}, serviceEndpointTypesTestCatalogue(),
		serviceendpoint.GetServiceEndpointTypesArgs{Type: converter.String("Subversion")})
	assert.Equal(t, []string{"subversion"}, serviceEndpointTypesNames(t, resp.State))

	resp = serviceEndpointTypesRead(t, map[string]string{"scheme": "Token"}, serviceEndpointTypesTestCatalogue(),
		serviceendpoint.GetServiceEndpointTypesArgs{Scheme: converter.String("Token")})
	assert.Equal(t, []string{"zeta"}, serviceEndpointTypesNames(t, resp.State))

	resp = serviceEndpointTypesRead(t, map[string]string{"type": "nothing"}, serviceEndpointTypesTestCatalogue(),
		serviceendpoint.GetServiceEndpointTypesArgs{Type: converter.String("nothing")})
	assert.Empty(t, serviceEndpointTypesNames(t, resp.State))
}

func TestServiceEndpointTypesDataSource_EmptyAndNilCatalogue(t *testing.T) {
	resp := serviceEndpointTypesRead(t, map[string]string{}, nil, serviceendpoint.GetServiceEndpointTypesArgs{})
	raw := resp.State.Raw
	var obj map[string]tftypes.Value
	require.NoError(t, raw.As(&obj))
	assert.False(t, obj["types"].IsNull(), "no types is an empty list, not null")
}

func TestServiceEndpointTypesDataSource_Errors(t *testing.T) {
	se, _, agg := newImportMocks(t)
	se.EXPECT().GetServiceEndpointTypes(gomock.Any(), gomock.Any()).Return(nil, errors.New("kaboom"))
	ds := NewServiceEndpointTypesDataSource().(*ServiceEndpointTypesDataSource)
	ds.client = agg
	resp := readDS(t, ds, map[string]string{})
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "kaboom")

	resp = readDS(t, NewServiceEndpointTypesDataSource(), map[string]string{})
	assert.True(t, resp.Diagnostics.HasError(), "no client is an error")
}

func TestServiceEndpointTypesDataSource_SchemaIsValid(t *testing.T) {
	sResp, _ := dataSourceSchemaAndType(t, NewServiceEndpointTypesDataSource())
	assert.Empty(t, sResp.Schema.ValidateImplementation(context.Background()))
	assert.True(t, sResp.Schema.Attributes["type"].IsOptional())
	assert.True(t, sResp.Schema.Attributes["scheme"].IsOptional())
	assert.True(t, sResp.Schema.Attributes["types"].IsComputed())
}
