package core

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"fmt"
	"regexp"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/projectproperties"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*ProjectPropertiesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ProjectPropertiesDataSource)(nil)
)

// projectPropertiesBatchSize is the number of project ids sent per request to the bulk
// properties route; the ids travel in the query string.
const projectPropertiesBatchSize = 50

// ProjectPropertiesDataSource is the terraform-plugin-framework implementation of
// data.betterado_project_properties: the properties of several projects in one read.
// ProjectPropertiesDataSource is the terraform-plugin-framework implementation of
// the betterado_project_properties data source.
type ProjectPropertiesDataSource struct {
	client *client.AggregatedClient
}

// NewProjectPropertiesDataSource returns a new datasource.DataSource for
// data.betterado_project_properties.
// NewProjectPropertiesDataSource returns a new datasource.DataSource.
func NewProjectPropertiesDataSource() datasource.DataSource {
	return &ProjectPropertiesDataSource{}
}

// projectPropertiesDataModel is the Terraform state model for data.betterado_project_properties.
type projectPropertiesDataModel struct {
	ID         types.String `tfsdk:"id"`
	ProjectIDs types.Set    `tfsdk:"project_ids"`
	Keys       types.List   `tfsdk:"keys"`
	Projects   types.Map    `tfsdk:"projects"`
}

// projectPropertiesEntryModel holds the properties of one project.
type projectPropertiesEntryModel struct {
	Properties types.Map `tfsdk:"properties"`
}

var projectPropertiesEntryAttrTypes = map[string]attr.Type{
	"properties": types.MapType{ElemType: types.StringType},
}

// ── Metadata ──────────────────────────────────────────────────────────────────

// projectPropertiesDataSourceModel is the Terraform state model for the betterado_project_properties data source.
type projectPropertiesDataSourceModel struct {
	ID         types.String `tfsdk:"id"`
	ProjectID  types.String `tfsdk:"project_id"`
	Keys       types.Set    `tfsdk:"keys"`
	Properties types.Map    `tfsdk:"properties"`
}

func (d *ProjectPropertiesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_project_properties"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (d *ProjectPropertiesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the properties (key/value pairs) of one or more projects in a single call.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed: true,
			},
			"project_ids": schema.SetAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: "The ids of the projects to read the properties of. A project that does not exist is an error.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.RegexMatches(projectIDPattern, "must be a project id (a UUID)")),
				},
			},
			"keys": schema.ListAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Property names to return; the wildcards `?` and `*` are supported. When omitted every property is returned.",
				Validators: []validator.List{
					listvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
				},
			},
			"projects": schema.MapNestedAttribute{
				Computed:    true,
				Description: "The properties of each project, keyed by project id. A project with no matching property has an empty map.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"properties": schema.MapAttribute{
							Computed:    true,
							ElementType: types.StringType,
							Description: "The project's properties, by name.",
						},
					},
				},
