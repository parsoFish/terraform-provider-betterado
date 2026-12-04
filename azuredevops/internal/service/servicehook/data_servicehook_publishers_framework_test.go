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

type publishersFixture struct {
	d       *servicehookPublishersDataSource
	org     *azdosdkmocks.MockServicehooksClient
	release *azdosdkmocks.MockServicehooksClient
}

func newPublishersFixture(t *testing.T, withRelease bool) publishersFixture {
	t.Helper()
	ctrl := gomock.NewController(t)
	org := azdosdkmocks.NewMockServicehooksClient(ctrl)
	release := azdosdkmocks.NewMockServicehooksClient(ctrl)
	c := &client.AggregatedClient{ServiceHooksClient: org, Ctx: context.Background()}
	if withRelease {
		c.ServiceHooksReleaseClient = release
	}
	return publishersFixture{d: &servicehookPublishersDataSource{client: c}, org: org, release: release}
}

func publishersSchema(t *testing.T, d *servicehookPublishersDataSource) datasource.SchemaResponse {
	t.Helper()
	var resp datasource.SchemaResponse
	d.Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.False(t, resp.Schema.ValidateImplementation(context.Background()).HasError())
	return resp
}

// publishersConfig is a config of the data source: every attribute null except the ones given.
func publishersConfig(t *testing.T, d *servicehookPublishersDataSource, values map[string]attr.Value) tfsdk.Config {
	t.Helper()
	s := publishersSchema(t, d).Schema
	objType := s.Type().TerraformType(context.Background()).(tftypes.Object)
	raw := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		raw[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range values {
		tv, err := v.ToTerraformValue(context.Background())
		require.NoError(t, err)
		raw[name] = tv
	}
	return tfsdk.Config{Schema: s, Raw: tftypes.NewValue(objType, raw)}
}

func publishersTestRead(t *testing.T, f publishersFixture, values map[string]attr.Value) (publishersDataModel, datasource.ReadResponse) {
	t.Helper()
	cfg := publishersConfig(t, f.d, values)
	resp := datasource.ReadResponse{State: tfsdk.State{Schema: cfg.Schema, Raw: tftypes.NewValue(cfg.Raw.Type(), nil)}}
	f.d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, &resp)
	var model publishersDataModel
	if !resp.Diagnostics.HasError() {
		require.False(t, resp.State.Get(context.Background(), &model).HasError())
	}
	return model, resp
}

func publishersTestPublisher(id string) servicehooks.Publisher {
	return servicehooks.Publisher{Id: converter.String(id), Name: converter.String("Name of " + id)}
}

func TestUnitServicehookPublishers_Metadata(t *testing.T) {
	var resp datasource.MetadataResponse
	NewServicehookPublishersDataSource().Metadata(context.Background(), datasource.MetadataRequest{ProviderTypeName: "betterado"}, &resp)
	assert.Equal(t, "betterado_servicehook_publishers", resp.TypeName)
}

