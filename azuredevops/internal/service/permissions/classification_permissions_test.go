//go:build all || permissions

package permissions

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// The area and the iteration permissions are one classification type with two trees; what is
// specific to it is how the node the token hangs on is looked up and when it is gone.

type classificationCase struct {
	aclFamilyCase
	noun string
}

func classificationCases(t *testing.T) []classificationCase {
	t.Helper()
	var cases []classificationCase
	for _, c := range aclFamilyCases(t) {
		if c.name == "area" || c.name == "iteration" {
			cases = append(cases, classificationCase{aclFamilyCase: c, noun: c.name})
		}
	}
	require.Len(t, cases, 2)
	return cases
}

func classificationTeamScope() map[string]string {
	return map[string]string{"project_id": aclFamilyProject, "path": "Team"}
}

func classificationNodeWithChildren() *workitemtracking.WorkItemClassificationNode {
	root := aclFamilyUUID(aclFamilyRootNode)
	return &workitemtracking.WorkItemClassificationNode{Identifier: &root, HasChildren: converter.Bool(true)}
}

func classificationStatusError(status int, message string) error {
	return azuredevops.WrappedError{StatusCode: &status, Message: converter.String(message)}
}

// classificationFakes is the family fakes with the node lookup replaced by the test's.
func classificationFakes(t *testing.T, c classificationCase, wit *azdosdkmocks.MockWorkitemtrackingClient) *aclFamilyFakes {
	t.Helper()
	f := newAclFamilyFakes(t, c.aclFamilyCase)
	f.client.WorkItemTrackingClient = wit
	return f
}

// A parent node deleted outside Terraform: the token lookup answers 404, which must remove the
// resource from state (Read) or finish quietly (Delete).
func TestClassificationPermissions_readRemovesTheResourceWhenTheNodeIsGone(t *testing.T) {
	for _, c := range classificationCases(t) {
		t.Run(c.name, func(t *testing.T) {
			wit := azdosdkmocks.NewMockWorkitemtrackingClient(gomock.NewController(t))
			gomock.InOrder(
				wit.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).Return(classificationNodeWithChildren(), nil),
				wit.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).Return(nil, classificationStatusError(404, "node deleted")),
			)
			f := classificationFakes(t, c, wit)
			state := aclPermissionsTestState(t, c.spec, classificationTeamScope(), map[string]string{"Read": "allow"})

			resp := resource.ReadResponse{State: state}
			(&aclPermissionsResource{spec: c.spec, client: f.client}).Read(context.Background(), resource.ReadRequest{State: state}, &resp)

			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
			assert.True(t, resp.State.Raw.IsNull(), "the resource must be removed from state")
		})
	}
}

// The last child of the project's root node is deleted: the root then has no children and the
// token lookup fails without an HTTP status.
func TestClassificationPermissions_readAndDeleteTreatAChildlessRootAsAGoneNode(t *testing.T) {
	for _, c := range classificationCases(t) {
		t.Run(c.name, func(t *testing.T) {
			wit := azdosdkmocks.NewMockWorkitemtrackingClient(gomock.NewController(t))
			root := aclFamilyUUID(aclFamilyRootNode)
			wit.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).
				Return(&workitemtracking.WorkItemClassificationNode{Identifier: &root}, nil).AnyTimes()
			f := classificationFakes(t, c, wit)
			r := &aclPermissionsResource{spec: c.spec, client: f.client}
			state := aclPermissionsTestState(t, c.spec, classificationTeamScope(), map[string]string{"Read": "allow"})

			readResp := resource.ReadResponse{State: state}
			r.Read(context.Background(), resource.ReadRequest{State: state}, &readResp)
			require.False(t, readResp.Diagnostics.HasError(), "%v", readResp.Diagnostics)
			assert.True(t, readResp.State.Raw.IsNull())

			deleteResp := resource.DeleteResponse{State: state}
			r.Delete(context.Background(), resource.DeleteRequest{State: state}, &deleteResp)
			require.False(t, deleteResp.Diagnostics.HasError(), "%v", deleteResp.Diagnostics)
		})
	}
}

