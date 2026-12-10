//go:build all || resource_feed_package_version_deprecation || resource_feed_package_version_listing || data_feed_packages || data_feed_package_version || data_feed_package_versions || data_feed_package_version_provenance

package acceptancetests

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha1" //nolint:gosec // npm's dist.shasum is SHA-1 by protocol
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
)

// The package acceptance tests need a package version in a feed, and no
// Terraform resource can publish one: the packaging protocols are pushed by
// their own tools. These helpers publish a minimal package over the protocol
// endpoint of the feed, with the same personal access token the provider uses.
// They only ever write into a feed the test created itself.

const (
	feedPackageStatePushTimeout    = 60 * time.Second
	feedPackageStateVisibleTimeout = 120 * time.Second
)

// feedPackageStateSpec is a package version the test publishes.
type feedPackageStateSpec struct {
	protocol string // "npm" | "nuget"
	name     string
	versions []string
}

// feedPackageStateName returns a unique lowercase package name from a fixture name.
func feedPackageStateName(fixtureName string) string {
	return strings.ToLower(fixtureName)
}

// feedPackageStatePkgsBase returns https://pkgs.dev.azure.com/<org>[/<project>]/_packaging/<feed>.
func feedPackageStatePkgsBase(projectID, feedID string) (string, error) {
	u, err := url.Parse(strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/"))
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("AZDO_ORG_SERVICE_URL is not a URL")
	}
	org := strings.Trim(u.Path, "/")
	if org == "" || strings.Contains(org, "/") {
		return "", fmt.Errorf("cannot derive the organisation from AZDO_ORG_SERVICE_URL")
	}
	base := "https://pkgs." + u.Host + "/" + org
	if projectID != "" {
		base += "/" + projectID
	}
	return base + "/_packaging/" + feedID, nil
}

