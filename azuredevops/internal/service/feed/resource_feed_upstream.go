package feed

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

// feedUpstreamSourceProtocols are the package types an upstream source can serve.
var feedUpstreamSourceProtocols = []string{"npm", "nuget", "maven", "pypi", "upack", "cargo"}

// feedUpstreamSourceTypes are the upstream source kinds the service knows.
var feedUpstreamSourceTypes = []string{"public", "internal"}

// feedUpstreamStatusDetailAttrTypes is the object type of one status_details element.
var feedUpstreamStatusDetailAttrTypes = map[string]attr.Type{
	"reason": types.StringType,
}

// feedUpstreamSourceAttrTypes is the object type of one upstream_source element.
var feedUpstreamSourceAttrTypes = map[string]attr.Type{
	"id":                              types.StringType,
	"name":                            types.StringType,
	"protocol":                        types.StringType,
	"location":                        types.StringType,
	"display_location":                types.StringType,
	"upstream_source_type":            types.StringType,
	"internal_upstream_collection_id": types.StringType,
	"internal_upstream_feed_id":       types.StringType,
	"internal_upstream_project_id":    types.StringType,
	"internal_upstream_view_id":       types.StringType,
	"service_endpoint_id":             types.StringType,
	"service_endpoint_project_id":     types.StringType,
	"status":                          types.StringType,
	"status_details":                  types.ListType{ElemType: types.ObjectType{AttrTypes: feedUpstreamStatusDetailAttrTypes}},
	"deleted_date":                    types.StringType,
}

type feedUpstreamSourceModel struct {
	ID                           types.String `tfsdk:"id"`
	Name                         types.String `tfsdk:"name"`
	Protocol                     types.String `tfsdk:"protocol"`
	Location                     types.String `tfsdk:"location"`
	DisplayLocation              types.String `tfsdk:"display_location"`
	UpstreamSourceType           types.String `tfsdk:"upstream_source_type"`
	InternalUpstreamCollectionID types.String `tfsdk:"internal_upstream_collection_id"`
	InternalUpstreamFeedID       types.String `tfsdk:"internal_upstream_feed_id"`
	InternalUpstreamProjectID    types.String `tfsdk:"internal_upstream_project_id"`
	InternalUpstreamViewID       types.String `tfsdk:"internal_upstream_view_id"`
	ServiceEndpointID            types.String `tfsdk:"service_endpoint_id"`
	ServiceEndpointProjectID     types.String `tfsdk:"service_endpoint_project_id"`
	Status                       types.String `tfsdk:"status"`
	StatusDetails                types.List   `tfsdk:"status_details"`
	DeletedDate                  types.String `tfsdk:"deleted_date"`
}

// feedUpstreamUUIDFields are the writable upstream attributes the service
// stores as GUIDs, in a fixed order shared by the model and the API struct.
var feedUpstreamUUIDFields = []string{
	"internal_upstream_collection_id",
	"internal_upstream_feed_id",
	"internal_upstream_project_id",
	"internal_upstream_view_id",
	"service_endpoint_id",
	"service_endpoint_project_id",
}

func feedUpstreamModelUUIDs(m *feedUpstreamSourceModel) []*types.String {
	return []*types.String{
		&m.InternalUpstreamCollectionID, &m.InternalUpstreamFeedID, &m.InternalUpstreamProjectID,
		&m.InternalUpstreamViewID, &m.ServiceEndpointID, &m.ServiceEndpointProjectID,
	}
}

func feedUpstreamAPIUUIDs(u *feedapi.UpstreamSource) []**uuid.UUID {
	return []**uuid.UUID{
		&u.InternalUpstreamCollectionId, &u.InternalUpstreamFeedId, &u.InternalUpstreamProjectId,
		&u.InternalUpstreamViewId, &u.ServiceEndpointId, &u.ServiceEndpointProjectId,
	}
}

func feedUpstreamOptionalUUID(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Optional:    true,
		Computed:    true,
		Description: description,
		Validators:  []validator.String{validate.UUIDStringCanonical()},
	}
}

