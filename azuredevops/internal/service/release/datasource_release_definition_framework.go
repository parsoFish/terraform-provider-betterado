package release

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	releaseapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/release"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Ensure interface compliance.
var _ datasource.DataSource = &releaseDefinitionDataSource{}

// releaseDefinitionDataSource is the terraform-plugin-framework data source for
// betterado_release_definition.
type releaseDefinitionDataSource struct {
	client *client.AggregatedClient
}

// NewReleaseDefinitionDataSource returns a new framework data source for betterado_release_definition.
func NewReleaseDefinitionDataSource() datasource.DataSource {
	return &releaseDefinitionDataSource{}
}

// releaseDefinitionDataModel is the tfsdk model for the data source: the lookup keys, then the release definition as
// the resource holds it (minus the resource's delete-time force_delete flag).
type releaseDefinitionDataModel struct {
	ID                  types.String `tfsdk:"id"`
	ProjectID           types.String `tfsdk:"project_id"`
	ReleaseDefinitionID types.Int64  `tfsdk:"release_definition_id"`
	Name                types.String `tfsdk:"name"`
	Path                types.String `tfsdk:"path"`
	Description         types.String `tfsdk:"description"`
	ReleaseNameFormat   types.String `tfsdk:"release_name_format"`
	Tags                types.Set    `tfsdk:"tags"`
	Revision            types.Int64  `tfsdk:"revision"`
	Stages              types.List   `tfsdk:"stages"`
	Variables           types.Map    `tfsdk:"variables"`
	VariableGroups      types.List   `tfsdk:"variable_groups"`
	Artifact            types.List   `tfsdk:"artifact"`
	Triggers            types.List   `tfsdk:"triggers"`
	Comment             types.String `tfsdk:"comment"`
	IsDisabled          types.Bool   `tfsdk:"is_disabled"`
	Properties          types.Map    `tfsdk:"properties"`
	CreatedBy           types.Object `tfsdk:"created_by"`
	CreatedOn           types.String `tfsdk:"created_on"`
	ModifiedBy          types.Object `tfsdk:"modified_by"`
	ModifiedOn          types.String `tfsdk:"modified_on"`
	IsDeleted           types.Bool   `tfsdk:"is_deleted"`
	LastReleaseID       types.Int64  `tfsdk:"last_release_id"`
	Source              types.String `tfsdk:"source"`
}

func (d *releaseDefinitionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_release_definition"
}

func (d *releaseDefinitionDataSource) Schema(ctx context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs, err := releaseDefinitionDataSourceAttributes(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Schema error", fmt.Sprintf("building the betterado_release_definition data source schema: %s", err))
		return
	}
	resp.Schema = schema.Schema{
		Description: "Reads a release definition from an Azure DevOps project, by its id or by its name (optionally within a folder).",
		Attributes:  attrs,
	}
}

func (d *releaseDefinitionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *releaseDefinitionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_release_definition data source Read: provider client not configured")
		return
	}

	var model releaseDefinitionDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	projectID := model.ProjectID.ValueString()
	byID := !model.ReleaseDefinitionID.IsNull() && !model.ReleaseDefinitionID.IsUnknown()
	defID, err := d.releaseDefinitionDataSourceID(&model, projectID)
	if err != nil {
		resp.Diagnostics.AddError("Lookup error", err.Error())
		return
	}

	def, err := d.client.ReleaseClient.GetReleaseDefinition(d.client.Ctx, releaseapi.GetReleaseDefinitionArgs{
		Project:      &projectID,
		DefinitionId: &defID,
	})
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Not found", fmt.Sprintf("release definition with ID %d not found in project %s", defID, projectID))
			return
		}
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("reading release definition (ID: %d): %+v", defID, err))
		return
	}
	// The path of a lookup by id is the one the definition has; a configured path that is another folder is a mistake.
	if byID && !model.Path.IsNull() && !model.Path.IsUnknown() {
		if def.Path != nil && !releaseDefinitionSamePath(*def.Path, model.Path.ValueString()) {
			resp.Diagnostics.AddError("Path mismatch", fmt.Sprintf("release definition %d is in folder %q, not %q", defID, *def.Path, model.Path.ValueString()))
			return
		}
	}

	var read releaseDefinitionModel
	read.Stages = types.ListNull(types.ObjectType{AttrTypes: stageAttrTypes})
	read.Variables = types.MapNull(types.ObjectType{AttrTypes: variableValueAttrTypes})
	read.Properties = types.MapNull(types.StringType)
	read.Tags = types.SetNull(types.StringType)
	resp.Diagnostics.Append(flattenReleaseDefinitionFramework(ctx, def, projectID, &read)...)
	// The definition does not carry its tags: they live on their own route.
	tags, err := releaseDefinitionReadTags(d.client.Ctx, d.client.ReleaseClient, projectID, defID)
	if err != nil {
		resp.Diagnostics.AddError("Tags error", err.Error())
		return
	}
	tagSet, diags := releaseDefinitionTagSet(tags)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	read.Tags = tagSet

	out := releaseDefinitionDataModelFromResource(&read)
	out.ProjectID = types.StringValue(projectID)
	out.ReleaseDefinitionID = types.Int64Value(int64(defID))
	out.ID = types.StringValue(strconv.Itoa(defID))
	resp.Diagnostics.Append(resp.State.Set(ctx, &out)...)
}

