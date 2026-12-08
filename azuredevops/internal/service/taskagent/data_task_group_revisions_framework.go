package taskagent

import (
	"context"
	"fmt"
	"sort"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/taskagent"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/taskagentlibrary"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*TaskGroupRevisionsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*TaskGroupRevisionsDataSource)(nil)
)

// TaskGroupRevisionsDataSource is the terraform-plugin-framework data source for
// betterado_task_group_revisions.
type TaskGroupRevisionsDataSource struct {
	client *client.AggregatedClient
}

// NewTaskGroupRevisionsDataSource returns a new framework data source for betterado_task_group_revisions.
func NewTaskGroupRevisionsDataSource() datasource.DataSource {
	return &TaskGroupRevisionsDataSource{}
}

// taskGroupRevisionsDataModel is the state model of betterado_task_group_revisions.
type taskGroupRevisionsDataModel struct {
	ID          types.String                  `tfsdk:"id"`
	ProjectID   types.String                  `tfsdk:"project_id"`
	TaskGroupID types.String                  `tfsdk:"task_group_id"`
	Revisions   []taskGroupRevisionsItemModel `tfsdk:"revisions"`
}

// taskGroupRevisionsItemModel is one revision of the task group's history.
type taskGroupRevisionsItemModel struct {
	Revision     types.Int64  `tfsdk:"revision"`
	MajorVersion types.Int64  `tfsdk:"major_version"`
	ChangeType   types.String `tfsdk:"change_type"`
	ChangedBy    types.String `tfsdk:"changed_by"`
	ChangedDate  types.String `tfsdk:"changed_date"`
	Comment      types.String `tfsdk:"comment"`
	FileID       types.Int64  `tfsdk:"file_id"`
}

func (d *TaskGroupRevisionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_task_group_revisions"
}

func (d *TaskGroupRevisionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to read the revision history of an Azure DevOps task group: who changed it, when, how and with what comment.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the data source, in the format `project_id/task_group_id`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project the task group belongs to.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"task_group_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the task group.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"revisions": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The revisions of the task group, oldest first.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"revision":      schema.Int64Attribute{Computed: true, Description: "The revision number."},
						"major_version": schema.Int64Attribute{Computed: true, Description: "The major version of the task group at this revision."},
						"change_type":   schema.StringAttribute{Computed: true, Description: "What the revision did: `add`, `update`, `delete` or `undelete`."},
						"changed_by":    schema.StringAttribute{Computed: true, Description: "The display name of the identity that made the change."},
						"changed_date":  schema.StringAttribute{Computed: true, Description: "When the change was made."},
						"comment":       schema.StringAttribute{Computed: true, Description: "The comment given with the change, empty when there was none."},
						"file_id":       schema.Int64Attribute{Computed: true, Description: "The ID of the stored content of the revision."},
					},
				},
			},
		},
	}
}

func (d *TaskGroupRevisionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data", fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData))
		return
	}
	d.client = agg
}

func (d *TaskGroupRevisionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model taskGroupRevisionsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID := model.ProjectID.ValueString()
	taskGroupID, err := uuid.Parse(model.TaskGroupID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid task_group_id", err.Error())
		return
	}

	revisions, err := d.client.TaskAgentLibraryClient.ListTaskGroupRevisions(ctx, &taskagentlibrary.ListTaskGroupRevisionsArgs{
		Project:     &projectID,
		TaskGroupID: &taskGroupID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading task group revisions",
			fmt.Sprintf("listing the revisions of task group %s in project %s: %v", taskGroupID, projectID, err))
		return
	}

	var listed []taskagent.TaskGroupRevision
	if revisions != nil {
		listed = *revisions
	}
	model.ID = types.StringValue(fmt.Sprintf("%s/%s", projectID, taskGroupID))
	model.Revisions = flattenTaskGroupRevisionsList(listed)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// flattenTaskGroupRevisionsList converts the API revisions into list items, oldest first.
func flattenTaskGroupRevisionsList(revisions []taskagent.TaskGroupRevision) []taskGroupRevisionsItemModel {
	items := make([]taskGroupRevisionsItemModel, 0, len(revisions))
	for i := range revisions {
		revision := &revisions[i]
		changeType := ""
		if revision.ChangeType != nil {
			changeType = string(*revision.ChangeType)
		}
		items = append(items, taskGroupRevisionsItemModel{
			Revision:     types.Int64Value(int64(converter.ToInt(revision.Revision, 0))),
			MajorVersion: types.Int64Value(int64(converter.ToInt(revision.MajorVersion, 0))),
			ChangeType:   types.StringValue(changeType),
			ChangedBy:    types.StringValue(identityDisplayName(revision.ChangedBy)),
			ChangedDate:  types.StringValue(timeString(revision.ChangedDate)),
			Comment:      types.StringValue(converter.ToString(revision.Comment, "")),
			FileID:       types.Int64Value(int64(converter.ToInt(revision.FileId, 0))),
		})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Revision.ValueInt64() < items[j].Revision.ValueInt64() })
	return items
}
