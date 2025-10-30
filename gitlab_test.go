package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"strings"
	"testing"
)

func TestPostGitLabMRNote_Success(t *testing.T) {
	// Setup fake GitLab server
	var received struct {
		Path  string
		Token string
		Body  string
		CT    string
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received.Path = r.URL.Path
		received.Token = r.Header.Get("PRIVATE-TOKEN")
		received.CT = r.Header.Get("Content-Type")
		b, _ := io.ReadAll(r.Body)
		received.Body = string(b)
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 123})
	}))
	defer ts.Close()

	u, _ := url.Parse(ts.URL)
	repoURL := u.Scheme + "://" + u.Host + "/group/proj.git"
	projectPath := "group/proj"
	mrIID := 7
	token := "t0k3n"
	note := "hello world"

	if err := postGitLabMRNote(repoURL, projectPath, mrIID, token, note, ts.Client()); err != nil {
		t.Fatalf("expected success, got error: %v", err)
	}
	// Verify request
	expectedPath := path.Join("/api/v4/projects", projectPath, "merge_requests", "7", "notes")
	if received.Path != expectedPath {
		t.Fatalf("unexpected path: got %s want %s", received.Path, expectedPath)
	}
	if received.Token != token {
		t.Fatalf("missing or wrong token header: got %q", received.Token)
	}
	if !strings.Contains(received.Body, note) {
		t.Fatalf("request body does not contain note, got: %s", received.Body)
	}
	if !strings.Contains(strings.ToLower(received.CT), "application/json") {
		t.Fatalf("content-type not json: %s", received.CT)
	}
}

func TestPostGitLabMRNote_Non2xx(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte("bad req"))
	}))
	defer ts.Close()
	u, _ := url.Parse(ts.URL)
	repoURL := u.Scheme + "://" + u.Host + "/g/p.git"
	err := postGitLabMRNote(repoURL, "g/p", 1, "tk", "n", ts.Client())
	if err == nil || !strings.Contains(err.Error(), "status=") {
		t.Fatalf("expected status error, got: %v", err)
	}
}

func TestPostGitLabMRNote_InvalidRepoURL(t *testing.T) {
	if err := postGitLabMRNote("://bad url", "g/p", 1, "tk", "n", nil); err == nil {
		t.Fatal("expected error for invalid repoURL, got nil")
	}
}

func TestPostGitLabMRNote_EmptyToken(t *testing.T) {
	u, _ := url.Parse("http://example.com")
	repoURL := u.String() + "/g/p.git"
	if err := postGitLabMRNote(repoURL, "g/p", 1, "", "n", nil); err == nil {
		t.Fatal("expected error for empty token, got nil")
	}
}

func TestPostGitLabMRNote_EmptyBody(t *testing.T) {
	u, _ := url.Parse("http://example.com")
	repoURL := u.String() + "/g/p.git"
	if err := postGitLabMRNote(repoURL, "g/p", 1, "tk", "\n\t  ", nil); err == nil {
		t.Fatal("expected error for empty body, got nil")
	}
}

func TestReadOutputAndPostComment_Success(t *testing.T) {
	// fake server
	var received struct {
		Path  string
		Token string
		Body  string
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received.Path = r.URL.Path
		received.Token = r.Header.Get("PRIVATE-TOKEN")
		b, _ := io.ReadAll(r.Body)
		received.Body = string(b)
		w.WriteHeader(http.StatusCreated)
	}))
	defer ts.Close()

	dir := t.TempDir()
	mrIID := 42
	content := "This is MR content"
	file := path.Join(dir, "output-mr-"+"42"+".md")
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}

	u, _ := url.Parse(ts.URL)
	repoURL := u.Scheme + "://" + u.Host + "/group/proj.git"
	projectPath := "group/proj"
	token := "abc"

	if err := readOutputAndPostComment(dir, token, projectPath, mrIID, repoURL, ts.Client()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(received.Path, "/api/v4/projects/") {
		t.Fatalf("unexpected request path: %s", received.Path)
	}
	if received.Token != token {
		t.Fatalf("token mismatch: %q", received.Token)
	}
	if !strings.Contains(received.Body, content) {
		t.Fatalf("body mismatch: %s", received.Body)
	}
}

func TestReadOutputAndPostComment_EmptyFile(t *testing.T) {
	dir := t.TempDir()
	mrIID := 5
	file := path.Join(dir, "output-mr-5.md")
	if err := os.WriteFile(file, []byte("\n\n\t  "), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	// any valid URL; postGitLabMRNote should not be hit due to empty file
	u, _ := url.Parse("http://gitlab.local:32303")
	repoURL := u.Scheme + "://" + u.Host + "/g/p.git"
	err := readOutputAndPostComment(dir, "tk", "g/p", mrIID, repoURL, nil)
	if err == nil || !strings.Contains(err.Error(), "is empty") {
		t.Fatalf("expected empty file error, got: %v", err)
	}
}

func TestReadOutputAndPostComment_MissingFile(t *testing.T) {
	dir := t.TempDir()
	u, _ := url.Parse("http://example.com")
	repoURL := u.Scheme + "://" + u.Host + "/g/p.git"
	err := readOutputAndPostComment(dir, "tk", "g/p", 123, repoURL, nil)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "failed to read") {
		t.Fatalf("expected read error, got: %v", err)
	}
}

func TestReadOutputAndPostComment_ValidationFromPoster(t *testing.T) {
	// Have a non-empty file so we reach poster
	dir := t.TempDir()
	mrIID := 3
	file := path.Join(dir, "output-mr-3.md")
	_ = os.WriteFile(file, []byte("x"), 0o644)
	u, _ := url.Parse("http://example.com")
	repoURL := u.Scheme + "://" + u.Host + "/g/p.git"
	// empty token triggers validation error in postGitLabMRNote
	err := readOutputAndPostComment(dir, "", "g/p", mrIID, repoURL, nil)
	if err == nil || !strings.Contains(err.Error(), "empty git token") {
		t.Fatalf("expected validation error, got: %v", err)
	}
}
