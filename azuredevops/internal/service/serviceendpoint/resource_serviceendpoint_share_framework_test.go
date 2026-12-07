//go:build all || serviceendpoint

package serviceendpoint

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

var serviceEndpointShareTestSharedID = uuid.MustParse("33333333-3333-3333-3333-333333333333")

func serviceEndpointShareTestResource(t *testing.T) (*ServiceEndpointShareResource, *azdosdkmocks.MockServiceendpointClient, *azdosdkmocks.MockCoreClient) {
	t.Helper()
	se, co, agg := newImportMocks(t)
	r := NewServiceEndpointShareResource().(*ServiceEndpointShareResource)
	r.client = agg
	r.interval = time.Millisecond
	r.timeout = 200 * time.Millisecond
	return r, se, co
}

// serviceEndpointShareTestEndpoint is the endpoint as the service returns it, shared into the given projects.
func serviceEndpointShareTestEndpoint(name, description string, shared ...uuid.UUID) *serviceendpoint.ServiceEndpoint {
	refs := []serviceendpoint.ServiceEndpointProjectReference{{
		ProjectReference: &serviceendpoint.ProjectReference{Id: &importTestProjectID},
		Name:             converter.String(name), Description: converter.String(description),
	}}
	for i := range shared {
		refs = append(refs, serviceendpoint.ServiceEndpointProjectReference{
			ProjectReference: &serviceendpoint.ProjectReference{Id: &shared[i]},
			Name:             converter.String(name + "-shared"), Description: converter.String(description + " (shared)"),
		})
	}
	return &serviceendpoint.ServiceEndpoint{
		Id: &importTestEndpointID, Name: converter.String(name), Description: converter.String(description),
		ServiceEndpointProjectReferences: &refs,
	}
}

func serviceEndpointShareTestValues(extra map[string]tftypes.Value) tftypes.Value {
	r := NewServiceEndpointShareResource()
	sResp := resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, &sResp)
	typ := sResp.Schema.Type().TerraformType(context.Background())
	obj := typ.(tftypes.Object)
	vals := map[string]tftypes.Value{}
	for name, at := range obj.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	for k, v := range extra {
		vals[k] = v
	}
	return tftypes.NewValue(typ, vals)
}

func serviceEndpointShareTestPlan(t *testing.T, name, description tftypes.Value) tfsdk.Plan {
	t.Helper()
	sResp := resource.SchemaResponse{}
	NewServiceEndpointShareResource().Schema(context.Background(), resource.SchemaRequest{}, &sResp)
	return tfsdk.Plan{Schema: sResp.Schema, Raw: serviceEndpointShareTestValues(map[string]tftypes.Value{
		"id":                  tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"service_endpoint_id": tftypes.NewValue(tftypes.String, importTestEndpointID.String()),
		"project_id":          tftypes.NewValue(tftypes.String, importTestProjectID.String()),
		"shared_project_id":   tftypes.NewValue(tftypes.String, serviceEndpointShareTestSharedID.String()),
		"name":                name,
		"description":         description,
	})}
}

func serviceEndpointShareTestState(t *testing.T) tfsdk.State {
	t.Helper()
	sResp := resource.SchemaResponse{}
	NewServiceEndpointShareResource().Schema(context.Background(), resource.SchemaRequest{}, &sResp)
	return tfsdk.State{Schema: sResp.Schema, Raw: serviceEndpointShareTestValues(map[string]tftypes.Value{
		"id":                  tftypes.NewValue(tftypes.String, serviceEndpointShareID(importTestEndpointID.String(), serviceEndpointShareTestSharedID.String())),
		"service_endpoint_id": tftypes.NewValue(tftypes.String, importTestEndpointID.String()),
		"project_id":          tftypes.NewValue(tftypes.String, importTestProjectID.String()),
		"shared_project_id":   tftypes.NewValue(tftypes.String, serviceEndpointShareTestSharedID.String()),
		"name":                tftypes.NewValue(tftypes.String, "old"),
		"description":         tftypes.NewValue(tftypes.String, "old"),
	})}
}

func serviceEndpointShareTestUnknown() tftypes.Value {
	return tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
}

