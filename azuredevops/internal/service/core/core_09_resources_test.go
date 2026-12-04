//go:build all || core

package core

import (
	"context"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	core09ProjectID = "11111111-1111-1111-1111-111111111111"
	core09Image     = "aGVsbG8=" // "hello"
	core09ImageHash = "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824"
)

func core09ResourceSchema(t *testing.T, r resource.Resource) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func core09ConfigureResource(t *testing.T, r resource.Resource, agg *client.AggregatedClient) {
	t.Helper()
	var resp resource.ConfigureResponse
	r.(resource.ResourceWithConfigure).Configure(context.Background(), resource.ConfigureRequest{ProviderData: agg}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
}

func core09NullRaw(s schema.Schema) tftypes.Value {
	return tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
}

// core09RawOf encodes a model into the raw value of the schema.
func core09RawOf(t *testing.T, s schema.Schema, model any) tftypes.Value {
	t.Helper()
	st := tfsdk.State{Schema: s, Raw: core09NullRaw(s)}
	require.False(t, st.Set(context.Background(), model).HasError())
	return st.Raw
}

// ── connected service ─────────────────────────────────────────────────────────

func core09ConnectedServiceFixture(t *testing.T) (*ConnectedServiceResource, *client.AggregatedClient, schema.Schema, *azdosdkmocks.MockCoreClient) {
	t.Helper()
	agg, m := core09CoreAgg(t)
	r := NewConnectedServiceResource().(*ConnectedServiceResource)
	core09ConfigureResource(t, r, agg)
	return r, agg, core09ResourceSchema(t, r), m
}

func core09ConnectedServicePlan() connectedServiceModel {
	return connectedServiceModel{
		ID: types.StringUnknown(), ProjectID: types.StringValue(core09ProjectID), Name: types.StringValue("svc"),
		Kind: types.StringValue("custom"), FriendlyName: types.StringValue("Svc"), Description: types.StringNull(),
		ServiceURI: types.StringValue("https://example.invalid"), CredentialsXML: types.StringValue("<c/>"),
	}
}

func core09SpeedUpConnectedService(t *testing.T) {
	t.Helper()
	timeout, interval := connectedServicePollTimeout, connectedServicePollInterval
	connectedServicePollTimeout, connectedServicePollInterval = 200*time.Millisecond, time.Millisecond
	t.Cleanup(func() { connectedServicePollTimeout, connectedServicePollInterval = timeout, interval })
}

func core09ConnectedServiceDetails() *adocore.WebApiConnectedServiceDetails {
	return &adocore.WebApiConnectedServiceDetails{
		Id: converter.String("svc"),
		ConnectedServiceMetaData: &adocore.WebApiConnectedService{
			Id: converter.String("svc"), Kind: converter.String("custom"), FriendlyName: converter.String("Svc"),
			ServiceUri: converter.String("https://example.invalid"),
		},
	}
}

func TestConnectedServiceResource_Schema_EveryConfigurableAttributeReplaces(t *testing.T) {
	s := core09ResourceSchema(t, NewConnectedServiceResource())
	nonNull := tftypes.NewValue(tftypes.Object{AttributeTypes: map[string]tftypes.Type{}}, map[string]tftypes.Value{})
	for _, name := range []string{"project_id", "name", "kind", "friendly_name", "description", "service_uri", "credentials_xml"} {
		sa, ok := s.Attributes[name].(schema.StringAttribute)
		require.True(t, ok, name)
		replaces := false
		for _, pm := range sa.PlanModifiers {
			resp := &planmodifier.StringResponse{PlanValue: types.StringValue("b")}
			pm.PlanModifyString(context.Background(), planmodifier.StringRequest{
				State:       tfsdk.State{Raw: nonNull},
				Plan:        tfsdk.Plan{Raw: nonNull},
				StateValue:  types.StringValue("a"),
				PlanValue:   types.StringValue("b"),
				ConfigValue: types.StringValue("b"),
			}, resp)
			replaces = replaces || resp.RequiresReplace
		}
		assert.True(t, replaces, "%s must force replacement: the service has no update route", name)
	}
	assert.True(t, s.Attributes["credentials_xml"].IsSensitive())
}

func TestConnectedServiceResource_Create_SendsTheServiceAndWaitsForTheRead(t *testing.T) {
	core09SpeedUpConnectedService(t)
	r, _, s, m := core09ConnectedServiceFixture(t)
	m.EXPECT().CreateConnectedService(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a adocore.CreateConnectedServiceArgs) (*adocore.WebApiConnectedService, error) {
			assert.Equal(t, core09ProjectID, *a.ProjectId)
			d := a.ConnectedServiceCreationData
			assert.Equal(t, "svc", *d.Id)
			assert.Equal(t, "svc", *d.ConnectedServiceMetaData.Id)
			assert.Equal(t, "custom", *d.ConnectedServiceMetaData.Kind)
			assert.Equal(t, "Svc", *d.ConnectedServiceMetaData.FriendlyName)
			assert.Equal(t, "https://example.invalid", *d.ConnectedServiceMetaData.ServiceUri)
			assert.Nil(t, d.ConnectedServiceMetaData.Description, "an unset description is not sent")
			assert.Equal(t, "<c/>", *d.CredentialsXml)
			return &adocore.WebApiConnectedService{Id: converter.String("svc")}, nil
		},
	)
	// The read straight after the create does not serve the service yet.
	gomock.InOrder(
		m.EXPECT().GetConnectedServiceDetails(gomock.Any(), gomock.Any()).Return(nil, notFoundErr()).Times(2),
		m.EXPECT().GetConnectedServiceDetails(gomock.Any(), gomock.Any()).Return(core09ConnectedServiceDetails(), nil),
	)

	plan := core09ConnectedServicePlan()
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: core09NullRaw(s)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: core09RawOf(t, s, &plan)}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got connectedServiceModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, core09ProjectID+"/svc", got.ID.ValueString())
	assert.Equal(t, "<c/>", got.CredentialsXML.ValueString(), "the service never returns the credentials: they stay as configured")
	assert.True(t, got.Description.IsNull(), "an unset description stays null")
}

