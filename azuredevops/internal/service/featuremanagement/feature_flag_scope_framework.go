package featuremanagement

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	featuremanagementapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/featuremanagement"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/converter"
)

const (
	// featureFlagScopeProject is the only named setting scope that Azure DevOps
	// Services feature definitions advertise (every other definition is
	// organization-wide, which the API models as a null setting scope).
	featureFlagScopeProject = "project"

	// featureFlagUserScope is the user scope every feature flag is managed at:
	// "host" applies to all users, "me" is a per-user preference.
	featureFlagUserScope = "host"

	featureFlagIDSeparator = "/"
)

var featureFlagUUIDRegexp = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// featureFlagSettleTimeout and featureFlagSettleInterval bound how long Create
// and Update wait for the service to serve the state that was just written.
// They are variables so a unit test can shorten them.
var (
	featureFlagSettleTimeout  = 90 * time.Second
	featureFlagSettleInterval = 2 * time.Second
)

// featureFlagScope is where a feature state applies. The zero value is the
// organization (host) scope; a named scope carries both a name and a value.
type featureFlagScope struct {
	Name  string
	Value string
}

func (s featureFlagScope) isOrganization() bool {
	return s.Name == "" && s.Value == ""
}

func (s featureFlagScope) String() string {
	if s.isOrganization() {
		return "organization"
	}
	return s.Name + featureFlagIDSeparator + s.Value
}

// featureFlagScopeOf builds the scope from the optional scope_name and
// scope_value attributes.
func featureFlagScopeOf(name, value types.String) featureFlagScope {
	return featureFlagScope{Name: name.ValueString(), Value: value.ValueString()}
}

// featureFlagID is the composite resource id: "<feature_id>" for the
// organization scope, "<feature_id>/<scope_name>/<scope_value>" otherwise.
func featureFlagID(featureID string, scope featureFlagScope) string {
	if scope.isOrganization() {
		return featureID
	}
	return strings.Join([]string{featureID, scope.Name, scope.Value}, featureFlagIDSeparator)
}

// parseFeatureFlagID is the inverse of featureFlagID.
func parseFeatureFlagID(id string) (string, featureFlagScope, error) {
	parts := strings.Split(id, featureFlagIDSeparator)
	for _, p := range parts {
		if p == "" {
			return "", featureFlagScope{}, fmt.Errorf("invalid feature flag id %q: empty segment", id)
		}
	}
	switch len(parts) {
	case 1:
		return parts[0], featureFlagScope{}, nil
	case 3:
		scope := featureFlagScope{Name: parts[1], Value: parts[2]}
		if diags := featureFlagValidateScope(types.StringValue(scope.Name), types.StringValue(scope.Value)); diags.HasError() {
			return "", featureFlagScope{}, fmt.Errorf("invalid feature flag id %q: %s", id, diags[0].Detail())
		}
		return parts[0], scope, nil
	default:
		return "", featureFlagScope{}, fmt.Errorf(
			"invalid feature flag id %q: expected \"<feature_id>\" or \"<feature_id>/<scope_name>/<scope_value>\"", id,
		)
	}
}

// featureFlagValidateScope checks the scope_name / scope_value pair. Both unset
// means the organization scope; otherwise both must be set, the name must be a
// scope the service advertises, and a project scope value must be a project id.
func featureFlagValidateScope(name, value types.String) diag.Diagnostics {
	var d diag.Diagnostics
	if name.IsUnknown() || value.IsUnknown() {
		return d
	}
	switch {
	case name.IsNull() && value.IsNull():
		return d
	case name.IsNull():
		d.AddAttributeError(path.Root("scope_name"), "Missing scope_name",
			"scope_name must be set together with scope_value; omit both to manage the organization-wide state.")
		return d
	case value.IsNull():
		d.AddAttributeError(path.Root("scope_value"), "Missing scope_value",
			"scope_value must be set together with scope_name; omit both to manage the organization-wide state.")
		return d
	}
	if name.ValueString() != featureFlagScopeProject {
		d.AddAttributeError(path.Root("scope_name"), "Invalid scope_name",
			fmt.Sprintf("scope_name must be %q (the only named scope feature definitions advertise), got %q. Omit scope_name and scope_value for the organization-wide state.",
				featureFlagScopeProject, name.ValueString()))
		return d
	}
	if !featureFlagUUIDRegexp.MatchString(value.ValueString()) {
		d.AddAttributeError(path.Root("scope_value"), "Invalid scope_value",
			fmt.Sprintf("scope_value must be a project id (UUID) when scope_name is %q, got %q. The service accepts any string here and would store the state under a key no project uses.",
				featureFlagScopeProject, value.ValueString()))
	}
	return d
}

