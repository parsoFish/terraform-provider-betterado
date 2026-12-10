package serviceendpoint

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/serviceendpoint"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/webapi"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
)

// Pieces shared by the betterado_serviceendpoint_generic_v2 resource and data
// source: the server-computed envelope fields (is_ready, is_shared, owner,
// created_by), the projects an endpoint is shared with, and the bounded wait
// for the sharing list to reflect a write.

// Defaults for the wait for the service to report a sharing change. Azure
// DevOps is eventually consistent after a write.

// seGenericV2CreatedByAttrTypes is the shape of the created_by object, the
// subset of the API's IdentityRef that identifies a person without links.
var seGenericV2CreatedByAttrTypes = map[string]attr.Type{
	"id":           types.StringType,
	"display_name": types.StringType,
	"unique_name":  types.StringType,
	"descriptor":   types.StringType,
}

// seGenericV2CreatedBy converts the API's createdBy identity. A missing
// identity is a null object.
func seGenericV2CreatedBy(ref *webapi.IdentityRef) types.Object {
	if ref == nil {
		return types.ObjectNull(seGenericV2CreatedByAttrTypes)
	}
	str := func(v *string) attr.Value {
		if v == nil {
			return types.StringNull()
		}
		return types.StringValue(*v)
	}
	return types.ObjectValueMust(seGenericV2CreatedByAttrTypes, map[string]attr.Value{
		"id":           str(ref.Id),
		"display_name": str(ref.DisplayName),
		"unique_name":  str(ref.UniqueName),
		"descriptor":   str(ref.Descriptor),
	})
}

// seGenericV2BoolOrFalse returns the value of an optional API boolean.
func seGenericV2BoolOrFalse(v *bool) types.Bool {
	return types.BoolValue(v != nil && *v)
}

// seGenericV2IsOwnerProject reports whether a project reference points at the
// endpoint's own project, given as an ID or a name.
func seGenericV2IsOwnerProject(ref serviceendpoint.ServiceEndpointProjectReference, ownerProject string) bool {
	if ref.ProjectReference == nil {
		return false
	}
	if ref.ProjectReference.Id != nil && strings.EqualFold(ref.ProjectReference.Id.String(), ownerProject) {
		return true
	}
	return ref.ProjectReference.Name != nil && strings.EqualFold(*ref.ProjectReference.Name, ownerProject)
}

// seGenericV2SharedProjectIDs lists the IDs of the projects the endpoint is
// shared with: every project reference except the endpoint's own project.
// The result is sorted and lower-case, so it compares as a set.
func seGenericV2SharedProjectIDs(ep *serviceendpoint.ServiceEndpoint, ownerProject string) []string {
	ids := []string{}
	if ep == nil || ep.ServiceEndpointProjectReferences == nil {
		return ids
	}
	for _, ref := range *ep.ServiceEndpointProjectReferences {
		if ref.ProjectReference == nil || ref.ProjectReference.Id == nil || seGenericV2IsOwnerProject(ref, ownerProject) {
			continue
		}
		ids = append(ids, strings.ToLower(ref.ProjectReference.Id.String()))
	}
	sort.Strings(ids)
	return ids
}

// seGenericV2SharedProjectSet builds the shared_project_ids value for the
// data source and for a Read. prior is the value held in state: when nothing
// is shared, a null prior stays null (the attribute was never set) and any
// other prior becomes an empty set.
func seGenericV2SharedProjectSet(ep *serviceendpoint.ServiceEndpoint, ownerProject string, priorSet types.Set) (types.Set, diag.Diagnostics) {
	ids := seGenericV2SharedProjectIDs(ep, ownerProject)
	if len(ids) == 0 && priorSet.IsNull() {
		return types.SetNull(types.StringType), nil
	}
	// Keep the configured spelling (letter case) when the same projects are shared.
	if !priorSet.IsNull() && !priorSet.IsUnknown() {
		if priorIDs, _ := seGenericV2PlannedSharedIDs(context.Background(), priorSet); seGenericV2SameIDs(priorIDs, ids) {
			return priorSet, nil
		}
	}
	return types.SetValueFrom(context.Background(), types.StringType, ids)
}

// seGenericV2PlannedSharedIDs returns the normalised project IDs of a
// shared_project_ids value; null and unknown are empty, and so is any element
// that is not yet known (a project created in the same configuration).
func seGenericV2PlannedSharedIDs(ctx context.Context, set types.Set) ([]string, diag.Diagnostics) {
	if set.IsNull() || set.IsUnknown() {
		return []string{}, nil
	}
	var raw []types.String
	diags := set.ElementsAs(ctx, &raw, false)
	ids := make([]string, 0, len(raw))
	for _, id := range raw {
		if id.IsNull() || id.IsUnknown() {
			continue
		}
		ids = append(ids, strings.ToLower(id.ValueString()))
	}
	sort.Strings(ids)
	return ids, diags
}

