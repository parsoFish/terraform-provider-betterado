package wiki

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	azwiki "github.com/microsoft/azure-devops-go-api/azuredevops/v7/wiki"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = (*WikiDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*WikiDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*WikiDataSource)(nil)
)

// WikiDataSource is the terraform-plugin-framework implementation of the
// betterado_wiki data source.
type WikiDataSource struct {
	client *client.AggregatedClient
}

// NewWikiDataSource returns a new datasource.DataSource for betterado_wiki.
func NewWikiDataSource() datasource.DataSource {
	return &WikiDataSource{}
}

func (d *WikiDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_wiki"
}

func (d *WikiDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Looks up an existing wiki in a project by name or ID.",
		Attributes: map[string]schema.Attribute{
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID of the project that contains the wiki.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The wiki ID (a UUID). Exactly one of `id` and `name` must be set.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The wiki name. Exactly one of `id` and `name` must be set.",
				Validators:  []validator.String{nonBlankValidator()},
			},
			"type": schema.StringAttribute{
				Computed:    true,
				Description: "The wiki type: `projectWiki` or `codeWiki`.",
			},
			"repository_id": schema.StringAttribute{
				Computed:    true,
				Description: "The ID of the git repository backing the wiki.",
			},
			"mapped_path": schema.StringAttribute{
				Computed:    true,
				Description: "The folder of the repository that is shown as the wiki.",
			},
			"version": schema.StringAttribute{
				Computed:    true,
				Description: "The first published branch of the wiki.",
			},
			"versions": schema.ListAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Every published branch of the wiki.",
			},
			"remote_url": schema.StringAttribute{
				Computed:    true,
				Description: "The remote web URL of the wiki.",
			},
			"url": schema.StringAttribute{
				Computed:    true,
				Description: "The REST URL of the wiki.",
			},
			"is_disabled": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the repository backing the wiki is disabled.",
			},
			"properties": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Server-provided properties of the wiki.",
			},
		},
	}
}

func (d *WikiDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *WikiDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError(
			"Unexpected Provider Data",
			fmt.Sprintf("Expected *client.AggregatedClient, got: %T", req.ProviderData),
		)
		return
	}
	d.client = agg
}

func (d *WikiDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model wikiModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	identifier := model.ID.ValueString()
	if identifier == "" {
		identifier = model.Name.ValueString()
	}

	wikiResp, err := d.client.WikiClient.GetWiki(ctx, azwiki.GetWikiArgs{
		Project:        converter.String(model.ProjectID.ValueString()),
		WikiIdentifier: converter.String(identifier),
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Wiki not found",
				fmt.Sprintf("No wiki %q in project %q.", identifier, model.ProjectID.ValueString()))
			return
		}
		resp.Diagnostics.AddError("Error reading wiki", err.Error())
		return
	}
	if wikiResp == nil {
		resp.Diagnostics.AddError("Error reading wiki", "the API returned no wiki")
		return
	}

	// The configured project_id is kept verbatim so state matches config.
	projectID := model.ProjectID
	flattenWiki(wikiResp, &model)
	model.ProjectID = projectID

	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
