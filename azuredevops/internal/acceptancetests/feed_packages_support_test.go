//go:build all || data_feed_ids || data_feed_package || data_feed_maven_package_version || data_feed_npm_package_version || data_feed_nuget_package_version || resource_feed_npm_package_dist_tag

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
	"sync"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	feedapi "github.com/microsoft/azure-devops-go-api/azuredevops/v7/feed"
	"github.com/parsoFish/terraform-provider-betterado/azuredevops/internal/acceptancetests/testutils"
)

// The package acceptance tests read packages, and no Terraform resource can
// publish one: the packaging protocols are pushed by their own tools. These
// helpers publish a minimal package over the protocol endpoint of a feed the
// test created itself, with the same personal access token the provider uses,
// and never write anywhere else.

const (
	feedPackagesPushTimeout = 60 * time.Second
	feedPackagesWaitTimeout = 90 * time.Second
	feedPackagesWaitStep    = 3 * time.Second
)

// feedPackagesFeedRef holds the ids of the feed a test created, captured from
// state after its first step so later steps can publish into it.
type feedPackagesFeedRef struct {
	mu        sync.Mutex
	feedID    string
	projectID string
}

func (r *feedPackagesFeedRef) get() (feedID, projectID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.feedID, r.projectID
}

// capture is a TestCheckFunc that records the ids of the betterado_feed at node.
func (r *feedPackagesFeedRef) capture(node string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		rs, ok := s.RootModule().Resources[node]
		if !ok {
			return fmt.Errorf("%s not found in state", node)
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		r.feedID = rs.Primary.ID
		r.projectID = rs.Primary.Attributes["project_id"]
		return nil
	}
}

