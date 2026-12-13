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
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/retry"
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

// featureFlagSettleTimeout, featureFlagRewriteAfter, featureFlagSettleInterval
// and featureFlagStableReads bound how long Create, Update and Delete wait for
// the service to serve the state that was just written.
// They are variables so a unit test can shorten them.
var (
	featureFlagSettleTimeout  = 120 * time.Second
	featureFlagSettleInterval = time.Second
	featureFlagRewriteAfter   = 20 * time.Second
	featureFlagStableReads    = 5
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

// featureFlagWriteError marks an error returned by the write itself, as opposed
// to the wait for the service to serve what was written.
type featureFlagWriteError struct{ err error }

func (e featureFlagWriteError) Error() string { return e.err.Error() }
func (e featureFlagWriteError) Unwrap() error { return e.err }

// featureFlagSettledWrite writes a feature state and waits until the service
// serves it consistently. Azure DevOps answers feature-state reads from several
// nodes whose caches go stale at different times: right after a write a read
// can return the previous state, and one matching read does not mean the next
// one will match. The wait therefore needs featureFlagStableReads matching
// reads in a row, and the write is re-issued when the state does not settle
// within featureFlagRewriteAfter (a write that raced a stale node can be
// dropped). It returns the last matching read.
func featureFlagSettledWrite(ctx context.Context, fc featuremanagementapi.Client, featureID string, scope featureFlagScope, want featuremanagementapi.ContributedFeatureEnabledValue, reason, reasonCode types.String) (*featuremanagementapi.ContributedFeatureState, error) {
	return featureFlagSettledWriteThen(ctx, fc, featureID, scope, want, reason, reasonCode, nil)
}

// featureFlagSettledWriteThen is featureFlagSettledWrite with a hook that runs once, as soon as
// the service has accepted the first write and before the wait that can still fail.
func featureFlagSettledWriteThen(ctx context.Context, fc featuremanagementapi.Client, featureID string, scope featureFlagScope, want featuremanagementapi.ContributedFeatureEnabledValue, reason, reasonCode types.String, accepted func()) (*featuremanagementapi.ContributedFeatureState, error) {
	var last string
	// Each round writes, then waits up to featureFlagRewriteAfter for the state to read
	// back stably; a write that raced a stale node can be dropped, so the next round writes again.
	state, err := retry.UntilValue(ctx, retry.Options{
		What:     fmt.Sprintf("feature %q at scope %s to reach state %q", featureID, scope, want),
		Timeout:  featureFlagSettleTimeout,
		Interval: featureFlagSettleInterval,
	}, func(ctx context.Context) (*featuremanagementapi.ContributedFeatureState, bool, error) {
		if err := featureFlagSet(ctx, fc, featureID, scope, want, reason, reasonCode); err != nil {
			return nil, false, featureFlagWriteError{err: err}
		}
		if accepted != nil {
			accepted()
			accepted = nil
		}
		attemptCtx, attemptCancel := context.WithTimeout(ctx, featureFlagRewriteAfter)
		defer attemptCancel()
		state, attemptLast := featureFlagAwaitStable(attemptCtx, fc, featureID, scope, string(want))
		last = attemptLast
		return state, state != nil, nil
	})
	if err != nil {
		if retry.IsTimeout(err) {
			return nil, retry.Describe(err, func(t *retry.TimeoutError) string {
				return fmt.Sprintf("feature %q at scope %s did not reach state %q within %s: %s", featureID, scope, want, t.Timeout, last)
			})
		}
		return nil, err
	}
	return state, nil
}

// featureFlagAwaitStable polls the read path until featureFlagStableReads
// consecutive reads serve the wanted state. It returns the last read on
// success and nil, with a description of what the service kept saying, when
// the context ends first. A failed read is not final: the nodes that answer
// reads come and go, so it restarts the run and is named if the wait ends.
func featureFlagAwaitStable(ctx context.Context, fc featuremanagementapi.Client, featureID string, scope featureFlagScope, want string) (*featuremanagementapi.ContributedFeatureState, string) {
	last := "no state returned"
	state, err := retry.UntilValue(ctx, retry.Options{
		What:      fmt.Sprintf("feature %q to serve state %q", featureID, want),
		Interval:  featureFlagSettleInterval,
		Stable:    featureFlagStableReads,
		Retryable: func(error) bool { return true },
	}, func(ctx context.Context) (*featuremanagementapi.ContributedFeatureState, bool, error) {
		state, err := featureFlagGet(ctx, fc, featureID, scope)
		switch {
		case err != nil:
			last = err.Error()
			return nil, false, err
		case state != nil && state.State != nil && string(*state.State) == want:
			return state, true, nil
		case state != nil && state.State != nil:
			last = fmt.Sprintf("service still reports state %q", string(*state.State))
		}
		return nil, false, nil
	})
	if err != nil {
		return nil, last
	}
	return state, last
}
