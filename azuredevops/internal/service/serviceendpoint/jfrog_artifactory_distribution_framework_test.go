//go:build all || serviceendpoint_typed

package serviceendpoint

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// Import and data source tests of the JFrog Artifactory V2 and JFrog
// Distribution V2 service endpoints. Everything here is prefixed jfrogAD so it
// cannot collide with helpers other service endpoint packages add.

type jfrogADCase struct {
	name         string // artifactory | distribution
	endpointType string
	newResource  func() resource.Resource
	setResClient func(r resource.Resource, c *client.AggregatedClient)
	newDS        func() datasource.DataSource
	setDSClient  func(d datasource.DataSource, c *client.AggregatedClient)
}

func jfrogADCases() []jfrogADCase {
	return []jfrogADCase{
		{
			name:         "artifactory",
			endpointType: "jfrogArtifactoryService",
			newResource:  NewServiceEndpointJFrogArtifactoryV2Resource,
			setResClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*endpointResource).client = c
			},
			newDS: NewServiceEndpointJFrogArtifactoryV2DataSource,
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*endpointDataSource).client = c
			},
		},
		{
			name:         "distribution",
			endpointType: "jfrogDistributionService",
			newResource:  NewServiceEndpointJFrogDistributionV2Resource,
			setResClient: func(r resource.Resource, c *client.AggregatedClient) {
				r.(*endpointResource).client = c
			},
			newDS: NewServiceEndpointJFrogDistributionV2DataSource,
			setDSClient: func(d datasource.DataSource, c *client.AggregatedClient) {
				d.(*endpointDataSource).client = c
			},
		},
	}
}

func (c jfrogADCase) endpoint() *serviceendpoint.ServiceEndpoint {
	return &serviceendpoint.ServiceEndpoint{
		Id:          &importTestEndpointID,
		Name:        converter.String("ep-" + c.name),
		Type:        converter.String(c.endpointType),
		Description: converter.String(c.name + " desc"),
		Url:         converter.String("https://" + c.name + ".example.com"),
		Authorization: &serviceendpoint.EndpointAuthorization{
			Scheme:     converter.String("Token"),
			Parameters: &map[string]string{},
		},
	}
}

func TestJFrogADResource_ImportThenRead(t *testing.T) {
	for _, tc := range jfrogADCases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID,
				Project:    converter.String(importTestProjectID.String()),
			}).Return(tc.endpoint(), nil)

			r := tc.newResource()
			tc.setResClient(r, agg)

			imp := runImport(t, r, importTestProjectID.String()+"/"+importTestEndpointID.String())
			require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)

			read := runReadFrom(t, r, imp.State)
			require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
			require.False(t, read.State.Raw.IsNull(), "state must survive Read")

			want := map[string]string{
				"project_id":            importTestProjectID.String(),
				"id":                    importTestEndpointID.String(),
				"service_endpoint_name": "ep-" + tc.name,
				"description":           tc.name + " desc",
				"url":                   "https://" + tc.name + ".example.com",
			}
			for attr, value := range want {
				got := stringAttr(t, read.State, attr)
				assert.False(t, got.IsNull(), attr)
				assert.Equal(t, value, got.ValueString(), attr)
			}
			var auth types.Map
			require.False(t, read.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
			assert.Equal(t, "Token", auth.Elements()["scheme"].(types.String).ValueString())
		})
	}
}

func jfrogADAssertDataSourceState(t *testing.T, tc jfrogADCase, resp *datasource.ReadResponse) {
	t.Helper()
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	want := map[string]string{
		"service_endpoint_id":   importTestEndpointID.String(),
		"service_endpoint_name": "ep-" + tc.name,
		"description":           tc.name + " desc",
		"url":                   "https://" + tc.name + ".example.com",
	}
	for attr, value := range want {
		assert.Equal(t, value, stringAttr(t, resp.State, attr).ValueString(), attr)
	}
	var auth types.Map
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root("authorization"), &auth).HasError())
	assert.Equal(t, "Token", auth.Elements()["scheme"].(types.String).ValueString())
}

func TestJFrogADDataSource_ReadByID(t *testing.T) {
	for _, tc := range jfrogADCases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
				EndpointId: &importTestEndpointID,
				Project:    converter.String("some project"),
			}).Return(tc.endpoint(), nil)
			ds := tc.newDS()
			tc.setDSClient(ds, agg)

			resp := readDS(t, ds, map[string]string{"project_id": "some project", "service_endpoint_id": importTestEndpointID.String()})
			jfrogADAssertDataSourceState(t, tc, resp)
			assert.Equal(t, "some project", stringAttr(t, resp.State, "project_id").ValueString())
		})
	}
}

func TestJFrogADDataSource_ReadByName(t *testing.T) {
	for _, tc := range jfrogADCases() {
		t.Run(tc.name, func(t *testing.T) {
			se, _, agg := newImportMocks(t)
			se.EXPECT().GetServiceEndpointsByNames(gomock.Any(), serviceendpoint.GetServiceEndpointsByNamesArgs{
				Project:       converter.String("p"),
				EndpointNames: &[]string{"the-name"},
				Type:          converter.String(tc.endpointType),
			}).Return(&[]serviceendpoint.ServiceEndpoint{*tc.endpoint()}, nil)
			ds := tc.newDS()
			tc.setDSClient(ds, agg)

			jfrogADAssertDataSourceState(t, tc, readDS(t, ds, map[string]string{"project_id": "p", "service_endpoint_name": "the-name"}))
		})
	}
}