func TestConnectedServiceResource_Create_NeverServedIsATimeoutError(t *testing.T) {
	core09SpeedUpConnectedService(t)
	r, _, s, m := core09ConnectedServiceFixture(t)
	m.EXPECT().CreateConnectedService(gomock.Any(), gomock.Any()).Return(&adocore.WebApiConnectedService{}, nil)
	m.EXPECT().GetConnectedServiceDetails(gomock.Any(), gomock.Any()).Return(nil, notFoundErr()).AnyTimes()

	plan := core09ConnectedServicePlan()
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: core09NullRaw(s)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: core09RawOf(t, s, &plan)}}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "not served")
}

func TestConnectedServiceResource_Create_ErrorsAreReturned(t *testing.T) {
	core09SpeedUpConnectedService(t)
	t.Run("create fails", func(t *testing.T) {
		r, _, s, m := core09ConnectedServiceFixture(t)
		m.EXPECT().CreateConnectedService(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		plan := core09ConnectedServicePlan()
		resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: core09NullRaw(s)}}
		r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: core09RawOf(t, s, &plan)}}, resp)
		assert.True(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("a read error other than 404 is not retried", func(t *testing.T) {
		r, _, s, m := core09ConnectedServiceFixture(t)
		m.EXPECT().CreateConnectedService(gomock.Any(), gomock.Any()).Return(&adocore.WebApiConnectedService{}, nil)
		m.EXPECT().GetConnectedServiceDetails(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom")).Times(1)
		plan := core09ConnectedServicePlan()
		resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: core09NullRaw(s)}}
		r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: core09RawOf(t, s, &plan)}}, resp)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestConnectedServiceResource_Read(t *testing.T) {
	state := core09ConnectedServicePlan()
	state.ID = types.StringValue(core09ProjectID + "/svc")

	t.Run("a 404 removes the resource", func(t *testing.T) {
		r, _, s, m := core09ConnectedServiceFixture(t)
		m.EXPECT().GetConnectedServiceDetails(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
		raw := core09RawOf(t, s, &state)
		resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: raw}}
		r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: raw}}, resp)
		assert.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("another error is returned, not treated as gone", func(t *testing.T) {
		r, _, s, m := core09ConnectedServiceFixture(t)
		m.EXPECT().GetConnectedServiceDetails(gomock.Any(), gomock.Any()).Return(nil, errors.New("boom"))
		raw := core09RawOf(t, s, &state)
		resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: raw}}
		r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: raw}}, resp)
		assert.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
	t.Run("drift in the description is detected and the credentials are kept", func(t *testing.T) {
		r, _, s, m := core09ConnectedServiceFixture(t)
		details := core09ConnectedServiceDetails()
		details.ConnectedServiceMetaData.Description = converter.String("changed outside")
		m.EXPECT().GetConnectedServiceDetails(gomock.Any(), gomock.Any()).Return(details, nil)
		raw := core09RawOf(t, s, &state)
		resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: raw}}
		r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: raw}}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got connectedServiceModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, "changed outside", got.Description.ValueString())
		assert.Equal(t, "<c/>", got.CredentialsXML.ValueString())
	})
}

