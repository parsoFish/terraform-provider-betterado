//go:build all || servicehook

package servicehook

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/forminput"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/servicehooks"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

type eventTypesFixture struct {
	client  *client.AggregatedClient
	org     *azdosdkmocks.MockServicehooksClient
	release *azdosdkmocks.MockServicehooksClient
}

func newEventTypesFixture(t *testing.T) eventTypesFixture {
	t.Helper()
	ctrl := gomock.NewController(t)
	org := azdosdkmocks.NewMockServicehooksClient(ctrl)
	release := azdosdkmocks.NewMockServicehooksClient(ctrl)
	return eventTypesFixture{
		client:  &client.AggregatedClient{ServiceHooksClient: org, ServiceHooksReleaseClient: release, Ctx: context.Background()},
		org:     org,
		release: release,
	}
}

// eventTypeConfigOf builds a config of a data source: every attribute null except the ones given.
func eventTypeConfigOf(t *testing.T, ds datasource.DataSource, values map[string]attr.Value) tfsdk.Config {
	t.Helper()
	var schemaResp datasource.SchemaResponse
	ds.Schema(context.Background(), datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)
	require.False(t, schemaResp.Schema.ValidateImplementation(context.Background()).HasError())
	objType := schemaResp.Schema.Type().TerraformType(context.Background()).(tftypes.Object)
	raw := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		raw[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range values {
		tv, err := v.ToTerraformValue(context.Background())
		require.NoError(t, err)
		raw[name] = tv
	}
	return tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, raw)}
}

func readDataSource(t *testing.T, ds datasource.DataSource, values map[string]attr.Value, into interface{}) datasource.ReadResponse {
	t.Helper()
	cfg := eventTypeConfigOf(t, ds, values)
	resp := datasource.ReadResponse{State: tfsdk.State{Schema: cfg.Schema, Raw: tftypes.NewValue(cfg.Raw.Type(), nil)}}
	ds.Read(context.Background(), datasource.ReadRequest{Config: cfg}, &resp)
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), into).HasError())
	}
	return resp
}

func apiEventType(id string) servicehooks.EventTypeDescriptor {
	mode := forminput.InputMode("textBox")
	return servicehooks.EventTypeDescriptor{
		Id:                        converter.String(id),
		Name:                      converter.String("Name of " + id),
		Description:               converter.String("Description of " + id),
		PublisherId:               converter.String("tfs"),
		SupportedResourceVersions: &[]string{"1.0", "2.0"},
		InputDescriptors: &[]forminput.InputDescriptor{
			{Id: converter.String("branch"), Name: converter.String("Branch"), InputMode: &mode},
		},
	}
}

func TestUnitServicehookEventType_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewServicehookEventTypeDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_servicehook_event_type", resp.TypeName)
	NewServicehookEventTypesDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_servicehook_event_types", resp.TypeName)
}

func TestUnitServicehookEventType_ReadsOneEventTypeFromTheOrganisationHost(t *testing.T) {
	f := newEventTypesFixture(t)
	f.org.EXPECT().GetEventType(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.GetEventTypeArgs) (*servicehooks.EventTypeDescriptor, error) {
			assert.Equal(t, "tfs", *args.PublisherId)
			assert.Equal(t, "git.push", *args.EventTypeId)
			e := apiEventType("git.push")
			return &e, nil
		},
	)

	var model eventTypeDataModel
	resp := readDataSource(t, &servicehookEventTypeDataSource{client: f.client}, map[string]attr.Value{
		"publisher_id": types.StringValue("tfs"), "event_type_id": types.StringValue("git.push"),
	}, &model)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "tfs/git.push", model.ID.ValueString())
	assert.Equal(t, "Name of git.push", model.Name.ValueString())
	assert.Equal(t, "Description of git.push", model.Description.ValueString())
	var versions []string
	require.False(t, model.SupportedResourceVersions.ElementsAs(context.Background(), &versions, false).HasError())
	assert.Equal(t, []string{"1.0", "2.0"}, versions)
	require.Len(t, model.InputDescriptors, 1)
	assert.Equal(t, "branch", model.InputDescriptors[0].ID.ValueString())
	assert.Equal(t, "textBox", model.InputDescriptors[0].InputMode.ValueString())
}

