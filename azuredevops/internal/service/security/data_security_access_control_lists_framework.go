package security

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/security"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// Ensure interface compliance.
var (
	_ datasource.DataSource              = &securityAccessControlListsDataSource{}
	_ datasource.DataSourceWithConfigure = &securityAccessControlListsDataSource{}
)

// securityLegacyDescriptorSeparator marks a legacy identity descriptor
// ("Microsoft.TeamFoundation.Identity;S-1-9-..."), which the Security REST API
// accepts as is. Anything without it is a subject descriptor and is resolved.
const securityLegacyDescriptorSeparator = ";"

// securityAccessControlListsDataSource is the data source for
// betterado_security_access_control_lists.
type securityAccessControlListsDataSource struct {
	client *client.AggregatedClient
}

// NewSecurityAccessControlListsDataSource returns the framework data source for
// betterado_security_access_control_lists.
func NewSecurityAccessControlListsDataSource() datasource.DataSource {
	return &securityAccessControlListsDataSource{}
}

type securityAccessControlListsModel struct {
	ID                  types.String `tfsdk:"id"`
	NamespaceID         types.String `tfsdk:"namespace_id"`
	Token               types.String `tfsdk:"token"`
	Descriptors         types.Set    `tfsdk:"descriptors"`
	IncludeExtendedInfo types.Bool   `tfsdk:"include_extended_info"`
	Recurse             types.Bool   `tfsdk:"recurse"`
	AccessControlLists  types.List   `tfsdk:"access_control_lists"`
}

type securityACLListModel struct {
	Token              types.String `tfsdk:"token"`
	InheritPermissions types.Bool   `tfsdk:"inherit_permissions"`
	Aces               types.List   `tfsdk:"aces"`
}

type securityACLAceModel struct {
	Descriptor     types.String `tfsdk:"descriptor"`
	Allow          types.Int64  `tfsdk:"allow"`
	Deny           types.Int64  `tfsdk:"deny"`
	EffectiveAllow types.Int64  `tfsdk:"effective_allow"`
	EffectiveDeny  types.Int64  `tfsdk:"effective_deny"`
	InheritedAllow types.Int64  `tfsdk:"inherited_allow"`
	InheritedDeny  types.Int64  `tfsdk:"inherited_deny"`
}

var securityACLAceAttrTypes = map[string]attr.Type{
	"descriptor":      types.StringType,
	"allow":           types.Int64Type,
	"deny":            types.Int64Type,
	"effective_allow": types.Int64Type,
	"effective_deny":  types.Int64Type,
	"inherited_allow": types.Int64Type,
	"inherited_deny":  types.Int64Type,
}

var securityACLListAttrTypes = map[string]attr.Type{
	"token":               types.StringType,
	"inherit_permissions": types.BoolType,
	"aces":                types.ListType{ElemType: types.ObjectType{AttrTypes: securityACLAceAttrTypes}},
}

func (d *securityAccessControlListsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_security_access_control_lists"
}

