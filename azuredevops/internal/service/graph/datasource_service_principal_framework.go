package graph

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	schemavalidator "github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource                     = &servicePrincipalDataSource{}
	_ datasource.DataSourceWithConfigValidators = &servicePrincipalDataSource{}
)

// servicePrincipalDataSource is the terraform-plugin-framework data source for
// betterado_service_principal.
type servicePrincipalDataSource struct {
	client *client.AggregatedClient
}

// NewServicePrincipalDataSource returns a new framework data source for
// betterado_service_principal.
func NewServicePrincipalDataSource() datasource.DataSource {
	return &servicePrincipalDataSource{}
}

// servicePrincipalDataSourceModel is the tfsdk model for the data source.
type servicePrincipalDataSourceModel struct {
	ID                types.String `tfsdk:"id"`
	DisplayName       types.String `tfsdk:"display_name"`
	OriginID          types.String `tfsdk:"origin_id"`
	Origin            types.String `tfsdk:"origin"`
	Descriptor        types.String `tfsdk:"descriptor"`
	ServicePrincipal  types.String `tfsdk:"service_principal_id"`
	ApplicationID     types.String `tfsdk:"application_id"`
	SubjectKind       types.String `tfsdk:"subject_kind"`
	Domain            types.String `tfsdk:"domain"`
	PrincipalName     types.String `tfsdk:"principal_name"`
	MailAddress       types.String `tfsdk:"mail_address"`
	DirectoryAlias    types.String `tfsdk:"directory_alias"`
	IsDeletedInOrigin types.Bool   `tfsdk:"is_deleted_in_origin"`
	MetaType          types.String `tfsdk:"meta_type"`
	LegacyDescriptor  types.String `tfsdk:"legacy_descriptor"`
}

func (d *servicePrincipalDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_service_principal"
}

func (d *servicePrincipalDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Looks up an Azure DevOps service principal by display name or by descriptor. Requires an organization backed by Microsoft Entra ID.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The descriptor of the service principal (used as the data source ID).",
			},
			"display_name": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The display name of the service principal to look up. Exactly one of display_name and descriptor must be set. A service principal whose name equals display_name wins over one whose name only contains it.",
				Validators:  []schemavalidator.String{stringvalidator.LengthAtLeast(1)},
			},
			"descriptor": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The descriptor of the service principal. Set it to look the service principal up by descriptor instead of by display_name.",
				Validators:  []schemavalidator.String{stringvalidator.LengthAtLeast(1)},
			},
			"origin_id": schema.StringAttribute{
				Computed:    true,
				Description: "The origin-specific identifier of the service principal (its object id in Microsoft Entra ID).",
			},
			"origin": schema.StringAttribute{
				Computed:    true,
				Description: "The origin of the service principal.",
			},
			"service_principal_id": schema.StringAttribute{
				Computed:    true,
				Description: "The storage key (UUID) of the service principal inside the organization.",
			},
			"application_id": schema.StringAttribute{
				Computed:    true,
				Description: "The application (client) id of the service principal.",
			},
			"subject_kind": schema.StringAttribute{
				Computed:    true,
				Description: "The kind of graph subject (for example `servicePrincipal`).",
			},
			"domain": schema.StringAttribute{
				Computed:    true,
				Description: "The container of origin of the service principal (the tenant id for Microsoft Entra ID).",
			},
			"principal_name": schema.StringAttribute{
				Computed:    true,
				Description: "The principal name of the service principal in its source provider.",
			},
			"mail_address": schema.StringAttribute{
				Computed:    true,
				Description: "The mail address of record of the service principal.",
			},
			"directory_alias": schema.StringAttribute{
				Computed:    true,
				Description: "The short name of the service principal in its backing directory.",
			},
			"is_deleted_in_origin": schema.BoolAttribute{
				Computed:    true,
				Description: "Whether the service principal has been deleted in its identity provider.",
			},
			"meta_type": schema.StringAttribute{
				Computed:    true,
				Description: "The meta type of the service principal in its origin.",
			},
			"legacy_descriptor": schema.StringAttribute{
				Computed:    true,
				Description: "The legacy (identity) descriptor of the service principal, the form other resources take as an identity descriptor.",
			},
		},
	}
}

