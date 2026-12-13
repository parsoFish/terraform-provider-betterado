//go:build all || licensing

package licensing

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensingrule"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestGroupLicensingRuleDataSource_MetadataAndConfigure(t *testing.T) {
	ds := NewGroupLicensingRuleDataSource()
	assert.Equal(t, "betterado_group_licensing_rule", licensingTestMetadata(ds))
	licensingTestConfigure(t, ds)
}

func groupLicensingRuleTestClients(t *testing.T) (*azdosdkmocks.MockLicensingruleClient, *client.AggregatedClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	rules := azdosdkmocks.NewMockLicensingruleClient(ctrl)
	return rules, &client.AggregatedClient{LicensingRuleClient: rules}
}

func groupLicensingRuleTestRule(descriptor string) *licensingrule.GroupLicensingRule {
	executed := azuredevops.Time{Time: time.Date(2026, 12, 4, 4, 9, 27, 0, time.UTC)}
	updated := azuredevops.Time{Time: time.Date(2026, 12, 3, 1, 2, 3, 0, time.UTC)}
	status := licensingrule.GroupLicensingRuleStatusValues.Applied
	pending := licensingrule.GroupLicensingRuleStatusValues.ApplyPending
	return &licensingrule.GroupLicensingRule{
		SubjectDescriptor: converter.String(descriptor),
		LicenseRule: &licensingrule.LicenseRule{
			License:      converter.String("Account-Express"),
			Status:       &status,
			LastExecuted: &executed,
			LastUpdated:  &updated,
		},
		ExtensionRules: &[]licensingrule.ExtensionRule{
			{ExtensionId: converter.String("ms.feed"), Status: &status},
			{ExtensionId: converter.String("fabrikam.tool"), Status: &pending},
		},
	}
}

func TestGroupLicensingRuleDataSource_Read_RuleFound(t *testing.T) {
	rules, clients := groupLicensingRuleTestClients(t)
	rules.EXPECT().
		GetGroupLicensingRule(context.Background(), licensingrule.GetGroupLicensingRuleArgs{SubjectDescriptor: converter.String("vssgp.abc")}).
		Return(groupLicensingRuleTestRule("vssgp.abc"), nil).
		Times(1)

	var out groupLicensingRuleDataModel
	resp := licensingTestRead(t, NewGroupLicensingRuleDataSource(), clients, &groupLicensingRuleDataModel{
		SubjectDescriptor: types.StringValue("vssgp.abc"),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	assert.Equal(t, "vssgp.abc", out.ID.ValueString())
	assert.True(t, out.RuleExists.ValueBool())
	assert.Equal(t, "Account-Express", out.License.ValueString())
	assert.Equal(t, "applied", out.Status.ValueString())
	assert.Equal(t, "2026-12-04T04:09:27Z", out.LastExecuted.ValueString())
	assert.Equal(t, "2026-12-03T01:02:03Z", out.LastUpdated.ValueString())
	require.Len(t, out.ExtensionRules, 2)
	assert.Equal(t, "ms.feed", out.ExtensionRules[0].ExtensionID.ValueString())
	assert.Equal(t, "applied", out.ExtensionRules[0].Status.ValueString())
	assert.Equal(t, "fabrikam.tool", out.ExtensionRules[1].ExtensionID.ValueString())
	assert.Equal(t, "applyPending", out.ExtensionRules[1].Status.ValueString())
}

// A group without a rule is answered 200 with a null body; the client decodes
// it to an empty rule. That is a result, not an error.
func TestGroupLicensingRuleDataSource_Read_GroupWithoutRule(t *testing.T) {
	rules, clients := groupLicensingRuleTestClients(t)
	rules.EXPECT().GetGroupLicensingRule(context.Background(), gomock.Any()).Return(&licensingrule.GroupLicensingRule{}, nil)

	var out groupLicensingRuleDataModel
	resp := licensingTestRead(t, NewGroupLicensingRuleDataSource(), clients, &groupLicensingRuleDataModel{
		SubjectDescriptor: types.StringValue("vssgp.none"),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	assert.Equal(t, "vssgp.none", out.ID.ValueString())
	assert.False(t, out.RuleExists.ValueBool())
	assert.True(t, out.License.IsNull())
	assert.True(t, out.Status.IsNull())
	assert.True(t, out.LastExecuted.IsNull())
	assert.Empty(t, out.ExtensionRules)
}

func TestGroupLicensingRuleDataSource_Read_NotFoundIsAnError(t *testing.T) {
	rules, clients := groupLicensingRuleTestClients(t)
	status := http.StatusNotFound
	rules.EXPECT().GetGroupLicensingRule(context.Background(), gomock.Any()).
		Return(nil, azuredevops.WrappedError{StatusCode: &status, Message: converter.String("no such group")})

	resp := licensingTestRead(t, NewGroupLicensingRuleDataSource(), clients, &groupLicensingRuleDataModel{
		SubjectDescriptor: types.StringValue("vssgp.bogus"),
	}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Summary(), "Group not found")
}

func TestGroupLicensingRuleDataSource_Read_ServiceErrorIsReturned(t *testing.T) {
	rules, clients := groupLicensingRuleTestClients(t)
	rules.EXPECT().GetGroupLicensingRule(context.Background(), gomock.Any()).Return(nil, errors.New("service unavailable"))

	resp := licensingTestRead(t, NewGroupLicensingRuleDataSource(), clients, &groupLicensingRuleDataModel{
		SubjectDescriptor: types.StringValue("vssgp.abc"),
	}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "service unavailable")
}

func TestGroupLicensingRuleDataSource_Read_Unconfigured(t *testing.T) {
	resp := licensingTestReadUnconfigured(t, NewGroupLicensingRuleDataSource(), &groupLicensingRuleDataModel{
		SubjectDescriptor: types.StringValue("vssgp.abc"),
	})
	require.True(t, resp.Diagnostics.HasError())
}