// feedPackagesPkgsBase returns https://pkgs.<host>/<org>[/<project>]/_packaging/<feed>.
func feedPackagesPkgsBase(projectID, feedID string) (string, error) {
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

func feedPackagesDo(method, target, contentType string, body []byte, extra map[string]string) error {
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
	resp, err := (&http.Client{Timeout: feedPackagesPushTimeout}).Do(req)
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

func feedPackagesGzipTar(name, content string) ([]byte, error) {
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

func feedPackagesZip(files map[string]string, order []string) ([]byte, error) {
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

// feedPackagesPushNpm publishes name@version (name may be scoped).
func feedPackagesPushNpm(ref *feedPackagesFeedRef, name, version string) error {
	feedID, projectID := ref.get()
	base, err := feedPackagesPkgsBase(projectID, feedID)
	if err != nil {
		return err
	}
	manifest := fmt.Sprintf(`{"name":%q,"version":%q,"description":"betterado acceptance fixture"}`, name, version)
	tarball, err := feedPackagesGzipTar("package/package.json", manifest)
	if err != nil {
		return err
	}
	sha1sum := sha1.Sum(tarball) //nolint:gosec // protocol requires it
	sha512sum := sha512.Sum512(tarball)
	registry := base + "/npm/registry/"
	escaped := strings.Replace(name, "/", "%2f", 1)
	last := name[strings.LastIndex(name, "/")+1:]
	attachment := name + "-" + version + ".tgz"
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
		"_attachments": map[string]any{attachment: map[string]any{
			"content_type": "application/octet-stream",
			"data":         base64.StdEncoding.EncodeToString(tarball),
			"length":       len(tarball),
		}},
	}
	body, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	return feedPackagesDo(http.MethodPut, registry+escaped, "application/json", body, nil)
}

// feedPackagesPushNuget publishes id version.
func feedPackagesPushNuget(ref *feedPackagesFeedRef, id, version string) error {
	feedID, projectID := ref.get()
	base, err := feedPackagesPkgsBase(projectID, feedID)
	if err != nil {
		return err
	}
	nuspec := fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://schemas.microsoft.com/packaging/2013/05/nuspec.xsd"><metadata><id>%s</id><version>%s</version><authors>betterado</authors><description>betterado acceptance fixture</description></metadata></package>`, id, version)
	files := map[string]string{
		"[Content_Types].xml":    `<?xml version="1.0" encoding="utf-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="nuspec" ContentType="application/octet"/><Default Extension="_" ContentType="application/octet"/></Types>`,
		"_rels/.rels":            `<?xml version="1.0" encoding="utf-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Type="http://schemas.microsoft.com/packaging/2010/07/manifest" Target="/` + id + `.nuspec" Id="R1"/></Relationships>`,
		id + ".nuspec":           nuspec,
		"lib/netstandard2.0/_._": "",
	}
	nupkg, err := feedPackagesZip(files, []string{"[Content_Types].xml", "_rels/.rels", id + ".nuspec", "lib/netstandard2.0/_._"})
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
	return feedPackagesDo(http.MethodPut, base+"/nuget/v2", mw.FormDataContentType(), buf.Bytes(), map[string]string{"X-NuGet-ApiKey": "az"})
}

// feedPackagesPushMaven publishes group:artifact version.
func feedPackagesPushMaven(ref *feedPackagesFeedRef, group, artifact, version string) error {
	feedID, projectID := ref.get()
	base, err := feedPackagesPkgsBase(projectID, feedID)
	if err != nil {
		return err
	}
	pom := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<project xmlns="http://maven.apache.org/POM/4.0.0"><modelVersion>4.0.0</modelVersion><groupId>%s</groupId><artifactId>%s</artifactId><version>%s</version><packaging>jar</packaging></project>`, group, artifact, version)
	jar, err := feedPackagesZip(map[string]string{"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\n"}, []string{"META-INF/MANIFEST.MF"})
	if err != nil {
		return err
	}
	dir := base + "/maven/v1/" + strings.ReplaceAll(group, ".", "/") + "/" + artifact + "/" + version + "/" + artifact + "-" + version
	if err := feedPackagesDo(http.MethodPut, dir+".pom", "application/xml", []byte(pom), nil); err != nil {
		return err
	}
	return feedPackagesDo(http.MethodPut, dir+".jar", "application/java-archive", jar, nil)
}

// feedPackagesWait retries check until it returns nil or the wait times out: a
// freshly published package is served a moment after the push is acknowledged.
func feedPackagesWait(what string, check func() error) error {
	deadline := time.Now().Add(feedPackagesWaitTimeout)
	for {
		err := check()
		if err == nil {
			return nil
		}
		if !time.Now().Before(deadline) {
			return fmt.Errorf("%s was not served within %s: %w", what, feedPackagesWaitTimeout, err)
		}
		time.Sleep(feedPackagesWaitStep)
	}
}

// feedPackagesCheckFeedsGone asserts every betterado_feed of the test is gone
// after destroy. DeleteFeed is a soft delete, so a feed that the service still
// returns counts as gone once it carries a DeletedDate or its change log says
// "delete". The service can serve the feed for a few seconds after the delete.
func feedPackagesCheckFeedsGone(s *terraform.State) error {
	clients, err := getDirectClient()
	if err != nil {
		return fmt.Errorf("getting direct client: %w", err)
	}
	for _, res := range s.RootModule().Resources {
		if res.Type != "betterado_feed" {
			continue
		}
		id, projectID := res.Primary.ID, res.Primary.Attributes["project_id"]
		err := testutils.EventuallyGone(func() error {
			var project *string
			if projectID != "" {
				project = &projectID
			}
			detail, getErr := clients.FeedClient.GetFeed(context.Background(), feedapi.GetFeedArgs{FeedId: &id, Project: project})
			if getErr != nil {
				return nil // 404: gone
			}
			if detail != nil && detail.DeletedDate != nil {
				return nil // soft-deleted
			}
			return fmt.Errorf("feed %s still exists after destroy", id)
		})
		if err != nil {
			return err
		}
	}
	return nil
}
