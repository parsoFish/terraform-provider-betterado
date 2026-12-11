//go:build all || resource_branchpolicy_work_item_linking

package branch

import (
	"context"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azuredevops "github.com/microsoft/azure-devops-go-api/azuredevops/v7"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/policy"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/require"
)

const (
	workItemLinkingTestProject = "6ddb680c-093d-4953-9561-2266eb7af800"
	workItemLinkingTestRepo    = "11111111-2222-3333-4444-555555555555"
)

// ── typed fixtures: the state of the resource as the tests write it ──────────

type workItemLinkingModel struct {
	ID        types.String `tfsdk:"id"`
	ProjectID types.String `tfsdk:"project_id"`
	Enabled   types.Bool   `tfsdk:"enabled"`
	Blocking  types.Bool   `tfsdk:"blocking"`
	Settings  types.List   `tfsdk:"settings"`

	IsEnterpriseManaged types.Bool   `tfsdk:"is_enterprise_managed"`
	Revision            types.Int64  `tfsdk:"revision"`
	CreatedBy           types.String `tfsdk:"created_by"`
	CreatedDate         types.String `tfsdk:"created_date"`
}

type workItemLinkingSettingsModel struct {
	Scope types.List `tfsdk:"scope"`
}

func workItemLinkingSettingsAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"scope": types.ListType{ElemType: types.ObjectType{AttrTypes: scopeAttrTypes()}},
	}
}

// ── harness ──────────────────────────────────────────────────────────────────

func workItemLinkingTestSettings(t *testing.T) types.List {
	t.Helper()
	scope, diags := types.ListValueFrom(context.Background(), types.ObjectType{AttrTypes: scopeAttrTypes()}, []scopeModel{{
		RepositoryID:  types.StringValue(workItemLinkingTestRepo),
		RepositoryRef: types.StringValue("refs/heads/release"),
		MatchType:     types.StringValue("Exact"),
	}})
	require.False(t, diags.HasError())
	list, diags := types.ListValueFrom(context.Background(),
		types.ObjectType{AttrTypes: workItemLinkingSettingsAttrTypes()},
		[]workItemLinkingSettingsModel{{Scope: scope}})
	require.False(t, diags.HasError())
	return list
}

// workItemLinkingPlanModel is what Terraform hands Create: configured fields
// known, the server-computed ones unknown.
func workItemLinkingPlanModel(t *testing.T) workItemLinkingModel {
	t.Helper()
	return workItemLinkingModel{
		ID:                  types.StringUnknown(),
		ProjectID:           types.StringValue(workItemLinkingTestProject),
		Enabled:             types.BoolValue(true),
		Blocking:            types.BoolValue(true),
		Revision:            types.Int64Unknown(),
		CreatedBy:           types.StringUnknown(),
		CreatedDate:         types.StringUnknown(),
		IsEnterpriseManaged: types.BoolUnknown(),
		Settings:            workItemLinkingTestSettings(t),
	}
}

func workItemLinkingAPIConfig(id, revision int) *policy.PolicyConfiguration {
	typeID := WorkItemLinking
	created := time.Date(2026, 12, 4, 9, 26, 2, 374314900, time.UTC)
	return &policy.PolicyConfiguration{
		Id:                  converter.Int(id),
		Revision:            converter.Int(revision),
		Type:                &policy.PolicyTypeRef{Id: &typeID},
		IsEnabled:           converter.Bool(true),
		IsBlocking:          converter.Bool(true),
		IsDeleted:           converter.Bool(false),
		IsEnterpriseManaged: converter.Bool(false),
		CreatedBy:           &webapi.IdentityRef{DisplayName: converter.String("Test Creator")},
		CreatedDate:         &azuredevops.Time{Time: created},
		Settings: map[string]interface{}{
			"scope": []interface{}{map[string]interface{}{
				"repositoryId": workItemLinkingTestRepo, "refName": "refs/heads/release", "matchKind": "Exact",
			}},
		},
	}
}
