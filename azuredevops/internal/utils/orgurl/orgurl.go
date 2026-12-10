// Package orgurl is the one place the provider reads an Azure DevOps organization URL.
//
// Azure DevOps Services names an organization in two ways, and the service accepts both:
// https://dev.azure.com/<organization> and the legacy https://<organization>.visualstudio.com.
// Its service hosts follow the same two shapes (https://vssps.dev.azure.com/<organization> and
// https://<organization>.vssps.visualstudio.com). Azure DevOps Server (on-premises) uses neither;
// the APIs that need a derived host exist only in the cloud service, so any other host is
// reported with a diagnostic that says so.
package orgurl

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Form is how an organization URL names the organization.
type Form int

const (
	// Modern is https://dev.azure.com/<organization>.
	Modern Form = iota
	// Legacy is https://<organization>.visualstudio.com.
	Legacy
)

const (
	modernHost       = "dev.azure.com"
	legacyHostSuffix = ".visualstudio.com"
)

// Org is the organization an Azure DevOps Services URL names.
type Org struct {
	// Name is the organization name. A legacy URL carries it in the host, so it is lower case;
	// a modern URL carries it in the path and it is returned as written.
	Name string
	// Form says which of the two shapes the URL had.
	Form Form
	// Path is what follows the organization in the URL (a project, an API route), without
	// leading or trailing slashes. Empty for an organization address.
	Path string
	// Sub is the service host the URL named ("vssps" for https://vssps.dev.azure.com/<org>),
	// empty for the organization host itself.
	Sub string
}

// ErrNoOrganization is wrapped by the error of a URL that is on an Azure DevOps Services host
// but names no organization (https://dev.azure.com/).
var ErrNoOrganization = errors.New("the URL names no organization")

// NotServicesError is returned for a URL that is not an Azure DevOps Services address.
type NotServicesError struct {
	URL    string
	Reason string
}

func (e *NotServicesError) Error() string {
	return fmt.Sprintf("organization URL %q is not an Azure DevOps Services URL (https://dev.azure.com/<organization> or https://<organization>.visualstudio.com)%s; "+
		"Azure DevOps Server (on-premises) is out of scope for the cloud-only APIs that need it", e.URL, e.Reason)
}

var hostLabel = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// Parse reads an organization URL in either form (http is read as https), with any trailing slashes, any letter case and
// any path after the organization (kept in Org.Path). The URL of a service host of the
// organization (https://vssps.dev.azure.com/<organization>) is read as well and keeps its host in
// Org.Sub. A URL on any other host is a *NotServicesError.
func Parse(raw string) (Org, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return Org{}, &NotServicesError{URL: raw, Reason: " (it is empty)"}
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return Org{}, fmt.Errorf("parsing organization URL: %w", err)
	}
	// http is read as https: a configuration written for 2.0.2 keeps working, and every URL
	// this package builds is https.
	if scheme := strings.ToLower(u.Scheme); scheme != "https" && scheme != "http" {
		return Org{}, fmt.Errorf("organization URL %q has no https scheme", raw)
	}
	host := strings.ToLower(u.Hostname())
	segments := strings.Split(strings.Trim(u.Path, "/"), "/")

	var org Org
	switch {
	case host == modernHost:
		org, err = parseModern(raw, "", segments)
	case strings.HasSuffix(host, "."+modernHost):
		sub := strings.TrimSuffix(host, "."+modernHost)
		if !hostLabel.MatchString(sub) {
			return Org{}, &NotServicesError{URL: raw}
		}
		org, err = parseModern(raw, sub, segments)
	case strings.HasSuffix(host, legacyHostSuffix):
		org, err = parseLegacy(raw, strings.TrimSuffix(host, legacyHostSuffix), strings.Join(segments, "/"))
	default:
		return Org{}, &NotServicesError{URL: raw}
	}
	if err != nil {
		return Org{}, err
	}
	if err := checkAddressParts(raw, u); err != nil {
		return Org{}, err
	}
	if err := checkOrganizationName(raw, org.Name); err != nil {
		return Org{}, err
	}
	return org, nil
}

// checkAddressParts rejects what no organization address has: credentials, a port, a query or a
// fragment. Each would be dropped or misread when a host is derived from the URL, so it is
// refused with the reason instead.
func checkAddressParts(raw string, u *url.URL) error {
	switch {
	case u.User != nil:
		return fmt.Errorf("organization URL %q must not carry credentials (user information): the provider authenticates with its own token", raw)
	case u.Port() != "":
		return fmt.Errorf("organization URL %q must not name a port (%s): Azure DevOps Services is served on the default https port", raw, u.Port())
	case u.RawQuery != "" || u.ForceQuery:
		return fmt.Errorf("organization URL %q must not carry a query string", raw)
	case u.Fragment != "" || strings.Contains(raw, "#"):
		return fmt.Errorf("organization URL %q must not carry a fragment", raw)
	}
	return nil
}

