//go:build integration
// +build integration

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// getEnvOrSkip returns env var value or skips the test with a clear message.
func getEnvOrSkip(t *testing.T, name string) string {
	t.Helper()
	v := strings.TrimSpace(os.Getenv(name))
	if v == "" {
		t.Skipf("integration: env %s not set; skipping", name)
	}
	return v
}

// buildBaseFromRepo extracts scheme://host from repoURL.
func buildBaseFromRepo(repoURL string) (string, error) {
	u, err := url.Parse(repoURL)
	if err != nil || u == nil || u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("invalid repo url: %v", err)
	}
	return fmt.Sprintf("%s://%s", u.Scheme, u.Host), nil
}

// maybeVerifyNote queries GitLab notes and checks the body contains the marker when GITLAB_VERIFY=true
func maybeVerifyNote(t *testing.T, repoURL, projectPath string, mrIID int, token, marker string) {
	t.Helper()
	if !strings.EqualFold(strings.TrimSpace(os.Getenv("GITLAB_VERIFY")), "true") {
		t.Log("integration: GITLAB_VERIFY not true; skipping API verification")
		return
	}
	base, err := buildBaseFromRepo(repoURL)
	if err != nil {
		t.Fatalf("parse base: %v", err)
	}
	proj := url.PathEscape(strings.TrimSpace(projectPath))
	getURL := fmt.Sprintf("%s/api/v4/projects/%s/merge_requests/%d/notes", base, proj, mrIID)

	req, err := http.NewRequest(http.MethodGet, getURL, nil)
	if err != nil {
		t.Fatalf("new req: %v", err)
	}
	req.Header.Set("PRIVATE-TOKEN", token)

	c := &http.Client{Timeout: 30 * time.Second}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatalf("get notes: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("get notes failed: status=%d body=%s", resp.StatusCode, string(b))
	}
	var notes []struct {
		Body string `json:"body"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&notes); err != nil {
		t.Fatalf("decode notes: %v", err)
	}
	for _, n := range notes {
		if strings.Contains(n.Body, marker) {
			t.Log("integration: verified note appears in MR notes")
			return
		}
	}
	t.Fatalf("verification failed: no note contains marker: %q", marker)
}

// TestGitLab_PostMRNote_Integration posts a note directly using postGitLabMRNote against a real GitLab.
func TestGitLab_PostMRNote_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("-short set; skipping integration test")
	}
	// Inputs
	token := getEnvOrSkip(t, "GITLAB_TOKEN")
	projectPath := getEnvOrSkip(t, "GITLAB_PROJECT_PATH") // e.g., group/subgroup/project
	mrIIDS := getEnvOrSkip(t, "GITLAB_MR_IID")
	mrIID, err := strconv.Atoi(strings.TrimSpace(mrIIDS))
	if err != nil || mrIID <= 0 {
		t.Skipf("integration: invalid GITLAB_MR_IID=%q; skipping", mrIIDS)
	}
	repoURL := strings.TrimSpace(os.Getenv("GITLAB_REPO_URL"))
	if repoURL == "" {
		base := strings.TrimSpace(os.Getenv("GITLAB_BASE_URL")) // e.g., http://gitlab.local:8080
		if base == "" {
			t.Skip("integration: set GITLAB_REPO_URL or GITLAB_BASE_URL to run")
		}
		// Construct a repoURL that includes scheme+host and a plausible path; only scheme+host are used.
		repoURL = strings.TrimRight(base, "/") + "/" + projectPath + ".git"
	}

	marker := fmt.Sprintf("[integration %d] %d", time.Now().Unix(), time.Now().UnixNano()%100000)
	body := "Automated integration note " + marker

	if err := postGitLabMRNote(repoURL, projectPath, mrIID, token, body, nil); err != nil {
		t.Fatalf("postGitLabMRNote failed: %v", err)
	}

	maybeVerifyNote(t, repoURL, projectPath, mrIID, token, marker)
}

// TestGitLab_ReadOutputAndPostComment_Integration writes output file and posts via helper against real GitLab.
func TestGitLab_ReadOutputAndPostComment_Integration(t *testing.T) {
	if testing.Short() {
		t.Skip("-short set; skipping integration test")
	}
	token := getEnvOrSkip(t, "GITLAB_TOKEN")
	projectPath := getEnvOrSkip(t, "GITLAB_PROJECT_PATH")
	mrIIDS := getEnvOrSkip(t, "GITLAB_MR_IID")
	mrIID, err := strconv.Atoi(strings.TrimSpace(mrIIDS))
	if err != nil || mrIID <= 0 {
		t.Skipf("integration: invalid GITLAB_MR_IID=%q; skipping", mrIIDS)
	}
	repoURL := strings.TrimSpace(os.Getenv("GITLAB_REPO_URL"))
	if repoURL == "" {
		base := strings.TrimSpace(os.Getenv("GITLAB_BASE_URL"))
		if base == "" {
			t.Skip("integration: set GITLAB_REPO_URL or GITLAB_BASE_URL to run")
		}
		repoURL = strings.TrimRight(base, "/") + "/" + projectPath + ".git"
	}

	dir := strings.TrimSpace(os.Getenv("GITLAB_OUTPUT_DIR"))
	if dir == "" {
		d, err := os.MkdirTemp("", "gitlab-int-*")
		if err != nil {
			t.Fatalf("temp dir: %v", err)
		}
		dir = d
	}
	marker := fmt.Sprintf("[integration %d] %d", time.Now().Unix(), time.Now().UnixNano()%100000)
	content := "Automated integration output body " + marker
	// Write output file expected by helper
	filePath := filepath.Join(dir, fmt.Sprintf("output-mr-%d.md", mrIID))
	if err := os.WriteFile(filePath, []byte(content), 0o644); err != nil {
		t.Fatalf("write output file: %v", err)
	}

	if err := readOutputAndPostComment(dir, token, projectPath, mrIID, repoURL, nil); err != nil {
		t.Fatalf("readOutputAndPostComment failed: %v", err)
	}

	maybeVerifyNote(t, repoURL, projectPath, mrIID, token, marker)
}
