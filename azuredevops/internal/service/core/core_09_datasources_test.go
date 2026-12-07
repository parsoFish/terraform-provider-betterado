//go:build all || core

package core

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	datasourceschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/coreextras"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// core09ReadDataSource drives ds.Read with the given config values (every other
// attribute null) so the real schema, config decoding and state encoding run.
func core09ReadDataSource(t *testing.T, ds datasource.DataSource, agg *client.AggregatedClient, cfg map[string]tftypes.Value) *datasource.ReadResponse {
	t.Helper()
	ctx := context.Background()

	var configureResp datasource.ConfigureResponse
	ds.(datasource.DataSourceWithConfigure).Configure(ctx, datasource.ConfigureRequest{ProviderData: agg}, &configureResp)
	require.False(t, configureResp.Diagnostics.HasError(), "%v", configureResp.Diagnostics)

	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError(), "%v", schemaResp.Diagnostics)

	objType, ok := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	require.True(t, ok)
	vals := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		vals[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range cfg {
		vals[name] = v
	}

	req := datasource.ReadRequest{Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, vals)}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, nil)}}
	ds.Read(ctx, req, resp)
	return resp
}

func core09Str(v string) tftypes.Value { return tftypes.NewValue(tftypes.String, v) }

func core09StateString(t *testing.T, resp *datasource.ReadResponse, attr string) string {
	t.Helper()
	var v string
	require.False(t, resp.State.GetAttribute(context.Background(), path.Root(attr), &v).HasError())
	return v
}

func core09CoreAgg(t *testing.T) (*client.AggregatedClient, *azdosdkmocks.MockCoreClient) {
	t.Helper()
	m := azdosdkmocks.NewMockCoreClient(gomock.NewController(t))
	return &client.AggregatedClient{CoreClient: m, Ctx: context.Background()}, m
}

// ── project collection ────────────────────────────────────────────────────────

func TestProjectCollectionDataSource_ReadByIDOrName(t *testing.T) {
	id := uuid.New()
	custom := adocore.ProcessCustomizationTypeValues.Inherited
	collection := &adocore.TeamProjectCollection{
		Id: &id, Name: converter.String("org"), Description: converter.String("the org"),
		State: converter.String("Started"), AvatarUrl: converter.String("https://example.invalid/a.png"),
		ProcessCustomizationType: &custom,
	}
	for name, cfg := range map[string]map[string]tftypes.Value{
		"by id":   {"collection_id": core09Str(id.String())},
		"by name": {"name": core09Str("org")},
	} {
		t.Run(name, func(t *testing.T) {
			agg, m := core09CoreAgg(t)
			m.EXPECT().GetProjectCollection(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, a adocore.GetProjectCollectionArgs) (*adocore.TeamProjectCollection, error) {
					for _, v := range cfg {
						assert.Equal(t, v.String(), `tftypes.String<"`+*a.CollectionId+`">`)
					}
					return collection, nil
				},
			)

			resp := core09ReadDataSource(t, NewProjectCollectionDataSource(), agg, cfg)
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, id.String(), core09StateString(t, resp, "id"))
			assert.Equal(t, id.String(), core09StateString(t, resp, "collection_id"))
			assert.Equal(t, "org", core09StateString(t, resp, "name"))
			assert.Equal(t, "the org", core09StateString(t, resp, "description"))
			assert.Equal(t, "Started", core09StateString(t, resp, "state"))
			assert.Equal(t, "inherited", core09StateString(t, resp, "process_customization_type"))
			assert.Equal(t, "https://example.invalid/a.png", core09StateString(t, resp, "avatar_url"))
		})
	}
}

