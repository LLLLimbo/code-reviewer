package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// postGitLabMRNote posts a note to a GitLab Merge Request using the given repoURL host and project path.
// - repoURL: repository HTTP URL from which scheme+host are derived (e.g., http://gitlab.local:32303/xxx/yyy.git)
// - projectPath: GitLab project's path_with_namespace (e.g., group/subgroup/project)
// - mrIID: the Merge Request IID
// - token: GitLab personal access token
// - noteBody: content of the note to post
// - client: optional HTTP client; if nil, a default with 30s timeout is used
func postGitLabMRNote(repoURL, projectPath string, mrIID int, token, noteBody string, client *http.Client) error {
	repoURL = strings.TrimSpace(repoURL)
	projectPath = strings.TrimSpace(projectPath)
	token = strings.TrimSpace(token)
	noteBody = strings.TrimSpace(noteBody)

	if repoURL == "" {
		return fmt.Errorf("post mr note: empty repoURL")
	}
	if projectPath == "" {
		return fmt.Errorf("post mr note: empty project path_with_namespace")
	}
	if token == "" {
		return fmt.Errorf("post mr note: empty git token")
	}
	if noteBody == "" {
		return fmt.Errorf("post mr note: empty note body")
	}

	repoU, parseErr := url.Parse(repoURL)
	if parseErr != nil || repoU == nil || repoU.Scheme == "" || repoU.Host == "" {
		return fmt.Errorf("post mr note: cannot parse repo url %q: %v", repoURL, parseErr)
	}
	base := fmt.Sprintf("%s://%s", repoU.Scheme, repoU.Host)
	apiBase := base + "/api/v4"
	projID := url.PathEscape(projectPath)
	postURL := fmt.Sprintf("%s/projects/%s/merge_requests/%d/notes", apiBase, projID, mrIID)

	payload := map[string]string{
		"body": noteBody,
	}
	payloadBytes, _ := json.Marshal(payload)

	req, reqErr := http.NewRequest(http.MethodPost, postURL, bytes.NewReader(payloadBytes))
	if reqErr != nil {
		return fmt.Errorf("post mr note: failed to create request: %w", reqErr)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("PRIVATE-TOKEN", token)

	c := client
	if c == nil {
		c = &http.Client{Timeout: 30 * time.Second}
	}
	resp, httpErr := c.Do(req)
	if httpErr != nil {
		return fmt.Errorf("post mr note: http post failed: %w", httpErr)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("post mr note: failed: status=%d body=%s", resp.StatusCode, string(bodyBytes))
	}
	return nil
}

// readOutputAndPostComment reads outputs/output-mr-<iid>.md (or from provided dir)
// and posts it as a GitLab MR note. Allows injecting http.Client for testing.
func readOutputAndPostComment(outputDir, token, projectPath string, mrIID int, repoURL string, client *http.Client) error {
	outputDir = strings.TrimSpace(outputDir)
	if outputDir == "" {
		outputDir = "outputs"
	}
	// Build path in a cross-platform way
	filePath := filepath.Join(outputDir, fmt.Sprintf("output-mr-%d.md", mrIID))
	b, err := os.ReadFile(filePath)
	if err != nil {
		return fmt.Errorf("read outputs: failed to read %s: %w", filePath, err)
	}
	body := strings.TrimSpace(string(b))
	if body == "" {
		return fmt.Errorf("read outputs: file %s is empty", filePath)
	}
	// Delegate posting and validation to postGitLabMRNote
	if err := postGitLabMRNote(repoURL, projectPath, mrIID, token, body, client); err != nil {
		return err
	}
	return nil
}