// releaseDefinitionDataSourceID resolves the definition the data source reads: the configured id, or the one definition
// of the configured name (in the configured folder, when one is given).
func (d *releaseDefinitionDataSource) releaseDefinitionDataSourceID(model *releaseDefinitionDataModel, projectID string) (int, error) {
	if !model.ReleaseDefinitionID.IsNull() && !model.ReleaseDefinitionID.IsUnknown() {
		return int(model.ReleaseDefinitionID.ValueInt64()), nil
	}
	if model.Name.IsNull() || model.Name.IsUnknown() || model.Name.ValueString() == "" {
		return 0, fmt.Errorf("one of release_definition_id or name must be set")
	}
	name := model.Name.ValueString()
	path := ""
	if !model.Path.IsNull() && !model.Path.IsUnknown() {
		path = model.Path.ValueString()
	}
	matches, err := releaseDefinitionDataSourceFindByName(d.client.Ctx, d.client.ReleaseClient, projectID, name, path)
	if err != nil {
		return 0, err
	}
	where := ""
	if path != "" {
		where = fmt.Sprintf(" in folder %q", path)
	}
	switch len(matches) {
	case 0:
		return 0, fmt.Errorf("no release definition with name %q found in project %s%s", name, projectID, where)
	case 1:
		return matches[0], nil
	default:
		return 0, fmt.Errorf("multiple release definitions with name %q found in project %s%s; set path or release_definition_id to disambiguate", name, projectID, where)
	}
}

// releaseDefinitionDataSourceMaxPages bounds the pages read while looking a name up.
const releaseDefinitionDataSourceMaxPages = 1000

// releaseDefinitionDataSourceFindByName returns the ids of the definitions named exactly name (in the folder path when
// one is given), reading every page of the service's answer.
func releaseDefinitionDataSourceFindByName(ctx context.Context, rc releaseapi.Client, projectID, name, path string) ([]int, error) {
	args := releaseapi.GetReleaseDefinitionsArgs{
		Project:          &projectID,
		SearchText:       converter.String(name),
		IsExactNameMatch: converter.Bool(true),
	}
	if path != "" {
		args.Path = converter.String(path)
	}
	var ids []int
	for page := 0; page < releaseDefinitionDataSourceMaxPages; page++ {
		listResp, err := rc.GetReleaseDefinitions(ctx, args)
		if err != nil {
			return nil, fmt.Errorf("listing release definitions with name %q in project %s: %w", name, projectID, err)
		}
		if listResp == nil {
			return ids, nil
		}
		for _, rd := range listResp.Value {
			if rd.Id == nil || rd.Name == nil || *rd.Name != name {
				continue
			}
			if path != "" && (rd.Path == nil || !releaseDefinitionSamePath(*rd.Path, path)) {
				continue
			}
			ids = append(ids, *rd.Id)
		}
		if listResp.ContinuationToken == "" || (args.ContinuationToken != nil && *args.ContinuationToken == listResp.ContinuationToken) {
			return ids, nil
		}
		args.ContinuationToken = converter.String(listResp.ContinuationToken)
	}
	return nil, fmt.Errorf("listing release definitions with name %q in project %s: more than %d pages", name, projectID, releaseDefinitionDataSourceMaxPages)
}

// releaseDefinitionSamePath compares two folder paths the way the service does: a missing leading backslash and a
// trailing one do not matter.
func releaseDefinitionSamePath(a, b string) bool {
	norm := func(p string) string { return strings.Trim(strings.ReplaceAll(p, "/", `\`), `\`) }
	return norm(a) == norm(b)
}

// releaseDefinitionDataModelFromResource copies what the resource's flatten produced into the data source model.
func releaseDefinitionDataModelFromResource(r *releaseDefinitionModel) releaseDefinitionDataModel {
	return releaseDefinitionDataModel{
		Name:              r.Name,
		Path:              r.Path,
		Description:       r.Description,
		ReleaseNameFormat: r.ReleaseNameFormat,
		Tags:              r.Tags,
		Revision:          r.Revision,
		Stages:            r.Stages,
		Variables:         r.Variables,
		VariableGroups:    r.VariableGroups,
		Artifact:          r.Artifact,
		Triggers:          r.Triggers,
		Comment:           r.Comment,
		IsDisabled:        r.IsDisabled,
		Properties:        r.Properties,
		CreatedBy:         r.CreatedBy,
		CreatedOn:         r.CreatedOn,
		ModifiedBy:        r.ModifiedBy,
		ModifiedOn:        r.ModifiedOn,
		IsDeleted:         r.IsDeleted,
		LastReleaseID:     r.LastReleaseID,
		Source:            r.Source,
	}
}
