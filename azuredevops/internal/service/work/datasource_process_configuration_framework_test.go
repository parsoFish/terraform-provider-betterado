//go:build all || work

package work

import (
	"context"
	"errors"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	adowork "github.com/microsoft/azure-devops-go-api/azuredevops/v7/work"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/workitemtracking"
	"github.com/parsoFish/terraform-provider-betterado/azdosdkmocks"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const processConfigurationTestProjectID = "6ddb680c-093d-4953-9561-2266eb7af800"

func processConfigurationTestSchema(t *testing.T) dsschema.Schema {
	t.Helper()
	var resp datasource.SchemaResponse
	NewProcessConfigurationDataSource().Schema(context.Background(), datasource.SchemaRequest{}, &resp)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)
	return resp.Schema
}

func processConfigurationTestRead(t *testing.T, mock *azdosdkmocks.MockWorkClient, projectID string) *datasource.ReadResponse {
	t.Helper()
	s := processConfigurationTestSchema(t)
	raw := tftypes.NewValue(s.Type().TerraformType(context.Background()), nil)
	st := tfsdk.State{Schema: s, Raw: raw}
	require.False(t, st.SetAttribute(context.Background(), path.Root("project_id"), projectID).HasError())

	d := &ProcessConfigurationDataSource{client: &client.AggregatedClient{WorkClient: mock, Ctx: context.Background()}}
	resp := &datasource.ReadResponse{State: tfsdk.State{Schema: s, Raw: raw}}
	d.Read(context.Background(), datasource.ReadRequest{Config: tfsdk.Config{Schema: s, Raw: st.Raw}}, resp)
	return resp
}

func processConfigurationTestCategory(name, ref string, witNames ...string) *adowork.CategoryConfiguration {
	wits := []workitemtracking.WorkItemTypeReference{}
	for _, n := range witNames {
		wits = append(wits, workitemtracking.WorkItemTypeReference{Name: converter.String(n), Url: converter.String("https://x/wit/" + n)})
	}
	return &adowork.CategoryConfiguration{Name: converter.String(name), ReferenceName: converter.String(ref), WorkItemTypes: &wits}
}

func processConfigurationTestValue() *adowork.ProcessConfiguration {
	fields := map[string]workitemtracking.WorkItemFieldReference{
		"Effort": {ReferenceName: converter.String("Microsoft.VSTS.Scheduling.StoryPoints"), Name: converter.String("Story Points"), Url: converter.String("https://x/f")},
		"Team":   {ReferenceName: converter.String("System.AreaPath"), Name: converter.String("Area Path")},
	}
	return &adowork.ProcessConfiguration{
		BugWorkItems:       processConfigurationTestCategory("Bugs", "Microsoft.BugCategory", "Bug"),
		RequirementBacklog: processConfigurationTestCategory("Stories", "Microsoft.RequirementCategory", "User Story", "Issue"),
		TaskBacklog:        processConfigurationTestCategory("Tasks", "Microsoft.TaskCategory", "Task"),
		PortfolioBacklogs: &[]adowork.CategoryConfiguration{
			*processConfigurationTestCategory("Epics", "Microsoft.EpicCategory", "Epic"),
			*processConfigurationTestCategory("Features", "Microsoft.FeatureCategory", "Feature"),
		},
		TypeFields: &fields,
		Url:        converter.String("https://x/_apis/work/processconfiguration"),
	}
}

func TestProcessConfigurationDataSource_Schema(t *testing.T) {
	s := processConfigurationTestSchema(t)
	require.Contains(t, s.Attributes, "project_id")
	assert.True(t, s.Attributes["project_id"].IsRequired())
	for _, n := range []string{"id", "bug_work_items", "portfolio_backlogs", "requirement_backlog", "task_backlog", "type_fields"} {
		require.Contains(t, s.Attributes, n, n)
		assert.True(t, s.Attributes[n].IsComputed(), n)
		assert.False(t, s.Attributes[n].IsOptional(), n)
	}
	for _, n := range []string{"bug_work_items", "requirement_backlog", "task_backlog"} {
		nested, ok := s.Attributes[n].(dsschema.SingleNestedAttribute)
		require.True(t, ok, n)
		for _, a := range []string{"name", "reference_name", "work_item_types"} {
			require.Contains(t, nested.Attributes, a, n+"."+a)
			assert.True(t, nested.Attributes[a].IsComputed(), n+"."+a)
		}
	}
	portfolio, ok := s.Attributes["portfolio_backlogs"].(dsschema.ListNestedAttribute)
	require.True(t, ok)
	for _, a := range []string{"name", "reference_name", "work_item_types"} {
		require.Contains(t, portfolio.NestedObject.Attributes, a, "portfolio_backlogs."+a)
	}
}

