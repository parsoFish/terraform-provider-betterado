package release

import (
	"context"
	"fmt"
	"maps"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = &releaseManualInterventionsDataSource{}
	_ datasource.DataSourceWithConfigure = &releaseManualInterventionsDataSource{}
)

// releaseManualInterventionsDataSource is the data source betterado_release_manual_interventions:
// the manual interventions of one release.
type releaseManualInterventionsDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseManualInterventionsDataSource returns a new framework data source for
// betterado_release_manual_interventions.
func NewReleaseManualInterventionsDataSource() datasource.DataSource {
	return &releaseManualInterventionsDataSource{}
}

type releaseManualInterventionsDataModel struct {
	ID                  types.String                     `tfsdk:"id"`
	ProjectID           types.String                     `tfsdk:"project_id"`
	ReleaseID           types.Int64                      `tfsdk:"release_id"`
	ManualInterventions []releaseManualInterventionModel `tfsdk:"manual_interventions"`
}

func (d *releaseManualInterventionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_manual_interventions"
}

func (d *releaseManualInterventionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	nested := releaseManualInterventionComputedAttributes()
	maps.Copy(nested, map[string]schema.Attribute{"id": releaseRuntimeComputedInt64("The ID of the manual intervention.")})
	resp.Schema = schema.Schema{
		Description: "Reads the manual interventions of a release from Azure DevOps. The list is empty for a release " +
			"that raised none.",
		Attributes: map[string]schema.Attribute{
			"id":         releaseRuntimeIDAttribute(),
			"project_id": releaseRuntimeProjectIDAttribute(),
			"release_id": releaseRuntimeRequiredIDAttribute("The numeric ID of the release."),
			"manual_interventions": schema.ListNestedAttribute{
				Computed:     true,
				Description:  "The manual interventions of the release, in the order the service returns them.",
				NestedObject: schema.NestedAttributeObject{Attributes: nested},
			},
		},
	}
}

func (d *releaseManualInterventionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := releaseRuntimeConfigure(req.ProviderData, &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *releaseManualInterventionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil || d.client.ReleaseClient == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_manual_interventions data source Read: provider client not configured")
		return
	}

	var model releaseManualInterventionsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	releaseID := int(model.ReleaseID.ValueInt64())
	interventions, err := d.client.ReleaseClient.GetManualInterventions(ctx, releaseapi.GetManualInterventionsArgs{
		Project:   &projectID,
		ReleaseId: &releaseID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading the manual interventions of release %d (project: %s): %+v", releaseID, projectID, err))
		return
	}

	items := make([]releaseManualInterventionModel, 0)
	if interventions != nil {
		for _, mi := range *interventions {
			items = append(items, releaseManualInterventionFlatten(mi))
		}
	}

	model.ManualInterventions = items
	model.ID = types.StringValue(fmt.Sprintf("release-manual-interventions-%s-%d", projectID, releaseID))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