func serviceEndpointShareTestCreate(t *testing.T, r *ServiceEndpointShareResource, plan tfsdk.Plan) *resource.CreateResponse {
	t.Helper()
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema, Raw: tftypes.NewValue(plan.Schema.Type().TerraformType(context.Background()), nil)}}
	r.Create(context.Background(), resource.CreateRequest{Plan: plan}, resp)
	return resp
}

func TestServiceEndpointShareCreate_DefaultsTheNameAndWaitsForAStaleRead(t *testing.T) {
	r, se, _ := serviceEndpointShareTestResource(t)
	unshared := serviceEndpointShareTestEndpoint("conn", "the description")
	shared := serviceEndpointShareTestEndpoint("conn", "the description", serviceEndpointShareTestSharedID)

	gomock.InOrder(
		// The name and description default to those in the endpoint's own project.
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), serviceendpoint.GetServiceEndpointDetailsArgs{
			EndpointId: &importTestEndpointID, Project: converter.String(importTestProjectID.String()),
		}).Return(unshared, nil),
		se.EXPECT().ShareServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args serviceendpoint.ShareServiceEndpointArgs) error {
				assert.Equal(t, importTestEndpointID, *args.EndpointId)
				refs := *args.EndpointProjectReferences
				require.Len(t, refs, 1)
				assert.Equal(t, serviceEndpointShareTestSharedID, *refs[0].ProjectReference.Id)
				assert.Equal(t, "conn", *refs[0].Name)
				assert.Equal(t, "the description", *refs[0].Description)
				return nil
			},
		),
		// Two reads that still show the endpoint unshared, then one that shows the share.
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(unshared, nil).Times(2),
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(shared, nil),
	)

	resp := serviceEndpointShareTestCreate(t, r, serviceEndpointShareTestPlan(t, serviceEndpointShareTestUnknown(), serviceEndpointShareTestUnknown()))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, importTestEndpointID.String()+"/"+serviceEndpointShareTestSharedID.String(), stringAttr(t, resp.State, "id").ValueString())
	assert.Equal(t, "conn", stringAttr(t, resp.State, "name").ValueString())
	assert.Equal(t, "the description", stringAttr(t, resp.State, "description").ValueString())
}

func TestServiceEndpointShareCreate_UsesTheConfiguredNameWithoutReadingFirst(t *testing.T) {
	r, se, _ := serviceEndpointShareTestResource(t)
	se.EXPECT().ShareServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
		func(_ context.Context, args serviceendpoint.ShareServiceEndpointArgs) error {
			ref := (*args.EndpointProjectReferences)[0]
			assert.Equal(t, "custom", *ref.Name)
			assert.Equal(t, "custom desc", *ref.Description)
			return nil
		},
	)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).
		Return(serviceEndpointShareTestEndpoint("conn", "d", serviceEndpointShareTestSharedID), nil)

	resp := serviceEndpointShareTestCreate(t, r, serviceEndpointShareTestPlan(t,
		tftypes.NewValue(tftypes.String, "custom"), tftypes.NewValue(tftypes.String, "custom desc")))
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	assert.Equal(t, "custom", stringAttr(t, resp.State, "name").ValueString())
}

func TestServiceEndpointShareCreate_TimesOutWithAClearError(t *testing.T) {
	r, se, _ := serviceEndpointShareTestResource(t)
	se.EXPECT().ShareServiceEndpoint(gomock.Any(), gomock.Any()).Return(nil)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).
		Return(serviceEndpointShareTestEndpoint("conn", "d"), nil).MinTimes(1)

	resp := serviceEndpointShareTestCreate(t, r, serviceEndpointShareTestPlan(t,
		tftypes.NewValue(tftypes.String, "n"), tftypes.NewValue(tftypes.String, "d")))
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "did not show as shared")
	assert.True(t, resp.State.Raw.IsNull(), "no state for a share that never showed up")
}

