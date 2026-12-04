package identity

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
)

// identityGroupNonBlank matches a string with at least one non-space character.
var identityGroupNonBlank = regexp.MustCompile(`\S`)

// identityGroupUUIDPattern matches a canonical UUID.
var identityGroupUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// identityGroupQueryMembershipValues are the values the service accepts for
// the queryMembership parameter of GET _apis/identities/{identityId}.
var identityGroupQueryMembershipValues = []string{"none", "direct", "expanded", "expandedUp", "expandedDown"}

// identityGroupPropertyFilter joins the requested property names into the
// comma separated form the service expects. It returns nil when none were
// requested, so the parameter is not sent.
func identityGroupPropertyFilter(names []string) *string {
	if len(names) == 0 {
		return nil
	}
	joined := strings.Join(names, ",")
	return &joined
}

// identityGroupListArgs carries the optional filters of the group listing.
type identityGroupListArgs struct {
	Recurse    *bool
	Deleted    *bool
	Properties *string
}

// identityGroupList lists the groups of a project scope with the optional
// ListGroups filters applied.
func identityGroupList(clients *client.AggregatedClient, projectID string, opts identityGroupListArgs) ([]identity.Identity, error) {
	response, err := clients.IdentityClient.ListGroups(clients.Ctx, identity.ListGroupsArgs{
		ScopeIds:   &projectID,
		Recurse:    opts.Recurse,
		Deleted:    opts.Deleted,
		Properties: opts.Properties,
	})
	if err != nil {
		return nil, fmt.Errorf("Getting groups: %v", err)
	}
	if response == nil {
		return nil, nil
	}
	return *response, nil
}

// identityGroupFind lists the groups of the project with the filters and
// returns the one named groupName, or nil when there is none.
func identityGroupFind(clients *client.AggregatedClient, projectID string, groupName string, opts identityGroupListArgs) (*identity.Identity, error) {
	groups, err := identityGroupList(clients, projectID, opts)
	if err != nil {
		return nil, err
	}
	return selectIdentityGroup(&groups, groupName), nil
}

// identityGroupFlatten copies the identity into the model's computed
// attributes. The caller has checked that group.Id is set.
func identityGroupFlatten(ctx context.Context, model *identityGroupDataSourceModel, group *identity.Identity) diag.Diagnostics {
	var diags diag.Diagnostics
	var d diag.Diagnostics

	model.ID = identityGroupUUID(group.Id)
	// descriptor and subject_descriptor have always been "" rather than null when absent.
	model.Descriptor = types.StringValue("")
	if group.Descriptor != nil {
		model.Descriptor = types.StringValue(*group.Descriptor)
	}
	model.SubjectDescriptor = types.StringValue("")
	if group.SubjectDescriptor != nil {
		model.SubjectDescriptor = types.StringValue(*group.SubjectDescriptor)
	}
	model.ProviderDisplayName = identityGroupString(group.ProviderDisplayName)
	model.CustomDisplayName = identityGroupString(group.CustomDisplayName)
	model.IsActive = types.BoolValue(group.IsActive != nil && *group.IsActive)
	model.IsContainer = types.BoolValue(group.IsContainer != nil && *group.IsContainer)
	model.MasterID = identityGroupUUID(group.MasterId)
	model.MetaTypeID = identityGroupInt64(group.MetaTypeId)
	model.ResourceVersion = identityGroupInt64(group.ResourceVersion)
	model.SocialDescriptor = identityGroupString(group.SocialDescriptor)
	model.UniqueUserID = identityGroupInt64(group.UniqueUserId)

	model.MemberIDs, d = identityGroupUUIDList(ctx, group.MemberIds)
	diags.Append(d...)
	model.MemberOf, d = identityGroupStringList(ctx, group.MemberOf)
	diags.Append(d...)
	model.Members, d = identityGroupStringList(ctx, group.Members)
	diags.Append(d...)
	model.Properties, d = types.MapValueFrom(ctx, types.StringType, identityGroupPropertyStrings(group.Properties))
	diags.Append(d...)
	return diags
}

func identityGroupString(v *string) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(*v)
}

func identityGroupInt64(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

func identityGroupUUID(v *uuid.UUID) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(v.String())
}

// identityGroupStringList turns a missing list into an empty one: the service
// omits the membership lists unless asked, and an empty list is stable.
func identityGroupStringList(ctx context.Context, values *[]string) (types.List, diag.Diagnostics) {
	items := []string{}
	if values != nil {
		items = *values
	}
	return types.ListValueFrom(ctx, types.StringType, items)
}

func identityGroupUUIDList(ctx context.Context, values *[]uuid.UUID) (types.List, diag.Diagnostics) {
	ids := []string{}
	if values != nil {
		for _, id := range *values {
			ids = append(ids, id.String())
		}
	}
	return types.ListValueFrom(ctx, types.StringType, ids)
}

// identityGroupPropertyStrings flattens the identity property bag
// ({"Name": {"$type": "System.String", "$value": "x"}}) into name -> value.
// Values that are not strings are rendered with %v.
func identityGroupPropertyStrings(bag interface{}) map[string]string {
	out := map[string]string{}
	props, ok := bag.(map[string]interface{})
	if !ok {
		return out
	}
	for name, raw := range props {
		entry, ok := raw.(map[string]interface{})
		if !ok {
			continue
		}
		value, present := entry["$value"]
		if !present || value == nil {
			out[name] = ""
			continue
		}
		if s, isString := value.(string); isString {
			out[name] = s
			continue
		}
		out[name] = fmt.Sprintf("%v", value)
	}
	return out
}
