package identity

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// Compile-time interface checks.
var (
	_ datasource.DataSource                     = (*identityScopeDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*identityScopeDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*identityScopeDataSource)(nil)
)

// identityScopeDataSource is the terraform-plugin-framework data source for
// betterado_identity_scope.
type identityScopeDataSource struct {
	client *client.AggregatedClient
}

// NewIdentityScopeDataSource returns a new framework data source for betterado_identity_scope.
func NewIdentityScopeDataSource() datasource.DataSource {
	return &identityScopeDataSource{}
}

// identityScopeDataSourceModel is the tfsdk model of the data source.
type identityScopeDataSourceModel struct {
	ID                types.String `tfsdk:"id"`
	Name              types.String `tfsdk:"name"`
	ScopeType         types.String `tfsdk:"scope_type"`
	ParentID          types.String `tfsdk:"parent_id"`
	Administrators    types.String `tfsdk:"administrators"`
	LocalScopeID      types.String `tfsdk:"local_scope_id"`
	SecuringHostID    types.String `tfsdk:"securing_host_id"`
	SubjectDescriptor types.String `tfsdk:"subject_descriptor"`
	IsActive          types.Bool   `tfsdk:"is_active"`
	IsGlobal          types.Bool   `tfsdk:"is_global"`
}

func (d *identityScopeDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_identity_scope"
}

func (d *identityScopeDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computedString := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: desc}
	}
	resp.Schema = schema.Schema{
		Description: "Looks up an Azure DevOps identity scope by ID or by name. Exactly one of `id` and `name` must be set.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The scope ID (a UUID). Set it to look the scope up by ID; the service also resolves a scope's local ID (a team project's scope by the project ID). As configured, it is returned unchanged.",
				Validators:  []validator.String{validate.UUIDStringCanonical()},
			},
			"name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The scope name. Set it to look the scope up by name.",
				Validators:  []validator.String{identityScopeNonBlankValidator()},
			},
			"scope_type":         computedString("The scope type: `generic`, `serviceHost` or `teamProject`."),
			"parent_id":          computedString("The ID of the parent scope."),
			"administrators":     computedString("The descriptor of the scope's administrators group."),
			"local_scope_id":     computedString("The scope's local ID within its host."),
			"securing_host_id":   computedString("The ID of the host that secures the scope."),
			"subject_descriptor": computedString("The subject descriptor of the scope."),
			"is_active": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the scope is active. False when the service omits it.",
			},
			"is_global": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the scope is the global scope. False when the service omits it.",
			},
		},
	}
}

func (d *identityScopeDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *identityScopeDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	agg, ok := req.ProviderData.(*client.AggregatedClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data type",
			fmt.Sprintf("Expected *client.AggregatedClient, got %T", req.ProviderData))
		return
	}
	d.client = agg
}

func (d *identityScopeDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_identity_scope data source Read: provider client not configured")
		return
	}
	var cfg identityScopeDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var (
		scope *identity.IdentityScope
		err   error
		by    string
	)
	switch {
	case identityScopeKnownValue(cfg.ID) != "":
		id, perr := uuid.Parse(cfg.ID.ValueString())
		if perr != nil {
			resp.Diagnostics.AddError("Invalid id", fmt.Sprintf("id is not a valid UUID: %v", perr))
			return
		}
		by = "id " + id.String()
		scope, err = d.client.IdentityClient.GetScopeById(ctx, identity.GetScopeByIdArgs{ScopeId: &id})
	case identityScopeKnownValue(cfg.Name) != "":
		by = "name " + cfg.Name.ValueString()
		scope, err = d.client.IdentityClient.GetScopeByName(ctx, identity.GetScopeByNameArgs{ScopeName: converter.String(cfg.Name.ValueString())})
	default:
		resp.Diagnostics.AddError("Missing lookup key", "Set exactly one of id and name.")
		return
	}
	if err != nil {
		if utils.ResponseWasNotFound(err) {
			resp.Diagnostics.AddError("Identity scope not found", fmt.Sprintf("No identity scope with %s: %v", by, err))
			return
		}
		resp.Diagnostics.AddError("Reading identity scope failed", fmt.Sprintf("Looking up the scope by %s: %v", by, err))
		return
	}
	if scope == nil || scope.Id == nil {
		resp.Diagnostics.AddError("Identity scope not found", fmt.Sprintf("The service returned no scope for %s.", by))
		return
	}

	// Reuse the resource's flatten: the lookup key is the prior value of the
	// shared attributes, and the create-only inputs do not exist here.
	flat := identityScopeFromAPI(identityScopeNullModel(), scope, "")
	state := identityScopeDataSourceModel{
		ID: flat.ID, Name: flat.Name, ScopeType: flat.ScopeType, ParentID: flat.ParentID,
		Administrators: flat.Administrators, LocalScopeID: flat.LocalScopeID,
		SecuringHostID: flat.SecuringHostID, SubjectDescriptor: flat.SubjectDescriptor,
		IsActive: flat.IsActive, IsGlobal: flat.IsGlobal,
	}
	// The lookup key stays exactly as configured: core rejects a data source
	// result that rewrites a configured value (the service may canonicalise case).
	if v := identityScopeKnownValue(cfg.ID); v != "" {
		state.ID = types.StringValue(v)
	}
	if v := identityScopeKnownValue(cfg.Name); v != "" {
		state.Name = types.StringValue(v)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
