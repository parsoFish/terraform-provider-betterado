//go:build all || permissions

package permissions

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtrackingprocess"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// The behaviour every ACL permissions type shares is tested once here, over a table of the types,
// instead of once per type: a type's own file keeps only what is specific to it (token building,
// ID parsing, how the object the token hangs on is looked up and when it is gone).

const (
	aclFamilyProject    = "11111111-2222-3333-4444-555555555555"
	aclFamilyGroup      = "vssgp.Uy0xLTktMTIzNDU2"
	aclFamilyDescriptor = "Microsoft.TeamFoundation.Identity;S-1-9-1551374245-1"
	aclFamilyRootNode   = "aaaaaaaa-0000-0000-0000-000000000001"
	aclFamilyParent     = "1a2b3c4d-0000-4000-8000-000000000002"
	aclFamilyProcess    = "1a2b3c4d-0000-4000-8000-000000000001"
	aclFamilyEndpoint   = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	aclFamilyBitRead    = 1
	aclFamilyBitWrite   = 2
	aclFamilyBitDelete  = 4
)

// aclFamilyCase is one permissions type: its spec, the scope its token is built from, how the
// clients behind its token lookup are faked and the import ID of its token.
type aclFamilyCase struct {
	name string
	spec aclPermissionsSpec
	// dataSource is the type's constructor of its data source.
	dataSource func() datasource.DataSource
	scope      map[string]string
	// wire adds the fakes of the lookups the token is derived from to the client.
	wire func(t *testing.T, c *client.AggregatedClient)
	// importToken is the token part of an import ID, idToken the one of the ID after the import
	// when the import rewrites it.
	importToken, idToken string
	// importScope are the scope values the import sets, by attribute name.
	importScope map[string]string
}

func (c aclFamilyCase) importID() string { return c.importToken + "/" + aclFamilyGroup }

func (c aclFamilyCase) wantID() string {
	if c.idToken != "" {
		return c.idToken + "/" + aclFamilyGroup
	}
	return c.importID()
}

func aclFamilyUUID(s string) uuid.UUID { return uuid.MustParse(s) }

func aclFamilyCases(t *testing.T) []aclFamilyCase {
	t.Helper()
	wireClassification := func(t *testing.T, c *client.AggregatedClient) {
		wit := azdosdkmocks.NewMockWorkitemtrackingClient(gomock.NewController(t))
		root := aclFamilyUUID(aclFamilyRootNode)
		wit.EXPECT().GetClassificationNode(gomock.Any(), gomock.Any()).
			Return(&workitemtracking.WorkItemClassificationNode{Identifier: &root, HasChildren: converter.Bool(true)}, nil).AnyTimes()
		c.WorkItemTrackingClient = wit
	}
	project := map[string]string{"project_id": aclFamilyProject}
	gitToken, err := buildGitToken(aclFamilyProject, aclFamilyEndpoint, "feature/x")
	require.NoError(t, err)
	parent := aclFamilyUUID(aclFamilyParent)
	return []aclFamilyCase{
		{
			name: "area", spec: areaPermissionsSpec(), dataSource: NewAreaPermissionsDataSource, scope: map[string]string{"project_id": aclFamilyProject, "path": ""},
			wire: wireClassification, importToken: aclFamilyProject, idToken: "vstfs:///Classification/Node/" + aclFamilyRootNode,
			importScope: project,
		},
		{
			name: "iteration", spec: iterationPermissionsSpec(), dataSource: NewIterationPermissionsDataSource, scope: map[string]string{"project_id": aclFamilyProject, "path": ""},
			wire: wireClassification, importToken: aclFamilyProject, idToken: "vstfs:///Classification/Node/" + aclFamilyRootNode,
			importScope: project,
		},
		{
			name: "build_definition", spec: buildDefinitionPermissionsSpec(), dataSource: NewBuildDefinitionPermissionsDataSource,
			scope: map[string]string{"project_id": aclFamilyProject, "build_definition_id": "42"},
			wire: func(t *testing.T, c *client.AggregatedClient) {
				bld := azdosdkmocks.NewMockBuildClient(gomock.NewController(t))
				bld.EXPECT().GetDefinition(gomock.Any(), gomock.Any()).
					Return(&build.BuildDefinition{Path: converter.String(`\dir1\dir2`)}, nil).AnyTimes()
				c.BuildClient = bld
			},
			importToken: aclFamilyProject + "/dir1/dir2/42",
			importScope: map[string]string{"project_id": aclFamilyProject, "build_definition_id": "42"},
		},
		{
			name: "build_folder", spec: buildFolderPermissionsSpec(), dataSource: NewBuildFolderPermissionsDataSource,
			scope: map[string]string{"project_id": aclFamilyProject, "path": `\a\b`},
			wire: func(t *testing.T, c *client.AggregatedClient) {
				bld := azdosdkmocks.NewMockBuildClient(gomock.NewController(t))
				bld.EXPECT().GetFolders(gomock.Any(), gomock.Any()).
					Return(&[]build.Folder{{Path: converter.String(`\a\b`)}}, nil).AnyTimes()
				c.BuildClient = bld
			},
			importToken: aclFamilyProject + "/a/b",
			importScope: map[string]string{"project_id": aclFamilyProject},
		},
		{
			name: "git", spec: gitPermissionsSpec(), dataSource: NewGitPermissionsDataSource,
			scope:       map[string]string{"project_id": aclFamilyProject, "repository_id": aclFamilyEndpoint, "branch_name": "feature/x"},
			importToken: gitToken,
			importScope: map[string]string{"project_id": aclFamilyProject, "repository_id": aclFamilyEndpoint},
		},
		{
			name: "library", spec: libraryPermissionsSpec(), dataSource: NewLibraryPermissionsDataSource, scope: project,
			importToken: "Library/" + aclFamilyProject, importScope: project,
		},
		{
			name: "serviceendpoint", spec: serviceendpointPermissionsSpec(), dataSource: NewServiceEndpointPermissionsDataSource,
			scope:       map[string]string{"project_id": aclFamilyProject, "serviceendpoint_id": aclFamilyEndpoint},
			importToken: buildServiceEndpointPermissionsToken(aclFamilyProject, aclFamilyEndpoint),
			importScope: map[string]string{"project_id": aclFamilyProject, "serviceendpoint_id": aclFamilyEndpoint},
		},
		{
			name: "servicehook", spec: servicehookPermissionsSpec(), dataSource: NewServiceHookPermissionsDataSource, scope: project,
			importToken: servicehookPermissionsToken(aclFamilyProject), importScope: project,
		},
		{
			name: "variable_group", spec: variableGroupPermissionsSpec(), dataSource: NewVariableGroupPermissionsDataSource,
			scope:       map[string]string{"project_id": aclFamilyProject, "variable_group_id": "42"},
			importToken: "Library/" + aclFamilyProject + "/VariableGroup/42",
			importScope: map[string]string{"project_id": aclFamilyProject, "variable_group_id": "42"},
		},
		{
			name: "workitemtrackingprocess_process", spec: witProcessPermissionsSpec(), dataSource: NewWorkItemTrackingProcessPermissionsDataSource,
			scope: map[string]string{"process_id": aclFamilyProcess},
			wire: func(t *testing.T, c *client.AggregatedClient) {
				proc := azdosdkmocks.NewMockWorkitemtrackingprocessClient(gomock.NewController(t))
				proc.EXPECT().GetProcessByItsId(gomock.Any(), gomock.Any()).
					Return(&workitemtrackingprocess.ProcessInfo{ParentProcessTypeId: &parent}, nil).AnyTimes()
				c.WorkItemTrackingProcessClient = proc
			},
			importToken: "$PROCESS:" + aclFamilyParent + ":" + aclFamilyProcess + ":",
			importScope: map[string]string{"process_id": aclFamilyProcess},
		},
	}
}