func TestUnitServicehookPublishers_ListMergesBothHostsOrderedByID(t *testing.T) {
	f := newPublishersFixture(t, true)
	f.org.EXPECT().ListPublishers(gomock.Any(), gomock.Any()).Return(&[]servicehooks.Publisher{publishersTestPublisher("tfs"), publishersTestPublisher("github")}, nil)
	f.release.EXPECT().ListPublishers(gomock.Any(), gomock.Any()).Return(&[]servicehooks.Publisher{
		publishersTestPublisher("rm"), publishersTestPublisher("tfs"), publishersTestPublisher("dockerhub"),
	}, nil)

	model, resp := publishersTestRead(t, f, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var ids []string
	for _, p := range model.Publishers {
		ids = append(ids, p.ID.ValueString())
	}
	assert.Equal(t, []string{"dockerhub", "github", "rm", "tfs"}, ids, "the union, tfs once, ordered by id")
	assert.Equal(t, "Name of tfs", model.Publishers[3].Name.ValueString(), "the organisation host wins a duplicate")
	assert.NotEmpty(t, model.ID.ValueString())
}

func TestUnitServicehookPublishers_WithoutAReleaseClientOnlyTheOrganisationHostIsAsked(t *testing.T) {
	f := newPublishersFixture(t, false)
	f.org.EXPECT().ListPublishers(gomock.Any(), gomock.Any()).Return(&[]servicehooks.Publisher{publishersTestPublisher("tfs")}, nil)
	model, resp := publishersTestRead(t, f, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Len(t, model.Publishers, 1)
}

func TestUnitServicehookPublishers_FiltersRunTheQuery(t *testing.T) {
	f := newPublishersFixture(t, true)
	wantInputs := map[string]string{"projectId": "11111111-1111-1111-1111-111111111111"}
	check := func(_ context.Context, args servicehooks.QueryPublishersArgs) (*servicehooks.PublishersQuery, error) {
		assert.Equal(t, []string{"rm", "tfs"}, *args.Query.PublisherIds)
		assert.Equal(t, wantInputs, *args.Query.PublisherInputs)
		return &servicehooks.PublishersQuery{Results: &[]servicehooks.Publisher{publishersTestPublisher("tfs")}}, nil
	}
	f.org.EXPECT().QueryPublishers(gomock.Any(), gomock.Any()).DoAndReturn(check)
	f.release.EXPECT().QueryPublishers(gomock.Any(), gomock.Any()).DoAndReturn(
		func(ctx context.Context, args servicehooks.QueryPublishersArgs) (*servicehooks.PublishersQuery, error) {
			// Both hosts get the same query; the release host answers with its own publisher.
			if _, err := check(ctx, args); err != nil {
				return nil, err
			}
			return &servicehooks.PublishersQuery{Results: &[]servicehooks.Publisher{publishersTestPublisher("rm")}}, nil
		},
	)

	ids, diags := types.SetValueFrom(context.Background(), types.StringType, []string{"tfs", "rm"})
	require.False(t, diags.HasError())
	model, resp := publishersTestRead(t, f, map[string]attr.Value{
		"publisher_ids":    ids,
		"publisher_inputs": consumerActionTestMap(t, wantInputs),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, model.Publishers, 2)
	assert.Equal(t, "rm", model.Publishers[0].ID.ValueString())
	assert.Equal(t, "tfs", model.Publishers[1].ID.ValueString())
}

func TestUnitServicehookPublishers_OnlyInputsFilterOmitsTheIDs(t *testing.T) {
	f := newPublishersFixture(t, false)
	f.org.EXPECT().QueryPublishers(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args servicehooks.QueryPublishersArgs) (*servicehooks.PublishersQuery, error) {
			assert.Nil(t, args.Query.PublisherIds)
			assert.NotNil(t, args.Query.PublisherInputs)
			return &servicehooks.PublishersQuery{}, nil
		},
	)
	model, resp := publishersTestRead(t, f, map[string]attr.Value{"publisher_inputs": consumerActionTestMap(t, map[string]string{"projectId": "x"})})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Empty(t, model.Publishers)
}

func TestUnitServicehookPublishers_ErrorsAreReturnedNotSwallowed(t *testing.T) {
	t.Run("organisation host", func(t *testing.T) {
		f := newPublishersFixture(t, true)
		f.org.EXPECT().ListPublishers(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		_, resp := publishersTestRead(t, f, nil)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "organisation host")
	})
	t.Run("release host", func(t *testing.T) {
		f := newPublishersFixture(t, true)
		f.org.EXPECT().ListPublishers(gomock.Any(), gomock.Any()).Return(&[]servicehooks.Publisher{publishersTestPublisher("tfs")}, nil)
		f.release.EXPECT().ListPublishers(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		_, resp := publishersTestRead(t, f, nil)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "release host")
	})
	t.Run("no client", func(t *testing.T) {
		d := &servicehookPublishersDataSource{}
		cfg := publishersConfig(t, d, nil)
		resp := datasource.ReadResponse{State: tfsdk.State{Schema: cfg.Schema}}
		d.Read(context.Background(), datasource.ReadRequest{Config: cfg}, &resp)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestUnitServicehookPublishers_FlattensEventsAndInputDescriptors(t *testing.T) {
	mode := forminput.InputMode("combo")
	dataType := forminput.InputDataType("string")
	descriptor := forminput.InputDescriptor{
		Id: converter.String("branch"), Name: converter.String("Branch"), Description: converter.String("filter"),
		InputMode: &mode, IsConfidential: converter.Bool(false), HasDynamicValueInformation: converter.Bool(true),
		DependencyInputIds: &[]string{"projectId"},
		Validation: &forminput.InputValidation{
			DataType: &dataType, IsRequired: converter.Bool(true), MinLength: converter.Int(1), MaxLength: converter.Int(50),
			MinValue: servicehookPublishersFloat(1.5), Pattern: converter.String("^a$"),
		},
		Values: &forminput.InputValues{
			DefaultValue: converter.String("all"), IsLimitedToPossibleValues: converter.Bool(true),
			PossibleValues: &[]forminput.InputValue{{Value: converter.String("all")}, {Value: converter.String("minimal")}},
		},
	}
	f := newPublishersFixture(t, false)
	f.org.EXPECT().ListPublishers(gomock.Any(), gomock.Any()).Return(&[]servicehooks.Publisher{{
		Id: converter.String("tfs"), Name: converter.String("Team Foundation Server"), ServiceInstanceType: converter.String("0002"),
		InputDescriptors: &[]forminput.InputDescriptor{descriptor},
		SupportedEvents: &[]servicehooks.EventTypeDescriptor{{
			Id: converter.String("git.push"), Name: converter.String("Code pushed"), PublisherId: converter.String("tfs"),
			SupportedResourceVersions: &[]string{"1.0"}, InputDescriptors: &[]forminput.InputDescriptor{descriptor},
		}},
	}, {Id: converter.String("audit")}}, nil)

	model, resp := publishersTestRead(t, f, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	require.Len(t, model.Publishers, 2)

	audit := model.Publishers[0]
	assert.Equal(t, "audit", audit.ID.ValueString())
	assert.Empty(t, audit.InputDescriptors)
	assert.Empty(t, audit.SupportedEvents)

	tfs := model.Publishers[1]
	assert.Equal(t, "0002", tfs.ServiceInstanceType.ValueString())
	require.Len(t, tfs.InputDescriptors, 1)
	in := tfs.InputDescriptors[0]
	assert.Equal(t, "branch", in.ID.ValueString())
	assert.Equal(t, "combo", in.InputMode.ValueString())
	assert.Equal(t, "string", in.DataType.ValueString())
	assert.True(t, in.IsRequired.ValueBool())
	assert.True(t, in.HasDynamicValueInformation.ValueBool())
	assert.Equal(t, int64(1), in.MinLength.ValueInt64())
	assert.Equal(t, int64(50), in.MaxLength.ValueInt64())
	assert.Equal(t, "1.5", in.MinValue.ValueString())
	assert.True(t, in.MaxValue.IsNull())
	assert.Equal(t, "^a$", in.Pattern.ValueString())
	assert.Equal(t, "all", in.DefaultValue.ValueString())
	assert.True(t, in.IsLimitedToPossibleValues.ValueBool())
	var possible, deps []string
	require.False(t, in.PossibleValues.ElementsAs(context.Background(), &possible, false).HasError())
	require.False(t, in.DependencyInputIDs.ElementsAs(context.Background(), &deps, false).HasError())
	assert.Equal(t, []string{"all", "minimal"}, possible)
	assert.Equal(t, []string{"projectId"}, deps)

	require.Len(t, tfs.SupportedEvents, 1)
	event := tfs.SupportedEvents[0]
	assert.Equal(t, "git.push", event.ID.ValueString())
	require.Len(t, event.InputDescriptors, 1)
	var versions []string
	require.False(t, event.SupportedResourceVersions.ElementsAs(context.Background(), &versions, false).HasError())
	assert.Equal(t, []string{"1.0"}, versions)
}

func TestUnitServicehookPublishers_FilterIDIsStableAndDistinguishesFilters(t *testing.T) {
	a := publishersFilterID([]string{"rm", "tfs"}, map[string]string{"a": "1", "b": "2"})
	assert.Equal(t, a, publishersFilterID([]string{"rm", "tfs"}, map[string]string{"b": "2", "a": "1"}))
	assert.NotEqual(t, a, publishersFilterID([]string{"rm"}, map[string]string{"a": "1", "b": "2"}))
	assert.NotEqual(t, a, publishersFilterID([]string{"rm", "tfs"}, map[string]string{"a": "1"}))
	assert.NotEqual(t, publishersFilterID(nil, nil), a)
}

func TestUnitServicehookPublishers_Configure(t *testing.T) {
	d := NewServicehookPublishersDataSource().(*servicehookPublishersDataSource)
	var resp datasource.ConfigureResponse
	d.Configure(context.Background(), datasource.ConfigureRequest{}, &resp)
	assert.False(t, resp.Diagnostics.HasError())
	d.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: 3}, &resp)
	assert.True(t, resp.Diagnostics.HasError())
	resp = datasource.ConfigureResponse{}
	d.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: &client.AggregatedClient{}}, &resp)
	assert.NotNil(t, d.client)
}

func servicehookPublishersFloat(f float64) *float64 { return &f }