func TestServiceEndpointShareCreate_StopsWaitingWhenTheContextEnds(t *testing.T) {
	r, se, _ := serviceEndpointShareTestResource(t)
	r.timeout = time.Minute
	r.interval = time.Minute
	ctx, cancel := context.WithCancel(context.Background())
	se.EXPECT().ShareServiceEndpoint(gomock.Any(), gomock.Any()).Return(nil)
	se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, serviceendpoint.GetServiceEndpointDetailsArgs) (*serviceendpoint.ServiceEndpoint, error) {
			cancel()
			return serviceEndpointShareTestEndpoint("conn", "d"), nil
		},
	)
	plan := serviceEndpointShareTestPlan(t, tftypes.NewValue(tftypes.String, "n"), tftypes.NewValue(tftypes.String, "d"))
	resp := &resource.CreateResponse{State: tfsdk.State{Schema: plan.Schema, Raw: tftypes.NewValue(plan.Schema.Type().TerraformType(ctx), nil)}}
	r.Create(ctx, resource.CreateRequest{Plan: plan}, resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "context canceled")
}

func TestServiceEndpointShareCreate_Errors(t *testing.T) {
	plan := func(t *testing.T) tfsdk.Plan {
		return serviceEndpointShareTestPlan(t, tftypes.NewValue(tftypes.String, "n"), tftypes.NewValue(tftypes.String, "d"))
	}
	t.Run("share rejected", func(t *testing.T) {
		r, se, _ := serviceEndpointShareTestResource(t)
		se.EXPECT().ShareServiceEndpoint(gomock.Any(), gomock.Any()).
			Return(azuredevops.WrappedError{StatusCode: converter.Int(400), Message: converter.String("name in use")})
		resp := serviceEndpointShareTestCreate(t, r, plan(t))
		require.True(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("endpoint to share is gone", func(t *testing.T) {
		r, se, _ := serviceEndpointShareTestResource(t)
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(404)})
		resp := serviceEndpointShareTestCreate(t, r, serviceEndpointShareTestPlan(t, serviceEndpointShareTestUnknown(), serviceEndpointShareTestUnknown()))
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "not found")
	})
	t.Run("read error while confirming", func(t *testing.T) {
		r, se, _ := serviceEndpointShareTestResource(t)
		se.EXPECT().ShareServiceEndpoint(gomock.Any(), gomock.Any()).Return(nil)
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500)})
		resp := serviceEndpointShareTestCreate(t, r, plan(t))
		assert.True(t, resp.Diagnostics.HasError())
	})
	t.Run("no client", func(t *testing.T) {
		r := NewServiceEndpointShareResource().(*ServiceEndpointShareResource)
		assert.True(t, serviceEndpointShareTestCreate(t, r, plan(t)).Diagnostics.HasError())
	})
}

func TestServiceEndpointShareRead(t *testing.T) {
	read := func(t *testing.T, r *ServiceEndpointShareResource) *resource.ReadResponse {
		state := serviceEndpointShareTestState(t)
		resp := &resource.ReadResponse{State: state}
		r.Read(context.Background(), resource.ReadRequest{State: state}, resp)
		return resp
	}
	t.Run("takes name and description from the shared project's reference", func(t *testing.T) {
		r, se, _ := serviceEndpointShareTestResource(t)
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).
			Return(serviceEndpointShareTestEndpoint("conn", "d", serviceEndpointShareTestSharedID), nil)
		resp := read(t, r)
		require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		assert.Equal(t, "conn-shared", stringAttr(t, resp.State, "name").ValueString())
		assert.Equal(t, "d (shared)", stringAttr(t, resp.State, "description").ValueString())
	})
	t.Run("removed when the share is gone", func(t *testing.T) {
		r, se, _ := serviceEndpointShareTestResource(t)
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(serviceEndpointShareTestEndpoint("conn", "d"), nil)
		resp := read(t, r)
		require.False(t, resp.Diagnostics.HasError())
		assert.True(t, resp.State.Raw.IsNull())
	})
	t.Run("removed when the endpoint is gone", func(t *testing.T) {
		for name, result := range map[string]struct {
			ep  *serviceendpoint.ServiceEndpoint
			err error
		}{"404": {err: azuredevops.WrappedError{StatusCode: converter.Int(404)}}, "empty body": {}} {
			r, se, _ := serviceEndpointShareTestResource(t)
			se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(result.ep, result.err)
			resp := read(t, r)
			require.False(t, resp.Diagnostics.HasError(), name)
			assert.True(t, resp.State.Raw.IsNull(), name)
		}
	})
	t.Run("other errors are returned and keep the state", func(t *testing.T) {
		r, se, _ := serviceEndpointShareTestResource(t)
		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).Return(nil, azuredevops.WrappedError{StatusCode: converter.Int(500)})
		resp := read(t, r)
		assert.True(t, resp.Diagnostics.HasError())
		assert.False(t, resp.State.Raw.IsNull())
	})
}

