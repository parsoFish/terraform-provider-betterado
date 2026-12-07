package advancedsecurity

// SecretProtectionFeatures is the Secret Protection half of a repository's
// enablement. Fields the service leaves out are nil.
type SecretProtectionFeatures struct {
	SecretProtectionEnabled                   *bool   `json:"secretProtectionEnabled,omitempty"`
	SecretProtectionEnablementLastChangedDate *string `json:"secretProtectionEnablementLastChangedDate,omitempty"`
	SecretProtectionChangedBy                 *string `json:"secretProtectionChangedBy,omitempty"`
}

// CodeSecurityFeatures is the Code Security half of a repository's enablement.
// The five feature flags are null on the service until they are set once.
type CodeSecurityFeatures struct {
	CodeSecurityEnabled                   *bool   `json:"codeSecurityEnabled,omitempty"`
	CodeSecurityEnablementLastChangedDate *string `json:"codeSecurityEnablementLastChangedDate,omitempty"`
	CodeSecurityChangedBy                 *string `json:"codeSecurityChangedBy,omitempty"`
	DependabotEnabled                     *bool   `json:"dependabotEnabled,omitempty"`
	DependencyScanningInjectionEnabled    *bool   `json:"dependencyScanningInjectionEnabled,omitempty"`
	CodeQLEnabled                         *bool   `json:"codeQLEnabled,omitempty"`
	AutofixEnabled                        *bool   `json:"autofixEnabled,omitempty"`
	MalwareAlertsEnabled                  *bool   `json:"malwareAlertsEnabled,omitempty"`
}

// EnablementOnCreateSettings are the defaults applied to repositories created
// after the setting is changed.
type EnablementOnCreateSettings struct {
	EnableSecretProtectionOnCreate *bool `json:"enableSecretProtectionOnCreate,omitempty"`
	EnableCodeSecurityOnCreate     *bool `json:"enableCodeSecurityOnCreate,omitempty"`
}

// RepoEnablement is the enablement of one repository (api-version 7.2-preview.3).
// It is both the body of the repository route and an element of the
// organisation and project lists; it is also the body of a repository update,
// where nil fields are left out and so left unchanged.
type RepoEnablement struct {
	IsBundledSKU             *bool                     `json:"isBundledSKU,omitempty"`
	ProjectID                *string                   `json:"projectId,omitempty"`
	RepositoryID             *string                   `json:"repositoryId,omitempty"`
	SecretProtectionFeatures *SecretProtectionFeatures `json:"secretProtectionFeatures,omitempty"`
	CodeSecurityFeatures     *CodeSecurityFeatures     `json:"codeSecurityFeatures,omitempty"`
}

// ScopeEnablement is the body of the organisation and the project routes: the
// on-create defaults of the scope and the enablement of every repository in it.
type ScopeEnablement struct {
	IsBundledSKU               *bool                       `json:"isBundledSKU,omitempty"`
	EnablementOnCreateSettings *EnablementOnCreateSettings `json:"enablementOnCreateSettings,omitempty"`
	ReposEnablementStatus      *[]RepoEnablement           `json:"reposEnablementStatus,omitempty"`
}

// ScopeEnablementUpdate is the body of an organisation or project update. Only
// the on-create defaults are sent: a bulk change of every repository is a
// one-shot operation that has no state to read back.
type ScopeEnablementUpdate struct {
	EnablementOnCreateSettings *EnablementOnCreateSettings `json:"enablementOnCreateSettings,omitempty"`
}
