package identity

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/azure-devops-go-api/azuredevops/v7/identity"
)

// Wire shape of one entry of an identity's property bag:
// {"Name": {"$type": "System.String", "$value": "..."}}.
const (
	identityRecordTypeKey     = "$type"
	identityRecordValueKey    = "$value"
	identityRecordStringType  = "System.String"
	identityRecordAllProps    = "*"
	identityRecordNotFoundFmt = "no identity matches %s"
)

// identityRecordQueryMembershipValues are the membership depths ReadIdentity accepts.
var identityRecordQueryMembershipValues = []string{"None", "Direct", "Expanded", "ExpandedUp", "ExpandedDown"}

// identityRecordPropertiesToMap flattens an identity's property bag to name -> text.
// A typed entry yields its $value (rendered as JSON when it is not a string); an
// entry without the type wrapper is taken as the value itself.
func identityRecordPropertiesToMap(raw interface{}) (map[string]string, error) {
	out := map[string]string{}
	if raw == nil {
		return out, nil
	}
	bag, ok := raw.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("identity properties are %T, expected an object", raw)
	}
	for name, entry := range bag {
		value := entry
		if typed, isTyped := entry.(map[string]interface{}); isTyped {
			if v, hasValue := typed[identityRecordValueKey]; hasValue {
				value = v
			}
		}
		text, err := identityRecordValueText(value)
		if err != nil {
			return nil, fmt.Errorf("identity property %q: %w", name, err)
		}
		out[name] = text
	}
	return out, nil
}

func identityRecordValueText(v interface{}) (string, error) {
	switch typed := v.(type) {
	case nil:
		return "", nil
	case string:
		return typed, nil
	default:
		b, err := json.Marshal(typed)
		if err != nil {
			return "", err
		}
		return string(b), nil
	}
}

// identityRecordStringProperty is the wire form of one string property.
func identityRecordStringProperty(value string) map[string]interface{} {
	return map[string]interface{}{
		identityRecordTypeKey:  identityRecordStringType,
		identityRecordValueKey: value,
	}
}

func identityRecordString(v *string) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(*v)
}

// identityRecordFlag reads a flag the service leaves out when it is false.
func identityRecordFlag(v *bool) types.Bool {
	return types.BoolValue(v != nil && *v)
}

func identityRecordInt(v *int) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

func identityRecordUUID(v *uuid.UUID) types.String {
	if v == nil {
		return types.StringNull()
	}
	return types.StringValue(v.String())
}

func identityRecordStringList(v *[]string) (types.List, diag.Diagnostics) {
	if v == nil {
		return types.ListNull(types.StringType), nil
	}
	return types.ListValueFrom(context.Background(), types.StringType, *v)
}

func identityRecordUUIDList(v *[]uuid.UUID) (types.List, diag.Diagnostics) {
	if v == nil {
		return types.ListNull(types.StringType), nil
	}
	ids := make([]string, 0, len(*v))
	for _, id := range *v {
		ids = append(ids, id.String())
	}
	return types.ListValueFrom(context.Background(), types.StringType, ids)
}

// identityRecordPresent reports whether the service returned an identity: an unknown
// key is answered with 200 and a null body, which decodes to an empty identity.
func identityRecordPresent(rec *identity.Identity) bool {
	return rec != nil && rec.Id != nil
}

// identityRecordPickOne selects the single identity of a ReadIdentities answer, dropping
// the empty elements the service returns for keys it does not know.
func identityRecordPickOne(records *[]identity.Identity, key string) (*identity.Identity, error) {
	var found []identity.Identity
	if records != nil {
		for _, rec := range *records {
			if identityRecordPresent(&rec) {
				found = append(found, rec)
			}
		}
	}
	switch len(found) {
	case 0:
		return nil, fmt.Errorf(identityRecordNotFoundFmt, key)
	case 1:
		return &found[0], nil
	default:
		return nil, fmt.Errorf("%s matches %d identities, expected one", key, len(found))
	}
}

// identityUUIDValidator rejects a string that is not a UUID at plan time.
type identityUUIDValidator struct{}

func (identityUUIDValidator) Description(_ context.Context) string { return "value must be a UUID" }

func (v identityUUIDValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (identityUUIDValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := uuid.Parse(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid identity id",
			fmt.Sprintf("%q is not a valid UUID: %s", req.ConfigValue.ValueString(), err))
	}
}

// identityRecordClearedProperty is the wire form of a property dropped from the bag.
func identityRecordClearedProperty() map[string]interface{} {
	return map[string]interface{}{
		identityRecordTypeKey:  identityRecordStringType,
		identityRecordValueKey: nil,
	}
}

// identityRecordPropertyFilter joins property names into the comma-separated query value.
func identityRecordPropertyFilter(names []string) string {
	return strings.Join(names, ",")
}
