package build

import (
	"context"
	"fmt"
	"strconv"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/build"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"

	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = &BuildRetentionLeaseDataSource{}
	_ datasource.DataSourceWithConfigure        = &BuildRetentionLeaseDataSource{}
	_ datasource.DataSourceWithConfigValidators = &BuildRetentionLeaseDataSource{}
)

// BuildRetentionLeaseDataSource is the framework data source for betterado_build_retention_lease.
// It finds retention leases by lease ID, by build, by owner, or by user.
type BuildRetentionLeaseDataSource struct {
	client *client.AggregatedClient
}

// NewBuildRetentionLeaseDataSource returns a new framework datasource.DataSource for betterado_build_retention_lease.
func NewBuildRetentionLeaseDataSource() datasource.DataSource {
	return &BuildRetentionLeaseDataSource{}
}

type buildRetentionLeaseDataSourceModel struct {
	ID           types.String                  `tfsdk:"id"`
	ProjectID    types.String                  `tfsdk:"project_id"`
	LeaseID      types.Int64                   `tfsdk:"lease_id"`
	BuildID      types.Int64                   `tfsdk:"build_id"`
	OwnerID      types.String                  `tfsdk:"owner_id"`
	UserID       types.String                  `tfsdk:"user_id"`
	DefinitionID types.Int64                   `tfsdk:"definition_id"`
	RunID        types.Int64                   `tfsdk:"run_id"`
	Leases       []buildRetentionLeaseListItem `tfsdk:"leases"`
}

type buildRetentionLeaseListItem struct {
	LeaseID         types.Int64  `tfsdk:"lease_id"`
	OwnerID         types.String `tfsdk:"owner_id"`
	RunID           types.Int64  `tfsdk:"run_id"`
	DefinitionID    types.Int64  `tfsdk:"definition_id"`
	ProtectPipeline types.Bool   `tfsdk:"protect_pipeline"`
	CreatedOn       types.String `tfsdk:"created_on"`
	ValidUntil      types.String `tfsdk:"valid_until"`
}

func (d *BuildRetentionLeaseDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_build_retention_lease"
}

func (d *BuildRetentionLeaseDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Finds retention leases of a project: one lease by `lease_id`, the leases protecting a build (`build_id`), " +
			"the leases of an owner (`owner_id`), or the leases of a user (`user_id`). Set exactly one of those four.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "`<project_id>/` followed by the lookup used: `lease/<id>`, `build/<id>`, `owner/<owner>` or `user/<id>`.",
			},
			"project_id": schema.StringAttribute{
				Required:    true,
				Description: "The ID or name of the project.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"lease_id": schema.Int64Attribute{
				Optional:    true,
				Description: "Returns the lease with this ID. A lease that does not exist is an error.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"build_id": schema.Int64Attribute{
				Optional:    true,
				Description: "Returns every lease that applies to this build (run).",
				Validators: []validator.Int64{
					int64validator.AtLeast(1),
					int64validator.ConflictsWith(path.MatchRoot("definition_id"), path.MatchRoot("run_id")),
				},
			},
			"owner_id": schema.StringAttribute{
				Optional:    true,
				Description: "Returns the leases owned by this owner string. May be narrowed with `definition_id` and `run_id`.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"user_id": schema.StringAttribute{
				Optional:    true,
				Description: "Returns the leases owned by the user with this ID (a UUID). May be narrowed with `definition_id` and `run_id`.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"definition_id": schema.Int64Attribute{
				Optional:    true,
				Description: "Limits an `owner_id` or `user_id` lookup to one pipeline.",
				Validators:  []validator.Int64{int64validator.AtLeast(1)},
			},
			"run_id": schema.Int64Attribute{
				Optional:    true,
				Description: "Limits an `owner_id` or `user_id` lookup to one run. Requires `definition_id`.",
				Validators: []validator.Int64{
					int64validator.AtLeast(1),
					int64validator.AlsoRequires(path.MatchRoot("definition_id")),
				},
			},
			"leases": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The leases found, empty when there are none.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"lease_id":         schema.Int64Attribute{Computed: true, Description: "The ID of the lease."},
						"owner_id":         schema.StringAttribute{Computed: true, Description: "The owner string of the lease."},
						"run_id":           schema.Int64Attribute{Computed: true, Description: "The ID of the protected run."},
						"definition_id":    schema.Int64Attribute{Computed: true, Description: "The ID of the pipeline the run belongs to."},
						"protect_pipeline": schema.BoolAttribute{Computed: true, Description: "Whether the lease also protects the pipeline."},
						"created_on":       schema.StringAttribute{Computed: true, Description: "When the lease was created (RFC 3339)."},
						"valid_until":      schema.StringAttribute{Computed: true, Description: "The last day the lease is valid (RFC 3339)."},
					},
				},
			},
		},
	}
}

func (d *BuildRetentionLeaseDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	selectors := []path.Expression{
		path.MatchRoot("lease_id"), path.MatchRoot("build_id"), path.MatchRoot("owner_id"), path.MatchRoot("user_id"),
	}
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(selectors...),
		datasourcevalidator.Conflicting(path.MatchRoot("lease_id"), path.MatchRoot("definition_id")),
		datasourcevalidator.Conflicting(path.MatchRoot("lease_id"), path.MatchRoot("run_id")),
	}
}

