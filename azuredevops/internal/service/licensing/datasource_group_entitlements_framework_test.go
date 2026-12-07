//go:build all || licensing

package licensing

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensingrule"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/memberentitlementmanagement"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestGroupEntitlementsDataSource_MetadataAndConfigure(t *testing.T) {
	ds := NewGroupEntitlementsDataSource()
	assert.Equal(t, "betterado_group_entitlements", licensingTestMetadata(ds))
	licensingTestConfigure(t, ds)
}

func groupEntitlementsTestClients(t *testing.T) (*azdosdkmocks.MockMemberentitlementmanagementClient, *client.AggregatedClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	members := azdosdkmocks.NewMockMemberentitlementmanagementClient(ctrl)
	return members, &client.AggregatedClient{MemberEntitleManagementClient: members, Ctx: context.Background()}
}

func TestGroupEntitlementsDataSource_Read_MapsEveryField(t *testing.T) {
	members, clients := groupEntitlementsTestClients(t)
	id := uuid.MustParse("2e03ed0e-f3e9-4a15-a036-2e9b949e106e")
	projectID := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	teamID := uuid.MustParse("22222222-2222-4222-8222-222222222222")
	executed := azuredevops.Time{Time: time.Date(2026, 12, 4, 4, 9, 27, 0, time.UTC)}
	express := licensing.AccountLicenseTypeValues.Express
	account := licensing.LicensingSourceValues.Account
	none := licensing.MsdnLicenseTypeValues.None
	github := licensing.GitHubLicenseTypeValues.None
	unknown := licensing.AssignmentSourceValues.Unknown
	applied := licensingrule.GroupLicensingRuleStatusValues.Applied
	contributor := memberentitlementmanagement.GroupTypeValues.ProjectContributor
	inherited := memberentitlementmanagement.ProjectPermissionInheritedValues.NotInherited

	members.EXPECT().
		GetGroupEntitlements(clients.Ctx, memberentitlementmanagement.GetGroupEntitlementsArgs{}).
		Return(&[]memberentitlementmanagement.GroupEntitlement{
			{
				Id: &id,
				Group: &graph.GraphGroup{
					DisplayName:   converter.String("Fabrikam Builders"),
					OriginId:      converter.String("origin-1"),
					Origin:        converter.String("vsts"),
					Description:   converter.String("builders"),
					PrincipalName: converter.String("[Contoso]\\Fabrikam Builders"),
					Descriptor:    converter.String("vssgp.abc"),
					SubjectKind:   converter.String("group"),
					Domain:        converter.String("vstfs:///Framework/IdentityDomain/x"),
					MailAddress:   converter.String("builders@example.invalid"),
					IsDeleted:     converter.Bool(true),
				},
				LicenseRule: &licensing.AccessLevel{
					AccountLicenseType: &express,
					LicensingSource:    &account,
					MsdnLicenseType:    &none,
					GitHubLicenseType:  &github,
					AssignmentSource:   &unknown,
					LicenseDisplayName: converter.String("Basic"),
					StatusMessage:      converter.String("all good"),
				},
				Status:       &applied,
				LastExecuted: &executed,
				ProjectEntitlements: &[]memberentitlementmanagement.ProjectEntitlement{{
					ProjectRef:                 &memberentitlementmanagement.ProjectRef{Id: &projectID, Name: converter.String("Contoso Web")},
					Group:                      &memberentitlementmanagement.Group{GroupType: &contributor, DisplayName: converter.String("Contributors")},
					TeamRefs:                   &[]memberentitlementmanagement.TeamRef{{Id: &teamID, Name: converter.String("Contoso Web Team")}},
					ProjectPermissionInherited: &inherited,
					AssignmentSource:           &unknown,
				}},
			},
			{},
		}, nil).
		Times(1)

	var out groupEntitlementsDataModel
	resp := licensingTestRead(t, NewGroupEntitlementsDataSource(), clients, &groupEntitlementsDataModel{}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	assert.Equal(t, "group_entitlements", out.ID.ValueString())
	require.Len(t, out.Entitlements, 2)
	g := out.Entitlements[0]
	assert.Equal(t, id.String(), g.ID.ValueString())
	assert.Equal(t, "Fabrikam Builders", g.DisplayName.ValueString())
	assert.Equal(t, "origin-1", g.OriginID.ValueString())
	assert.Equal(t, "vsts", g.Origin.ValueString())
	assert.Equal(t, "builders", g.Description.ValueString())
	assert.Equal(t, "[Contoso]\\Fabrikam Builders", g.PrincipalName.ValueString())
	assert.Equal(t, "vssgp.abc", g.Descriptor.ValueString())
	assert.Equal(t, "group", g.SubjectKind.ValueString())
	assert.Equal(t, "vstfs:///Framework/IdentityDomain/x", g.Domain.ValueString())
	assert.Equal(t, "builders@example.invalid", g.MailAddress.ValueString())
	assert.True(t, g.IsDeleted.ValueBool())
	assert.Equal(t, "express", g.AccountLicenseType.ValueString())
	assert.Equal(t, "account", g.LicensingSource.ValueString())
	assert.Equal(t, "none", g.MsdnLicenseType.ValueString())
	assert.Equal(t, "none", g.GitHubLicenseType.ValueString())
	assert.Equal(t, "unknown", g.AssignmentSource.ValueString())
	assert.Equal(t, "Basic", g.LicenseDisplayName.ValueString())
	assert.True(t, g.LicenseStatus.IsNull())
	assert.Equal(t, "all good", g.LicenseStatusMessage.ValueString())
	assert.Equal(t, "applied", g.Status.ValueString())
	assert.Equal(t, "2026-12-04T04:09:27Z", g.LastExecuted.ValueString())
	require.Len(t, g.ProjectEntitlements, 1)
	p := g.ProjectEntitlements[0]
	assert.Equal(t, projectID.String(), p.ProjectID.ValueString())
	assert.Equal(t, "Contoso Web", p.ProjectName.ValueString())
	assert.Equal(t, "projectContributor", p.GroupType.ValueString())
	assert.Equal(t, "Contributors", p.GroupDisplayName.ValueString())
	require.Len(t, p.TeamIDs, 1)
	assert.Equal(t, teamID.String(), p.TeamIDs[0].ValueString())
	require.Len(t, p.TeamNames, 1)
	assert.Equal(t, "Contoso Web Team", p.TeamNames[0].ValueString())
	assert.Equal(t, "notInherited", p.ProjectPermissionInherited.ValueString())
	assert.Equal(t, "unknown", p.AssignmentSource.ValueString())

	bare := out.Entitlements[1]
	assert.True(t, bare.ID.IsNull())
	assert.True(t, bare.Descriptor.IsNull())
	assert.True(t, bare.IsDeleted.IsNull())
	assert.True(t, bare.AccountLicenseType.IsNull())
	assert.Empty(t, bare.ProjectEntitlements)
}

func TestGroupEntitlementsDataSource_Read_EmptyIsEmptyNotNull(t *testing.T) {
	members, clients := groupEntitlementsTestClients(t)
	members.EXPECT().GetGroupEntitlements(clients.Ctx, gomock.Any()).Return(&[]memberentitlementmanagement.GroupEntitlement{}, nil)

	var out groupEntitlementsDataModel
	resp := licensingTestRead(t, NewGroupEntitlementsDataSource(), clients, &groupEntitlementsDataModel{}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	require.NotNil(t, out.Entitlements)
	assert.Empty(t, out.Entitlements)
}

func TestGroupEntitlementsDataSource_Read_ServiceErrorIsReturned(t *testing.T) {
	members, clients := groupEntitlementsTestClients(t)
	members.EXPECT().GetGroupEntitlements(clients.Ctx, gomock.Any()).Return(nil, errors.New("list refused"))

	resp := licensingTestRead(t, NewGroupEntitlementsDataSource(), clients, &groupEntitlementsDataModel{}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "list refused")
}

func TestGroupEntitlementsDataSource_Read_Unconfigured(t *testing.T) {
	resp := licensingTestReadUnconfigured(t, NewGroupEntitlementsDataSource(), &groupEntitlementsDataModel{})
	require.True(t, resp.Diagnostics.HasError())
}