// aclFamilyFakes is a client whose namespace has the actions Read, Write and Delete and knows the
// test group; the answers of the ACL query are scripted per test.
type aclFamilyFakes struct {
	security *azdosdkmocks.MockSecurityClient
	client   *client.AggregatedClient
}

func newAclFamilyFakes(t *testing.T, c aclFamilyCase) *aclFamilyFakes {
	t.Helper()
	ctrl := gomock.NewController(t)
	sec := azdosdkmocks.NewMockSecurityClient(ctrl)
	ident := azdosdkmocks.NewMockIdentityClient(ctrl)
	sec.EXPECT().QuerySecurityNamespaces(gomock.Any(), gomock.Any()).
		Return(&[]security.SecurityNamespaceDescription{{Actions: &[]security.ActionDefinition{
			{Name: converter.String("Read"), Bit: converter.Int(aclFamilyBitRead)},
			{Name: converter.String("Write"), Bit: converter.Int(aclFamilyBitWrite)},
			{Name: converter.String("Delete"), Bit: converter.Int(aclFamilyBitDelete)},
		}}}, nil).AnyTimes()
	ident.EXPECT().ReadIdentities(gomock.Any(), gomock.Any()).
		Return(&[]identity.Identity{{
			Descriptor:        converter.String(aclFamilyDescriptor),
			SubjectDescriptor: converter.String(aclFamilyGroup),
		}}, nil).AnyTimes()
	agg := &client.AggregatedClient{SecurityClient: sec, IdentityClient: ident}
	if c.wire != nil {
		c.wire(t, agg)
	}
	return &aclFamilyFakes{security: sec, client: agg}
}

func (f *aclFamilyFakes) namespace(t *testing.T, c aclFamilyCase) *securityhelper.SecurityNamespace {
	t.Helper()
	sn, err := c.spec.Namespace(context.Background(), f.client, c.scope)
	require.NoError(t, err)
	return sn
}

// aclFamilyACL builds the ACL the service returns for the test principal.
func aclFamilyACL(allow, deny int, ext *security.AceExtendedInformation, inherit bool) *[]security.AccessControlList {
	return &[]security.AccessControlList{{
		InheritPermissions: &inherit,
		AcesDictionary: &map[string]security.AccessControlEntry{
			aclFamilyDescriptor: {
				Descriptor:   converter.String(aclFamilyDescriptor),
				Allow:        &allow,
				Deny:         &deny,
				ExtendedInfo: ext,
			},
		},
	}}
}

// aclFamilyCaptureWrite records the ACE the next SetAccessControlEntries call posts.
func aclFamilyCaptureWrite(f *aclFamilyFakes, posted *security.AccessControlEntry, merge *bool) {
	f.security.EXPECT().SetAccessControlEntries(gomock.Any(), gomock.Any()).
		DoAndReturn(func(_ context.Context, args security.SetAccessControlEntriesArgs) (*[]security.AccessControlEntry, error) {
			container := args.Container.(struct {
				Token                *string                        `json:"token,omitempty"`
				Merge                *bool                          `json:"merge,omitempty"`
				AccessControlEntries *[]security.AccessControlEntry `json:"accessControlEntries,omitempty"`
			})
			*posted = (*container.AccessControlEntries)[0]
			*merge = *container.Merge
			return &[]security.AccessControlEntry{}, nil
		})
}