func (d *securityAccessControlListsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Description: "Lists the access control lists (ACLs) of a security namespace: for each token whether it inherits permissions and the access control entries (allow and deny bit masks per identity), optionally with the child tokens of a hierarchical token.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The namespace id and the token, joined by '/'.",
			},
			"namespace_id": schema.StringAttribute{
				Required:    true,
				Description: "The id of the security namespace (see the betterado_security_namespaces data source).",
				Validators: []validator.String{
					stringvalidator.RegexMatches(
						regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`),
						"must be a valid UUID",
					),
				},
			},
			"token": schema.StringAttribute{
				Optional:    true,
				Description: "Only return the ACL of this security token. When unset, every ACL of the namespace is returned.",
				Validators:  []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"descriptors": schema.SetAttribute{
				Optional:    true,
				ElementType: types.StringType,
				Description: "Only return the ACEs of these identities. Each is a subject descriptor (for example from betterado_group) or a legacy identity descriptor.",
				Validators:  []validator.Set{setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
			},
			"include_extended_info": schema.BoolAttribute{
				Optional:    true,
				Computed:    true,
				Description: "Populate the effective and inherited bit masks of every ACE. Defaults to true.",
			},
			"recurse": schema.BoolAttribute{
				Optional:    true,
				Description: "For a hierarchical namespace, also return the ACLs of the child tokens of `token`.",
			},
			"access_control_lists": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The ACLs found, ordered by token.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"token": schema.StringAttribute{
							Computed:    true,
							Description: "The security token the ACL is for.",
						},
						"inherit_permissions": schema.BoolAttribute{
							Computed:    true,
							Description: "Whether the token inherits permissions from its parent.",
						},
						"aces": schema.ListNestedAttribute{
							Computed:    true,
							Description: "The access control entries of the ACL, ordered by descriptor.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"descriptor":      schema.StringAttribute{Computed: true, Description: "The legacy identity descriptor the entry is for."},
									"allow":           schema.Int64Attribute{Computed: true, Description: "Bit mask of the permissions explicitly allowed."},
									"deny":            schema.Int64Attribute{Computed: true, Description: "Bit mask of the permissions explicitly denied."},
									"effective_allow": schema.Int64Attribute{Computed: true, Description: "Bit mask of the allowed permissions after inheritance. Null unless include_extended_info is true."},
									"effective_deny":  schema.Int64Attribute{Computed: true, Description: "Bit mask of the denied permissions after inheritance. Null unless include_extended_info is true."},
									"inherited_allow": schema.Int64Attribute{Computed: true, Description: "Bit mask of the permissions allowed by inheritance. Null unless include_extended_info is true."},
									"inherited_deny":  schema.Int64Attribute{Computed: true, Description: "Bit mask of the permissions denied by inheritance. Null unless include_extended_info is true."},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (d *securityAccessControlListsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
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

func (d *securityAccessControlListsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if d.client == nil {
		resp.Diagnostics.AddError("Client not configured", "betterado_security_access_control_lists data source Read: provider client not configured")
		return
	}

	var model securityAccessControlListsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	namespaceID, err := uuid.Parse(model.NamespaceID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("invalid namespace_id: %v", err))
		return
	}

	// The extended information is on unless the configuration turns it off.
	includeExtended := model.IncludeExtendedInfo.IsNull() || model.IncludeExtendedInfo.ValueBool()

	args := security.QueryAccessControlListsArgs{
		SecurityNamespaceId: &namespaceID,
		IncludeExtendedInfo: &includeExtended,
	}
	token := ""
	if !model.Token.IsNull() {
		token = model.Token.ValueString()
		args.Token = &token
	}
	if !model.Recurse.IsNull() {
		recurse := model.Recurse.ValueBool()
		args.Recurse = &recurse
	}
	if !model.Descriptors.IsNull() {
		joined, derr := d.resolveDescriptors(ctx, model.Descriptors)
		resp.Diagnostics.Append(derr...)
		if resp.Diagnostics.HasError() {
			return
		}
		if joined != "" {
			args.Descriptors = &joined
		}
	}

	acls, err := d.client.SecurityClient.QueryAccessControlLists(ctx, args)
	if err != nil {
		resp.Diagnostics.AddError("Read error", fmt.Sprintf("querying access control lists of namespace %s: %v", namespaceID, err))
		return
	}

	list, diags := securityFlattenAccessControlLists(ctx, acls, includeExtended)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	model.ID = types.StringValue(namespaceID.String() + "/" + token)
	model.IncludeExtendedInfo = types.BoolValue(includeExtended)
	model.AccessControlLists = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &model)...)
}

// resolveDescriptors turns the configured descriptors into the sorted,
// comma-separated legacy descriptor filter the REST API takes.
func (d *securityAccessControlListsDataSource) resolveDescriptors(ctx context.Context, set types.Set) (string, diag.Diagnostics) {
	var configured []string
	diags := set.ElementsAs(ctx, &configured, false)
	if diags.HasError() {
		return "", diags
	}
	resolved := make([]string, 0, len(configured))
	for _, desc := range configured {
		if strings.Contains(desc, securityLegacyDescriptorSeparator) {
			resolved = append(resolved, desc)
			continue
		}
		legacy, err := resolveIdentityDescriptor(d.client, desc)
		if err != nil {
			diags.AddError("Read error", fmt.Sprintf("resolving descriptor %q: %v", desc, err))
			return "", diags
		}
		resolved = append(resolved, legacy)
	}
	sort.Strings(resolved)
	return strings.Join(resolved, ","), diags
}

// securityFlattenAccessControlLists maps the API result to the state list,
// ordered by token with the ACEs ordered by descriptor so reads are stable.
func securityFlattenAccessControlLists(ctx context.Context, acls *[]security.AccessControlList, includeExtended bool) (types.List, diag.Diagnostics) {
	listType := types.ObjectType{AttrTypes: securityACLListAttrTypes}
	var all []security.AccessControlList
	if acls != nil {
		all = append(all, *acls...)
	}
	sort.SliceStable(all, func(i, j int) bool { return securityStr(all[i].Token) < securityStr(all[j].Token) })

	var diags diag.Diagnostics
	elems := make([]securityACLListModel, 0, len(all))
	for _, acl := range all {
		aces, d := securityFlattenAces(ctx, acl.AcesDictionary, includeExtended)
		diags.Append(d...)
		inherit := types.BoolNull()
		if acl.InheritPermissions != nil {
			inherit = types.BoolValue(*acl.InheritPermissions)
		}
		elems = append(elems, securityACLListModel{
			Token:              types.StringPointerValue(acl.Token),
			InheritPermissions: inherit,
			Aces:               aces,
		})
	}
	if diags.HasError() {
		return types.ListNull(listType), diags
	}
	out, d := types.ListValueFrom(ctx, listType, elems)
	diags.Append(d...)
	return out, diags
}

func securityFlattenAces(ctx context.Context, dict *map[string]security.AccessControlEntry, includeExtended bool) (types.List, diag.Diagnostics) {
	aceType := types.ObjectType{AttrTypes: securityACLAceAttrTypes}
	entries := []securityACLAceModel{}
	if dict != nil {
		for key, ace := range *dict {
			descriptor := key
			if ace.Descriptor != nil {
				descriptor = *ace.Descriptor
			}
			entry := securityACLAceModel{
				Descriptor:     types.StringValue(descriptor),
				Allow:          securityInt64(ace.Allow),
				Deny:           securityInt64(ace.Deny),
				EffectiveAllow: types.Int64Null(),
				EffectiveDeny:  types.Int64Null(),
				InheritedAllow: types.Int64Null(),
				InheritedDeny:  types.Int64Null(),
			}
			if includeExtended {
				// The service omits zero-valued extended fields.
				ext := ace.ExtendedInfo
				if ext == nil {
					ext = &security.AceExtendedInformation{}
				}
				entry.EffectiveAllow = securityInt64(ext.EffectiveAllow)
				entry.EffectiveDeny = securityInt64(ext.EffectiveDeny)
				entry.InheritedAllow = securityInt64(ext.InheritedAllow)
				entry.InheritedDeny = securityInt64(ext.InheritedDeny)
			}
			entries = append(entries, entry)
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Descriptor.ValueString() < entries[j].Descriptor.ValueString() })
	return types.ListValueFrom(ctx, aceType, entries)
}

func securityStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// securityInt64 reads an absent bit mask as 0: no bits set.
func securityInt64(i *int) types.Int64 {
	if i == nil {
		return types.Int64Value(0)
	}
	return types.Int64Value(int64(*i))
}
