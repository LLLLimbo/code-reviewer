package main

import (
	"crypto/rand"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

func urlWithToken(raw string, token string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	// Use GitLab recommended username "oauth2" with PAT as password
	u.User = url.UserPassword("oauth2", token)
	return u.String(), nil
}

func ensureDir(path string) error {
	return os.MkdirAll(path, 0o755)
}

// removeDirWithRetry tries to remove a directory with retries to mitigate transient file locks (common on Windows)
func removeDirWithRetry(dir string, attempts int, delay time.Duration) error {
	if strings.TrimSpace(dir) == "" {
		return fmt.Errorf("empty dir path")
	}
	var lastErr error
	for i := 1; i <= attempts; i++ {
		lastErr = os.RemoveAll(dir)
		if lastErr == nil || os.IsNotExist(lastErr) {
			return nil
		}
		log.Printf("removeDirWithRetry: attempt %d/%d failed to remove %s: %v", i, attempts, dir, lastErr)
		time.Sleep(delay)
	}
	return lastErr
}

func runGit(args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func cloneOrUpdateRepo(httpURL, pathWithNamespace, ref, defaultBranch, token string) error {
	if httpURL == "" {
		return fmt.Errorf("empty git http url")
	}
	branch := ""
	if strings.HasPrefix(ref, "refs/heads/") {
		branch = strings.TrimPrefix(ref, "refs/heads/")
	}
	if branch == "" {
		branch = defaultBranch
	}
	relDir := filepath.FromSlash(filepath.Join("repos", pathWithNamespace))
	dir := relDir
	if err := ensureDir(filepath.Dir(dir)); err != nil {
		return err
	}
	urlToUse := httpURL
	if token != "" {
		if u, err := urlWithToken(httpURL, token); err == nil {
			urlToUse = u
		} else {
			log.Printf("warning: failed to build token URL: %v, fallback to plain URL", err)
		}
	}
	// If directory exists and contains a .git folder, do pull, else clone
	if st, err := os.Stat(dir); err == nil && st.IsDir() {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			// update remote to include token each time (safe no-op if same)
			if err := runGit("-C", dir, "remote", "set-url", "origin", urlToUse); err != nil {
				return err
			}
			if err := runGit("-C", dir, "fetch", "--all", "--prune"); err != nil {
				return err
			}
			if branch != "" {
				_ = runGit("-C", dir, "checkout", branch)
			}
			if err := runGit("-C", dir, "pull", "--ff-only", "origin", branch); err != nil {
				return err
			}
			return nil
		}
	}
	// fresh clone
	if err := ensureDir(dir); err != nil {
		return err
	}
	if err := runGit("clone", "--branch", branch, "--single-branch", urlToUse, dir); err != nil {
		// If branch might not exist, try default clone
		log.Printf("git clone with branch failed: %v, retrying without --branch", err)
		if err2 := runGit("clone", urlToUse, dir); err2 != nil {
			return err2
		}
	}
	return nil
}

// genUUIDv4 generates a UUID v4 string without requiring external dependencies
func genUUIDv4() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		// Fallback: use pid and zeros; uniqueness not critical across sessions
		return fmt.Sprintf("%x-%x", os.Getpid(), b)
	}
	// Set version (4) and variant (RFC 4122)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// cloneRepoToDir clones the repo into targetDir (fresh clone only)
func cloneRepoToDir(httpURL, ref, defaultBranch, token, targetDir string) error {
	if httpURL == "" {
		return fmt.Errorf("empty git http url")
	}
	branch := ""
	if strings.HasPrefix(ref, "refs/heads/") {
		branch = strings.TrimPrefix(ref, "refs/heads/")
	}
	if branch == "" {
		branch = defaultBranch
	}
	if err := ensureDir(filepath.Dir(targetDir)); err != nil {
		return err
	}
	// Remove existing targetDir to ensure a clean clone
	if st, err := os.Stat(targetDir); err == nil && st.IsDir() {
		if err := os.RemoveAll(targetDir); err != nil {
			return fmt.Errorf("failed to remove existing tmp dir: %w", err)
		}
	}
	urlToUse := httpURL
	if token != "" {
		if u, err := urlWithToken(httpURL, token); err == nil {
			urlToUse = u
		} else {
			log.Printf("warning: failed to build token URL: %v, fallback to plain URL", err)
		}
	}
	if err := runGit("clone", "--branch", branch, "--single-branch", urlToUse, targetDir); err != nil {
		log.Printf("git clone with branch failed: %v, retrying without --branch", err)
		if err2 := runGit("clone", urlToUse, targetDir); err2 != nil {
			return err2
		}
	}
	return nil
}

// findTokenForRepo finds the access token from config.yml that matches the repo HTTP URL
func findTokenForRepo(cfg Config, repoHTTPURL string) string {
	repoHTTPURL = strings.TrimSpace(repoHTTPURL)
	if repoHTTPURL == "" {
		return ""
	}
	repoU, err := url.Parse(repoHTTPURL)
	if err != nil {
		return ""
	}
	// Prefer exact host match
	for _, g := range cfg.Git {
		if strings.TrimSpace(g.URL) == "" || strings.TrimSpace(g.AccessToken) == "" {
			continue
		}
		if u, err := url.Parse(g.URL); err == nil {
			if strings.EqualFold(repoU.Host, u.Host) {
				return g.AccessToken
			}
		}
	}
	// Fallback to prefix match
	for _, g := range cfg.Git {
		if strings.TrimSpace(g.URL) == "" || strings.TrimSpace(g.AccessToken) == "" {
			continue
		}
		if strings.HasPrefix(repoHTTPURL, g.URL) {
			return g.AccessToken
		}
	}
	return ""
}