// featureFlagSet writes a feature state at the given scope.
func featureFlagSet(ctx context.Context, fc featuremanagementapi.Client, featureID string, scope featureFlagScope, state featuremanagementapi.ContributedFeatureEnabledValue, reason, reasonCode types.String) error {
	feature := &featuremanagementapi.ContributedFeatureState{
		FeatureId: converter.String(featureID),
		State:     &state,
		Scope: &featuremanagementapi.ContributedFeatureSettingScope{
			UserScoped: converter.Bool(false),
		},
	}
	var reasonArg, reasonCodeArg *string
	if !reason.IsNull() && !reason.IsUnknown() {
		reasonArg = converter.String(reason.ValueString())
	}
	if !reasonCode.IsNull() && !reasonCode.IsUnknown() {
		reasonCodeArg = converter.String(reasonCode.ValueString())
	}

	if scope.isOrganization() {
		_, err := fc.SetFeatureState(ctx, featuremanagementapi.SetFeatureStateArgs{
			Feature:    feature,
			FeatureId:  converter.String(featureID),
			UserScope:  converter.String(featureFlagUserScope),
			Reason:     reasonArg,
			ReasonCode: reasonCodeArg,
		})
		return err
	}
	feature.Scope.SettingScope = converter.String(scope.Name)
	_, err := fc.SetFeatureStateForScope(ctx, featuremanagementapi.SetFeatureStateForScopeArgs{
		Feature:    feature,
		FeatureId:  converter.String(featureID),
		UserScope:  converter.String(featureFlagUserScope),
		ScopeName:  converter.String(scope.Name),
		ScopeValue: converter.String(scope.Value),
		Reason:     reasonArg,
		ReasonCode: reasonCodeArg,
	})
	return err
}

// featureFlagGet reads the effective feature state at the given scope.
func featureFlagGet(ctx context.Context, fc featuremanagementapi.Client, featureID string, scope featureFlagScope) (*featuremanagementapi.ContributedFeatureState, error) {
	if scope.isOrganization() {
		return fc.GetFeatureState(ctx, featuremanagementapi.GetFeatureStateArgs{
			FeatureId: converter.String(featureID),
			UserScope: converter.String(featureFlagUserScope),
		})
	}
	return fc.GetFeatureStateForScope(ctx, featuremanagementapi.GetFeatureStateForScopeArgs{
		FeatureId:  converter.String(featureID),
		UserScope:  converter.String(featureFlagUserScope),
		ScopeName:  converter.String(scope.Name),
		ScopeValue: converter.String(scope.Value),
	})
}

// featureFlagAwaitState polls the read path until it serves the state that was
// written, because the service answers reads with the previous state for a few
// seconds after a write. It returns the last read that matched, or a clear
// error when the timeout passes or the context ends.
func featureFlagAwaitState(ctx context.Context, fc featuremanagementapi.Client, featureID string, scope featureFlagScope, want string) (*featuremanagementapi.ContributedFeatureState, error) {
	ctx, cancel := context.WithTimeout(ctx, featureFlagSettleTimeout)
	defer cancel()

	last := "no state returned"
	for {
		state, err := featureFlagGet(ctx, fc, featureID, scope)
		switch {
		case err != nil && ctx.Err() == nil:
			last = err.Error()
		case err == nil && state != nil && state.State != nil && string(*state.State) == want:
			return state, nil
		case err == nil && state != nil && state.State != nil:
			last = fmt.Sprintf("service still reports state %q", string(*state.State))
		}

		timer := time.NewTimer(featureFlagSettleInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, fmt.Errorf("feature %q at scope %s did not reach state %q within %s: %s",
				featureID, scope, want, featureFlagSettleTimeout, last)
		case <-timer.C:
		}
	}
}