// ConfigValidators requires exactly one lookup key.
func (d *servicePrincipalDataSource) ConfigValidators(_ context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(
			path.MatchRoot("display_name"),
			path.MatchRoot("descriptor"),
		),
	}
}

func (d *servicePrincipalDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *servicePrincipalDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_service_principal data source Read: provider client not configured")
		return
	}

	var model servicePrincipalDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	descriptor, err := d.resolveDescriptor(ctx, model)
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}

	servicePrincipal, err := getServicePrincipal(ctx, d.client, &descriptor)
	if err != nil {
		resp.Diagnostics.AddError("Read error",
			fmt.Sprintf("Finding service principal with descriptor %q: %v", descriptor, err))
		return
	}
	if servicePrincipal == nil {
		resp.Diagnostics.AddError("Read error",
			fmt.Sprintf("Finding service principal with descriptor %q: the service returned no service principal", descriptor))
		return
	}

	storageKey, err := servicePrincipalStorageKey(ctx, d.client, servicePrincipal.Descriptor)
	if err != nil {
		resp.Diagnostics.AddError("Read error", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, flattenServicePrincipalDataSource(servicePrincipal, storageKey))...)
}

// resolveDescriptor returns the descriptor of the service principal the
// configuration names: the configured descriptor, or the one of the identity
// whose display name matches display_name.
func (d *servicePrincipalDataSource) resolveDescriptor(ctx context.Context, model servicePrincipalDataSourceModel) (string, error) {
	if isSet(model.Descriptor) {
		return model.Descriptor.ValueString(), nil
	}

	displayName := model.DisplayName.ValueString()
	identities, err := getIdentityServicePrincipalsWithFilterValue(ctx, d.client, converter.String("General"), displayName)
	if err != nil {
		return "", fmt.Errorf("Finding service principal with display name %q: %w", displayName, err)
	}
	if identities == nil || len(*identities) == 0 {
		return "", fmt.Errorf("Finding service principal with display name %q: the service returned no identity of that name", displayName)
	}

	flattened, err := flattenIdentityServicePrincipals(identities)
	if err != nil {
		return "", fmt.Errorf("Flatten service principals: %w", err)
	}

	target := validateIdentityServicePrincipal(flattened, displayName)
	if target == nil {
		return "", fmt.Errorf("Could not find service principal with name: %s", displayName)
	}
	if target.SubjectDescriptor == nil || *target.SubjectDescriptor == "" {
		return "", fmt.Errorf("The identity %q has no subject descriptor, so it is not a graph service principal", displayName)
	}
	return *target.SubjectDescriptor, nil
}

// flattenServicePrincipalDataSource maps the service principal to the data
// source model.
func flattenServicePrincipalDataSource(sp *graph.GraphServicePrincipal, storageKey types.String) servicePrincipalDataSourceModel {
	return servicePrincipalDataSourceModel{
		ID:                strPtrToStringValue(sp.Descriptor),
		Descriptor:        strPtrToStringValue(sp.Descriptor),
		DisplayName:       strPtrToStringValue(sp.DisplayName),
		OriginID:          strPtrToStringValue(sp.OriginId),
		Origin:            strPtrToStringValue(sp.Origin),
		ServicePrincipal:  storageKey,
		ApplicationID:     servicePrincipalString(sp.ApplicationId),
		SubjectKind:       servicePrincipalString(sp.SubjectKind),
		Domain:            servicePrincipalString(sp.Domain),
		PrincipalName:     servicePrincipalString(sp.PrincipalName),
		MailAddress:       servicePrincipalString(sp.MailAddress),
		DirectoryAlias:    servicePrincipalString(sp.DirectoryAlias),
		IsDeletedInOrigin: servicePrincipalBool(sp.IsDeletedInOrigin),
		MetaType:          servicePrincipalString(sp.MetaType),
		LegacyDescriptor:  servicePrincipalString(sp.LegacyDescriptor),
	}
}