func TestProjectCollectionDataSource_ReadErrors(t *testing.T) {
	cases := map[string]struct {
		got *adocore.TeamProjectCollection
		err error
	}{
		"api error":     {nil, errors.New("boom")},
		"no collection": {nil, nil},
		"collection id": {&adocore.TeamProjectCollection{Name: converter.String("x")}, nil},
		"not found 404": {nil, notFoundErr()},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			agg, m := core09CoreAgg(t)
			m.EXPECT().GetProjectCollection(gomock.Any(), gomock.Any()).Return(tc.got, tc.err)
			resp := core09ReadDataSource(t, NewProjectCollectionDataSource(), agg, map[string]tftypes.Value{"name": core09Str("x")})
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}

// ── project collections ───────────────────────────────────────────────────────

func core09CollectionRefs(n int) *[]adocore.TeamProjectCollectionReference {
	refs := make([]adocore.TeamProjectCollectionReference, n)
	for i := range refs {
		id := uuid.New()
		refs[i] = adocore.TeamProjectCollectionReference{Id: &id, Name: converter.String("c")}
	}
	return &refs
}

func TestProjectCollectionsDataSource_ReadsEveryPage(t *testing.T) {
	agg, m := core09CoreAgg(t)
	gomock.InOrder(
		m.EXPECT().GetProjectCollections(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, a adocore.GetProjectCollectionsArgs) (*[]adocore.TeamProjectCollectionReference, error) {
				assert.Equal(t, 0, *a.Skip)
				assert.Equal(t, projectCollectionsPageSize, *a.Top)
				return core09CollectionRefs(projectCollectionsPageSize), nil
			},
		),
		m.EXPECT().GetProjectCollections(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, a adocore.GetProjectCollectionsArgs) (*[]adocore.TeamProjectCollectionReference, error) {
				assert.Equal(t, projectCollectionsPageSize, *a.Skip)
				return core09CollectionRefs(2), nil
			},
		),
	)

	resp := core09ReadDataSource(t, NewProjectCollectionsDataSource(), agg, nil)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model projectCollectionsDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Len(t, model.Collections.Elements(), projectCollectionsPageSize+2)
	assert.Equal(t, projectCollectionsDataSourceID, model.ID.ValueString())
}