func TestProcessConfigurationDataSource_Read_FlattensEveryField(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetProcessConfiguration(gomock.Any(), adowork.GetProcessConfigurationArgs{
		Project: converter.String(processConfigurationTestProjectID),
	}).Return(processConfigurationTestValue(), nil)

	resp := processConfigurationTestRead(t, mock, processConfigurationTestProjectID)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got processConfigurationModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.Equal(t, processConfigurationTestProjectID, got.ID.ValueString())
	assert.Equal(t, processConfigurationTestProjectID, got.ProjectID.ValueString())

	check := func(obj basetypes.ObjectValue, name, ref string, wits ...string) {
		t.Helper()
		var c processConfigurationCategoryModel
		require.False(t, obj.As(context.Background(), &c, basetypes.ObjectAsOptions{}).HasError())
		assert.Equal(t, name, c.Name.ValueString())
		assert.Equal(t, ref, c.ReferenceName.ValueString())
		var gotWits []processConfigurationWorkItemTypeModel
		require.False(t, c.WorkItemTypes.ElementsAs(context.Background(), &gotWits, false).HasError())
		require.Len(t, gotWits, len(wits))
		for i, w := range wits {
			assert.Equal(t, w, gotWits[i].Name.ValueString())
		}
	}
	check(got.BugWorkItems, "Bugs", "Microsoft.BugCategory", "Bug")
	check(got.RequirementBacklog, "Stories", "Microsoft.RequirementCategory", "User Story", "Issue")
	check(got.TaskBacklog, "Tasks", "Microsoft.TaskCategory", "Task")

	portfolio := got.PortfolioBacklogs.Elements()
	require.Len(t, portfolio, 2)
	check(portfolio[0].(basetypes.ObjectValue), "Epics", "Microsoft.EpicCategory", "Epic")
	check(portfolio[1].(basetypes.ObjectValue), "Features", "Microsoft.FeatureCategory", "Feature")

	var fields map[string]processConfigurationFieldModel
	require.False(t, got.TypeFields.ElementsAs(context.Background(), &fields, false).HasError())
	require.Len(t, fields, 2)
	assert.Equal(t, "Microsoft.VSTS.Scheduling.StoryPoints", fields["Effort"].ReferenceName.ValueString())
	assert.Equal(t, "Story Points", fields["Effort"].Name.ValueString())
	assert.Equal(t, "System.AreaPath", fields["Team"].ReferenceName.ValueString())
}

func TestProcessConfigurationDataSource_Read_AbsentPartsAreNullOrEmpty(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetProcessConfiguration(gomock.Any(), gomock.Any()).Return(&adowork.ProcessConfiguration{
		TaskBacklog: &adowork.CategoryConfiguration{Name: converter.String("Tasks")},
	}, nil)

	resp := processConfigurationTestRead(t, mock, processConfigurationTestProjectID)
	require.False(t, resp.Diagnostics.HasError(), "%v", resp.Diagnostics)

	var got processConfigurationModel
	require.False(t, resp.State.Get(context.Background(), &got).HasError())
	assert.True(t, got.BugWorkItems.IsNull())
	assert.True(t, got.RequirementBacklog.IsNull())
	assert.False(t, got.TaskBacklog.IsNull())
	assert.False(t, got.PortfolioBacklogs.IsNull())
	assert.Empty(t, got.PortfolioBacklogs.Elements())
	assert.False(t, got.TypeFields.IsNull())
	assert.Empty(t, got.TypeFields.Elements())

	var task processConfigurationCategoryModel
	require.False(t, got.TaskBacklog.As(context.Background(), &task, basetypes.ObjectAsOptions{}).HasError())
	assert.Equal(t, "Tasks", task.Name.ValueString())
	assert.True(t, task.ReferenceName.IsNull())
	assert.False(t, task.WorkItemTypes.IsNull())
	assert.Empty(t, task.WorkItemTypes.Elements())
}

func TestProcessConfigurationDataSource_Read_ServiceErrorIsReturned(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetProcessConfiguration(gomock.Any(), gomock.Any()).Return(nil, errors.New("TF400813: boom"))

	resp := processConfigurationTestRead(t, mock, processConfigurationTestProjectID)
	require.True(t, resp.Diagnostics.HasError())
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), "TF400813: boom")
	assert.Contains(t, resp.Diagnostics.Errors()[0].Detail(), processConfigurationTestProjectID)
}

func TestProcessConfigurationDataSource_Read_NilResponseIsAnError(t *testing.T) {
	ctrl := gomock.NewController(t)
	mock := azdosdkmocks.NewMockWorkClient(ctrl)
	mock.EXPECT().GetProcessConfiguration(gomock.Any(), gomock.Any()).Return(nil, nil)

	resp := processConfigurationTestRead(t, mock, processConfigurationTestProjectID)
	require.True(t, resp.Diagnostics.HasError())
}

func TestProcessConfigurationDataSource_Configure(t *testing.T) {
	d := &ProcessConfigurationDataSource{}

	var ok datasource.ConfigureResponse
	d.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: &client.AggregatedClient{}}, &ok)
	assert.False(t, ok.Diagnostics.HasError())
	assert.NotNil(t, d.client)

	var bad datasource.ConfigureResponse
	d.Configure(context.Background(), datasource.ConfigureRequest{ProviderData: "wrong"}, &bad)
	assert.True(t, bad.Diagnostics.HasError())
}
