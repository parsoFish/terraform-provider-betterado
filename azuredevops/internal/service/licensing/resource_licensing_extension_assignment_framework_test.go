//go:build all || licensing

package licensing

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const (
	extensionAssignmentTestExtension = "fabrikam.contoso-tool"
	extensionAssignmentTestUser      = "11111111-1111-1111-1111-111111111111"
)

// extensionAssignmentTestResource builds the resource with a tight poll and a mock client.
func extensionAssignmentTestResource(t *testing.T) (*ExtensionAssignmentResource, *azdosdkmocks.MockLicensingClient, extensionAssignmentTestSchema) {
	t.Helper()
	ctrl := gomock.NewController(t)
	lic := azdosdkmocks.NewMockLicensingClient(ctrl)
	r := NewExtensionAssignmentResource().(*ExtensionAssignmentResource)
	r.pollInterval = time.Millisecond
	r.pollTimeout = 200 * time.Millisecond
	r.client = &client.AggregatedClient{LicensingClient: lic, Ctx: context.Background()}

	var schemaResp resource.SchemaResponse
	r.Schema(context.Background(), resource.SchemaRequest{}, &schemaResp)
	require.False(t, schemaResp.Diagnostics.HasError())
	require.False(t, schemaResp.Schema.ValidateImplementation(context.Background()).HasError())
	return r, lic, schemaResp.Schema
}

func extensionAssignmentTestModel() extensionAssignmentModel {
	return extensionAssignmentModel{
		ID:               types.StringUnknown(),
		ExtensionID:      types.StringValue(extensionAssignmentTestExtension),
		UserID:           types.StringValue(extensionAssignmentTestUser),
		LicensingSource:  types.StringValue("account"),
		IsAutoAssignment: types.BoolValue(false),
	}
}

func extensionAssignmentTestState(t *testing.T, s extensionAssignmentTestSchema, m *extensionAssignmentModel) tfsdk.State {
	t.Helper()
	ctx := context.Background()
	st := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	if m != nil {
		require.False(t, st.Set(ctx, m).HasError())
	}
	return st
}

func extensionAssignmentTestPlan(t *testing.T, s extensionAssignmentTestSchema, m extensionAssignmentModel) tfsdk.Plan {
	t.Helper()
	st := extensionAssignmentTestState(t, s, &m)
	return tfsdk.Plan{Schema: s, Raw: st.Raw}
}

func extensionAssignmentTestStatus(userID, status string) *map[string]licensing.ExtensionAssignmentDetails {
	return &map[string]licensing.ExtensionAssignmentDetails{userID: {AssignmentStatus: &status}}
}

func extensionAssignmentTestWrapped(code int) error {
	return azuredevops.WrappedError{StatusCode: &code}
}

func extensionAssignmentTestResult(result, message string) *[]licensing.ExtensionOperationResult {
	return &[]licensing.ExtensionOperationResult{{Result: &result, Message: &message}}
}

func TestExtensionAssignmentResource_MetadataSchemaAndConfigure(t *testing.T) {
	r, _, s := extensionAssignmentTestResource(t)
	var meta resource.MetadataResponse
	r.Metadata(context.Background(), resource.MetadataRequest{ProviderTypeName: "betterado"}, &meta)
	assert.Equal(t, "betterado_licensing_extension_assignment", meta.TypeName)
	for _, name := range []string{"extension_id", "user_id", "licensing_source", "is_auto_assignment"} {
		assert.Contains(t, s.Attributes, name)
	}

	var nilResp resource.ConfigureResponse
	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: nil}, &nilResp)
	assert.False(t, nilResp.Diagnostics.HasError())
	var wrongResp resource.ConfigureResponse
	r.Configure(context.Background(), resource.ConfigureRequest{ProviderData: 42}, &wrongResp)
	assert.True(t, wrongResp.Diagnostics.HasError())
}

