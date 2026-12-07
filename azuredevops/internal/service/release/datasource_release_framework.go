package release

import (
	"context"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Ensure interface compliance.
var _ datasource.DataSourceWithConfigure = &releaseInstanceDataSource{}

// releaseInstanceDataSource is the terraform-plugin-framework data source for betterado_release:
// one release (a run of a release definition).
type releaseInstanceDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseDataSource returns a new framework data source for betterado_release.
func NewReleaseDataSource() datasource.DataSource {
	return &releaseInstanceDataSource{}
}

// releaseInstanceArtifactItem is one element of the artifacts list.
type releaseInstanceArtifactItem struct {
	Alias      types.String `tfsdk:"alias"`
	Type       types.String `tfsdk:"type"`
	IsPrimary  types.Bool   `tfsdk:"is_primary"`
	IsRetained types.Bool   `tfsdk:"is_retained"`
}

// releaseInstanceEnvironmentItem is one element of the environments (stages) list.
type releaseInstanceEnvironmentItem struct {
	ID                       types.Int64   `tfsdk:"id"`
	Name                     types.String  `tfsdk:"name"`
	Status                   types.String  `tfsdk:"status"`
	Rank                     types.Int64   `tfsdk:"rank"`
	DefinitionEnvironmentID  types.Int64   `tfsdk:"definition_environment_id"`
	TriggerReason            types.String  `tfsdk:"trigger_reason"`
	TimeToDeploy             types.Float64 `tfsdk:"time_to_deploy"`
	CreatedOn                types.String  `tfsdk:"created_on"`
	ModifiedOn               types.String  `tfsdk:"modified_on"`
	PreDeployApprovalStepIDs []int64       `tfsdk:"pre_deploy_approval_step_ids"`
	PostDeployApprovalStepID []int64       `tfsdk:"post_deploy_approval_step_ids"`
}

// releaseInstanceDataModel is the tfsdk model for the data source.
type releaseInstanceDataModel struct {
	ID                        types.String                     `tfsdk:"id"`
	ProjectID                 types.String                     `tfsdk:"project_id"`
	ReleaseID                 types.Int64                      `tfsdk:"release_id"`
	Name                      types.String                     `tfsdk:"name"`
	Description               types.String                     `tfsdk:"description"`
	Comment                   types.String                     `tfsdk:"comment"`
	Status                    types.String                     `tfsdk:"status"`
	Reason                    types.String                     `tfsdk:"reason"`
	KeepForever               types.Bool                       `tfsdk:"keep_forever"`
	ReleaseDefinitionID       types.Int64                      `tfsdk:"release_definition_id"`
	ReleaseDefinitionName     types.String                     `tfsdk:"release_definition_name"`
	ReleaseDefinitionPath     types.String                     `tfsdk:"release_definition_path"`
	ReleaseDefinitionRevision types.Int64                      `tfsdk:"release_definition_revision"`
	DefinitionSnapshotRev     types.Int64                      `tfsdk:"definition_snapshot_revision"`
	ReleaseNameFormat         types.String                     `tfsdk:"release_name_format"`
	PoolName                  types.String                     `tfsdk:"pool_name"`
	LogsContainerURL          types.String                     `tfsdk:"logs_container_url"`
	TriggeringArtifactAlias   types.String                     `tfsdk:"triggering_artifact_alias"`
	CreatedBy                 types.String                     `tfsdk:"created_by"`
	CreatedOn                 types.String                     `tfsdk:"created_on"`
	ModifiedBy                types.String                     `tfsdk:"modified_by"`
	ModifiedOn                types.String                     `tfsdk:"modified_on"`
	Tags                      []string                         `tfsdk:"tags"`
	Variables                 map[string]string                `tfsdk:"variables"`
	Artifacts                 []releaseInstanceArtifactItem    `tfsdk:"artifacts"`
	Environments              []releaseInstanceEnvironmentItem `tfsdk:"environments"`
}

func (d *releaseInstanceDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release"
}

func (d *releaseInstanceDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computedString := func(description string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: description}
	}
	resp.Schema = schema.Schema{
		Description: "Reads one release (a run of a release definition) from Azure DevOps: its status, the definition it came from, " +
			"its artifacts and the state of each stage. A release is created by a person or a trigger, never by Terraform.",
		Attributes: map[string]schema.Attribute{
			"id": computedString("A stable ID for this data source."),
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project the release belongs to.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"release_id": schema.Int64Attribute{
				Required:    true,
				Description: "The numeric ID of the release.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"name":                    computedString("The name of the release."),
			"description":             computedString("The description of the release."),
			"comment":                 computedString("The comment of the release."),
			"status":                  computedString("The status of the release: `draft`, `active`, `abandoned` or `undefined`."),
			"reason":                  computedString("Why the release was created: `manual`, `continuousIntegration`, `schedule`, `pullRequest` or `none`."),
			"keep_forever":            schema.BoolAttribute{Computed: true, Description: "Whether the release is excluded from the retention policies."},
			"release_definition_id":   schema.Int64Attribute{Computed: true, Description: "The ID of the release definition the release was created from."},
			"release_definition_name": computedString("The name of the release definition the release was created from."),
			"release_definition_path": computedString("The folder path of the release definition."),
			"release_definition_revision": schema.Int64Attribute{
				Computed:    true,
				Description: "The revision of the release definition the release was created from.",
			},
			"definition_snapshot_revision": schema.Int64Attribute{
				Computed:    true,
				Description: "The revision number of the definition snapshot the release runs.",
			},
			"release_name_format":       computedString("The release name format of the definition."),
			"pool_name":                 computedString("The name of the agent pool of the release."),
			"logs_container_url":        computedString("The URL of the logs container of the release."),
			"triggering_artifact_alias": computedString("The alias of the artifact that triggered the release, if any."),
			"created_by":                computedString("The display name of the identity that created the release."),
			"created_on":                computedString("When the release was created, in RFC3339 format."),
			"modified_by":               computedString("The display name of the identity that last modified the release."),
			"modified_on":               computedString("When the release was last modified, in RFC3339 format."),
			"tags": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The tags of the release.",
			},
			"variables": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "The release variables and their values. The value of a secret variable is not returned by the service and is empty.",
			},
			"artifacts": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The artifacts of the release.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"alias":       computedString("The alias of the artifact."),
						"type":        computedString("The type of the artifact, for example `Build`, `Git` or `GitHub`."),
						"is_primary":  schema.BoolAttribute{Computed: true, Description: "Whether the artifact is the primary artifact."},
						"is_retained": schema.BoolAttribute{Computed: true, Description: "Whether the release retains the artifact."},
					},
				},
			},
			"environments": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The stages (environments) of the release, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":     schema.Int64Attribute{Computed: true, Description: "The ID of the stage in this release."},
						"name":   computedString("The name of the stage."),
						"status": computedString("The status of the stage, for example `notStarted`, `inProgress`, `succeeded`, `rejected` or `canceled`."),
						"rank":   schema.Int64Attribute{Computed: true, Description: "The rank (order) of the stage."},
						"definition_environment_id": schema.Int64Attribute{
							Computed:    true,
							Description: "The ID of the stage in the release definition.",
						},
						"trigger_reason": computedString("What triggered the stage."),
						"time_to_deploy": schema.Float64Attribute{Computed: true, Description: "The time the stage took to deploy, in minutes."},
						"created_on":     computedString("When the stage was created, in RFC3339 format."),
						"modified_on":    computedString("When the stage was last modified, in RFC3339 format."),
						"pre_deploy_approval_step_ids": schema.ListAttribute{
							Computed:    true,
							ElementType: types.Int64Type,
							Description: "The IDs of the pre-deployment approval steps of the stage; pass one to `betterado_release_approval_history`. The service creates them when the stage starts.",
						},
						"post_deploy_approval_step_ids": schema.ListAttribute{
							Computed:    true,
							ElementType: types.Int64Type,
							Description: "The IDs of the post-deployment approval steps of the stage.",
						},
					},
				},
			},
		},
	}
}

