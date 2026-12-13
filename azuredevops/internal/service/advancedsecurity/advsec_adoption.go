package advancedsecurity

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/adoption"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/utils/sdk/advancedsecurity"
)

// The enablement resources adopt the settings the scope already has when they are
// created and put them back on destroy (AGENTS.md rule 6). This is the private-state
// key of the record.
const advsecAdoptionPriorKey = "prior"

// advsecScopeRecord is what an organisation or a project had before the resource
// managed it: its two on-create defaults. A default the service leaves unset is off.
type advsecScopeRecord struct {
	SecretProtection bool `json:"enableSecretProtectionOnCreate"`
	CodeSecurity     bool `json:"enableCodeSecurityOnCreate"`
}

func advsecScopeRecordOf(got *advancedsecurity.ScopeEnablement) advsecScopeRecord {
	var record advsecScopeRecord
	if got != nil && got.EnablementOnCreateSettings != nil {
		s := got.EnablementOnCreateSettings
		record.SecretProtection = s.EnableSecretProtectionOnCreate != nil && *s.EnableSecretProtectionOnCreate
		record.CodeSecurity = s.EnableCodeSecurityOnCreate != nil && *s.EnableCodeSecurityOnCreate
	}
	return record
}

// advsecScopeAdopt records the on-create defaults the scope has now.
func advsecScopeAdopt(ctx context.Context, what string, ops advsecScopeOps, store adoption.Store) diag.Diagnostics {
	var diags diag.Diagnostics
	current, err := ops.get(ctx)
	if err == nil && current == nil {
		err = errors.New("the service returned no settings")
	}
	if err != nil {
		diags.AddError("Error reading the Advanced Security settings before adopting them",
			fmt.Sprintf("reading the Advanced Security settings of %s: %s", what, err))
		return diags
	}
	diags.Append(adoption.Record(ctx, store, advsecAdoptionPriorKey, advsecScopeRecordOf(current))...)
	return diags
}

// advsecScopeRestore puts the recorded on-create defaults back and reads them back. An imported
// resource has no record and leaves them as they are.
func advsecScopeRestore(ctx context.Context, what string, ops advsecScopeOps, store adoption.Store) diag.Diagnostics {
	return adoption.Restore(ctx, store, adoption.Plan[advsecScopeRecord]{
		What: "Advanced Security settings of " + what,
		Key:  advsecAdoptionPriorKey,
		Put: func(ctx context.Context, want advsecScopeRecord) error {
			secret, code := want.SecretProtection, want.CodeSecurity
			return ops.update(ctx, advancedsecurity.ScopeEnablementUpdate{EnablementOnCreateSettings: &advancedsecurity.EnablementOnCreateSettings{
				EnableSecretProtectionOnCreate: &secret,
				EnableCodeSecurityOnCreate:     &code,
			}})
		},
		Get: func(ctx context.Context) (advsecScopeRecord, error) {
			got, err := ops.get(ctx)
			if err != nil {
				return advsecScopeRecord{}, err
			}
			return advsecScopeRecordOf(got), nil
		},
		Matches: func(want, got advsecScopeRecord) bool { return want == got },
		Gone:    utils.ResponseWasNotFound,
		Timeout: advsecSettleTimeout, Interval: advsecSettleInterval,
	})
}

// repositoryEnablementRecord is what a repository had before the resource managed it. A
// feature flag the service has never set is nil: it cannot be unset, so it is put back as off.
type repositoryEnablementRecord struct {
	SecretProtection            *bool `json:"secretProtectionEnabled"`
	CodeSecurity                *bool `json:"codeSecurityEnabled"`
	Dependabot                  *bool `json:"dependabotEnabled"`
	DependencyScanningInjection *bool `json:"dependencyScanningInjectionEnabled"`
	CodeQL                      *bool `json:"codeQLEnabled"`
	Autofix                     *bool `json:"autofixEnabled"`
	MalwareAlerts               *bool `json:"malwareAlertsEnabled"`
}

func repositoryEnablementRecordOf(got *advancedsecurity.RepoEnablement) repositoryEnablementRecord {
	var record repositoryEnablementRecord
	if got == nil {
		return record
	}
	if s := got.SecretProtectionFeatures; s != nil {
		record.SecretProtection = s.SecretProtectionEnabled
	}
	if c := got.CodeSecurityFeatures; c != nil {
		record.CodeSecurity = c.CodeSecurityEnabled
		record.Dependabot = c.DependabotEnabled
		record.DependencyScanningInjection = c.DependencyScanningInjectionEnabled
		record.CodeQL = c.CodeQLEnabled
		record.Autofix = c.AutofixEnabled
		record.MalwareAlerts = c.MalwareAlertsEnabled
	}
	return record
}

