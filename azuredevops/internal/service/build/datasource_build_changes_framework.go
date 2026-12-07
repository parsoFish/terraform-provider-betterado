package build

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// buildChangesMaxPages bounds the continuation-token loop of one build's change list.
const buildChangesMaxPages = 200

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = &BuildChangesDataSource{}
	_ datasource.DataSourceWithConfigure        = &BuildChangesDataSource{}
	_ datasource.DataSourceWithConfigValidators = &BuildChangesDataSource{}
)

// BuildChangesDataSource is the framework data source for betterado_build_changes. It reads the
// changes (commits or changesets) associated with one build, or the changes between two builds.
type BuildChangesDataSource struct {
	client *client.AggregatedClient
}

// NewBuildChangesDataSource returns a new framework datasource.DataSource for betterado_build_changes.
func NewBuildChangesDataSource() datasource.DataSource {
	return &BuildChangesDataSource{}
}

type buildChangesDataSourceModel struct {
	ID                  types.String            `tfsdk:"id"`
	ProjectID           types.String            `tfsdk:"project_id"`
	BuildID             types.Int64             `tfsdk:"build_id"`
	FromBuildID         types.Int64             `tfsdk:"from_build_id"`
	ToBuildID           types.Int64             `tfsdk:"to_build_id"`
	Top                 types.Int64             `tfsdk:"top"`
	IncludeSourceChange types.Bool              `tfsdk:"include_source_change"`
	Changes             []buildChangesChangeRow `tfsdk:"changes"`
}

type buildChangesChangeRow struct {
	ID               types.String `tfsdk:"id"`
	Message          types.String `tfsdk:"message"`
	MessageTruncated types.Bool   `tfsdk:"message_truncated"`
	Type             types.String `tfsdk:"type"`
	AuthorName       types.String `tfsdk:"author_display_name"`
	AuthorUniqueName types.String `tfsdk:"author_unique_name"`
	Pusher           types.String `tfsdk:"pusher"`
	Timestamp        types.String `tfsdk:"timestamp"`
	Location         types.String `tfsdk:"location"`
	DisplayURI       types.String `tfsdk:"display_uri"`
}

func (d *BuildChangesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_changes"
}

func (d *BuildChangesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the source changes (commits) that went into a build, or the changes between two builds. " +
			"Set `build_id`, or set both `from_build_id` and `to_build_id`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<project_id>/<build_id>`, or `<project_id>/<from_build_id>..<to_build_id>` for a range.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project the builds ran in.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"build_id": schema.Int64Attribute{
				Optional:    true,
				Description: "The ID of the build whose changes are read. Conflicts with `from_build_id` and `to_build_id`.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"from_build_id": schema.Int64Attribute{
				Optional:    true,
				Description: "The ID of the first build of a range. Requires `to_build_id`.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"to_build_id": schema.Int64Attribute{
				Optional:    true,
				Description: "The ID of the last build of a range. Requires `from_build_id`.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"top": schema.Int64Attribute{
				Optional:    true,
				Description: "The maximum number of changes to return. Without it every change is returned.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"include_source_change": schema.BoolAttribute{
				Optional:    true,
				Description: "Whether to include the changes of the source provider that the build did not record itself. Only with `build_id`.",
			},
			"changes": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The changes, empty when there are none.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"id":                  schema.StringAttribute{Computed: true, Description: "The change identifier: the commit SHA, or the changeset ID."},
						"message":             schema.StringAttribute{Computed: true, Description: "The commit message or changeset description."},
						"message_truncated":   schema.BoolAttribute{Computed: true, Description: "Whether `message` was truncated."},
						"type":                schema.StringAttribute{Computed: true, Description: "The change type, for example `TfsGit` or `commit`."},
						"author_display_name": schema.StringAttribute{Computed: true, Description: "The display name of the author."},
						"author_unique_name":  schema.StringAttribute{Computed: true, Description: "The unique name (sign-in address) of the author."},
						"pusher":              schema.StringAttribute{Computed: true, Description: "The person or process that pushed the change."},
						"timestamp":           schema.StringAttribute{Computed: true, Description: "When the change was made (RFC 3339)."},
						"location":            schema.StringAttribute{Computed: true, Description: "The link to the full representation of the change."},
						"display_uri":         schema.StringAttribute{Computed: true, Description: "The link to a user-friendly representation of the change."},
					},
				},
			},
		},
	}
}

