package memberentitlementmanagement

import (
	"context"
	"regexp"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/entitlementreads"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*LicensingExtensionStatusDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*LicensingExtensionStatusDataSource)(nil)
)

// licensingExtensionStatusIDPattern accepts what one URL path segment can hold.
var licensingExtensionStatusIDPattern = regexp.MustCompile(`^[^/\s]+$`)

// LicensingExtensionStatusDataSource is the terraform-plugin-framework
// implementation of the betterado_licensing_extension_status data source.
type LicensingExtensionStatusDataSource struct {
	client *client.AggregatedClient
}

// NewLicensingExtensionStatusDataSource returns a new datasource.DataSource for betterado_licensing_extension_status.
func NewLicensingExtensionStatusDataSource() datasource.DataSource {
	return &LicensingExtensionStatusDataSource{}
}

// licensingExtensionStatusUserModel says whether the extension is assigned to one user.
type licensingExtensionStatusUserModel struct {
	UserID               types.String `tfsdk:"user_id"`
	AssignmentStatus     types.String `tfsdk:"assignment_status"`
	SourceCollectionName types.String `tfsdk:"source_collection_name"`
}

// licensingExtensionStatusDataModel is the Terraform state model of the data source.
type licensingExtensionStatusDataModel struct {
	ID          types.String                        `tfsdk:"id"`
	ExtensionID types.String                        `tfsdk:"extension_id"`
	Users       []licensingExtensionStatusUserModel `tfsdk:"users"`
}

func (d *LicensingExtensionStatusDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_licensing_extension_status"
}

func (d *LicensingExtensionStatusDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads, for one extension, whether it is assigned to each user of the organisation.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source: the extension id.",
			},
			"extension_id": schema.StringAttribute{
				Required:    true,
				Description: "Gallery id of the extension, \"<publisher>.<extension>\", for example ms.feed.",
				Validators: []validator.String{
					stringvalidator.LengthAtLeast(1),
					stringvalidator.RegexMatches(licensingExtensionStatusIDPattern, "must not contain a slash or whitespace"),
				},
			},
			"users": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The assignment status of the extension for each user, sorted by user id.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"user_id": schema.StringAttribute{
						Computed:    true,
						Description: "Id of the user.",
					},
					"assignment_status": schema.StringAttribute{
						Computed:    true,
						Description: "Whether the extension is assigned to the user, for example assigned, notAssigned or pending.",
					},
					"source_collection_name": schema.StringAttribute{
						Computed:    true,
						Description: "Name of the collection the assignment comes from, when the service sends one.",
					},
				}},
			},
		},
	}
}

func (d *LicensingExtensionStatusDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := entitlementReadsClient(req, &resp.Diagnostics); agg != nil {
		d.client = agg
	}
}

func (d *LicensingExtensionStatusDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model licensingExtensionStatusDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	extensionID := model.ExtensionID.ValueString()
	users, err := d.client.EntitlementReadsClient.GetExtensionStatusForUsers(d.client.Ctx, entitlementreads.GetExtensionStatusForUsersArgs{
		ExtensionId: &extensionID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading the extension status of "+extensionID, err.Error())
		return
	}

	model.ID = types.StringValue(extensionID)
	model.Users = licensingExtensionStatusFlatten(users)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// licensingExtensionStatusFlatten maps the answer, keyed by user id, to a list
// sorted by user id; a nil map yields an empty (never null) list.
func licensingExtensionStatusFlatten(in map[string]entitlementreads.ExtensionAssignmentDetails) []licensingExtensionStatusUserModel {
	ids := make([]string, 0, len(in))
	for id := range in {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	out := make([]licensingExtensionStatusUserModel, 0, len(ids))
	for _, id := range ids {
		details := in[id]
		out = append(out, licensingExtensionStatusUserModel{
			UserID:               types.StringValue(id),
			AssignmentStatus:     types.StringPointerValue(details.AssignmentStatus),
			SourceCollectionName: types.StringPointerValue(details.SourceCollectionName),
		})
	}
	return out
}
