package release

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/forminput"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/releasereads"
)

// Ensure interface compliance.
var _ datasource.DataSourceWithConfigure = &releaseArtifactTypesDataSource{}

// releaseArtifactTypesDataSource is the data source for betterado_release_artifact_types.
type releaseArtifactTypesDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseArtifactTypesDataSource returns the betterado_release_artifact_types data source.
func NewReleaseArtifactTypesDataSource() datasource.DataSource {
	return &releaseArtifactTypesDataSource{}
}

type releaseArtifactTypesInputModel struct {
	ID                types.String `tfsdk:"id"`
	Name              types.String `tfsdk:"name"`
	Description       types.String `tfsdk:"description"`
	InputMode         types.String `tfsdk:"input_mode"`
	IsConfidential    types.Bool   `tfsdk:"is_confidential"`
	GroupName         types.String `tfsdk:"group_name"`
	ValueHint         types.String `tfsdk:"value_hint"`
	DataType          types.String `tfsdk:"data_type"`
	IsRequired        types.Bool   `tfsdk:"is_required"`
	DependencyInputID []string     `tfsdk:"dependency_input_ids"`
}

type releaseArtifactTypesItemModel struct {
	Name                             types.String                     `tfsdk:"name"`
	DisplayName                      types.String                     `tfsdk:"display_name"`
	EndpointTypeID                   types.String                     `tfsdk:"endpoint_type_id"`
	ArtifactType                     types.String                     `tfsdk:"artifact_type"`
	UniqueSourceIdentifier           types.String                     `tfsdk:"unique_source_identifier"`
	IsCommitsTraceabilitySupported   types.Bool                       `tfsdk:"is_commits_traceability_supported"`
	IsWorkitemsTraceabilitySupported types.Bool                       `tfsdk:"is_workitems_traceability_supported"`
	IsTriggerSupported               types.Bool                       `tfsdk:"is_trigger_supported"`
	InputDescriptors                 []releaseArtifactTypesInputModel `tfsdk:"input_descriptors"`
}

type releaseArtifactTypesDataModel struct {
	ID            types.String                    `tfsdk:"id"`
	ProjectID     types.String                    `tfsdk:"project_id"`
	ArtifactTypes []releaseArtifactTypesItemModel `tfsdk:"artifact_types"`
}

func (d *releaseArtifactTypesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_artifact_types"
}

func (d *releaseArtifactTypesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the catalog of artifact types a release definition can use (Build, Azure Repos Git, GitHub, " +
			"Azure Artifacts, container registries, Jenkins, ...) with the inputs each type takes.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "A stable ID for this data source (the project ID).",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project.",
			},
			"artifact_types": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The artifact types, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"name":                                schema.StringAttribute{Computed: true, Description: "The artifact type name, as used in a release definition artifact's type (for example Build)."},
						"display_name":                        schema.StringAttribute{Computed: true, Description: "The display name of the artifact type."},
						"endpoint_type_id":                    schema.StringAttribute{Computed: true, Description: "The service endpoint type the artifact type uses."},
						"artifact_type":                       schema.StringAttribute{Computed: true, Description: "The artifact kind: Build, Package, Source or ContainerImage. Null when the service does not classify the type."},
						"unique_source_identifier":            schema.StringAttribute{Computed: true, Description: "The template that identifies a source of this artifact type."},
						"is_commits_traceability_supported":   schema.BoolAttribute{Computed: true, Description: "Whether commits can be traced from a release back to this artifact type."},
						"is_workitems_traceability_supported": schema.BoolAttribute{Computed: true, Description: "Whether work items can be traced from a release back to this artifact type."},
						"is_trigger_supported":                schema.BoolAttribute{Computed: true, Description: "Whether a new artifact version can trigger a release. Null when the type has no trigger configuration."},
						"input_descriptors": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The inputs an artifact of this type takes.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"id":                   schema.StringAttribute{Computed: true, Description: "The input id."},
									"name":                 schema.StringAttribute{Computed: true, Description: "The input label."},
									"description":          schema.StringAttribute{Computed: true, Description: "What the input is used for."},
									"input_mode":           schema.StringAttribute{Computed: true, Description: "How the value is entered (for example combo, textbox, none)."},
									"is_confidential":      schema.BoolAttribute{Computed: true, Description: "Whether the input is a secret."},
									"group_name":           schema.StringAttribute{Computed: true, Description: "The group the input belongs to."},
									"value_hint":           schema.StringAttribute{Computed: true, Description: "A placeholder hint for the value."},
									"data_type":            schema.StringAttribute{Computed: true, Description: "The data type the value is validated as."},
									"is_required":          schema.BoolAttribute{Computed: true, Description: "Whether the input must be given."},
									"dependency_input_ids": schema.ListAttribute{Computed: true, ElementType: types.StringType, Description: "The ids of the inputs this input depends on."},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *releaseArtifactTypesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := releaseReadsConfigureClient(req, resp); c != nil {
		d.client = c
	}
}