// feedUpstreamSourceNestedObject is the schema of one upstream_source element.
func feedUpstreamSourceNestedObject() schema.NestedAttributeObject {
	return schema.NestedAttributeObject{
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:    true,
				Description: "The service-assigned ID of the upstream source.",
			},
			"name": schema.StringAttribute{
				Required:    true,
				Description: "The display name of the upstream source.",
				Validators:  []validator.String{stringNotWhiteSpace()},
			},
			"protocol": schema.StringAttribute{
				Required:    true,
				Description: "The package type of the upstream source: one of npm, nuget, maven, pypi, upack, cargo (case-insensitive).",
				Validators: []validator.String{
					stringvalidator.OneOfCaseInsensitive(feedUpstreamSourceProtocols...),
				},
			},
			"location": schema.StringAttribute{
				Required:    true,
				Description: "The locator of the upstream source: the URL of a public registry, or the azure-feed:// locator of an internal feed.",
				Validators:  []validator.String{stringNotWhiteSpace()},
			},
			"display_location": schema.StringAttribute{
				Computed:    true,
				Description: "A human-readable locator for the upstream source. It can change over time.",
			},
			"upstream_source_type": schema.StringAttribute{
				Optional:    true,
				Computed:    true,
				Description: "The kind of upstream source: `public` (the default) or `internal`.",
				Validators: []validator.String{
					stringvalidator.OneOf(feedUpstreamSourceTypes...),
				},
			},
			"internal_upstream_collection_id": feedUpstreamOptionalUUID("For an internal upstream source, the ID of the Azure DevOps organization that contains the referenced feed."),
			"internal_upstream_feed_id":       feedUpstreamOptionalUUID("For an internal upstream source, the ID of the referenced feed."),
			"internal_upstream_project_id":    feedUpstreamOptionalUUID("For an internal upstream source, the ID of the project of the referenced feed."),
			"internal_upstream_view_id":       feedUpstreamOptionalUUID("For an internal upstream source, the ID of the view of the referenced feed."),
			"service_endpoint_id":             feedUpstreamOptionalUUID("The ID of the service endpoint that holds the credentials for a private external upstream source."),
			"service_endpoint_project_id":     feedUpstreamOptionalUUID("The ID of the project of the service endpoint named by `service_endpoint_id`."),
			"status": schema.StringAttribute{
				Computed:    true,
				Description: "The health of the upstream source: `ok` or `disabled`.",
			},
			"status_details": schema.ListNestedAttribute{
				Computed:    true,
				Description: "The reasons for the status of the upstream source.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"reason": schema.StringAttribute{Computed: true, Description: "A human-readable reason for the status."},
					},
				},
			},
			"deleted_date": schema.StringAttribute{
				Computed:    true,
				Description: "When the upstream source was deleted (RFC 3339), if it was.",
			},
		},
	}
}

func feedUpstreamKey(protocol, location string) string {
	return strings.ToLower(protocol) + "|" + strings.ToLower(location)
}

func feedUpstreamStatusDetailsValue(details *[]feedapi.UpstreamStatusDetail) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: feedUpstreamStatusDetailAttrTypes}
	if details == nil {
		return types.ListValueMust(elemType, []attr.Value{}), nil
	}
	elems := make([]attr.Value, 0, len(*details))
	for _, d := range *details {
		obj, diags := types.ObjectValue(feedUpstreamStatusDetailAttrTypes, map[string]attr.Value{"reason": feedStringValue(d.Reason)})
		if diags.HasError() {
			return types.ListNull(elemType), diags
		}
		elems = append(elems, obj)
	}
	return types.ListValue(elemType, elems)
}

// feedUpstreamSourceFlatten maps one API upstream source onto the element model.
func feedUpstreamSourceFlatten(u feedapi.UpstreamSource) (feedUpstreamSourceModel, diag.Diagnostics) {
	src := feedUpstreamSourceModel{
		ID:                 feedUUIDValue(u.Id),
		Name:               feedStringValue(u.Name),
		Protocol:           feedStringValue(u.Protocol),
		Location:           feedStringValue(u.Location),
		DisplayLocation:    feedStringValue(u.DisplayLocation),
		UpstreamSourceType: types.StringNull(),
		Status:             types.StringNull(),
		DeletedDate:        feedTimeValue(u.DeletedDate),
	}
	if u.UpstreamSourceType != nil {
		src.UpstreamSourceType = types.StringValue(string(*u.UpstreamSourceType))
	}
	if u.Status != nil {
		src.Status = types.StringValue(string(*u.Status))
	}
	apiUUIDs := feedUpstreamAPIUUIDs(&u)
	for i, dst := range feedUpstreamModelUUIDs(&src) {
		*dst = feedUUIDValue(*apiUUIDs[i])
	}
	details, diags := feedUpstreamStatusDetailsValue(u.StatusDetails)
	src.StatusDetails = details
	return src, diags
}

// feedUpstreamSourcesValue maps the API list onto the attribute. Entries that
// match a prior element (same protocol and location) keep the prior order and
// the prior spelling of the protocol, since the service canonicalises it
// ("Maven"); the rest follow in API order.
func feedUpstreamSourcesValue(ctx context.Context, prior types.List, api *[]feedapi.UpstreamSource) (types.List, diag.Diagnostics) {
	elemType := types.ObjectType{AttrTypes: feedUpstreamSourceAttrTypes}
	if api == nil {
		return types.ListValueMust(elemType, []attr.Value{}), nil
	}
	var priorElems []feedUpstreamSourceModel
	if !prior.IsNull() && !prior.IsUnknown() {
		if d := prior.ElementsAs(ctx, &priorElems, false); d.HasError() {
			return types.ListNull(elemType), d
		}
	}
	converted := make([]feedUpstreamSourceModel, len(*api))
	for i, u := range *api {
		src, d := feedUpstreamSourceFlatten(u)
		if d.HasError() {
			return types.ListNull(elemType), d
		}
		converted[i] = src
	}

	used := make([]bool, len(converted))
	ordered := make([]feedUpstreamSourceModel, 0, len(converted))
	for _, p := range priorElems {
		key := feedUpstreamKey(p.Protocol.ValueString(), p.Location.ValueString())
		for i, c := range converted {
			if used[i] || feedUpstreamKey(c.Protocol.ValueString(), c.Location.ValueString()) != key {
				continue
			}
			used[i] = true
			c.Protocol = p.Protocol
			ordered = append(ordered, c)
			break
		}
	}
	for i, c := range converted {
		if !used[i] {
			ordered = append(ordered, c)
		}
	}
	return types.ListValueFrom(ctx, elemType, ordered)
}