// seGenericV2SameIDs compares two sorted ID lists.
func seGenericV2SameIDs(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// seGenericV2Difference returns the IDs in from that are not in other.
func seGenericV2Difference(from, other []string) []string {
	skip := make(map[string]struct{}, len(other))
	for _, id := range other {
		skip[id] = struct{}{}
	}
	out := []string{}
	for _, id := range from {
		if _, found := skip[id]; !found {
			out = append(out, id)
		}
	}
	return out
}

// seGenericV2ShareRefs builds one project reference per shared project, each
// carrying the endpoint's name and description.
func seGenericV2ShareRefs(sharedIDs []string, name, description string) (*[]serviceendpoint.ServiceEndpointProjectReference, error) {
	refs := make([]serviceendpoint.ServiceEndpointProjectReference, 0, len(sharedIDs))
	for _, raw := range sharedIDs {
		id, err := uuid.Parse(raw)
		if err != nil {
			return nil, fmt.Errorf("shared project ID %q is not a UUID: %w", raw, err)
		}
		refs = append(refs, serviceendpoint.ServiceEndpointProjectReference{
			ProjectReference: &serviceendpoint.ProjectReference{Id: &id},
			Name:             &name,
			Description:      &description,
		})
	}
	return &refs, nil
}

// seGenericV2ProjectRefs builds the project references of a create: the
// endpoint's own project first, then each shared project.
func seGenericV2ProjectRefs(ownerID uuid.UUID, sharedIDs []string, name, description string) (*[]serviceendpoint.ServiceEndpointProjectReference, error) {
	shared, err := seGenericV2ShareRefs(sharedIDs, name, description)
	if err != nil {
		return nil, err
	}
	refs := append([]serviceendpoint.ServiceEndpointProjectReference{{
		ProjectReference: &serviceendpoint.ProjectReference{Id: &ownerID},
		Name:             &name,
		Description:      &description,
	}}, *shared...)
	return &refs, nil
}

// seGenericV2SharingReflected reports whether a reading of the endpoint shows
// the wanted sharing: the shared projects equal want and isShared agrees. A
// write's own response can carry the new project list yet a stale isShared.
func seGenericV2SharingReflected(ep *serviceendpoint.ServiceEndpoint, project string, want []string) bool {
	if ep == nil {
		return false
	}
	isShared := ep.IsShared != nil && *ep.IsShared // the service may leave a false out
	return seGenericV2SameIDs(seGenericV2SharedProjectIDs(ep, project), want) && isShared == (len(want) > 0)
}

// seGenericV2AwaitSharing reads the endpoint until the projects it is shared
// with equal want, and returns that reading. It polls on a bounded schedule
// and stops with a clear error when the service has not caught up in time.
// seen, when non-nil, is a reading the caller already holds (a write's own
// response); it is checked before any read is issued.
func seGenericV2AwaitSharing(
	ctx context.Context,
	c *client.AggregatedClient,
	endpointID uuid.UUID,
	project string,
	want []string,
	seen *serviceendpoint.ServiceEndpoint,
	timeout, interval time.Duration,
) (*serviceendpoint.ServiceEndpoint, error) {
	if seGenericV2SharingReflected(seen, project, want) {
		return seen, nil
	}
	var got []string
	ep, err := retry.UntilValue(ctx, retry.Options{
		What:      fmt.Sprintf("the projects service endpoint %s is shared with to equal %v", endpointID, want),
		Timeout:   timeout,
		Interval:  interval,
		Retryable: utils.ResponseWasNotFound,
	}, func(ctx context.Context) (*serviceendpoint.ServiceEndpoint, bool, error) {
		ep, err := c.ServiceEndpointClient.GetServiceEndpointDetails(ctx, serviceendpoint.GetServiceEndpointDetailsArgs{
			EndpointId: &endpointID,
			Project:    &project,
		})
		if err != nil {
			if utils.ResponseWasNotFound(err) {
				return nil, false, err
			}
			return nil, false, fmt.Errorf("reading service endpoint %s: %w", endpointID, err)
		}
		if ep == nil || ep.Id == nil {
			return nil, false, nil
		}
		got = seGenericV2SharedProjectIDs(ep, project)
		return ep, seGenericV2SharingReflected(ep, project, want), nil
	})
	if err != nil {
		return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
			return fmt.Sprintf("service endpoint %s: shared projects are %v after %s, expected %v", endpointID, got, t.Timeout, want)
		})
	}
	return ep, nil
}

// ── plan modifier for the created_by object ───────────────────────────────────

type seGenericV2UseStateForUnknownObjectModifier struct{}

func seGenericV2UseStateForUnknownObject() planmodifier.Object {
	return seGenericV2UseStateForUnknownObjectModifier{}
}

func (m seGenericV2UseStateForUnknownObjectModifier) Description(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m seGenericV2UseStateForUnknownObjectModifier) MarkdownDescription(_ context.Context) string {
	return "uses prior state value when unknown"
}

func (m seGenericV2UseStateForUnknownObjectModifier) PlanModifyObject(_ context.Context, req planmodifier.ObjectRequest, resp *planmodifier.ObjectResponse) {
	if !req.PlanValue.IsUnknown() || req.StateValue.IsNull() {
		return
	}
	resp.PlanValue = req.StateValue
}