func (d *BuildChangesDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.AtLeastOneOf(path.MatchRoot("build_id"), path.MatchRoot("from_build_id")),
		datasourcevalidator.Conflicting(path.MatchRoot("build_id"), path.MatchRoot("from_build_id")),
		datasourcevalidator.Conflicting(path.MatchRoot("build_id"), path.MatchRoot("to_build_id")),
		datasourcevalidator.RequiredTogether(path.MatchRoot("from_build_id"), path.MatchRoot("to_build_id")),
		datasourcevalidator.Conflicting(path.MatchRoot("include_source_change"), path.MatchRoot("from_build_id")),
	}
}

func (d *BuildChangesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("betterado_build_changes: expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *BuildChangesDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_changes Read: provider client not configured")
		return
	}
	var model buildChangesDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	project := model.ProjectID.ValueString()
	var top *int
	if !model.Top.IsNull() {
		top = converter.Int(int(model.Top.ValueInt64()))
	}

	var changes []build.Change
	var err error
	if !model.BuildID.IsNull() {
		model.ID = types.StringValue(fmt.Sprintf("%s/%d", project, model.BuildID.ValueInt64()))
		changes, err = d.readBuildChanges(ctx, project, int(model.BuildID.ValueInt64()), top, model.IncludeSourceChange)
	} else {
		model.ID = types.StringValue(fmt.Sprintf("%s/%d..%d", project, model.FromBuildID.ValueInt64(), model.ToBuildID.ValueInt64()))
		var list *[]build.Change
		list, err = d.client.BuildClient.GetChangesBetweenBuilds(ctx, build.GetChangesBetweenBuildsArgs{
			Project:     converter.String(project),
			FromBuildId: converter.Int(int(model.FromBuildID.ValueInt64())),
			ToBuildId:   converter.Int(int(model.ToBuildID.ValueInt64())),
			Top:         top,
		})
		if list != nil {
			changes = *list
		}
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading build changes", err.Error())
		return
	}

	model.Changes = buildChangesFlatten(changes)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// readBuildChanges reads the changes of one build, following the continuation token until the
// list is complete. An explicit `top` is a single page request: the caller asked for that many.
func (d *BuildChangesDataSource) readBuildChanges(ctx context.Context, project string, buildID int, top *int, includeSource types.Bool) ([]build.Change, error) {
	var all []build.Change
	var token *string
	for page := 0; page < buildChangesMaxPages; page++ {
		args := build.GetBuildChangesArgs{
			Project:           converter.String(project),
			BuildId:           converter.Int(buildID),
			Top:               top,
			ContinuationToken: token,
		}
		if !includeSource.IsNull() {
			args.IncludeSourceChange = converter.Bool(includeSource.ValueBool())
		}
		got, err := d.client.BuildClient.GetBuildChanges(ctx, args)
		if err != nil {
			return nil, err
		}
		if got == nil {
			return nil, fmt.Errorf("the API returned no change list for build %d", buildID)
		}
		all = append(all, got.Value...)
		if top != nil || got.ContinuationToken == "" {
			return all, nil
		}
		token = converter.String(got.ContinuationToken)
	}
	return nil, fmt.Errorf("build %d has more than %d pages of changes; set top to read fewer", buildID, buildChangesMaxPages)
}

// buildChangesFlatten maps API changes to schema rows. The result is never nil so an empty
// change list reads as an empty list.
func buildChangesFlatten(changes []build.Change) []buildChangesChangeRow {
	rows := make([]buildChangesChangeRow, 0, len(changes))
	for _, c := range changes {
		row := buildChangesChangeRow{
			ID:               types.StringPointerValue(c.Id),
			Message:          types.StringPointerValue(c.Message),
			MessageTruncated: types.BoolPointerValue(c.MessageTruncated),
			Type:             types.StringPointerValue(c.Type),
			AuthorName:       types.StringNull(),
			AuthorUniqueName: types.StringNull(),
			Pusher:           types.StringPointerValue(c.Pusher),
			Timestamp:        types.StringNull(),
			Location:         types.StringPointerValue(c.Location),
			DisplayURI:       types.StringPointerValue(c.DisplayUri),
		}
		if c.Author != nil {
			row.AuthorName = types.StringPointerValue(c.Author.DisplayName)
			row.AuthorUniqueName = types.StringPointerValue(c.Author.UniqueName)
		}
		if c.Timestamp != nil {
			row.Timestamp = types.StringValue(c.Timestamp.Time.UTC().Format(time.RFC3339))
		}
		rows = append(rows, row)
	}
	return rows
}