func TestConnectedServiceResource_Delete_OnlyWarns(t *testing.T) {
	r, _, s, _ := core09ConnectedServiceFixture(t) // a mock with no expectations: any API call fails the test
	state := core09ConnectedServicePlan()
	state.ID = types.StringValue(core09ProjectID + "/svc")
	raw := core09RawOf(t, s, &state)
	resp := &resource.DeleteResponse{State: tfsdk.State{Schema: s, Raw: raw}}
	r.Delete(context.Background(), resource.DeleteRequest{State: tfsdk.State{Schema: s, Raw: raw}}, resp)
	assert.False(t, resp.Diagnostics.HasError())
	require.Equal(t, 1, resp.Diagnostics.WarningsCount())
	assert.Contains(t, resp.Diagnostics.Warnings()[0].Detail(), "remains in project "+core09ProjectID)
}

func TestConnectedServiceResource_ImportState(t *testing.T) {
	t.Run("project id and name", func(t *testing.T) {
		r, _, s, m := core09ConnectedServiceFixture(t)
		m.EXPECT().GetConnectedServiceDetails(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, a adocore.GetConnectedServiceDetailsArgs) (*adocore.WebApiConnectedServiceDetails, error) {
				assert.Equal(t, core09ProjectID, *a.ProjectId)
				assert.Equal(t, "svc", *a.Name)
				return core09ConnectedServiceDetails(), nil
			},
		)
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: core09NullRaw(s)}}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: core09ProjectID + "/svc"}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got connectedServiceModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, "svc", got.Name.ValueString())
		assert.Equal(t, core09ProjectID+"/svc", got.ID.ValueString())
		assert.True(t, got.CredentialsXML.IsNull())
	})
	for _, id := range []string{"svc", "/svc", core09ProjectID + "/"} {
		t.Run("malformed "+id, func(t *testing.T) {
			r, _, s, _ := core09ConnectedServiceFixture(t)
			resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: core09NullRaw(s)}}
			r.ImportState(context.Background(), resource.ImportStateRequest{ID: id}, resp)
			assert.True(t, resp.Diagnostics.HasError())
		})
	}
}

// ── project avatar ────────────────────────────────────────────────────────────

func core09AvatarFixture(t *testing.T) (*ProjectAvatarResource, schema.Schema, *azdosdkmocks.MockCoreClient) {
	t.Helper()
	agg, m := core09CoreAgg(t)
	r := NewProjectAvatarResource().(*ProjectAvatarResource)
	core09ConfigureResource(t, r, agg)
	return r, core09ResourceSchema(t, r), m
}

func core09AvatarModel(image string) projectAvatarModel {
	return projectAvatarModel{
		ID: types.StringUnknown(), ProjectID: types.StringValue(core09ProjectID),
		Image: types.StringValue(image), ImageSHA256: types.StringUnknown(),
	}
}

