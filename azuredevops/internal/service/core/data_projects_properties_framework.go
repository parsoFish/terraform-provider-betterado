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
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	adocore "github.com/microsoft/azure-devops-go-api/azuredevops/v7/core"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/projectproperties"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*ProjectsPropertiesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ProjectsPropertiesDataSource)(nil)
)

// projectsPropertiesBatchSize is the number of project ids sent per request to the bulk
// properties route; the ids travel in the query string.
const projectsPropertiesBatchSize = 50

// ProjectsPropertiesDataSource is the terraform-plugin-framework implementation of
// data.betterado_projects_properties: the properties of several projects in one read.
type ProjectsPropertiesDataSource struct {
	client *client.AggregatedClient
}

// NewProjectsPropertiesDataSource returns a new datasource.DataSource for
// data.betterado_projects_properties.
func NewProjectsPropertiesDataSource() datasource.DataSource {
	return &ProjectsPropertiesDataSource{}
}

// projectsPropertiesDataModel is the Terraform state model for data.betterado_projects_properties.
type projectsPropertiesDataModel struct {
	ID         types.String `tfsdk:"id"`
	ProjectIDs types.Set    `tfsdk:"project_ids"`
	Keys       types.List   `tfsdk:"keys"`
	Projects   types.Map    `tfsdk:"projects"`
}

// projectsPropertiesEntryModel holds the properties of one project.
type projectsPropertiesEntryModel struct {
	Properties types.Map `tfsdk:"properties"`
}

var projectsPropertiesEntryAttrTypes = map[string]attr.Type{
	"properties": types.MapType{ElemType: types.StringType},
}

// ── Metadata ──────────────────────────────────────────────────────────────────

func (d *ProjectsPropertiesDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_projects_properties"
}

// ── Schema ────────────────────────────────────────────────────────────────────

func (d *ProjectsPropertiesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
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
					setvalidator.ValueStringsAre(validate.UUIDStringCanonical()),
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
			},
		},
	}
}

// ── Configure ─────────────────────────────────────────────────────────────────

func (d *ProjectsPropertiesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *ProjectsPropertiesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model projectsPropertiesDataModel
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

	ids, err := projectsPropertiesParseIDs(rawIDs)
	if err != nil {
		resp.Diagnostics.AddError("invalid project_ids", err.Error())
		return
	}

	found, err := projectsPropertiesFetch(ctx, d.client, ids, keys)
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
		entry, diags := types.ObjectValueFrom(ctx, projectsPropertiesEntryAttrTypes, projectsPropertiesEntryModel{Properties: propsVal})
		resp.Diagnostics.Append(diags...)
		entries[id.String()] = entry
	}
	if resp.Diagnostics.HasError() {
		return
	}
	projects, diags := types.MapValue(types.ObjectType{AttrTypes: projectsPropertiesEntryAttrTypes}, entries)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.Projects = projects
	model.ID = types.StringValue(projectsPropertiesDataSourceID(ids, keys))
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// projectsPropertiesParseIDs parses the configured ids, drops duplicates (ids differing
// only in case are the same project) and returns them sorted, so the requests are
// deterministic.
func projectsPropertiesParseIDs(raw []string) ([]uuid.UUID, error) {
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

// projectsPropertiesFetch reads the properties of the given projects, in batches, and
// returns them by project id. A project the service does not return is absent from the
// result; a project the service rejects is an error.
func projectsPropertiesFetch(ctx context.Context, agg *client.AggregatedClient, ids []uuid.UUID, keys []string) (map[uuid.UUID]map[string]string, error) {
	result := make(map[uuid.UUID]map[string]string, len(ids))
	for start := 0; start < len(ids); start += projectsPropertiesBatchSize {
		batch := ids[start:min(start+projectsPropertiesBatchSize, len(ids))]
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
			props, err := projectsPropertiesFlatten(entry)
			if err != nil {
				return nil, fmt.Errorf("project %s: %w", entry.ProjectId, err)
			}
			result[*entry.ProjectId] = props
		}
	}
	return result, nil
}

// projectsPropertiesFlatten turns the service's name/value list into a map. A value that
// is not text is rendered as JSON; a null value is the empty string.
func projectsPropertiesFlatten(entry adocore.ProjectProperties) (map[string]string, error) {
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

// projectsPropertiesDataSourceID derives a stable id from the request.
func projectsPropertiesDataSourceID(ids []uuid.UUID, keys []string) string {
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, id.String())
	}
	h := sha1.New()
	_, _ = h.Write([]byte(strings.Join(parts, "-") + "#" + strings.Join(keys, "-")))
	return "project-properties#" + base64.URLEncoding.EncodeToString(h.Sum(nil))
}
