package licensing

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/licensing"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

var (
	_ datasource.DataSource              = (*AccountAssignedExtensionsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*AccountAssignedExtensionsDataSource)(nil)
)

// licensingAccountAssignedExtensionsID is the id of the data source: the list
// is one document per organisation.
const licensingAccountAssignedExtensionsID = "licensing_account_assigned_extensions"

// AccountAssignedExtensionsDataSource is the
// betterado_licensing_account_assigned_extensions data source: the extensions
// assigned to users of the organisation.
type AccountAssignedExtensionsDataSource struct {
	client *client.AggregatedClient
}

// NewAccountAssignedExtensionsDataSource returns the betterado_licensing_account_assigned_extensions data source.
func NewAccountAssignedExtensionsDataSource() datasource.DataSource {
	return &AccountAssignedExtensionsDataSource{}
}

// accountAssignedExtensionModel is one extension assigned in the organisation.
type accountAssignedExtensionModel struct {
	ExtensionID      types.String `tfsdk:"extension_id"`
	AssignmentSource types.String `tfsdk:"assignment_source"`
	LicensingSource  types.String `tfsdk:"licensing_source"`
}

// accountAssignedExtensionsDataModel is the state of the data source.
type accountAssignedExtensionsDataModel struct {
	ID         types.String                    `tfsdk:"id"`
	Extensions []accountAssignedExtensionModel `tfsdk:"extensions"`
}

func (d *AccountAssignedExtensionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_licensing_account_assigned_extensions"
}

func (d *AccountAssignedExtensionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Reads the extensions assigned to users of the Azure DevOps organization.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, Description: "A fixed id: the list is one document per organization."},
			"extensions": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The assigned extensions, in the order the service returns them. Empty when no extension is assigned.",
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"extension_id":      schema.StringAttribute{Computed: true, Description: "The gallery id of the extension, <publisher>.<extension>."},
					"assignment_source": schema.StringAttribute{Computed: true, Description: "How the extension was assigned: none, unknown or groupRule."},
					"licensing_source":  schema.StringAttribute{Computed: true, Description: "Where the extension licence comes from, for example account or msdn."},
				}},
			},
		},
	}
}

func (d *AccountAssignedExtensionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if agg := licensingDataSourceClient(req.ProviderData, &resp.Diagnostics); agg != nil {
		d.client = agg
	}
}

func (d *AccountAssignedExtensionsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Provider not configured", "The provider has not been properly configured with Azure DevOps credentials.")
		return
	}
	found, err := d.client.LicensingClient.GetAccountAssignedExtensions(d.client.Ctx, licensing.GetAccountAssignedExtensionsArgs{})
	if err != nil {
		resp.Diagnostics.AddError("Error reading assigned extensions", fmt.Sprintf("reading the extensions assigned in the organization: %s", err))
		return
	}
	state := accountAssignedExtensionsDataModel{
		ID:         types.StringValue(licensingAccountAssignedExtensionsID),
		Extensions: accountAssignedExtensionsFlatten(found),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// accountAssignedExtensionsFlatten maps the API list to the state list; a nil list is empty.
func accountAssignedExtensionsFlatten(found *[]licensing.ExtensionSource) []accountAssignedExtensionModel {
	out := make([]accountAssignedExtensionModel, 0)
	if found == nil {
		return out
	}
	for _, e := range *found {
		out = append(out, accountAssignedExtensionModel{
			ExtensionID:      types.StringPointerValue(e.ExtensionGalleryId),
			AssignmentSource: licensingStringOf(e.AssignmentSource),
			LicensingSource:  licensingStringOf(e.LicensingSource),
		})
	}
	return out
}
