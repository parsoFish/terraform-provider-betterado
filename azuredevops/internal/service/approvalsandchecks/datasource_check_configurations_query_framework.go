package approvalsandchecks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/pipelineschecksextras"
)

var (
	_ datasource.DataSource              = (*CheckConfigurationsQueryDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*CheckConfigurationsQueryDataSource)(nil)
)

// CheckConfigurationsQueryDataSource lists the checks configured on several resources at once.
type CheckConfigurationsQueryDataSource struct {
	client *client.AggregatedClient
}

func NewCheckConfigurationsQueryDataSource() datasource.DataSource {
	return &CheckConfigurationsQueryDataSource{}
}

func (d *CheckConfigurationsQueryDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_check_configurations_query"
}

func (d *CheckConfigurationsQueryDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := checkConfigDataClient(req, resp); agg != nil {
		d.client = agg
	}
}

func (d *CheckConfigurationsQueryDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the check configurations (of any type) configured on several resources in one call. Each check reports the resource it belongs to.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "A synthetic id derived from the project and the queried resources."},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The id or name of the project.",
				Validators:  checkConfigNotBlankValidators(),
			},
			"resources": schema.ListNestedAttribute{
				Required:    true,
				Description: "The resources to query.",
				Validators:  []validator.List{listvalidator.SizeAtLeast(1)},
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id": schema.StringAttribute{
							Required:    true,
							Description: "The id of the resource. For a repository it is `<project id>.<repository id>`.",
							Validators:  checkConfigNotBlankValidators(),
						},
						"type": schema.StringAttribute{
							Required:    true,
							Description: "The type of the resource: endpoint, environment, queue, repository, securefile or variablegroup.",
							Validators:  checkConfigNotBlankValidators(),
						},
					},
				},
			},
			"checks": checkConfigListAttribute(),
		},
	}
}

type checkConfigurationsQueryResource struct {
	ID   types.String `tfsdk:"id"`
	Type types.String `tfsdk:"type"`
}

// checkConfigurationsQueryDataModel is the state of betterado_check_configurations_query.
type checkConfigurationsQueryDataModel struct {
	ID        types.String                       `tfsdk:"id"`
	ProjectID types.String                       `tfsdk:"project_id"`
	Resources []checkConfigurationsQueryResource `tfsdk:"resources"`
	Checks    types.List                         `tfsdk:"checks"`
}

func (d *CheckConfigurationsQueryDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model checkConfigurationsQueryDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}
	projectID := model.ProjectID.ValueString()

	asked := make([]pipelineschecksextras.Resource, 0, len(model.Resources))
	keys := make([]string, 0, len(model.Resources))
	for i := range model.Resources {
		id, kind := model.Resources[i].ID.ValueString(), model.Resources[i].Type.ValueString()
		asked = append(asked, pipelineschecksextras.Resource{Id: &id, Type: &kind})
		keys = append(keys, kind+"/"+id)
	}
	expand := pipelineschecksextras.CheckConfigurationExpandParameterValues.Settings
	checks, err := d.client.PipelinesChecksClientExtras.QueryCheckConfigurationsOnResources(d.client.Ctx, pipelineschecksextras.QueryCheckConfigurationsOnResourcesArgs{
		Project: &projectID, Resources: &asked, Expand: &expand,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error querying check configurations", err.Error())
		return
	}
	var found []pipelineschecksextras.CheckConfiguration
	if checks != nil {
		found = *checks
	}
	list, err := flattenCheckConfigList(found)
	if err != nil {
		resp.Diagnostics.AddError("Error flattening check configurations", err.Error())
		return
	}
	sum := sha256.Sum256([]byte(strings.Join(keys, "\n")))
	model.ID = types.StringValue(fmt.Sprintf("%s/%s", projectID, hex.EncodeToString(sum[:8])))
	model.Checks = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