func TestUnitServicehookEventType_AReleasePublisherIsReadFromTheReleaseHost(t *testing.T) {
	f := newEventTypesFixture(t)
	f.release.EXPECT().GetEventType(gomock.Any(), gomock.Any()).Return(&servicehooks.EventTypeDescriptor{Id: converter.String("ms.vss-release.release-created-event")}, nil)

	var model eventTypeDataModel
	resp := readDataSource(t, &servicehookEventTypeDataSource{client: f.client}, map[string]attr.Value{
		"publisher_id": types.StringValue("rm"), "event_type_id": types.StringValue("ms.vss-release.release-created-event"),
	}, &model)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, model.InputDescriptors, "no inputs is an empty list")
	assert.False(t, model.SupportedResourceVersions.IsNull())
}

func TestUnitServicehookEventType_ANotFoundIsAnErrorNotAnEmptyResult(t *testing.T) {
	f := newEventTypesFixture(t)
	f.org.EXPECT().GetEventType(gomock.Any(), gomock.Any()).Return(nil, consumerActionTestNotFound())

	var model eventTypeDataModel
	resp := readDataSource(t, &servicehookEventTypeDataSource{client: f.client}, map[string]attr.Value{
		"publisher_id": types.StringValue("tfs"), "event_type_id": types.StringValue("nope"),
	}, &model)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), `"nope"`)
}

func TestUnitServicehookEventType_AServiceErrorIsReturned(t *testing.T) {
	f := newEventTypesFixture(t)
	f.org.EXPECT().GetEventType(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	var model eventTypeDataModel
	resp := readDataSource(t, &servicehookEventTypeDataSource{client: f.client}, map[string]attr.Value{
		"publisher_id": types.StringValue("tfs"), "event_type_id": types.StringValue("git.push"),
	}, &model)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "boom")
}

func TestUnitServicehookEventType_WithoutAClientItFailsClearly(t *testing.T) {
	var model eventTypeDataModel
	resp := readDataSource(t, &servicehookEventTypeDataSource{}, map[string]attr.Value{
		"publisher_id": types.StringValue("tfs"), "event_type_id": types.StringValue("git.push"),
	}, &model)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "provider client not configured")
}

func TestUnitServicehookEventTypes_ListsTheEventTypesOrderedByID(t *testing.T) {
	f := newEventTypesFixture(t)
	f.org.EXPECT().ListEventTypes(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.ListEventTypesArgs) (*[]servicehooks.EventTypeDescriptor, error) {
			assert.Equal(t, "tfs", *args.PublisherId)
			return &[]servicehooks.EventTypeDescriptor{apiEventType("git.push"), apiEventType("build.complete")}, nil
		},
	)

	var model eventTypesDataModel
	resp := readDataSource(t, &servicehookEventTypesDataSource{client: f.client}, map[string]attr.Value{
		"publisher_id": types.StringValue("tfs"),
	}, &model)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	assert.Equal(t, "tfs", model.ID.ValueString())
	require.Len(t, model.EventTypes, 2)
	assert.Equal(t, "build.complete", model.EventTypes[0].ID.ValueString())
	assert.Equal(t, "git.push", model.EventTypes[1].ID.ValueString())
	assert.Equal(t, "Name of git.push", model.EventTypes[1].Name.ValueString())
	require.Len(t, model.EventTypes[1].InputDescriptors, 1)
}

func TestUnitServicehookEventTypes_AReleasePublisherUsesTheReleaseHostAndNoneIsAnEmptyList(t *testing.T) {
	f := newEventTypesFixture(t)
	f.release.EXPECT().ListEventTypes(gomock.Any(), gomock.Any()).Return(nil, nil)

	var model eventTypesDataModel
	resp := readDataSource(t, &servicehookEventTypesDataSource{client: f.client}, map[string]attr.Value{
		"publisher_id": types.StringValue("dockerhub"),
	}, &model)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.NotNil(t, model.EventTypes)
	assert.Empty(t, model.EventTypes)
}

func TestUnitServicehookEventTypes_AServiceErrorIsReturned(t *testing.T) {
	f := newEventTypesFixture(t)
	f.org.EXPECT().ListEventTypes(gomock.Any(), gomock.Any()).Return(nil, consumerActionTestNotFound())
	var model eventTypesDataModel
	resp := readDataSource(t, &servicehookEventTypesDataSource{client: f.client}, map[string]attr.Value{
		"publisher_id": types.StringValue("nope"),
	}, &model)
	require.True(t, resp.Diagnostics.HasError(), "a missing publisher is an error, not an empty list")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), `"nope"`)
}

func TestUnitServicehookEventTypes_WithoutAClientItFailsClearly(t *testing.T) {
	var model eventTypesDataModel
	resp := readDataSource(t, &servicehookEventTypesDataSource{}, map[string]attr.Value{
		"publisher_id": types.StringValue("tfs"),
	}, &model)
	require.True(t, resp.Diagnostics.HasError())
}