func TestExtensionAssignmentResource_Validators(t *testing.T) {
	_, _, s := extensionAssignmentTestResource(t)
	check := func(attr string, value string) bool {
		a := s.Attributes[attr]
		type stringValidators interface {
			StringValidators() []validator.String
		}
		vs := a.(stringValidators).StringValidators()
		bad := false
		for _, v := range vs {
			var resp validator.StringResponse
			v.ValidateString(context.Background(), validator.StringRequest{ConfigValue: types.StringValue(value)}, &resp)
			bad = bad || resp.Diagnostics.HasError()
		}
		return !bad
	}
	assert.True(t, check("user_id", extensionAssignmentTestUser))
	assert.False(t, check("user_id", "not-a-uuid"))
	assert.False(t, check("user_id", ""))
	assert.True(t, check("extension_id", "ms.vss-code-search"))
	assert.False(t, check("extension_id", "nopublisher"))
	assert.False(t, check("extension_id", "a/b.c"))
	assert.True(t, check("licensing_source", "account"))
	assert.True(t, check("licensing_source", "msdn"))
	assert.False(t, check("licensing_source", "none"))
	assert.False(t, check("licensing_source", "bogus"))
}

func TestExtensionAssignmentResource_Create_AssignsAndWaitsOutAStaleRead(t *testing.T) {
	r, lic, s := extensionAssignmentTestResource(t)
	ext, user := extensionAssignmentTestExtension, uuid.MustParse(extensionAssignmentTestUser)
	source, auto := licensing.LicensingSourceValues.Account, false

	lic.EXPECT().AssignExtensionToUsers(gomock.Any(), licensing.AssignExtensionToUsersArgs{Body: &licensing.ExtensionAssignment{
		ExtensionGalleryId: &ext, UserIds: &[]uuid.UUID{user}, LicensingSource: &source, IsAutoAssignment: &auto,
	}}).Return(extensionAssignmentTestResult("success", ""), nil)
	gomock.InOrder(
		lic.EXPECT().GetExtensionStatusForUsers(gomock.Any(), gomock.Any()).Return(extensionAssignmentTestStatus(extensionAssignmentTestUser, "notAssigned"), nil).Times(2),
		lic.EXPECT().GetExtensionStatusForUsers(gomock.Any(), gomock.Any()).Return(extensionAssignmentTestStatus(extensionAssignmentTestUser, "assigned"), nil),
	)

	resp := resource.CreateResponse{State: extensionAssignmentTestState(t, s, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: extensionAssignmentTestPlan(t, s, extensionAssignmentTestModel())}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	var got extensionAssignmentModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, extensionAssignmentTestExtension+"/"+extensionAssignmentTestUser, got.ID.ValueString())
	assert.Equal(t, "account", got.LicensingSource.ValueString())
}

func TestExtensionAssignmentResource_Create_ServiceRefusalIsAnError(t *testing.T) {
	r, lic, s := extensionAssignmentTestResource(t)
	lic.EXPECT().AssignExtensionToUsers(gomock.Any(), gomock.Any()).Return(extensionAssignmentTestResult("error", "no seats left"), nil)

	resp := resource.CreateResponse{State: extensionAssignmentTestState(t, s, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: extensionAssignmentTestPlan(t, s, extensionAssignmentTestModel())}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "no seats left")
	assert.True(t, resp.State.Raw.IsNull(), "a refused assignment leaves no state")
}

