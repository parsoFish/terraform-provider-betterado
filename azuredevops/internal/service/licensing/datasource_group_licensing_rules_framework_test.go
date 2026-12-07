//go:build all || licensing

package licensing

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensingrule"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestGroupLicensingRulesDataSource_MetadataAndConfigure(t *testing.T) {
	ds := NewGroupLicensingRulesDataSource()
	assert.Equal(t, "betterado_group_licensing_rules", licensingTestMetadata(ds))
	licensingTestConfigure(t, ds)
}

func groupLicensingRulesTestDescriptors(values ...string) types.Set {
	elems := make([]attr.Value, 0, len(values))
	for _, v := range values {
		elems = append(elems, types.StringValue(v))
	}
	return types.SetValueMust(types.StringType, elems)
}

func groupLicensingRulesTestClients(t *testing.T) (*azdosdkmocks.MockLicensingruleClient, *client.AggregatedClient) {
	t.Helper()
	ctrl := gomock.NewController(t)
	rules := azdosdkmocks.NewMockLicensingruleClient(ctrl)
	return rules, &client.AggregatedClient{LicensingRuleClient: rules, Ctx: context.Background()}
}

// The request carries every descriptor, sorted, and the answer keeps only the
// rules the service holds: an entry that names no group is a group without one.
func TestGroupLicensingRulesDataSource_Read_SendsSortedDescriptorsAndSkipsEmptyEntries(t *testing.T) {
	rules, clients := groupLicensingRulesTestClients(t)
	rules.EXPECT().
		LookupGroupLicensingRules(clients.Ctx, licensingrule.LookupGroupLicensingRulesArgs{
			Lookup: &licensingrule.GraphSubjectLookup{LookupKeys: &[]licensingrule.GraphSubjectLookupKey{
				{Descriptor: converter.String("vssgp.a")},
				{Descriptor: converter.String("vssgp.b")},
				{Descriptor: converter.String("vssgp.c")},
			}},
		}).
		Return(&[]licensingrule.GroupLicensingRule{
			*groupLicensingRuleTestRule("vssgp.a"),
			{},
			*groupLicensingRuleTestRule("vssgp.c"),
		}, nil).
		Times(1)

	var out groupLicensingRulesDataModel
	resp := licensingTestRead(t, NewGroupLicensingRulesDataSource(), clients, &groupLicensingRulesDataModel{
		SubjectDescriptors: groupLicensingRulesTestDescriptors("vssgp.c", "vssgp.a", "vssgp.b"),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)

	assert.Equal(t, licensingHashStrings([]string{"vssgp.a", "vssgp.b", "vssgp.c"}), out.ID.ValueString())
	require.Len(t, out.Rules, 2)
	assert.Equal(t, "vssgp.a", out.Rules[0].SubjectDescriptor.ValueString())
	assert.Equal(t, "Account-Express", out.Rules[0].License.ValueString())
	assert.Equal(t, "applied", out.Rules[0].Status.ValueString())
	require.Len(t, out.Rules[0].ExtensionRules, 2)
	assert.Equal(t, "ms.feed", out.Rules[0].ExtensionRules[0].ExtensionID.ValueString())
	assert.Equal(t, "vssgp.c", out.Rules[1].SubjectDescriptor.ValueString())
}

func TestGroupLicensingRulesDataSource_Read_NoRulesFoundIsEmptyNotNull(t *testing.T) {
	rules, clients := groupLicensingRulesTestClients(t)
	rules.EXPECT().LookupGroupLicensingRules(clients.Ctx, gomock.Any()).Return(&[]licensingrule.GroupLicensingRule{}, nil)

	var out groupLicensingRulesDataModel
	resp := licensingTestRead(t, NewGroupLicensingRulesDataSource(), clients, &groupLicensingRulesDataModel{
		SubjectDescriptors: groupLicensingRulesTestDescriptors("vssgp.a"),
	}, &out)
	require.False(t, resp.Diagnostics.HasError(), "diagnostics: %v", resp.Diagnostics)
	require.NotNil(t, out.Rules)
	assert.Empty(t, out.Rules)
}

func TestGroupLicensingRulesDataSource_Read_ServiceErrorIsReturned(t *testing.T) {
	rules, clients := groupLicensingRulesTestClients(t)
	rules.EXPECT().LookupGroupLicensingRules(clients.Ctx, gomock.Any()).Return(nil, errors.New("lookup refused"))

	resp := licensingTestRead(t, NewGroupLicensingRulesDataSource(), clients, &groupLicensingRulesDataModel{
		SubjectDescriptors: groupLicensingRulesTestDescriptors("vssgp.a"),
	}, nil)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "lookup refused")
}

func TestGroupLicensingRulesDataSource_Read_Unconfigured(t *testing.T) {
	resp := licensingTestReadUnconfigured(t, NewGroupLicensingRulesDataSource(), &groupLicensingRulesDataModel{
		SubjectDescriptors: groupLicensingRulesTestDescriptors("vssgp.a"),
	})
	require.True(t, resp.Diagnostics.HasError())
}