// fields lists the record's flags next to the live ones, in a fixed order.
func (r repositoryEnablementRecord) fields() []*bool {
	return []*bool{r.SecretProtection, r.CodeSecurity, r.Dependabot, r.DependencyScanningInjection, r.CodeQL, r.Autofix, r.MalwareAlerts}
}

// repositoryEnablementRecordMatches reports whether got shows want: a flag recorded as unset
// matches a flag that is unset or off.
func repositoryEnablementRecordMatches(want, got repositoryEnablementRecord) bool {
	wf, gf := want.fields(), got.fields()
	for i := range wf {
		w, g := wf[i], gf[i]
		switch {
		case w == nil:
			if g != nil && *g {
				return false
			}
		case g == nil || *g != *w:
			return false
		}
	}
	return true
}

// repositoryEnablementRestoreBody builds the update that puts want back over current: every
// recorded flag is sent, and a flag recorded as unset is sent as off only if it is on now.
func repositoryEnablementRestoreBody(want, current repositoryEnablementRecord) advancedsecurity.RepoEnablement {
	off := false
	pick := func(w, c *bool) *bool {
		switch {
		case w != nil:
			v := *w
			return &v
		case c != nil && *c:
			return &off
		}
		return nil
	}
	body := advancedsecurity.RepoEnablement{}
	if v := pick(want.SecretProtection, current.SecretProtection); v != nil {
		body.SecretProtectionFeatures = &advancedsecurity.SecretProtectionFeatures{SecretProtectionEnabled: v}
	}
	code := advancedsecurity.CodeSecurityFeatures{
		CodeSecurityEnabled:                pick(want.CodeSecurity, current.CodeSecurity),
		DependabotEnabled:                  pick(want.Dependabot, current.Dependabot),
		DependencyScanningInjectionEnabled: pick(want.DependencyScanningInjection, current.DependencyScanningInjection),
		CodeQLEnabled:                      pick(want.CodeQL, current.CodeQL),
		AutofixEnabled:                     pick(want.Autofix, current.Autofix),
		MalwareAlertsEnabled:               pick(want.MalwareAlerts, current.MalwareAlerts),
	}
	if code != (advancedsecurity.CodeSecurityFeatures{}) {
		body.CodeSecurityFeatures = &code
	}
	return body
}

// repositoryEnablementAdopt records the settings the repository has now.
func repositoryEnablementAdopt(ctx context.Context, c advancedsecurity.Client, project, repository string, store adoption.Store) diag.Diagnostics {
	var diags diag.Diagnostics
	current, err := c.GetRepositoryEnablement(ctx, project, repository)
	if err == nil && current == nil {
		err = errors.New("the service returned no settings")
	}
	if err != nil {
		diags.AddError("Error reading the Advanced Security settings before adopting them",
			fmt.Sprintf("reading the Advanced Security settings of repository %q in project %q: %s", repository, project, err))
		return diags
	}
	diags.Append(adoption.Record(ctx, store, advsecAdoptionPriorKey, repositoryEnablementRecordOf(current))...)
	return diags
}

// repositoryEnablementRestore puts the recorded settings back and reads them back. An imported
// resource has no record and leaves them as they are.
func repositoryEnablementRestore(ctx context.Context, c advancedsecurity.Client, project, repository string, store adoption.Store) diag.Diagnostics {
	read := func(ctx context.Context) (repositoryEnablementRecord, error) {
		got, err := c.GetRepositoryEnablement(ctx, project, repository)
		if err != nil {
			return repositoryEnablementRecord{}, err
		}
		return repositoryEnablementRecordOf(got), nil
	}
	return adoption.Restore(ctx, store, adoption.Plan[repositoryEnablementRecord]{
		What: fmt.Sprintf("Advanced Security settings of repository %q in project %q", repository, project),
		Key:  advsecAdoptionPriorKey,
		Put: func(ctx context.Context, want repositoryEnablementRecord) error {
			current, err := read(ctx)
			if err != nil {
				return err
			}
			body := repositoryEnablementRestoreBody(want, current)
			if body.SecretProtectionFeatures == nil && body.CodeSecurityFeatures == nil {
				return nil // nothing was ever set and nothing is on
			}
			return c.UpdateRepositoryEnablement(ctx, project, repository, body)
		},
		Get:     read,
		Matches: repositoryEnablementRecordMatches,
		Gone:    utils.ResponseWasNotFound,
		Timeout: advsecSettleTimeout, Interval: advsecSettleInterval,
	})
}
