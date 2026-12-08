package release

import (
	"context"
	"fmt"
	"regexp"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

var (
	_ datasource.DataSource              = &releaseTaskAttachmentsDataSource{}
	_ datasource.DataSourceWithConfigure = &releaseTaskAttachmentsDataSource{}
)

// releaseTaskAttachmentsUUIDPattern matches the canonical text form of a plan id.
var releaseTaskAttachmentsUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// releaseTaskAttachmentsDataSource is the data source betterado_release_task_attachments: the
// metadata of the attachments of one type that the tasks of one deployment attempt added.
type releaseTaskAttachmentsDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseTaskAttachmentsDataSource returns a new framework data source for
// betterado_release_task_attachments.
func NewReleaseTaskAttachmentsDataSource() datasource.DataSource {
	return &releaseTaskAttachmentsDataSource{}
}

type releaseTaskAttachmentModel struct {
	Name       types.String `tfsdk:"name"`
	Type       types.String `tfsdk:"type"`
	RecordID   types.String `tfsdk:"record_id"`
	TimelineID types.String `tfsdk:"timeline_id"`
	CreatedOn  types.String `tfsdk:"created_on"`
	ModifiedOn types.String `tfsdk:"modified_on"`
	ModifiedBy types.String `tfsdk:"modified_by"`
}

type releaseTaskAttachmentsDataModel struct {
	ID            types.String                 `tfsdk:"id"`
	ProjectID     types.String                 `tfsdk:"project_id"`
	ReleaseID     types.Int64                  `tfsdk:"release_id"`
	EnvironmentID types.Int64                  `tfsdk:"environment_id"`
	AttemptID     types.Int64                  `tfsdk:"attempt_id"`
	PlanID        types.String                 `tfsdk:"plan_id"`
	Type          types.String                 `tfsdk:"type"`
	Attachments   []releaseTaskAttachmentModel `tfsdk:"attachments"`
}

func (d *releaseTaskAttachmentsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_task_attachments"
}

func (d *releaseTaskAttachmentsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the metadata of the task attachments of one type in a deployment attempt of a release " +
			"stage (the attachments a task adds with ##vso[task.addattachment]). The list is empty when no task added " +
			"an attachment of the type; the content of an attachment is not read.",
		Attributes: map[string]schema.Attribute{
			"id":             releaseRuntimeIDAttribute(),
			"project_id":     releaseRuntimeProjectIDAttribute(),
			"release_id":     releaseRuntimeRequiredIDAttribute("The numeric ID of the release."),
			"environment_id": releaseRuntimeRequiredIDAttribute("The numeric ID of the release stage (environment)."),
			"attempt_id":     releaseRuntimeRequiredIDAttribute("The attempt number of the deployment."),
			"plan_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the plan of the deploy phase (the runPlanId of the phase in the release stage).",
				Validators: []validator.String{
					validate.UUIDStringCanonical(),
				},
			},
			"type": schema.StringAttribute{
				Required:    true,
				Description: "The type of the attachments to list.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"attachments": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The attachments of the type, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":        releaseRuntimeComputedString("The name of the attachment."),
						"type":        releaseRuntimeComputedString("The type of the attachment."),
						"record_id":   releaseRuntimeComputedString("The ID of the timeline record of the task that added the attachment."),
						"timeline_id": releaseRuntimeComputedString("The ID of the timeline of the task that added the attachment."),
						"created_on":  releaseRuntimeComputedString("The date and time the attachment was created in RFC3339 format."),
						"modified_on": releaseRuntimeComputedString("The date and time the attachment was modified in RFC3339 format."),
						"modified_by": releaseRuntimeComputedString("The display name of the identity that modified the attachment."),
					},
				},
			},
		},
	}
}

func (d *releaseTaskAttachmentsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := releaseRuntimeConfigure(req.ProviderData, &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *releaseTaskAttachmentsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.ReleaseClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_task_attachments data source Read: provider client not configured")
		return
	}

	var model releaseTaskAttachmentsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	planID, err := uuid.Parse(model.PlanID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Invalid plan_id", fmt.Sprintf("plan_id %q is not a UUID: %v", model.PlanID.ValueString(), err))
		return
	}
	projectID := model.ProjectID.ValueString()
	releaseID := int(model.ReleaseID.ValueInt64())
	environmentID := int(model.EnvironmentID.ValueInt64())
	attemptID := int(model.AttemptID.ValueInt64())
	attachmentType := model.Type.ValueString()

	attachments, err := d.client.ReleaseClient.GetReleaseTaskAttachments(ctx, releaseapi.GetReleaseTaskAttachmentsArgs{
		Project:       &projectID,
		ReleaseId:     &releaseID,
		EnvironmentId: &environmentID,
		AttemptId:     &attemptID,
		PlanId:        &planID,
		Type:          &attachmentType,
	})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading the %q task attachments of release %d, stage %d, attempt %d (project: %s): %+v", attachmentType, releaseID, environmentID, attemptID, projectID, err))
		return
	}

	items := make([]releaseTaskAttachmentModel, 0)
	if attachments != nil {
		for _, a := range *attachments {
			item := releaseTaskAttachmentModel{
				Name:       types.StringValue(converter.ToString(a.Name, "")),
				Type:       types.StringValue(converter.ToString(a.Type, "")),
				RecordID:   types.StringValue(""),
				TimelineID: types.StringValue(""),
				CreatedOn:  types.StringValue(releaseRuntimeTime(a.CreatedOn)),
				ModifiedOn: types.StringValue(releaseRuntimeTime(a.ModifiedOn)),
				ModifiedBy: types.StringValue(releaseRuntimeIdentityName(a.ModifiedBy)),
			}
			if a.RecordId != nil {
				item.RecordID = types.StringValue(a.RecordId.String())
			}
			if a.TimelineId != nil {
				item.TimelineID = types.StringValue(a.TimelineId.String())
			}
			items = append(items, item)
		}
	}

	model.Attachments = items
	model.ID = types.StringValue(fmt.Sprintf("release-task-attachments-%s-%d-%d-%d-%s-%s", projectID, releaseID, environmentID, attemptID, planID, attachmentType))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