func TestExtensionAssignmentResource_Create_ApiErrorIsAnError(t *testing.T) {
	r, lic, s := extensionAssignmentTestResource(t)
	lic.EXPECT().AssignExtensionToUsers(gomock.Any(), gomock.Any()).Return(nil, extensionAssignmentTestWrapped(http.StatusInternalServerError))

	resp := resource.CreateResponse{State: extensionAssignmentTestState(t, s, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: extensionAssignmentTestPlan(t, s, extensionAssignmentTestModel())}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.True(t, resp.State.Raw.IsNull())
}

func TestExtensionAssignmentResource_Create_NeverShowingUpTimesOutAndTaints(t *testing.T) {
	r, lic, s := extensionAssignmentTestResource(t)
	lic.EXPECT().AssignExtensionToUsers(gomock.Any(), gomock.Any()).Return(extensionAssignmentTestResult("success", ""), nil)
	lic.EXPECT().GetExtensionStatusForUsers(gomock.Any(), gomock.Any()).Return(&map[string]licensing.ExtensionAssignmentDetails{}, nil).AnyTimes()

	resp := resource.CreateResponse{State: extensionAssignmentTestState(t, s, nil)}
	r.Create(context.Background(), resource.CreateRequest{Plan: extensionAssignmentTestPlan(t, s, extensionAssignmentTestModel())}, &resp)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "still not assigned")
	assert.False(t, resp.State.Raw.IsNull(), "the state is kept so the half-made assignment is tainted")
}

func TestExtensionAssignmentResource_Read(t *testing.T) {
	cases := []struct {
		name       string
		status     *map[string]licensing.ExtensionAssignmentDetails
		err        error
		wantGone   bool
		wantErrMsg bool
	}{
		{name: "assigned", status: extensionAssignmentTestStatus("11111111-1111-1111-1111-111111111111", "assigned")},
		{name: "assigned, id in other case", status: extensionAssignmentTestStatus("11111111-1111-1111-1111-111111111111", "Assigned")},
		{name: "not assigned", status: extensionAssignmentTestStatus(extensionAssignmentTestUser, "notAssigned"), wantGone: true},
		{name: "user absent", status: &map[string]licensing.ExtensionAssignmentDetails{}, wantGone: true},
		{name: "extension unknown", err: extensionAssignmentTestWrapped(http.StatusNotFound), wantGone: true},
		{name: "server error", err: extensionAssignmentTestWrapped(http.StatusInternalServerError), wantErrMsg: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, lic, s := extensionAssignmentTestResource(t)
			lic.EXPECT().GetExtensionStatusForUsers(gomock.Any(), gomock.Any()).Return(tc.status, tc.err)
			model := extensionAssignmentTestModel()
			model.ID = types.StringValue(extensionAssignmentTestExtension + "/" + extensionAssignmentTestUser)
			resp := resource.ReadResponse{State: extensionAssignmentTestState(t, s, &model)}
			r.Read(context.Background(), resource.ReadRequest{State: extensionAssignmentTestState(t, s, &model)}, &resp)
			assert.Equal(t, tc.wantErrMsg, resp.Diagnostics.HasError())
			if !tc.wantErrMsg {
				assert.Equal(t, tc.wantGone, resp.State.Raw.IsNull())
			}
		})
	}
}