func TestProjectAvatarResource_Create_SendsTheDecodedImageAndStoresItsHash(t *testing.T) {
	r, s, m := core09AvatarFixture(t)
	m.EXPECT().SetProjectAvatar(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a adocore.SetProjectAvatarArgs) error {
			assert.Equal(t, core09ProjectID, *a.ProjectId)
			assert.Equal(t, []byte("hello"), *a.AvatarBlob.Image)
			return nil
		},
	)
	plan := core09AvatarModel(core09Image)
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: core09NullRaw(s)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: core09RawOf(t, s, &plan)}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got projectAvatarModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, core09ProjectID, got.ID.ValueString())
	assert.Equal(t, core09ImageHash, got.ImageSHA256.ValueString())
	assert.Equal(t, core09Image, got.Image.ValueString())
}

func TestProjectAvatarResource_Create_And_Update_Errors(t *testing.T) {
	t.Run("the api error is returned", func(t *testing.T) {
		r, s, m := core09AvatarFixture(t)
		m.EXPECT().SetProjectAvatar(gomock.Any(), gomock.Any()).Return(errors.New("boom"))
		plan := core09AvatarModel(core09Image)
		resp := &resource.CreateResponse{State: tfsdk.State{Schema: s, Raw: core09NullRaw(s)}}
		r.Create(context.Background(), resource.CreateRequest{Plan: tfsdk.Plan{Schema: s, Raw: core09RawOf(t, s, &plan)}}, resp)
		assert.True(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("an undecodable image is refused before any call", func(t *testing.T) {
		r, s, _ := core09AvatarFixture(t)
		plan := core09AvatarModel("not base64!")
		resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: core09NullRaw(s)}}
		r.Update(context.Background(), resource.UpdateRequest{Plan: tfsdk.Plan{Schema: s, Raw: core09RawOf(t, s, &plan)}}, resp)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestProjectAvatarResource_Update_SetsTheNewImage(t *testing.T) {
	r, s, m := core09AvatarFixture(t)
	m.EXPECT().SetProjectAvatar(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, a adocore.SetProjectAvatarArgs) error {
			assert.Equal(t, []byte("world"), *a.AvatarBlob.Image)
			return nil
		},
	)
	next := base64.StdEncoding.EncodeToString([]byte("world"))
	plan := core09AvatarModel(next)
	resp := &resource.UpdateResponse{State: tfsdk.State{Schema: s, Raw: core09NullRaw(s)}}
	r.Update(context.Background(), resource.UpdateRequest{Plan: tfsdk.Plan{Schema: s, Raw: core09RawOf(t, s, &plan)}}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	var got projectAvatarModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, projectAvatarHash(next), got.ImageSHA256.ValueString())
	assert.NotEqual(t, core09ImageHash, got.ImageSHA256.ValueString())
}

func TestProjectAvatarResource_Read(t *testing.T) {
	state := projectAvatarModel{
		ID: types.StringValue(core09ProjectID), ProjectID: types.StringValue(core09ProjectID),
		Image: types.StringValue(core09Image), ImageSHA256: types.StringValue(core09ImageHash),
	}
	run := func(t *testing.T, getErr error) *resource.ReadResponse {
		r, s, m := core09AvatarFixture(t)
		m.EXPECT().GetProject(gomock.Any(), gomock.Any()).Return(&adocore.TeamProject{}, getErr)
		raw := core09RawOf(t, s, &state)
		resp := &resource.ReadResponse{State: tfsdk.State{Schema: s, Raw: raw}}
		r.Read(context.Background(), resource.ReadRequest{State: tfsdk.State{Schema: s, Raw: raw}}, resp)
		return resp
	}

	t.Run("the state is kept while the project exists", func(t *testing.T) {
		resp := run(t, nil)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got projectAvatarModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, state, got)
	})
	t.Run("a deleted project removes the resource", func(t *testing.T) {
		resp := run(t, notFoundErr())
		assert.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("another error is returned, not treated as gone", func(t *testing.T) {
		resp := run(t, errors.New("boom"))
		assert.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
}

func TestProjectAvatarResource_Delete(t *testing.T) {
	state := projectAvatarModel{
		ID: types.StringValue(core09ProjectID), ProjectID: types.StringValue(core09ProjectID),
		Image: types.StringValue(core09Image), ImageSHA256: types.StringValue(core09ImageHash),
	}
	run := func(t *testing.T, removeErr error) *resource.DeleteResponse {
		r, s, m := core09AvatarFixture(t)
		m.EXPECT().RemoveProjectAvatar(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, a adocore.RemoveProjectAvatarArgs) error {
				assert.Equal(t, core09ProjectID, *a.ProjectId)
				return removeErr
			},
		)
		raw := core09RawOf(t, s, &state)
		resp := &resource.DeleteResponse{State: tfsdk.State{Schema: s, Raw: raw}}
		r.Delete(context.Background(), resource.DeleteRequest{State: tfsdk.State{Schema: s, Raw: raw}}, resp)
		return resp
	}
	assert.False(t, run(t, nil).Diagnostics.HasError())
	assert.False(t, run(t, notFoundErr()).Diagnostics.HasError(), "a project that is already gone has no avatar")
	assert.True(t, run(t, errors.New("boom")).Diagnostics.HasError())
}

func TestProjectAvatarResource_ImportState(t *testing.T) {
	t.Run("a project id leaves the image unset", func(t *testing.T) {
		r, s, m := core09AvatarFixture(t)
		m.EXPECT().GetProject(gomock.Any(), gomock.Any()).Return(&adocore.TeamProject{}, nil)
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: core09NullRaw(s)}}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: core09ProjectID}, resp)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		var got projectAvatarModel
		require.False(t, resp.State.Get(context.Background(), &got).HasError())
		assert.Equal(t, core09ProjectID, got.ProjectID.ValueString())
		assert.True(t, got.Image.IsNull())
	})
	t.Run("a name is refused", func(t *testing.T) {
		r, s, _ := core09AvatarFixture(t)
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: core09NullRaw(s)}}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: "my-project"}, resp)
		assert.True(t, resp.Diagnostics.HasError())
	})
	t.Run("an unknown project is an error", func(t *testing.T) {
		r, s, m := core09AvatarFixture(t)
		m.EXPECT().GetProject(gomock.Any(), gomock.Any()).Return(nil, notFoundErr())
		resp := &resource.ImportStateResponse{State: tfsdk.State{Schema: s, Raw: core09NullRaw(s)}}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: core09ProjectID}, resp)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestProjectAvatarImageValidator(t *testing.T) {
	cases := map[string]bool{
		core09Image:   true,
		"":            false,
		"not base64!": false,
	}
	for in, ok := range cases {
		var resp validator.StringResponse
		projectAvatarImageValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(in)}, &resp)
		assert.Equal(t, ok, !resp.Diagnostics.HasError(), "%q", in)
	}
	var resp validator.StringResponse
	projectAvatarImageValidator{}.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringUnknown()}, &resp)
	assert.False(t, resp.Diagnostics.HasError(), "an unknown image is validated once it is known")
}

