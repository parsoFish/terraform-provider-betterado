package permissions

// acl_permissions_spec.go describes one permissions resource (and its data source) that reads and
// writes a principal's entry on one security token through the namespace ACL API. A type is a
// small aclPermissionsSpec: its names and words, the attributes its token is built from, how the
// token becomes a namespace, and the few places where the service or the type behaves
// differently. aclPermissionsResource and aclPermissionsDataSource own everything else.

import (
	"context"
	"regexp"
	"time"

	datasourceschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/client"
	securityhelper "github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/service/permissions/utils"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/utils/validate"
)

const (
	// aclPermissionsDefaultTimeout bounds how long Create and Update wait for the service to
	// report the permissions that were written; the `timeouts` block overrides it.
	aclPermissionsDefaultTimeout = 10 * time.Minute
	// aclPermissionsPermissionsDescription describes the permissions attribute of the resources.
	aclPermissionsPermissionsDescription = "Permission name to `allow`, `deny` or `notset` (any letter case)."
)

// aclPermissionsPollInterval is how often the sync loop re-reads the ACL after a write. A variable
// so the unit tests can shorten it.
var aclPermissionsPollInterval = 5 * time.Second

var (
	aclPermissionsNotBlankRegex = regexp.MustCompile(`\S`)
	// permissionsUUIDRegex matches a canonical UUID.
	permissionsUUIDRegex = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
)

// aclAbsentPolicy says what Read does when the token has no ACL at all.
type aclAbsentPolicy int

const (
	// aclAbsentRemoves drops the resource from state.
	aclAbsentRemoves aclAbsentPolicy = iota
	// aclAbsentKeepsNotSet drops the resource unless every permission it manages is "notset",
	// the one configuration an absent ACL satisfies.
	aclAbsentKeepsNotSet
)

// aclWaitPolicy says when the wait after a write counts the service as caught up.
type aclWaitPolicy int

const (
	// aclWaitNeedsACL needs the permissions to read back and the ACL to exist.
	aclWaitNeedsACL aclWaitPolicy = iota
	// aclWaitAcceptsNotSet also accepts an absent ACL when every written permission is "notset":
	// writing nothing but "notset" can leave no ACL behind.
	aclWaitAcceptsNotSet
	// aclWaitIgnoresACL needs only the permissions to read back.
	aclWaitIgnoresACL
)

// aclWords are the phrases the descriptions of a type's attributes are made of.
type aclWords struct {
	// On is what the permissions are held on, as the resource says it: "the library", "this folder".
	On string
	// Of is the subject of the inherit_permissions description: "the library token", "this area".
	Of string
	// Parent names what the token inherits from: "token", "area". The plural adds an "s".
	Parent string
	// DataOf, DataNull and DataSetOn are the same phrases as the data source says them:
	// "the token" in "Whether the ACL of the token inherits", "the token" in "Null when the token has
	// no ACL", "the library token" in "set on the library token itself".
	DataOf, DataNull, DataSetOn string
}

// aclScope is one attribute the token is built from.
type aclScope struct {
	Name string
	// Attribute and DataAttribute are the attribute in the resource and in the data source.
	Attribute     schema.Attribute
	DataAttribute datasourceschema.Attribute
	// NullWhenEmpty makes an import write null, not "", for a scope value the ID does not carry.
	NullWhenEmpty bool
}

// aclImportID is a parsed import ID.
type aclImportID struct {
	// Scope holds the scope attribute values the ID names ("" for one it does not).
	Scope     map[string]string
	Principal string
	// Token is the ACL token the ID carries verbatim, or "" when the token is derived from Scope.
	Token string
}

// aclNamespaceFunc opens the security namespace on the token of the scope values (a null or unknown
// attribute reads as "").
type aclNamespaceFunc func(ctx context.Context, c *client.AggregatedClient, scope map[string]string) (*securityhelper.SecurityNamespace, error)

// aclPermissionsSpec describes one permissions type.
type aclPermissionsSpec struct {
	// TypeSuffix is the type name after the provider prefix: "library_permissions".
	TypeSuffix string
	// Description and DataDescription are the schema descriptions of the resource and the data source.
	Description, DataDescription string
	// IDDescription is the description of the resource's id, "" for none.
	IDDescription string
	// IDVolatile leaves the id out of UseStateForUnknown: the token it holds can change in place.
	IDVolatile bool
	Words      aclWords
	// Scope lists the attributes the token is built from, in the order the plan check reads them.
	Scope []aclScope

	// Namespace opens the namespace on the token of the scope values.
	Namespace aclNamespaceFunc
	// ResolveError, when set, prefixes ("getting build definition") an error of Namespace in Read,
	// Delete, import, apply and the data source, for a token that is looked up rather than built.
	ResolveError string
	// WriteNamespace, when set, opens the namespace on Create and Update instead of Namespace; the
	// timeout bounds a wait for the object the token hangs on to become visible.
	WriteNamespace func(ctx context.Context, c *client.AggregatedClient, scope map[string]string, timeout time.Duration) (*securityhelper.SecurityNamespace, error)
	// Gone reports that an error of Namespace means the object the token hangs on no longer exists:
	// Read removes the resource, Delete and the plan check have nothing to do.
	Gone func(error) bool
	// GoneMessage, when set, is the error import and the data source report for such an object.
	GoneMessage func(scope map[string]string) string
	// ACEGone reports that an error of reading the principal's entry means the entry is gone.
	ACEGone func(error) bool

	Absent aclAbsentPolicy
	Wait   aclWaitPolicy

	// ParseImport splits an import ID.
	ParseImport func(id string) (aclImportID, error)
	// ImportKeepsID makes the state id the import ID as given, not the token the namespace reports.
	ImportKeepsID bool
	// ImportCheck, when set, rejects an import whose ID does not match the namespace opened for it.
	ImportCheck func(scope map[string]string, id aclImportID, sn *securityhelper.SecurityNamespace) error
}

func (s aclPermissionsSpec) typeName() string { return "betterado_" + s.TypeSuffix }

// aclProjectIDScope is the project_id scope attribute: the project the token belongs to. required
// says whether it must be set; the description is that of the data source, the resource has none.
func aclProjectIDScope(required bool, dataDescription string) aclScope {
	resourceAttribute := schema.StringAttribute{
		Required:      required,
		Optional:      !required,
		PlanModifiers: []planmodifier.String{ppRequiresReplaceString()},
		Validators:    []validator.String{validate.UUIDStringCanonical()},
	}
	dataAttribute := datasourceschema.StringAttribute{
		Required:    required,
		Optional:    !required,
		Description: dataDescription,
		Validators:  []validator.String{validate.UUIDStringCanonical()},
	}
	return aclScope{Name: "project_id", Attribute: resourceAttribute, DataAttribute: dataAttribute, NullWhenEmpty: !required}
}
