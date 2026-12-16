package coverage

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/magodo/azure-rest-api-index/azidx"
)

const (
	testIndexRelease = "index-2026-07-27"
	testIndexSHA256  = "aad0a3b6a91d6d3774873a259102070032111fec0f92d373a0aa3baaf9c5bb72"
)

var pinnedTestIndex *azidx.Index

// SetupPinnedIndex configures the pinned online snapshot for a non-parallel test.
// It downloads the index once and restores the previous globals after each test.
func SetupPinnedIndex(t *testing.T) string {
	t.Helper()

	previousReleaseURL, previousRepoURL, previousCache := indexReleaseURL, azureRepoURL, indexCache
	t.Cleanup(func() {
		indexReleaseURL, azureRepoURL, indexCache = previousReleaseURL, previousRepoURL, previousCache
	})

	indexReleaseURL = serveTestIndexRelease(t, "sha256:"+testIndexSHA256)
	indexCache = pinnedTestIndex
	index, err := GetIndex("")
	if err != nil {
		t.Fatalf("load pinned test index: %v", err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(index.Commit) {
		t.Fatalf("test index must record a full commit SHA, got %q", index.Commit)
	}
	pinnedTestIndex = index
	azureRepoURL = "https://raw.githubusercontent.com/Azure/azure-rest-api-specs/" + index.Commit + "/specification/"
	return azureRepoURL
}

// SetupPinnedIndexCacheFile writes the pinned index to a temporary cache file for a non-parallel test.
// It clears the in-memory index and disables downloads, so index lookups must load the returned file.
func SetupPinnedIndexCacheFile(t *testing.T) (cacheFile, repoURL string) {
	t.Helper()

	repoURL = SetupPinnedIndex(t)
	data, err := json.Marshal(indexCache)
	if err != nil {
		t.Fatalf("marshal pinned test index: %v", err)
	}
	cacheFile = filepath.Join(t.TempDir(), "index.json")
	if err := os.WriteFile(cacheFile, data, 0o600); err != nil {
		t.Fatalf("write pinned test index cache: %v", err)
	}

	indexCache = nil
	indexReleaseURL = "http://127.0.0.1:0/index-download-disabled"
	return cacheFile, repoURL
}

func TestSetupPinnedIndex(t *testing.T) {
	previousReleaseURL, previousRepoURL, previousCache := indexReleaseURL, azureRepoURL, indexCache
	t.Cleanup(func() {
		indexReleaseURL, azureRepoURL, indexCache = previousReleaseURL, previousRepoURL, previousCache
	})
	staleIndex := &azidx.Index{Commit: "stale"}
	indexCache = staleIndex

	t.Run("pinned snapshot", func(t *testing.T) {
		repoURL := SetupPinnedIndex(t)
		index, err := GetIndex("")
		if err != nil {
			t.Fatal(err)
		}
		if index == staleIndex {
			t.Fatal("pinned setup reused the previous index cache")
		}
		expectedURL := "https://raw.githubusercontent.com/Azure/azure-rest-api-specs/" + index.Commit + "/specification/"
		if repoURL != expectedURL || azureRepoURL != expectedURL {
			t.Fatalf("spec URL %q does not match index commit %q", azureRepoURL, index.Commit)
		}
	})

	if indexReleaseURL != previousReleaseURL || azureRepoURL != previousRepoURL || indexCache != staleIndex {
		t.Fatal("pinned setup did not restore the previous index configuration")
	}
}

func TestGetIndexRejectsDigestMismatch(t *testing.T) {
	SetupPinnedIndex(t)
	indexCache = nil
	indexReleaseURL = serveTestIndexRelease(t, "sha256:"+strings.Repeat("0", 64))

	if _, err := GetIndex(""); err == nil || !strings.Contains(err.Error(), "SHA-256 mismatch") {
		t.Fatalf("expected a SHA-256 mismatch, got %v", err)
	}
	if indexCache != nil {
		t.Fatal("unverified index must not be cached")
	}
}

func TestGetIndexRequiresPublishedDigest(t *testing.T) {
	previousReleaseURL, previousCache := indexReleaseURL, indexCache
	t.Cleanup(func() {
		indexReleaseURL, indexCache = previousReleaseURL, previousCache
	})
	indexReleaseURL = serveTestIndexRelease(t, "")
	indexCache = nil

	if _, err := GetIndex(""); err == nil || !strings.Contains(err.Error(), "does not provide a valid SHA-256 digest") {
		t.Fatalf("expected a missing digest error, got %v", err)
	}
}

func serveTestIndexRelease(t *testing.T, digest string) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if _, err := fmt.Fprintf(w, `{"tag_name":%q,"assets":[{"name":"index.json.zip","digest":%q}]}`, testIndexRelease, digest); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(server.Close)
	return server.URL
}
