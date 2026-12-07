package memberentitlementmanagement

import (
	"context"
	"regexp"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/entitlementreads"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource              = (*LicensingUserExtensionEntitlementsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*LicensingUserExtensionEntitlementsDataSource)(nil)
)

// licensingUserExtensionUUIDPattern matches the textual form of a UUID.
var licensingUserExtensionUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// LicensingUserExtensionEntitlementsDataSource is the terraform-plugin-framework
// implementation of the betterado_licensing_user_extension_entitlements data source.
type LicensingUserExtensionEntitlementsDataSource struct {
	client *client.AggregatedClient
}

// NewLicensingUserExtensionEntitlementsDataSource returns a new datasource.DataSource
// for betterado_licensing_user_extension_entitlements.
func NewLicensingUserExtensionEntitlementsDataSource() datasource.DataSource {
	return &LicensingUserExtensionEntitlementsDataSource{}
}

// licensingUserExtensionModel is one extension assigned to the user.
type licensingUserExtensionModel struct {
	ExtensionID        types.String `tfsdk:"extension_id"`
	ExtensionGalleryID types.String `tfsdk:"extension_gallery_id"`
	LicensingSource    types.String `tfsdk:"licensing_source"`
	AssignmentSource   types.String `tfsdk:"assignment_source"`
}

// licensingUserExtensionEntitlementsDataModel is the Terraform state model of the data source.
type licensingUserExtensionEntitlementsDataModel struct {
	ID         types.String                  `tfsdk:"id"`
	UserID     types.String                  `tfsdk:"user_id"`
	Extensions []licensingUserExtensionModel `tfsdk:"extensions"`
}

func (d *LicensingUserExtensionEntitlementsDataSource) Metadata(_ context.Context, _ datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = "betterado_licensing_user_extension_entitlements"
}

func (d *LicensingUserExtensionEntitlementsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the extensions assigned to one user, and where each assignment comes from.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "Identifier of the data source: the user id.",
			},
			"user_id": schema.StringAttribute{
				Required:    true,
				Description: "Id (a UUID) of the user, as in the id of a betterado_user_entitlements entry.",
				Validators:  []validator.String{stringvalidator.RegexMatches(licensingUserExtensionUUIDPattern, "must be a UUID")},
			},
			"extensions": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The extensions assigned to the user, sorted by extension id.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"extension_id": schema.StringAttribute{
						Computed:    true,
						Description: "Key the service lists the extension under.",
					},
					"extension_gallery_id": schema.StringAttribute{
						Computed:    true,
						Description: "Gallery id of the extension, \"<publisher>.<extension>\".",
					},
					"licensing_source": schema.StringAttribute{
						Computed:    true,
						Description: "Where the extension licence comes from, for example account, msdn or trial.",
					},
					"assignment_source": schema.StringAttribute{
						Computed:    true,
						Description: "How the extension was assigned, for example none, implicit or groupRule.",
					},
				}},
			},
		},
	}
}

func (d *LicensingUserExtensionEntitlementsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := entitlementReadsClient(req, &resp.Diagnostics); agg != nil {
		d.client = agg
	}
}

func (d *LicensingUserExtensionEntitlementsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var model licensingUserExtensionEntitlementsDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	userID, err := uuid.Parse(model.UserID.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("user_id"), "Invalid user_id", err.Error())
		return
	}
	extensions, err := d.client.EntitlementReadsClient.GetExtensionsAssignedToUser(d.client.Ctx, entitlementreads.GetExtensionsAssignedToUserArgs{
		UserId: &userID,
	})
	if err != nil {
		resp.Diagnostics.AddError("Error reading the extensions of user "+userID.String(), err.Error())
		return
	}

	model.ID = types.StringValue(userID.String())
	model.Extensions = licensingUserExtensionsFlatten(extensions)
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// licensingUserExtensionsFlatten maps the answer; none yields an empty (never null) list.
func licensingUserExtensionsFlatten(in []entitlementreads.UserExtension) []licensingUserExtensionModel {
	out := make([]licensingUserExtensionModel, 0, len(in))
	for _, e := range in {
		out = append(out, licensingUserExtensionModel{
			ExtensionID:        types.StringValue(e.ExtensionID),
			ExtensionGalleryID: types.StringPointerValue(e.ExtensionGalleryID),
			LicensingSource:    types.StringPointerValue(e.LicensingSource),
			AssignmentSource:   types.StringPointerValue(e.AssignmentSource),
		})
	}
	return out
}