func (d *releaseInstanceDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData),
		)
		return
	}
	d.client = c
}

func (d *releaseInstanceDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release data source Read: provider client not configured")
		return
	}

	var model releaseInstanceDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	releaseID := int(model.ReleaseID.ValueInt64())
	rel, err := d.client.ReleaseClient.GetRelease(ctx, releaseapi.GetReleaseArgs{
		Project:   &projectID,
		ReleaseId: &releaseID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading release %d (project: %s): %s", releaseID, projectID, err))
		return
	}
	if rel == nil || rel.Id == nil {
		resp.Diagnostics.AddError("Not found", fmt.Sprintf("release %d not found in project %s", releaseID, projectID))
		return
	}

	releaseInstanceFlatten(&model, rel)
	model.ID = types.StringValue(fmt.Sprintf("release-%s-%d", projectID, releaseID))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// releaseInstanceFlatten maps the API release onto the model. Absent values are empty or zero, never null,
// so a re-read produces no diff.
func releaseInstanceFlatten(model *releaseInstanceDataModel, rel *releaseapi.Release) {
	model.Name = releaseInstanceString(rel.Name)
	model.Description = releaseInstanceString(rel.Description)
	model.Comment = releaseInstanceString(rel.Comment)
	model.Status = types.StringValue("")
	if rel.Status != nil {
		model.Status = types.StringValue(string(*rel.Status))
	}
	model.Reason = types.StringValue("")
	if rel.Reason != nil {
		model.Reason = types.StringValue(string(*rel.Reason))
	}
	model.KeepForever = types.BoolValue(rel.KeepForever != nil && *rel.KeepForever)
	model.ReleaseDefinitionRevision = releaseInstanceInt64(rel.ReleaseDefinitionRevision)
	model.DefinitionSnapshotRev = releaseInstanceInt64(rel.DefinitionSnapshotRevision)
	model.ReleaseNameFormat = releaseInstanceString(rel.ReleaseNameFormat)
	model.PoolName = releaseInstanceString(rel.PoolName)
	model.LogsContainerURL = releaseInstanceString(rel.LogsContainerUrl)
	model.TriggeringArtifactAlias = releaseInstanceString(rel.TriggeringArtifactAlias)
	model.CreatedBy = types.StringValue(releaseInstanceIdentityName(rel.CreatedBy))
	model.CreatedOn = types.StringValue(releaseInstanceTimeString(rel.CreatedOn))
	model.ModifiedBy = types.StringValue(releaseInstanceIdentityName(rel.ModifiedBy))
	model.ModifiedOn = types.StringValue(releaseInstanceTimeString(rel.ModifiedOn))

	model.ReleaseDefinitionID = types.Int64Value(0)
	model.ReleaseDefinitionName = types.StringValue("")
	model.ReleaseDefinitionPath = types.StringValue("")
	if def := rel.ReleaseDefinition; def != nil {
		model.ReleaseDefinitionID = releaseInstanceInt64(def.Id)
		model.ReleaseDefinitionName = releaseInstanceString(def.Name)
		model.ReleaseDefinitionPath = releaseInstanceString(def.Path)
	}

	model.Tags = make([]string, 0)
	if rel.Tags != nil {
		model.Tags = append(model.Tags, *rel.Tags...)
	}

	model.Variables = make(map[string]string)
	if rel.Variables != nil {
		for name, variable := range *rel.Variables {
			value := ""
			if variable.Value != nil {
				value = *variable.Value
			}
			model.Variables[name] = value
		}
	}

	model.Artifacts = make([]releaseInstanceArtifactItem, 0)
	if rel.Artifacts != nil {
		for _, artifact := range *rel.Artifacts {
			model.Artifacts = append(model.Artifacts, releaseInstanceArtifactItem{
				Alias:      releaseInstanceString(artifact.Alias),
				Type:       releaseInstanceString(artifact.Type),
				IsPrimary:  types.BoolValue(artifact.IsPrimary != nil && *artifact.IsPrimary),
				IsRetained: types.BoolValue(artifact.IsRetained != nil && *artifact.IsRetained),
			})
		}
	}

	model.Environments = make([]releaseInstanceEnvironmentItem, 0)
	if rel.Environments != nil {
		for _, env := range *rel.Environments {
			item := releaseInstanceEnvironmentItem{
				ID:                       releaseInstanceInt64(env.Id),
				Name:                     releaseInstanceString(env.Name),
				Status:                   types.StringValue(""),
				Rank:                     releaseInstanceInt64(env.Rank),
				DefinitionEnvironmentID:  releaseInstanceInt64(env.DefinitionEnvironmentId),
				TriggerReason:            releaseInstanceString(env.TriggerReason),
				TimeToDeploy:             types.Float64Value(0),
				CreatedOn:                types.StringValue(releaseInstanceTimeString(env.CreatedOn)),
				ModifiedOn:               types.StringValue(releaseInstanceTimeString(env.ModifiedOn)),
				PreDeployApprovalStepIDs: releaseInstanceApprovalStepIDs(env.PreDeployApprovals),
				PostDeployApprovalStepID: releaseInstanceApprovalStepIDs(env.PostDeployApprovals),
			}
			if env.Status != nil {
				item.Status = types.StringValue(string(*env.Status))
			}
			if env.TimeToDeploy != nil {
				item.TimeToDeploy = types.Float64Value(*env.TimeToDeploy)
			}
			model.Environments = append(model.Environments, item)
		}
	}
}

// releaseInstanceApprovalStepIDs lists the IDs of approval steps in ascending order.
func releaseInstanceApprovalStepIDs(approvals *[]releaseapi.ReleaseApproval) []int64 {
	ids := make([]int64, 0)
	if approvals == nil {
		return ids
	}
	for _, approval := range *approvals {
		if approval.Id != nil {
			ids = append(ids, int64(*approval.Id))
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func releaseInstanceString(s *string) types.String {
	if s == nil {
		return types.StringValue("")
	}
	return types.StringValue(*s)
}

func releaseInstanceInt64(i *int) types.Int64 {
	if i == nil {
		return types.Int64Value(0)
	}
	return types.Int64Value(int64(*i))
}