func (d *BuildRetentionLeaseDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Provider Data",
			fmt.Sprintf("betterado_build_retention_lease: expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = c
}

func (d *BuildRetentionLeaseDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_build_retention_lease Read: provider client not configured")
		return
	}
	var model buildRetentionLeaseDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	leases, lookup, err := d.find(ctx, model)
	if err != nil {
		resp.Diagnostics.AddError("Error reading build retention leases", err.Error())
		return
	}
	model.ID = types.StringValue(model.ProjectID.ValueString() + "/" + lookup)
	model.Leases = buildRetentionLeaseFlattenList(leases)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// find runs the lookup the configuration selects and returns the leases with a label for the id.
func (d *BuildRetentionLeaseDataSource) find(ctx context.Context, m buildRetentionLeaseDataSourceModel) ([]build.RetentionLease, string, error) {
	project := converter.String(m.ProjectID.ValueString())
	optInt := func(v types.Int64) *int {
		if v.IsNull() {
			return nil
		}
		return converter.Int(int(v.ValueInt64()))
	}
	bc := d.client.BuildClient

	switch {
	case !m.LeaseID.IsNull():
		id := int(m.LeaseID.ValueInt64())
		one, err := bc.GetRetentionLease(ctx, build.GetRetentionLeaseArgs{Project: project, LeaseId: converter.Int(id)})
		if err != nil {
			if utils.ResponseWasNotFound(err) || buildRetentionLeaseServiceMissing(err) {
				return nil, "", fmt.Errorf("project %q has no retention lease %d: %w", m.ProjectID.ValueString(), id, err)
			}
			return nil, "", err
		}
		if one == nil {
			return nil, "", fmt.Errorf("the API returned no lease %d", id)
		}
		return []build.RetentionLease{*one}, "lease/" + strconv.Itoa(id), nil

	case !m.BuildID.IsNull():
		id := int(m.BuildID.ValueInt64())
		list, err := bc.GetRetentionLeasesForBuild(ctx, build.GetRetentionLeasesForBuildArgs{Project: project, BuildId: converter.Int(id)})
		return derefLeases(list), "build/" + strconv.Itoa(id), err

	case !m.UserID.IsNull():
		user, err := uuid.Parse(m.UserID.ValueString())
		if err != nil {
			return nil, "", fmt.Errorf("user_id is not a UUID: %w", err)
		}
		list, err := bc.GetRetentionLeasesByUserId(ctx, build.GetRetentionLeasesByUserIdArgs{
			Project: project, UserOwnerId: &user, DefinitionId: optInt(m.DefinitionID), RunId: optInt(m.RunID),
		})
		return derefLeases(list), "user/" + user.String(), err

	default:
		owner := m.OwnerID.ValueString()
		if !m.DefinitionID.IsNull() && !m.RunID.IsNull() {
			list, err := bc.GetRetentionLeasesByMinimalRetentionLeases(ctx, build.GetRetentionLeasesByMinimalRetentionLeasesArgs{
				Project: project,
				LeasesToFetch: &[]build.MinimalRetentionLease{{
					OwnerId: converter.String(owner), DefinitionId: optInt(m.DefinitionID), RunId: optInt(m.RunID),
				}},
			})
			return derefLeases(list), "owner/" + owner, err
		}
		list, err := bc.GetRetentionLeasesByOwnerId(ctx, build.GetRetentionLeasesByOwnerIdArgs{
			Project: project, OwnerId: converter.String(owner), DefinitionId: optInt(m.DefinitionID), RunId: optInt(m.RunID),
		})
		return derefLeases(list), "owner/" + owner, err
	}
}

func derefLeases(list *[]build.RetentionLease) []build.RetentionLease {
	if list == nil {
		return nil
	}
	return *list
}

// buildRetentionLeaseFlattenList maps API leases to rows; the result is never nil.
func buildRetentionLeaseFlattenList(leases []build.RetentionLease) []buildRetentionLeaseListItem {
	rows := make([]buildRetentionLeaseListItem, 0, len(leases))
	for _, l := range leases {
		row := buildRetentionLeaseListItem{
			LeaseID:         types.Int64Null(),
			OwnerID:         types.StringPointerValue(l.OwnerId),
			RunID:           types.Int64Null(),
			DefinitionID:    types.Int64Null(),
			ProtectPipeline: types.BoolValue(l.ProtectPipeline != nil && *l.ProtectPipeline),
			CreatedOn:       buildRetentionLeaseTime(l.CreatedOn),
			ValidUntil:      buildRetentionLeaseTime(l.ValidUntil),
		}
		if l.LeaseId != nil {
			row.LeaseID = types.Int64Value(int64(*l.LeaseId))
		}
		if l.RunId != nil {
			row.RunID = types.Int64Value(int64(*l.RunId))
		}
		if l.DefinitionId != nil {
			row.DefinitionID = types.Int64Value(int64(*l.DefinitionId))
		}
		rows = append(rows, row)
	}
	return rows
}
