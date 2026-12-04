//go:build (all || resource_feed_package_version_promotion) && !exclude_resource_feed_package_version_promotion

package acceptancetests

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha1" //nolint:gosec // npm's dist.shasum is SHA-1 by protocol
	"crypto/sha256"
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
)

// The promotion acceptance tests need a package version in a feed, and no
// Terraform resource can publish one: the packaging protocols are pushed by
// their own tools. These helpers publish a minimal package over the protocol
// endpoint of the feed, with the same personal access token the provider uses.
// They only ever write into a feed the test created itself.

const feedPromotionPushTimeout = 60 * time.Second

// feedPromotionPackageSpec is a package version the test publishes.
type feedPromotionPackageSpec struct {
	protocol string // npm | nuget | maven | pypi
	name     string // as the feed reports it (maven: group:artifact)
	version  string
}

// feedPromotionPkgsBase returns https://pkgs.dev.azure.com/<org>[/<project>]/_packaging/<feed>.
func feedPromotionPkgsBase(projectID, feedID string) (string, error) {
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

func feedPromotionDo(method, target, contentType string, body []byte, extra map[string]string) error {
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
	client := &http.Client{Timeout: feedPromotionPushTimeout}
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

// feedPromotionPush publishes spec into the feed.
func feedPromotionPush(projectID, feedID string, spec feedPromotionPackageSpec) error {
	base, err := feedPromotionPkgsBase(projectID, feedID)
	if err != nil {
		return err
	}
	switch spec.protocol {
	case "npm":
		return feedPromotionPushNpm(base, spec)
	case "nuget":
		return feedPromotionPushNuget(base, spec)
	case "maven":
		return feedPromotionPushMaven(base, spec)
	case "pypi":
		return feedPromotionPushPypi(base, spec)
	}
	return fmt.Errorf("no push helper for protocol %q", spec.protocol)
}

func feedPromotionGzipTar(files map[string]string, order []string) ([]byte, error) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, name := range order {
		content := files[name]
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(content)), ModTime: time.Unix(0, 0)}); err != nil {
			return nil, err
		}
		if _, err := tw.Write([]byte(content)); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func feedPromotionZip(files map[string]string, order []string) ([]byte, error) {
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

func feedPromotionPushNpm(base string, spec feedPromotionPackageSpec) error {
	manifest := fmt.Sprintf(`{"name":%q,"version":%q,"description":"betterado acceptance fixture"}`, spec.name, spec.version)
	tarball, err := feedPromotionGzipTar(map[string]string{"package/package.json": manifest}, []string{"package/package.json"})
	if err != nil {
		return err
	}
	sha1sum := sha1.Sum(tarball) //nolint:gosec // protocol requires it
	sha512sum := sha512.Sum512(tarball)
	registry := base + "/npm/registry/"
	escaped := strings.Replace(spec.name, "/", "%2f", 1)
	last := spec.name[strings.LastIndex(spec.name, "/")+1:]
	attachment := spec.name + "-" + spec.version + ".tgz"
	doc := map[string]any{
		"_id":         spec.name,
		"name":        spec.name,
		"description": "betterado acceptance fixture",
		"dist-tags":   map[string]string{"latest": spec.version},
		"versions": map[string]any{spec.version: map[string]any{
			"name": spec.name, "version": spec.version, "_id": spec.name + "@" + spec.version,
			"dist": map[string]string{
				"integrity": "sha512-" + base64.StdEncoding.EncodeToString(sha512sum[:]),
				"shasum":    hex.EncodeToString(sha1sum[:]),
				"tarball":   registry + escaped + "/-/" + last + "-" + spec.version + ".tgz",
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
	return feedPromotionDo(http.MethodPut, registry+escaped, "application/json", body, nil)
}

func feedPromotionMultipart(fields [][2]string, fileField, fileName string, file []byte) ([]byte, string, error) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, f := range fields {
		if err := mw.WriteField(f[0], f[1]); err != nil {
			return nil, "", err
		}
	}
	part, err := mw.CreateFormFile(fileField, fileName)
	if err != nil {
		return nil, "", err
	}
	if _, err := part.Write(file); err != nil {
		return nil, "", err
	}
	if err := mw.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), mw.FormDataContentType(), nil
}

func feedPromotionPushNuget(base string, spec feedPromotionPackageSpec) error {
	nuspec := fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://schemas.microsoft.com/packaging/2013/05/nuspec.xsd"><metadata><id>%s</id><version>%s</version><authors>betterado</authors><description>betterado acceptance fixture</description></metadata></package>`, spec.name, spec.version)
	files := map[string]string{
		"[Content_Types].xml":    `<?xml version="1.0" encoding="utf-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="nuspec" ContentType="application/octet"/><Default Extension="_" ContentType="application/octet"/></Types>`,
		"_rels/.rels":            `<?xml version="1.0" encoding="utf-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Type="http://schemas.microsoft.com/packaging/2010/07/manifest" Target="/` + spec.name + `.nuspec" Id="R1"/></Relationships>`,
		spec.name + ".nuspec":    nuspec,
		"lib/netstandard2.0/_._": "",
	}
	nupkg, err := feedPromotionZip(files, []string{"[Content_Types].xml", "_rels/.rels", spec.name + ".nuspec", "lib/netstandard2.0/_._"})
	if err != nil {
		return err
	}
	body, contentType, err := feedPromotionMultipart(nil, "package", "package.nupkg", nupkg)
	if err != nil {
		return err
	}
	return feedPromotionDo(http.MethodPut, base+"/nuget/v2", contentType, body, map[string]string{"X-NuGet-ApiKey": "az"})
}

func feedPromotionPushMaven(base string, spec feedPromotionPackageSpec) error {
	group, artifact, ok := strings.Cut(spec.name, ":")
	if !ok {
		return fmt.Errorf("maven name %q must be group:artifact", spec.name)
	}
	pom := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<project xmlns="http://maven.apache.org/POM/4.0.0"><modelVersion>4.0.0</modelVersion><groupId>%s</groupId><artifactId>%s</artifactId><version>%s</version><packaging>jar</packaging></project>`, group, artifact, spec.version)
	jar, err := feedPromotionZip(map[string]string{"META-INF/MANIFEST.MF": "Manifest-Version: 1.0\n"}, []string{"META-INF/MANIFEST.MF"})
	if err != nil {
		return err
	}
	dir := base + "/maven/v1/" + strings.ReplaceAll(group, ".", "/") + "/" + artifact + "/" + spec.version + "/" + artifact + "-" + spec.version
	if err := feedPromotionDo(http.MethodPut, dir+".pom", "application/xml", []byte(pom), nil); err != nil {
		return err
	}
	return feedPromotionDo(http.MethodPut, dir+".jar", "application/java-archive", jar, nil)
}

func feedPromotionPushPypi(base string, spec feedPromotionPackageSpec) error {
	root := spec.name + "-" + spec.version
	pkgInfo := fmt.Sprintf("Metadata-Version: 2.1\nName: %s\nVersion: %s\nSummary: betterado acceptance fixture\n", spec.name, spec.version)
	setup := fmt.Sprintf("from setuptools import setup\nsetup(name=%q, version=%q)\n", spec.name, spec.version)
	sdist, err := feedPromotionGzipTar(
		map[string]string{root + "/PKG-INFO": pkgInfo, root + "/setup.py": setup},
		[]string{root + "/PKG-INFO", root + "/setup.py"},
	)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(sdist)
	body, contentType, err := feedPromotionMultipart([][2]string{
		{":action", "file_upload"},
		{"protocol_version", "1"},
		{"metadata_version", "2.1"},
		{"name", spec.name},
		{"version", spec.version},
		{"filetype", "sdist"},
		{"pyversion", "source"},
		{"summary", "betterado acceptance fixture"},
		{"sha256_digest", hex.EncodeToString(digest[:])},
	}, "content", root+".tar.gz", sdist)
	if err != nil {
		return err
	}
	return feedPromotionDo(http.MethodPost, base+"/pypi/upload/", contentType, body, nil)
}