// feedUpstreamPriorElement finds the prior element for the same upstream
// (protocol and location), if any.
func feedUpstreamPriorElement(prior []feedUpstreamSourceModel, e feedUpstreamSourceModel) *feedUpstreamSourceModel {
	key := feedUpstreamKey(e.Protocol.ValueString(), e.Location.ValueString())
	for i := range prior {
		if feedUpstreamKey(prior[i].Protocol.ValueString(), prior[i].Location.ValueString()) == key {
			return &prior[i]
		}
	}
	return nil
}

// feedUpstreamSourcesFromPlan builds the API list from the plan. A writable
// value the plan leaves unknown (the practitioner did not configure it) is
// carried over from the same upstream in `prior`, so replacing the list does
// not drop what the service already holds for it.
func feedUpstreamSourcesFromPlan(ctx context.Context, list, prior types.List) (*[]feedapi.UpstreamSource, diag.Diagnostics) {
	if list.IsNull() || list.IsUnknown() {
		return nil, nil
	}
	var elems, priorElems []feedUpstreamSourceModel
	if d := list.ElementsAs(ctx, &elems, false); d.HasError() {
		return nil, d
	}
	if !prior.IsNull() && !prior.IsUnknown() {
		if d := prior.ElementsAs(ctx, &priorElems, false); d.HasError() {
			return nil, d
		}
	}
	var diags diag.Diagnostics
	out := make([]feedapi.UpstreamSource, 0, len(elems))
	for _, e := range elems {
		name, protocol, location := e.Name.ValueString(), e.Protocol.ValueString(), e.Location.ValueString()
		before := feedUpstreamPriorElement(priorElems, e)
		kind := feedapi.UpstreamSourceTypeValues.Public
		switch {
		case feedKnownString(e.UpstreamSourceType):
			kind = feedapi.UpstreamSourceType(e.UpstreamSourceType.ValueString())
		case before != nil && feedKnownString(before.UpstreamSourceType):
			kind = feedapi.UpstreamSourceType(before.UpstreamSourceType.ValueString())
		}
		src := feedapi.UpstreamSource{Name: &name, Protocol: &protocol, Location: &location, UpstreamSourceType: &kind}

		apiUUIDs := feedUpstreamAPIUUIDs(&src)
		var beforeUUIDs []*types.String
		if before != nil {
			beforeUUIDs = feedUpstreamModelUUIDs(before)
		}
		for i, v := range feedUpstreamModelUUIDs(&e) {
			value := *v
			if value.IsUnknown() && beforeUUIDs != nil {
				value = *beforeUUIDs[i]
			}
			if !feedKnownString(value) {
				continue
			}
			id, err := uuid.Parse(value.ValueString())
			if err != nil {
				diags.AddError("Invalid upstream_source", fmt.Sprintf("%s %q is not a UUID: %s", feedUpstreamUUIDFields[i], value.ValueString(), err))
				return nil, diags
			}
			*apiUUIDs[i] = &id
		}
		out = append(out, src)
	}
	return &out, diags
}

// feedUpstreamSourcesEqual compares two upstream_source lists on what the
// practitioner controls (name, protocol, location and, when known on both
// sides, the type and the GUID references); computed fields such as status
// differ between plan and state without meaning a change.
func feedUpstreamSourcesEqual(ctx context.Context, a, b types.List) bool {
	if a.IsNull() != b.IsNull() || a.IsUnknown() != b.IsUnknown() {
		return false
	}
	var ea, eb []feedUpstreamSourceModel
	if a.ElementsAs(ctx, &ea, false).HasError() || b.ElementsAs(ctx, &eb, false).HasError() {
		return false
	}
	if len(ea) != len(eb) {
		return false
	}
	for i := range ea {
		x, y := ea[i], eb[i]
		if !x.Name.Equal(y.Name) || !x.Location.Equal(y.Location) ||
			!strings.EqualFold(x.Protocol.ValueString(), y.Protocol.ValueString()) {
			return false
		}
		if feedKnownString(x.UpstreamSourceType) && feedKnownString(y.UpstreamSourceType) &&
			!x.UpstreamSourceType.Equal(y.UpstreamSourceType) {
			return false
		}
		yUUIDs := feedUpstreamModelUUIDs(&y)
		for j, xv := range feedUpstreamModelUUIDs(&x) {
			if feedKnownString(*xv) && feedKnownString(*yUUIDs[j]) && !strings.EqualFold(xv.ValueString(), yUUIDs[j].ValueString()) {
				return false
			}
		}
	}
	return true
}