func TestServiceEndpointShareDelete_RemovesOnlyTheSharedProject(t *testing.T) {
	for name, deleteErr := range map[string]error{
		"deleted": nil,
		"gone":    azuredevops.WrappedError{StatusCode: converter.Int(404)},
	} {
		t.Run(name, func(t *testing.T) {
			r, se, _ := serviceEndpointShareTestResource(t)
			se.EXPECT().DeleteServiceEndpoint(gomock.Any(), gomock.Any()).DoAndReturn(
				func(_ context.Context, args serviceendpoint.DeleteServiceEndpointArgs) error {
					assert.Equal(t, importTestEndpointID, *args.EndpointId)
					// The endpoint's own project must never be in the list: that would delete the endpoint.
					assert.Equal(t, []string{serviceEndpointShareTestSharedID.String()}, *args.ProjectIds)
					return deleteErr
				},
			)
			state := serviceEndpointShareTestState(t)
			resp := &resource.DeleteResponse{State: state}
			r.Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
			assert.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		})
	}
	t.Run("other errors", func(t *testing.T) {
		r, se, _ := serviceEndpointShareTestResource(t)
		se.EXPECT().DeleteServiceEndpoint(gomock.Any(), gomock.Any()).Return(azuredevops.WrappedError{StatusCode: converter.Int(403)})
		state := serviceEndpointShareTestState(t)
		resp := &resource.DeleteResponse{State: state}
		r.Delete(context.Background(), resource.DeleteRequest{State: state}, resp)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestServiceEndpointShareImport(t *testing.T) {
	importID := importTestProjectID.String() + "/" + importTestEndpointID.String() + "/" + serviceEndpointShareTestSharedID.String()
	t.Run("by project ids", func(t *testing.T) {
		r, se, _ := serviceEndpointShareTestResource(t)
		imp := runImport(t, r, importID)
		require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
		assert.Equal(t, importTestProjectID.String(), stringAttr(t, imp.State, "project_id").ValueString())
		assert.Equal(t, serviceEndpointShareTestSharedID.String(), stringAttr(t, imp.State, "shared_project_id").ValueString())
		assert.Equal(t, importTestEndpointID.String(), stringAttr(t, imp.State, "service_endpoint_id").ValueString())
		assert.Equal(t, importTestEndpointID.String()+"/"+serviceEndpointShareTestSharedID.String(), stringAttr(t, imp.State, "id").ValueString())

		se.EXPECT().GetServiceEndpointDetails(gomock.Any(), gomock.Any()).
			Return(serviceEndpointShareTestEndpoint("conn", "d", serviceEndpointShareTestSharedID), nil)
		read := runReadFrom(t, r, imp.State)
		require.False(t, read.Diagnostics.HasError(), "%v", read.Diagnostics)
		assert.Equal(t, "conn-shared", stringAttr(t, read.State, "name").ValueString())
	})
	t.Run("by project names", func(t *testing.T) {
		r, _, co := serviceEndpointShareTestResource(t)
		co.EXPECT().GetProject(gomock.Any(), gomock.Any()).DoAndReturn(
			func(_ context.Context, args core.GetProjectArgs) (*core.TeamProject, error) {
				id := importTestProjectID
				if *args.ProjectId == "other" {
					id = serviceEndpointShareTestSharedID
				}
				return &core.TeamProject{Id: &id}, nil
			},
		).Times(2)
		imp := runImport(t, r, "home/"+importTestEndpointID.String()+"/other")
		require.False(t, imp.Diagnostics.HasError(), "%v", imp.Diagnostics)
		assert.Equal(t, importTestProjectID.String(), stringAttr(t, imp.State, "project_id").ValueString())
		assert.Equal(t, serviceEndpointShareTestSharedID.String(), stringAttr(t, imp.State, "shared_project_id").ValueString())
	})
	t.Run("rejects bad ids", func(t *testing.T) {
		r, _, _ := serviceEndpointShareTestResource(t)
		for _, bad := range []string{"", importTestEndpointID.String(), "a/b", importTestProjectID.String() + "/not-a-uuid/" + serviceEndpointShareTestSharedID.String(), "p/" + importTestEndpointID.String() + "/", "a/b/c/d"} {
			assert.True(t, runImport(t, r, bad).Diagnostics.HasError(), "id %q", bad)
		}
	})
}

func TestServiceEndpointShareValidateConfig_RejectsSharingIntoTheOwnProject(t *testing.T) {
	r := NewServiceEndpointShareResource().(*ServiceEndpointShareResource)
	sResp := resource.SchemaResponse{}
	r.Schema(context.Background(), resource.SchemaRequest{}, &sResp)
	validate := func(project, shared tftypes.Value) bool {
		cfg := tfsdk.Config{Schema: sResp.Schema, Raw: serviceEndpointShareTestValues(map[string]tftypes.Value{"project_id": project, "shared_project_id": shared})}
		resp := &resource.ValidateConfigResponse{}
		r.ValidateConfig(context.Background(), resource.ValidateConfigRequest{Config: cfg}, resp)
		return resp.Diagnostics.HasError()
	}
	str := func(v string) tftypes.Value { return tftypes.NewValue(tftypes.String, v) }
	assert.True(t, validate(str(importTestProjectID.String()), str(importTestProjectID.String())))
	assert.True(t, validate(str("AAAAAAAA-0000-0000-0000-000000000001"), str("aaaaaaaa-0000-0000-0000-000000000001")))
	assert.False(t, validate(str(importTestProjectID.String()), str(serviceEndpointShareTestSharedID.String())))
	assert.False(t, validate(serviceEndpointShareTestUnknown(), str(importTestProjectID.String())), "an unknown ID cannot be judged at plan time")
}

func TestServiceEndpointShareSchema_EveryAttributeForcesANewShare(t *testing.T) {
	sResp := resource.SchemaResponse{}
	NewServiceEndpointShareResource().Schema(context.Background(), resource.SchemaRequest{}, &sResp)
	require.Empty(t, sResp.Schema.ValidateImplementation(context.Background()))

	state := serviceEndpointShareTestState(t)
	plan := tfsdk.Plan{Schema: state.Schema, Raw: state.Raw}
	for attr, changed := range map[string]string{
		"service_endpoint_id": uuid.NewString(), "project_id": uuid.NewString(), "shared_project_id": uuid.NewString(),
		"name": "renamed", "description": "redescribed",
	} {
		a, ok := sResp.Schema.Attributes[attr].(schema.StringAttribute)
		require.True(t, ok, attr)
		replace := false
		for _, m := range a.PlanModifiers {
			resp := &planmodifier.StringResponse{PlanValue: types.StringValue(changed)}
			m.PlanModifyString(context.Background(), planmodifier.StringRequest{
				State: state, Plan: plan,
				StateValue: types.StringValue("prior"), PlanValue: types.StringValue(changed), ConfigValue: types.StringValue(changed),
			}, resp)
			replace = replace || resp.RequiresReplace
		}
		assert.True(t, replace, "changing %s must force a new share", attr)
	}

	// A computed name left out of the config keeps its prior value instead of forcing a new share.
	name := sResp.Schema.Attributes["name"].(schema.StringAttribute)
	resp := &planmodifier.StringResponse{PlanValue: types.StringUnknown()}
	for _, m := range name.PlanModifiers {
		m.PlanModifyString(context.Background(), planmodifier.StringRequest{
			State: state, Plan: plan,
			StateValue: types.StringValue("prior"), PlanValue: resp.PlanValue, ConfigValue: types.StringNull(),
		}, resp)
	}
	assert.Equal(t, "prior", resp.PlanValue.ValueString())
	assert.False(t, resp.RequiresReplace)

	r := NewServiceEndpointShareResource()
	upd := &resource.UpdateResponse{State: state}
	r.Update(context.Background(), resource.UpdateRequest{State: state}, upd)
	assert.True(t, upd.Diagnostics.HasError(), "Update must refuse rather than silently keep a stale share")
}