func TestProjectAvatarImageHash(t *testing.T) {
	assert.Equal(t, core09ImageHash, projectAvatarHash(core09Image))
	assert.Equal(t, "", projectAvatarHash("not base64!"))
}

func TestProjectAvatarImageHashModifier_PlansTheHashOfThePlannedImage(t *testing.T) {
	r, s, _ := core09AvatarFixture(t)
	_ = r
	plan := core09AvatarModel(core09Image)
	planObj := tfsdk.Plan{Schema: s, Raw: core09RawOf(t, s, &plan)}

	resp := &planmodifier.StringResponse{PlanValue: types.StringUnknown()}
	projectAvatarImageHashModifier{}.PlanModifyString(context.Background(), planmodifier.StringRequest{Plan: planObj}, resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, core09ImageHash, resp.PlanValue.ValueString())

	// An image that is not known yet leaves the hash unknown.
	unknown := core09AvatarModel(core09Image)
	unknown.Image = types.StringUnknown()
	resp = &planmodifier.StringResponse{PlanValue: types.StringUnknown()}
	projectAvatarImageHashModifier{}.PlanModifyString(context.Background(), planmodifier.StringRequest{
		Plan: tfsdk.Plan{Schema: s, Raw: core09RawOf(t, s, &unknown)},
	}, resp)
	assert.True(t, resp.PlanValue.IsUnknown())
}