func TestProjectCollectionsDataSource_EmptyAndErrors(t *testing.T) {
	t.Run("an empty list is an empty list", func(t *testing.T) {
		agg, m := core09CoreAgg(t)
		m.EXPECT().GetProjectCollections(gomock.Any(), gomock.Any()).Return(&[]adocore.TeamProjectCollectionReference{}, nil)
		resp := core09ReadDataSource(t, NewProjectCollectionsDataSource(), agg, nil)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var model projectCollectionsDataModel
		require.False(t, resp.State.Get(context.Background(), &model).HasError())
		assert.Empty(t, model.Collections.Elements())
	})
	t.Run("an api error is returned", func(t *testing.T) {
		agg, m := core09CoreAgg(t)
		m.EXPECT().GetProjectCollections(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		resp := core09ReadDataSource(t, NewProjectCollectionsDataSource(), agg, nil)
		assert.True(t, resp.Diagnostics.HasError())
	})
	t.Run("a service that never ends the list is an error, not a hang", func(t *testing.T) {
		agg, m := core09CoreAgg(t)
		m.EXPECT().GetProjectCollections(gomock.Any(), gomock.Any()).
			DoAndReturn(func(context.Context, adocore.GetProjectCollectionsArgs) (*[]adocore.TeamProjectCollectionReference, error) {
				return core09CollectionRefs(projectCollectionsPageSize), nil
			}).Times(projectCollectionsMaxPages)
		resp := core09ReadDataSource(t, NewProjectCollectionsDataSource(), agg, nil)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

// ── connected services ────────────────────────────────────────────────────────

func TestConnectedServicesDataSource_ReadListsServicesAndFiltersByKind(t *testing.T) {
	agg, m := core09CoreAgg(t)
	m.EXPECT().GetConnectedServices(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a adocore.GetConnectedServicesArgs) (*[]adocore.WebApiConnectedService, error) {
			assert.Equal(t, "proj", *a.ProjectId)
			require.NotNil(t, a.Kind)
			assert.Equal(t, adocore.ConnectedServiceKindValues.Chef, *a.Kind)
			return &[]adocore.WebApiConnectedService{{
				Id: converter.String("svc"), Kind: converter.String("chef"), FriendlyName: converter.String("Svc"),
				Description: converter.String("d"), ServiceUri: converter.String("https://example.invalid"),
			}}, nil
		},
	)

	resp := core09ReadDataSource(t, NewConnectedServicesDataSource(), agg, map[string]tftypes.Value{
		"project_id": core09Str("proj"), "kind": core09Str("chef"),
	})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model connectedServicesDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	require.Len(t, model.Services.Elements(), 1)
	assert.Contains(t, model.Services.String(), `"name":"svc"`)
	assert.Contains(t, model.Services.String(), `"friendly_name":"Svc"`)
	assert.Contains(t, model.Services.String(), `"service_uri":"https://example.invalid"`)
}

func TestConnectedServicesDataSource_NoKindMeansNoFilter(t *testing.T) {
	agg, m := core09CoreAgg(t)
	m.EXPECT().GetConnectedServices(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a adocore.GetConnectedServicesArgs) (*[]adocore.WebApiConnectedService, error) {
			assert.Nil(t, a.Kind)
			return &[]adocore.WebApiConnectedService{}, nil
		},
	)
	resp := core09ReadDataSource(t, NewConnectedServicesDataSource(), agg, map[string]tftypes.Value{"project_id": core09Str("proj")})
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var model connectedServicesDataModel
	require.False(t, resp.State.Get(context.Background(), &model).HasError())
	assert.Empty(t, model.Services.Elements())
}

func TestConnectedServicesDataSource_ReadErrorIsReturned(t *testing.T) {
	agg, m := core09CoreAgg(t)
	m.EXPECT().GetConnectedServices(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	resp := core09ReadDataSource(t, NewConnectedServicesDataSource(), agg, map[string]tftypes.Value{"project_id": core09Str("proj")})
	assert.True(t, resp.Diagnostics.HasError())
}

func TestConnectedServiceKinds_AreTheSDKKinds(t *testing.T) {
	assert.ElementsMatch(t, []string{"custom", "azureSubscription", "chef", "generic"}, connectedServiceKinds())
}

// ── project settings ──────────────────────────────────────────────────────────

func TestProjectSettingsDataSource_Read(t *testing.T) {
	for name, tc := range map[string]struct {
		answer *coreextras.ProjectSettings
		want   string
	}{
		"a message":          {&coreextras.ProjectSettings{AdminMessage: converter.String("down at noon")}, "down at noon"},
		"an empty message":   {&coreextras.ProjectSettings{AdminMessage: converter.String("")}, ""},
		"an omitted message": {&coreextras.ProjectSettings{}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			extras := azdosdkmocks.NewMockCoreextrasClient(gomock.NewController(t))
			extras.EXPECT().GetProjectSettings(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, a *coreextras.GetProjectSettingsArgs) (*coreextras.ProjectSettings, error) {
					assert.Equal(t, "proj", *a.Project)
					return tc.answer, nil
				},
			)
			agg := &client.AggregatedClient{CoreExtrasClient: extras, Ctx: context.Background()}

			resp := core09ReadDataSource(t, NewProjectSettingsDataSource(), agg, map[string]tftypes.Value{"project_id": core09Str("proj")})
			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.Equal(t, tc.want, core09StateString(t, resp, "admin_message"))
			assert.Equal(t, "proj", core09StateString(t, resp, "id"))
		})
	}
}

func TestProjectSettingsDataSource_ReadErrorIsReturned(t *testing.T) {
	extras := azdosdkmocks.NewMockCoreextrasClient(gomock.NewController(t))
	extras.EXPECT().GetProjectSettings(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
	agg := &client.AggregatedClient{CoreExtrasClient: extras, Ctx: context.Background()}
	resp := core09ReadDataSource(t, NewProjectSettingsDataSource(), agg, map[string]tftypes.Value{"project_id": core09Str("proj")})
	assert.True(t, resp.Diagnostics.HasError())
}

// core09ValidateAttr runs the validators of one string attribute of a data
// source against a config holding the given values.
func core09ValidateAttr(t *testing.T, ds datasource.DataSource, attr string, cfg map[string]string) bool {
	t.Helper()
	ctx := context.Background()
	var schemaResp datasource.SchemaResponse
	ds.Schema(ctx, datasource.SchemaRequest{}, &schemaResp)
	objType := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	vals := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		vals[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range cfg {
		vals[name] = core09Str(v)
	}
	config := tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, vals)}
	var val types.String
	require.False(t, config.GetAttribute(ctx, path.Root(attr), &val).HasError())

	sa := schemaResp.Schema.Attributes[attr].(datasourceschema.StringAttribute)
	ok := true
	for _, v := range sa.Validators {
		r := &validator.StringResponse{}
		v.ValidateString(ctx, validator.StringRequest{Path: path.Root(attr), PathExpression: path.MatchRoot(attr), Config: config, ConfigValue: val}, r)
		ok = ok && !r.Diagnostics.HasError()
	}
	return ok
}

func TestProjectCollectionDataSource_ExactlyOneOfCollectionIDAndName(t *testing.T) {
	ds := NewProjectCollectionDataSource()
	assert.True(t, core09ValidateAttr(t, ds, "name", map[string]string{"name": "org"}), "name only")
	assert.False(t, core09ValidateAttr(t, ds, "name", map[string]string{"name": "org", "collection_id": "x"}), "both")
	assert.False(t, core09ValidateAttr(t, ds, "name", map[string]string{}), "neither")
}

func TestConnectedServicesDataSource_KindMustBeAKnownKind(t *testing.T) {
	ds := NewConnectedServicesDataSource()
	assert.True(t, core09ValidateAttr(t, ds, "kind", map[string]string{"kind": "azureSubscription"}))
	assert.False(t, core09ValidateAttr(t, ds, "kind", map[string]string{"kind": "ftp"}))
}