func (d *ProjectPropertiesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Use this data source to read the properties of an Azure DevOps project: the process template, " +
			"source-control flags, team count and default team set by the service, project tags and custom properties.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The UUID of the project.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The UUID of the project.",
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`),
						"must be a valid UUID",
					),
				},
			},
			"keys": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Property names to read; `*` and `?` wildcards are supported. All properties are read when unset.",
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
				},
			},
			"properties": schema.MapAttribute{
				Computed:    true,
				ElementType: types.StringType,
				Description: "Map of property name to value. Non-string values are rendered as text.",
			},
		},
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (d *ProjectPropertiesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

// ── Read ──────────────────────────────────────────────────────────────────────

func (d *ProjectPropertiesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model projectPropertiesDataModel
func (d *ProjectPropertiesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model projectPropertiesDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var rawIDs []string
	resp.Diagnostics.Append(model.ProjectIDs.ElementsAs(ctx, &rawIDs, false)...)
	var keys []string
	if !model.Keys.IsNull() && !model.Keys.IsUnknown() {
		resp.Diagnostics.Append(model.Keys.ElementsAs(ctx, &keys, false)...)
	}
	if resp.Diagnostics.HasError() {
		return
	}

	ids, err := projectPropertiesParseIDs(rawIDs)
	if err != nil {
		resp.Diagnostics.AddError("invalid project_ids", err.Error())
		return
	}

	found, err := projectPropertiesFetch(ctx, d.client, ids, keys)
	if err != nil {
		resp.Diagnostics.AddError("reading project properties", fmt.Sprintf("Error reading the properties of %d project(s): %v", len(ids), err))
		return
	}

	entries := make(map[string]attr.Value, len(ids))
	for _, id := range ids {
		props := found[id]
		if props == nil {
			props = map[string]string{}
		}
		propsVal, diags := types.MapValueFrom(ctx, types.StringType, props)
		resp.Diagnostics.Append(diags...)
		entry, diags := types.ObjectValueFrom(ctx, projectPropertiesEntryAttrTypes, projectPropertiesEntryModel{Properties: propsVal})
		resp.Diagnostics.Append(diags...)
		entries[id.String()] = entry
	}
	if resp.Diagnostics.HasError() {
		return
	}
	projects, diags := types.MapValue(types.ObjectType{AttrTypes: projectPropertiesEntryAttrTypes}, entries)
	projectID, err := uuid.Parse(model.ProjectID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("parsing project_id", err.Error())
		return
	}

	args := adocore.GetProjectPropertiesArgs{ProjectId: &projectID}
	if !model.Keys.IsNull() && !model.Keys.IsUnknown() {
		var keys []string
		resp.Diagnostics.Append(model.Keys.ElementsAs(ctx, &keys, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		args.Keys = &keys
	}

	props, err := d.client.CoreClient.GetProjectProperties(d.client.Ctx, args)
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("project not found", fmt.Sprintf("project %s does not exist", projectID))
			return
		}
		resp.Diagnostics.AddError("reading project properties", err.Error())
		return
	}

	values, diags := types.MapValueFrom(ctx, types.StringType, projectPropertiesToMap(props))
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.Projects = projects
	model.ID = types.StringValue(projectPropertiesDataSourceID(ids, keys))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// projectPropertiesParseIDs parses the configured ids, drops duplicates (ids differing
// only in case are the same project) and returns them sorted, so the requests are
// deterministic.
func projectPropertiesParseIDs(raw []string) ([]uuid.UUID, error) {
	seen := make(map[uuid.UUID]struct{}, len(raw))
	ids := make([]uuid.UUID, 0, len(raw))
	for _, r := range raw {
		id, err := uuid.Parse(r)
		if err != nil {
			return nil, fmt.Errorf("%q is not a project id: %w", r, err)
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	return ids, nil
}

// projectPropertiesFetch reads the properties of the given projects, in batches, and
// returns them by project id. A project the service does not return is absent from the
// result; a project the service rejects is an error.
func projectPropertiesFetch(ctx context.Context, agg *client.AggregatedClient, ids []uuid.UUID, keys []string) (map[uuid.UUID]map[string]string, error) {
	result := make(map[uuid.UUID]map[string]string, len(ids))
	for start := 0; start < len(ids); start += projectPropertiesBatchSize {
		batch := ids[start:min(start+projectPropertiesBatchSize, len(ids))]
		args := &projectproperties.GetProjectsPropertiesArgs{ProjectIds: &batch}
		if len(keys) > 0 {
			args.Properties = &keys
		}
		page, err := agg.ProjectPropertiesClient.GetProjectsProperties(ctx, args)
		if err != nil {
			return nil, err
		}
		if page == nil {
			continue
		}
		for _, entry := range *page {
			if entry.ProjectId == nil {
				continue
			}
			props, err := projectPropertiesFlatten(entry)
			if err != nil {
				return nil, fmt.Errorf("project %s: %w", entry.ProjectId, err)
			}
			result[*entry.ProjectId] = props
		}
	}
	return result, nil
}

// projectPropertiesFlatten turns the service's name/value list into a map. A value that
// is not text is rendered as JSON; a null value is the empty string.
func projectPropertiesFlatten(entry adocore.ProjectProperties) (map[string]string, error) {
	props := map[string]string{}
	if entry.Properties == nil {
		return props, nil
	}
	for _, p := range *entry.Properties {
		if p.Name == nil {
			continue
		}
		switch v := p.Value.(type) {
		case nil:
			props[*p.Name] = ""
		case string:
			props[*p.Name] = v
		default:
			encoded, err := json.Marshal(v)
			if err != nil {
				return nil, fmt.Errorf("property %q: %w", *p.Name, err)
			}
			props[*p.Name] = string(encoded)
		}
	}
	return props, nil
}

// projectPropertiesDataSourceID derives a stable id from the request.
func projectPropertiesDataSourceID(ids []uuid.UUID, keys []string) string {
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, id.String())
	}
	h := sha1.New()
	_, _ = h.Write([]byte(strings.Join(parts, "-") + "#" + strings.Join(keys, "-")))
	return "project-properties#" + base64.URLEncoding.EncodeToString(h.Sum(nil))
}
	model.ID = types.StringValue(projectID.String())
	model.Properties = values
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}