// organizationNamePattern is the shape of an organization name as Microsoft documents it
// ("Create an organization": English letters, numbers and hyphens; it starts and ends with a
// letter or a number; at most 50 characters).
var organizationNamePattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,48}[A-Za-z0-9])?$`)

func checkOrganizationName(raw, name string) error {
	if !organizationNamePattern.MatchString(name) {
		return fmt.Errorf("organization URL %q names the organization %q, which no organization can have: a name has English letters, numbers and hyphens only, "+
			"starts and ends with a letter or a number, and has at most 50 characters", raw, name)
	}
	return nil
}

func parseModern(raw, sub string, segments []string) (Org, error) {
	if segments[0] == "" {
		return Org{}, fmt.Errorf("organization URL %q must be of the form https://%s/<organization>: it names no organization: %w", raw, modernHost, ErrNoOrganization)
	}
	return Org{Name: segments[0], Form: Modern, Sub: sub, Path: strings.Join(segments[1:], "/")}, nil
}

func parseLegacy(raw, labels, path string) (Org, error) {
	parts := strings.Split(labels, ".")
	if slices.Contains(parts, "") {
		return Org{}, fmt.Errorf("organization URL %q is not of the form https://<organization>%s", raw, legacyHostSuffix)
	}
	switch len(parts) {
	case 1:
		return Org{Name: parts[0], Form: Legacy, Path: path}, nil
	case 2:
		if parts[0] == "app" && parts[1] == "vssps" {
			return Org{}, fmt.Errorf("organization URL %q is the global identity host: it names no organization", raw)
		}
		return Org{Name: parts[0], Form: Legacy, Sub: parts[1], Path: path}, nil
	}
	return Org{}, fmt.Errorf("organization URL %q is not of the form https://<organization>%s", raw, legacyHostSuffix)
}

// ParseExact is Parse for a URL that must be an organization address: a path after the
// organization is an error.
func ParseExact(raw string) (Org, error) {
	org, err := Parse(raw)
	if err != nil {
		return Org{}, err
	}
	if org.Path != "" {
		return Org{}, fmt.Errorf("organization URL %q must be of the form %s: it has a path (%q) after the organization", raw, org.URL(), org.Path)
	}
	return org, nil
}

// ParseAddress is Parse for a URL that is the address of an organization and nothing else:
// no path after the organization and no service host (https://vssps.dev.azure.com/<organization>).
func ParseAddress(raw string) (Org, error) {
	org, err := ParseExact(raw)
	if err != nil {
		return Org{}, err
	}
	if org.Sub != "" {
		return Org{}, fmt.Errorf("organization URL %q is the address of the %s service host, not of the organization: expected %s", raw, org.Sub, org.URL())
	}
	return org, nil
}

// URL is the organization address in the form the URL had, without a trailing slash. The host
// is lower case; the organization name of a modern URL keeps the case it was written in (the
// service ignores it, and what a person typed is what they see back).
func (o Org) URL() string {
	if o.Form == Legacy {
		return "https://" + o.Name + legacyHostSuffix
	}
	return "https://" + modernHost + "/" + o.Name
}

// ServiceURL is the address of a service host of the organization ("vssps", "vsrm", "vsaex",
// "feeds"...) in the form the organization URL had. An empty sub is the organization host.
// Every service host is served in both forms (https://<host>.dev.azure.com/<organization> and
// https://<organization>.<host>.visualstudio.com; read live for vssps, vsrm, vsaex, feeds, pkgs,
// almsearch, extmgmt, vstmr, auditservice and advsec).
func (o Org) ServiceURL(sub string) (string, error) {
	if sub == "" {
		return o.URL(), nil
	}
	if !hostLabel.MatchString(sub) {
		return "", fmt.Errorf("service host %q is not a valid host label", sub)
	}
	if o.Form == Modern {
		return "https://" + sub + "." + modernHost + "/" + o.Name, nil
	}
	return "https://" + o.Name + "." + sub + legacyHostSuffix, nil
}

// NormalizeScheme returns raw with an http scheme turned into https when raw is an Azure DevOps
// Services URL, and raw unchanged otherwise (another host, a test server). Services answers on
// https only, and a configuration written for 2.0.2 may say http.
func NormalizeScheme(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) < len("http://") || !strings.EqualFold(trimmed[:len("http://")], "http://") {
		return raw
	}
	if _, err := Parse(trimmed); err != nil {
		return raw
	}
	return "https://" + trimmed[len("http://"):]
}