func (d *releaseArtifactTypesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.ReleaseReadsClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_artifact_types data source Read: provider client not configured")
		return
	}

	var model releaseArtifactTypesDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	artifactTypes, err := d.client.ReleaseReadsClient.GetArtifactTypes(ctx, releasereads.GetArtifactTypesArgs{Project: &projectID})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading release artifact types (project: %s): %+v", projectID, err))
		return
	}

	model.ID = releaseReadsStringValue(projectID)
	model.ArtifactTypes = flattenReleaseArtifactTypes(artifactTypes)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

func flattenReleaseArtifactTypes(in *[]releaseapi.ArtifactTypeDefinition) []releaseArtifactTypesItemModel {
	out := make([]releaseArtifactTypesItemModel, 0)
	if in == nil {
		return out
	}
	for _, a := range *in {
		item := releaseArtifactTypesItemModel{
			Name:                             releaseReadsStringPtr(a.Name),
			DisplayName:                      releaseReadsStringPtr(a.DisplayName),
			EndpointTypeID:                   releaseReadsStringPtr(a.EndpointTypeId),
			ArtifactType:                     releaseReadsStringPtr(a.ArtifactType),
			UniqueSourceIdentifier:           releaseReadsStringPtr(a.UniqueSourceIdentifier),
			IsCommitsTraceabilitySupported:   releaseReadsBoolPtr(a.IsCommitsTraceabilitySupported),
			IsWorkitemsTraceabilitySupported: releaseReadsBoolPtr(a.IsWorkitemsTraceabilitySupported),
			IsTriggerSupported:               releaseReadsBoolPtr(nil),
			InputDescriptors:                 make([]releaseArtifactTypesInputModel, 0),
		}
		if a.ArtifactTriggerConfiguration != nil {
			item.IsTriggerSupported = releaseReadsBoolPtr(a.ArtifactTriggerConfiguration.IsTriggerSupported)
		}
		if a.InputDescriptors != nil {
			for _, in := range *a.InputDescriptors {
				item.InputDescriptors = append(item.InputDescriptors, flattenReleaseArtifactInput(in))
			}
		}
		out = append(out, item)
	}
	return out
}

func flattenReleaseArtifactInput(in forminput.InputDescriptor) releaseArtifactTypesInputModel {
	m := releaseArtifactTypesInputModel{
		ID:                releaseReadsStringPtr(in.Id),
		Name:              releaseReadsStringPtr(in.Name),
		Description:       releaseReadsStringPtr(in.Description),
		InputMode:         types.StringNull(),
		IsConfidential:    releaseReadsBoolPtr(in.IsConfidential),
		GroupName:         releaseReadsStringPtr(in.GroupName),
		ValueHint:         releaseReadsStringPtr(in.ValueHint),
		DataType:          types.StringNull(),
		IsRequired:        types.BoolNull(),
		DependencyInputID: make([]string, 0),
	}
	if in.InputMode != nil {
		m.InputMode = types.StringValue(string(*in.InputMode))
	}
	if in.Validation != nil {
		if in.Validation.DataType != nil {
			m.DataType = types.StringValue(string(*in.Validation.DataType))
		}
		m.IsRequired = releaseReadsBoolPtr(in.Validation.IsRequired)
	}
	if in.DependencyInputIds != nil {
		m.DependencyInputID = append(m.DependencyInputID, *in.DependencyInputIds...)
	}
	return m
}
