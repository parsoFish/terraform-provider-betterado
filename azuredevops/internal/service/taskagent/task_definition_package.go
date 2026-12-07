package taskagent

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

const (
	// taskDefinitionManifestName is the manifest at the root of a task package.
	taskDefinitionManifestName = "task.json"
	// taskDefinitionMaxPackageBytes bounds the package read into memory.
	taskDefinitionMaxPackageBytes = 100 << 20
	// taskDefinitionMaxManifestBytes bounds the manifest read out of the package.
	taskDefinitionMaxManifestBytes = 4 << 20
)

// taskDefinitionPackage is a task package read from disk: the bytes to upload
// and what its manifest declares.
type taskDefinitionPackage struct {
	Content []byte
	SHA256  string
	TaskID  uuid.UUID
	Name    string
	Version string
}

// taskDefinitionNumber reads a version part that a manifest writes as a number
// or as a string.
type taskDefinitionNumber int

func (n *taskDefinitionNumber) UnmarshalJSON(b []byte) error {
	text := strings.Trim(strings.TrimSpace(string(b)), `"`)
	v, err := strconv.Atoi(text)
	if err != nil || v < 0 {
		return fmt.Errorf("%s is not a non-negative integer", string(b))
	}
	*n = taskDefinitionNumber(v)
	return nil
}

type taskDefinitionManifest struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version struct {
		Major *taskDefinitionNumber `json:"major"`
		Minor *taskDefinitionNumber `json:"minor"`
		Patch *taskDefinitionNumber `json:"patch"`
	} `json:"version"`
}

// taskDefinitionPackageHash returns the SHA-256 of the file, hex encoded.
func taskDefinitionPackageHash(path string) (string, error) {
	content, err := taskDefinitionReadFile(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:]), nil
}

func taskDefinitionReadFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.IsDir() {
		return nil, fmt.Errorf("%s is a directory, not a task package (a zip file)", path)
	}
	if info.Size() > taskDefinitionMaxPackageBytes {
		return nil, fmt.Errorf("%s is %d bytes, over the %d byte limit of a task package", path, info.Size(), int64(taskDefinitionMaxPackageBytes))
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return content, nil
}

// readTaskDefinitionPackage reads the zip at path and the manifest at its root.
// It fails at once on a file that is not a zip, has no root task.json, or whose
// manifest has no valid id, name or version.
func readTaskDefinitionPackage(path string) (*taskDefinitionPackage, error) {
	content, err := taskDefinitionReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading the task package: %w", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return nil, fmt.Errorf("%s is not a zip file: %w", path, err)
	}

	var manifestFile *zip.File
	for _, f := range zr.File {
		if strings.EqualFold(f.Name, taskDefinitionManifestName) {
			manifestFile = f
			break
		}
	}
	if manifestFile == nil {
		return nil, fmt.Errorf("%s has no %s at the root of the package", path, taskDefinitionManifestName)
	}
	rc, err := manifestFile.Open()
	if err != nil {
		return nil, fmt.Errorf("opening %s in %s: %w", taskDefinitionManifestName, path, err)
	}
	defer rc.Close()
	raw, err := io.ReadAll(io.LimitReader(rc, taskDefinitionMaxManifestBytes+1))
	if err != nil {
		return nil, fmt.Errorf("reading %s in %s: %w", taskDefinitionManifestName, path, err)
	}
	if len(raw) > taskDefinitionMaxManifestBytes {
		return nil, fmt.Errorf("%s in %s is over %d bytes", taskDefinitionManifestName, path, taskDefinitionMaxManifestBytes)
	}

	var manifest taskDefinitionManifest
	if err := json.Unmarshal(bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")), &manifest); err != nil {
		return nil, fmt.Errorf("%s in %s is not valid JSON: %w", taskDefinitionManifestName, path, err)
	}
	taskID, err := uuid.Parse(manifest.ID)
	if err != nil {
		return nil, fmt.Errorf("%s in %s has no valid id (a UUID): %w", taskDefinitionManifestName, path, err)
	}
	if strings.TrimSpace(manifest.Name) == "" {
		return nil, fmt.Errorf("%s in %s has no name", taskDefinitionManifestName, path)
	}
	v := manifest.Version
	if v.Major == nil || v.Minor == nil || v.Patch == nil {
		return nil, errors.New(taskDefinitionManifestName + " in " + path + " must declare version.Major, version.Minor and version.Patch")
	}

	sum := sha256.Sum256(content)
	return &taskDefinitionPackage{
		Content: content,
		SHA256:  hex.EncodeToString(sum[:]),
		TaskID:  taskID,
		Name:    manifest.Name,
		Version: fmt.Sprintf("%d.%d.%d", *v.Major, *v.Minor, *v.Patch),
	}, nil
}