func feedPackageStateDo(method, target, contentType string, body []byte, extra map[string]string) error {
	req, err := http.NewRequest(method, target, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.SetBasicAuth("", os.Getenv("AZDO_PERSONAL_ACCESS_TOKEN"))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for k, v := range extra {
		req.Header.Set(k, v)
	}
	client := &http.Client{Timeout: feedPackageStatePushTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	payload, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return fmt.Errorf("%s %s: HTTP %d: %s", method, strings.SplitN(target, "?", 2)[0], resp.StatusCode, strings.TrimSpace(string(payload)))
	}
	return nil
}

// feedPackageStatePush publishes every version of spec into the feed.
func feedPackageStatePush(projectID, feedID string, spec feedPackageStateSpec) error {
	base, err := feedPackageStatePkgsBase(projectID, feedID)
	if err != nil {
		return err
	}
	for _, version := range spec.versions {
		switch spec.protocol {
		case "npm":
			err = feedPackageStatePushNpm(base, spec.name, version)
		case "nuget":
			err = feedPackageStatePushNuget(base, spec.name, version)
		default:
			err = fmt.Errorf("no push helper for protocol %q", spec.protocol)
		}
		if err != nil {
			return fmt.Errorf("pushing %s %s %s: %w", spec.protocol, spec.name, version, err)
		}
	}
	return nil
}

func feedPackageStateGzipTar(name, content string) ([]byte, error) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(content)), ModTime: time.Unix(0, 0)}); err != nil {
		return nil, err
	}
	if _, err := tw.Write([]byte(content)); err != nil {
		return nil, err
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func feedPackageStateZip(files map[string]string, order []string) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range order {
		w, err := zw.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(files[name])); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func feedPackageStatePushNpm(base, name, version string) error {
	manifest := fmt.Sprintf(`{"name":%q,"version":%q,"description":"betterado acceptance fixture"}`, name, version)
	tarball, err := feedPackageStateGzipTar("package/package.json", manifest)
	if err != nil {
		return err
	}
	sha1sum := sha1.Sum(tarball) //nolint:gosec // protocol requires it
	sha512sum := sha512.Sum512(tarball)
	registry := base + "/npm/registry/"
	escaped := strings.Replace(name, "/", "%2f", 1)
	last := name[strings.LastIndex(name, "/")+1:]
	doc := map[string]any{
		"_id":         name,
		"name":        name,
		"description": "betterado acceptance fixture",
		"dist-tags":   map[string]string{"latest": version},
		"versions": map[string]any{version: map[string]any{
			"name": name, "version": version, "_id": name + "@" + version,
			"dist": map[string]string{
				"integrity": "sha512-" + base64.StdEncoding.EncodeToString(sha512sum[:]),
				"shasum":    hex.EncodeToString(sha1sum[:]),
				"tarball":   registry + escaped + "/-/" + last + "-" + version + ".tgz",
			},
		}},
		"_attachments": map[string]any{name + "-" + version + ".tgz": map[string]any{
			"content_type": "application/octet-stream",
			"data":         base64.StdEncoding.EncodeToString(tarball),
			"length":       len(tarball),
		}},
	}
	body, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	return feedPackageStateDo(http.MethodPut, registry+escaped, "application/json", body, nil)
}

func feedPackageStatePushNuget(base, name, version string) error {
	nuspec := fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://schemas.microsoft.com/packaging/2013/05/nuspec.xsd"><metadata><id>%s</id><version>%s</version><authors>betterado</authors><description>betterado acceptance fixture</description></metadata></package>`, name, version)
	files := map[string]string{
		"[Content_Types].xml":    `<?xml version="1.0" encoding="utf-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="nuspec" ContentType="application/octet"/><Default Extension="_" ContentType="application/octet"/></Types>`,
		"_rels/.rels":            `<?xml version="1.0" encoding="utf-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Type="http://schemas.microsoft.com/packaging/2010/07/manifest" Target="/` + name + `.nuspec" Id="R1"/></Relationships>`,
		name + ".nuspec":         nuspec,
		"lib/netstandard2.0/_._": "",
	}
	nupkg, err := feedPackageStateZip(files, []string{"[Content_Types].xml", "_rels/.rels", name + ".nuspec", "lib/netstandard2.0/_._"})
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("package", "package.nupkg")
	if err != nil {
		return err
	}
	if _, err := part.Write(nupkg); err != nil {
		return err
	}
	if err := mw.Close(); err != nil {
		return err
	}
	return feedPackageStateDo(http.MethodPut, base+"/nuget/v2", mw.FormDataContentType(), buf.Bytes(), map[string]string{"X-NuGet-ApiKey": "az"})
}

// checkFeedPackageStatePushed returns a check that publishes spec into the feed
// at feedNode (a feed the test created) and waits until the feed lists every
// version, because the feed index follows the push by a few seconds.
func checkFeedPackageStatePushed(feedNode string, spec feedPackageStateSpec) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		res, ok := s.RootModule().Resources[feedNode]
		if !ok {
			return fmt.Errorf("%s not found in state", feedNode)
		}
		feedID := res.Primary.Attributes["id"]
		projectID := res.Primary.Attributes["project_id"]
		if err := feedPackageStatePush(projectID, feedID, spec); err != nil {
			return err
		}
		return feedPackageStateWaitVisible(feedID, projectID, spec)
	}
}

func feedPackageStateWaitVisible(feedID, projectID string, spec feedPackageStateSpec) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("getting direct client: %v", err)
	}
	protocol := map[string]string{"npm": "npm", "nuget": "NuGet"}[spec.protocol]
	deadline := time.Now().Add(feedPackageStateVisibleTimeout)
	for {
		all := true
		got, listErr := clients.FeedClient.GetPackages(context.Background(), feedapi.GetPackagesArgs{
			FeedId: &feedID, Project: nilIfEmptyStr(projectID), ProtocolType: &protocol,
			PackageNameQuery: &spec.name, IncludeAllVersions: feedPackageStateBoolPtr(true),
		})
		if listErr == nil && got != nil {
			seen := map[string]bool{}
			for _, p := range *got {
				if p.Name == nil || !strings.EqualFold(*p.Name, spec.name) || p.Versions == nil {
					continue
				}
				for _, v := range *p.Versions {
					if v.Version != nil {
						seen[*v.Version] = true
					}
				}
			}
			for _, v := range spec.versions {
				all = all && seen[v]
			}
			if all {
				return nil
			}
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("package %s %v did not appear in feed %s within %s (last error: %v)", spec.name, spec.versions, feedID, feedPackageStateVisibleTimeout, listErr)
		}
		time.Sleep(2 * time.Second)
	}
}

func feedPackageStateBoolPtr(b bool) *bool { return &b }

// feedPackageStateOrgURL is the organisation URL without a trailing slash.
func feedPackageStateOrgURL() string {
	return strings.TrimRight(os.Getenv("AZDO_ORG_SERVICE_URL"), "/")
}
