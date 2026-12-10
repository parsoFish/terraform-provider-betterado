package graph

import (
	"context"
	"crypto/sha1" //nolint:gosec // an identifier, not a security boundary
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	graphapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/graph"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Ensure interface compliance.
var _ datasource.DataSource = &servicePrincipalsListDataSource{}

// servicePrincipalsListDataSource is the terraform-plugin-framework data source
// for betterado_service_principals: every service principal in a scope.
type servicePrincipalsListDataSource struct {
	client *client.AggregatedClient
}

// NewServicePrincipalsDataSource returns a new framework data source for betterado_service_principals.
func NewServicePrincipalsDataSource() datasource.DataSource {
	return &servicePrincipalsListDataSource{}
}

type servicePrincipalsListModel struct {
	ID                types.String `tfsdk:"id"`
	ScopeDescriptor   types.String `tfsdk:"scope_descriptor"`
	ServicePrincipals types.Set    `tfsdk:"service_principals"`
}

// servicePrincipalsListItemAttrTypes is the attr.Type map of one entry of service_principals.
var servicePrincipalsListItemAttrTypes = map[string]attr.Type{
	"descriptor":           types.StringType,
	"display_name":         types.StringType,
	"origin":               types.StringType,
	"origin_id":            types.StringType,
	"subject_kind":         types.StringType,
	"domain":               types.StringType,
	"mail_address":         types.StringType,
	"principal_name":       types.StringType,
	"directory_alias":      types.StringType,
	"meta_type":            types.StringType,
	"application_id":       types.StringType,
	"is_deleted_in_origin": types.BoolType,
}

type servicePrincipalsListItemModel struct {
	Descriptor        types.String `tfsdk:"descriptor"`
	DisplayName       types.String `tfsdk:"display_name"`
	Origin            types.String `tfsdk:"origin"`
	OriginID          types.String `tfsdk:"origin_id"`
	SubjectKind       types.String `tfsdk:"subject_kind"`
	Domain            types.String `tfsdk:"domain"`
	MailAddress       types.String `tfsdk:"mail_address"`
	PrincipalName     types.String `tfsdk:"principal_name"`
	DirectoryAlias    types.String `tfsdk:"directory_alias"`
	MetaType          types.String `tfsdk:"meta_type"`
	ApplicationID     types.String `tfsdk:"application_id"`
	IsDeletedInOrigin types.Bool   `tfsdk:"is_deleted_in_origin"`
}

func (d *servicePrincipalsListDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_service_principals"
}

func (d *servicePrincipalsListDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	computedString := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Computed: true, Description: desc}
	}
	resp.Schema = schema.Schema{
		Description: "Lists the service principals in an Azure DevOps scope (the organisation by default).",
		Attributes: map[string]schema.Attribute{
			"id": computedString("A hash of the scope and the returned service principal descriptors."),
			"scope_descriptor": schema.StringAttribute{
				Optional:    true,
				Description: "The descriptor of a non-default scope (collection or project) to list the service principals of.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"service_principals": schema.SetNestedAttribute{
				Computed:    true,
				Description: "The service principals in the scope.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"descriptor":      computedString("The descriptor of the service principal."),
						"display_name":    computedString("The display name of the service principal."),
						"origin":          computedString("The type of source provider for the origin identifier (for example aad)."),
						"origin_id":       computedString("The unique identifier from the system of origin (the Entra object id)."),
						"subject_kind":    computedString("The kind of the subject (servicePrincipal)."),
						"domain":          computedString("The container of origin (for Entra, the tenant id)."),
						"mail_address":    computedString("The email address of record."),
						"principal_name":  computedString("The principal name from the source provider."),
						"directory_alias": computedString("The short name of the service principal in the backing directory."),
						"meta_type":       computedString("The meta type of the service principal in the origin."),
						"application_id":  computedString("The application (client) id of the service principal."),
						"is_deleted_in_origin": schema.BoolAttribute{
							Computed:    true,
							Description: "True when the service principal has been deleted in the identity provider.",
						},
					},
				},
			},
		},
	}
}

func (d *servicePrincipalsListDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *servicePrincipalsListDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_service_principals data source Read: provider client not configured")
		return
	}

	var model servicePrincipalsListModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var scope *string
	if !model.ScopeDescriptor.IsNull() && !model.ScopeDescriptor.IsUnknown() {
		scope = model.ScopeDescriptor.ValueStringPointer()
	}
	all, err := listAllServicePrincipals(ctx, d.client, scope)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("listing service principals: %s", err))
		return
	}

	items, descriptors := flattenServicePrincipalsList(all)
	set, diags := types.SetValueFrom(ctx, types.ObjectType{AttrTypes: servicePrincipalsListItemAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	h := sha1.New() //nolint:gosec // an identifier, not a security boundary
	_, _ = h.Write([]byte(model.ScopeDescriptor.ValueString() + "|" + strings.Join(descriptors, "-")))
	model.ID = types.StringValue("service-principals#" + base64.URLEncoding.EncodeToString(h.Sum(nil)))
	model.ServicePrincipals = set
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// listAllServicePrincipals pages through the list with the continuation token.
// A token the service repeats is an error, not an endless loop.
func listAllServicePrincipals(ctx context.Context, c *client.AggregatedClient, scope *string) ([]graphapi.GraphServicePrincipal, error) {
	var all []graphapi.GraphServicePrincipal
	seen := map[string]bool{}
	args := graphapi.ListServicePrincipalsArgs{ScopeDescriptor: scope}
	for {
		page, err := c.GraphClient.ListServicePrincipals(ctx, args)
		if err != nil {
			return nil, err
		}
		if page == nil {
			return all, nil
		}
		if page.GraphServicePrincipals != nil {
			all = append(all, *page.GraphServicePrincipals...)
		}
		token := ""
		if page.ContinuationToken != nil && len(*page.ContinuationToken) > 0 {
			token = (*page.ContinuationToken)[0]
		}
		if token == "" {
			return all, nil
		}
		if seen[token] {
			return nil, fmt.Errorf("the service returned continuation token %q twice", token)
		}
		seen[token] = true
		args.ContinuationToken = &token
	}
}

func flattenServicePrincipalsList(in []graphapi.GraphServicePrincipal) ([]servicePrincipalsListItemModel, []string) {
	items := make([]servicePrincipalsListItemModel, 0, len(in))
	descriptors := make([]string, 0, len(in))
	for _, sp := range in {
		deleted := types.BoolValue(false)
		if sp.IsDeletedInOrigin != nil {
			deleted = types.BoolValue(*sp.IsDeletedInOrigin)
		}
		items = append(items, servicePrincipalsListItemModel{
			Descriptor:        strPtrToStringValue(sp.Descriptor),
			DisplayName:       strPtrToStringValue(sp.DisplayName),
			Origin:            strPtrToStringValue(sp.Origin),
			OriginID:          strPtrToStringValue(sp.OriginId),
			SubjectKind:       strPtrToStringValue(sp.SubjectKind),
			Domain:            strPtrToStringValue(sp.Domain),
			MailAddress:       strPtrToStringValue(sp.MailAddress),
			PrincipalName:     strPtrToStringValue(sp.PrincipalName),
			DirectoryAlias:    strPtrToStringValue(sp.DirectoryAlias),
			MetaType:          strPtrToStringValue(sp.MetaType),
			ApplicationID:     strPtrToStringValue(sp.ApplicationId),
			IsDeletedInOrigin: deleted,
		})
		if sp.Descriptor != nil {
			descriptors = append(descriptors, *sp.Descriptor)
		}
	}
	return items, descriptors
}