func TestExtensionAssignmentResource_Delete(t *testing.T) {
	model := extensionAssignmentTestModel()
	model.ID = types.StringValue(extensionAssignmentTestExtension + "/" + extensionAssignmentTestUser)
	ext, user := extensionAssignmentTestExtension, uuid.MustParse(extensionAssignmentTestUser)

	t.Run("revokes and waits out a stale read", func(t *testing.T) {
		r, lic, s := extensionAssignmentTestResource(t)
		lic.EXPECT().RevokeExtensionFromUsers(gomock.Any(), licensing.RevokeExtensionFromUsersArgs{ExtensionId: &ext, UserIds: &[]uuid.UUID{user}}).
			Return(&[]licensing.ExtensionOperationResult{}, nil)
		gomock.InOrder(
			lic.EXPECT().GetExtensionStatusForUsers(gomock.Any(), gomock.Any()).Return(extensionAssignmentTestStatus(extensionAssignmentTestUser, "assigned"), nil),
			lic.EXPECT().GetExtensionStatusForUsers(gomock.Any(), gomock.Any()).Return(extensionAssignmentTestStatus(extensionAssignmentTestUser, "notAssigned"), nil),
		)
		var resp resource.DeleteResponse
		r.Delete(context.Background(), resource.DeleteRequest{State: extensionAssignmentTestState(t, s, &model)}, &resp)
		assert.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	})

	t.Run("already gone is not an error", func(t *testing.T) {
		r, lic, s := extensionAssignmentTestResource(t)
		lic.EXPECT().RevokeExtensionFromUsers(gomock.Any(), gomock.Any()).Return(nil, extensionAssignmentTestWrapped(http.StatusNotFound))
		var resp resource.DeleteResponse
		r.Delete(context.Background(), resource.DeleteRequest{State: extensionAssignmentTestState(t, s, &model)}, &resp)
		assert.False(t, resp.Diagnostics.HasError())
	})

	t.Run("service error is returned", func(t *testing.T) {
		r, lic, s := extensionAssignmentTestResource(t)
		lic.EXPECT().RevokeExtensionFromUsers(gomock.Any(), gomock.Any()).Return(nil, extensionAssignmentTestWrapped(http.StatusInternalServerError))
		var resp resource.DeleteResponse
		r.Delete(context.Background(), resource.DeleteRequest{State: extensionAssignmentTestState(t, s, &model)}, &resp)
		assert.True(t, resp.Diagnostics.HasError())
	})

	t.Run("refused operation is returned", func(t *testing.T) {
		r, lic, s := extensionAssignmentTestResource(t)
		lic.EXPECT().RevokeExtensionFromUsers(gomock.Any(), gomock.Any()).Return(extensionAssignmentTestResult("error", "cannot revoke"), nil)
		var resp resource.DeleteResponse
		r.Delete(context.Background(), resource.DeleteRequest{State: extensionAssignmentTestState(t, s, &model)}, &resp)
		require.True(t, resp.Diagnostics.HasError())
		assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "cannot revoke")
	})

	t.Run("still assigned after the timeout is returned", func(t *testing.T) {
		r, lic, s := extensionAssignmentTestResource(t)
		lic.EXPECT().RevokeExtensionFromUsers(gomock.Any(), gomock.Any()).Return(&[]licensing.ExtensionOperationResult{}, nil)
		lic.EXPECT().GetExtensionStatusForUsers(gomock.Any(), gomock.Any()).Return(extensionAssignmentTestStatus(extensionAssignmentTestUser, "assigned"), nil).AnyTimes()
		var resp resource.DeleteResponse
		r.Delete(context.Background(), resource.DeleteRequest{State: extensionAssignmentTestState(t, s, &model)}, &resp)
		assert.True(t, resp.Diagnostics.HasError())
	})
}

func TestExtensionAssignmentResource_ImportState(t *testing.T) {
	r, _, s := extensionAssignmentTestResource(t)

	resp := resource.ImportStateResponse{State: extensionAssignmentTestState(t, s, nil)}
	r.ImportState(context.Background(), resource.ImportStateRequest{ID: extensionAssignmentTestExtension + "/" + extensionAssignmentTestUser}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	var got extensionAssignmentModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, extensionAssignmentTestExtension, got.ExtensionID.ValueString())
	assert.Equal(t, extensionAssignmentTestUser, got.UserID.ValueString())
	assert.Equal(t, "account", got.LicensingSource.ValueString())
	assert.False(t, got.IsAutoAssignment.ValueBool())

	for _, bad := range []string{"", "onlyone", "/" + extensionAssignmentTestUser, extensionAssignmentTestExtension + "/", extensionAssignmentTestExtension + "/not-a-uuid"} {
		badResp := resource.ImportStateResponse{State: extensionAssignmentTestState(t, s, nil)}
		r.ImportState(context.Background(), resource.ImportStateRequest{ID: bad}, &badResp)
		assert.True(t, badResp.Diagnostics.HasError(), "id %q must be rejected", bad)
	}
}

// extensionAssignmentTestSchema names the framework resource schema type.
type extensionAssignmentTestSchema = rschema.Schema