func TestClassificationPermissions_readReturnsOtherLookupErrors(t *testing.T) {
	for _, c := range classificationCases(t) {
		t.Run(c.name, func(t *testing.T) {
			wit := azdosdkmocks.NewMockWorkitemtrackingClient(gomock.NewController(t))
			wit.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).
				Return(nil, classificationStatusError(500, "boom")).AnyTimes()
			f := classificationFakes(t, c, wit)
			state := aclPermissionsTestState(t, c.spec, classificationTeamScope(), map[string]string{"Read": "allow"})

			resp := resource.ReadResponse{State: state}
			(&aclPermissionsResource{spec: c.spec, client: f.client}).Read(context.Background(), resource.ReadRequest{State: state}, &resp)

			assert.True(t, resp.Diagnostics.HasError(), "only a 404 means gone")
			assert.False(t, resp.State.Raw.IsNull())
		})
	}
}

func TestClassificationPermissions_deleteSucceedsWhenTheNodeIsGone(t *testing.T) {
	for _, c := range classificationCases(t) {
		t.Run(c.name, func(t *testing.T) {
			wit := azdosdkmocks.NewMockWorkitemtrackingClient(gomock.NewController(t))
			gomock.InOrder(
				wit.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).Return(classificationNodeWithChildren(), nil),
				wit.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).Return(nil, classificationStatusError(404, "node deleted")),
			)
			f := classificationFakes(t, c, wit) // no SetAccessControlEntries expected: a write would fail the test
			state := aclPermissionsTestState(t, c.spec, classificationTeamScope(), map[string]string{"Read": "allow"})

			resp := resource.DeleteResponse{State: state}
			(&aclPermissionsResource{spec: c.spec, client: f.client}).Delete(context.Background(), resource.DeleteRequest{State: state}, &resp)

			require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
		})
	}
}

func TestClassificationPermissions_importIDsSplitFromBothEnds(t *testing.T) {
	for _, c := range classificationCases(t) {
		t.Run(c.name, func(t *testing.T) {
			for _, tc := range []struct {
				id, project, path, principal string
			}{
				{aclFamilyProject + "/grp", aclFamilyProject, "", "grp"},
				{aclFamilyProject + "/Team/Sub/grp", aclFamilyProject, "Team/Sub", "grp"},
			} {
				project, path, principal, err := parseClassificationPermissionsImportID(c.noun, tc.id)
				require.NoError(t, err, tc.id)
				assert.Equal(t, tc.project, project)
				assert.Equal(t, tc.path, path)
				assert.Equal(t, tc.principal, principal)
			}
		})
	}
}

func classificationImport(t *testing.T, c classificationCase, f *aclFamilyFakes, id string) resource.ImportStateResponse {
	t.Helper()
	sch := c.spec.resourceSchema(context.Background())
	resp := resource.ImportStateResponse{State: tfsdk.State{
		Schema: sch, Raw: tftypes.NewValue(sch.Type().TerraformType(context.Background()), nil),
	}}
	(&aclPermissionsResource{spec: c.spec, client: f.client}).ImportState(context.Background(), resource.ImportStateRequest{ID: id}, &resp)
	return resp
}

func TestClassificationPermissions_importRejectsAMalformedID(t *testing.T) {
	for _, c := range classificationCases(t) {
		t.Run(c.name, func(t *testing.T) {
			f := newAclFamilyFakes(t, c.aclFamilyCase)
			for _, id := range []string{"", "nogroup", "not-a-uuid/" + aclFamilyGroup, aclFamilyProject + "/ "} {
				assert.True(t, classificationImport(t, c, f, id).Diagnostics.HasError(), "id %q", id)
			}
		})
	}
}

func TestClassificationPermissions_importOfANodeWithoutAnACLFails(t *testing.T) {
	for _, c := range classificationCases(t) {
		t.Run(c.name, func(t *testing.T) {
			f := newAclFamilyFakes(t, c.aclFamilyCase)
			f.security.EXPECT().QueryAccessControlLists(gomock.Any(), gomock.Any()).Return(&[]security.AccessControlList{}, nil).AnyTimes()

			assert.True(t, classificationImport(t, c, f, c.importID()).Diagnostics.HasError())
		})
	}
}
