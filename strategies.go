package main

import (
	"encoding/json"
	"fmt"
	"log"
	"path/filepath"
	"strings"
	"time"
)

// WebhookStrategy defines strategy per event kind (push, merge_request, ...)
// CanHandle should be fast and side-effect free
// Process performs the full async workflow: clone, prompt, run, cleanup

type WebhookStrategy interface {
	CanHandle(header string, body []byte) bool
	Process(body []byte, cfg Config, defaultGitToken string, runner Runner)
}

// PushStrategy handles GitLab push events with @reviewer in commit messages

type PushStrategy struct{}

func (PushStrategy) CanHandle(header string, body []byte) bool {
	var evt GitLabPushEvent
	if err := json.Unmarshal(body, &evt); err != nil {
		return false
	}
	return isPushEvent(evt, header)
}

func (PushStrategy) Process(body []byte, cfg Config, defaultGitToken string, runner Runner) {
	var evt GitLabPushEvent
	if err := json.Unmarshal(body, &evt); err != nil {
		log.Printf("push strategy: failed to parse payload: %v", err)
		return
	}
	// Only when push, check commit message contains @reviewer
	if !commitHasReviewer(evt.Commits) {
		log.Printf("push strategy: ignored: no @reviewer in commit messages for %s", evt.Project.PathWithNamespace)
		return
	}
	// Clone repo into tmp dir and run provider
	repoURL := strings.TrimSpace(evt.Project.GitHTTPURL)
	if repoURL == "" {
		log.Printf("push strategy: invalid webhook: missing project.git_http_url")
		return
	}
	commitID := strings.TrimSpace(evt.After)
	if commitID == "" && len(evt.Commits) > 0 {
		commitID = strings.TrimSpace(evt.Commits[len(evt.Commits)-1].ID)
	}
	if commitID == "" {
		log.Printf("push strategy: invalid webhook: missing commit id")
		return
	}
	token := findTokenForRepo(cfg, repoURL)
	if token == "" && strings.TrimSpace(defaultGitToken) != "" {
		token = strings.TrimSpace(defaultGitToken)
	}
	tmpDir := filepath.FromSlash(fmt.Sprintf("tmp-repo-%s", commitID))
	if err := cloneRepoToDir(repoURL, evt.Ref, evt.Project.DefaultBranch, token, tmpDir); err != nil {
		log.Printf("push strategy: clone to %s failed: %v", tmpDir, err)
		return
	}
	vars := map[string]string{
		"commit_id": strings.TrimSpace(commitID),
		"type":      "单个 commit",
	}
	prompt, err := preparePromptWithVars(vars)
	if err != nil {
		log.Printf("push strategy: failed to prepare prompt: %v", err)
		_ = removeDirWithRetry(tmpDir, 5, time.Second)
		return
	}
	// Determine timeout from config (minutes); default to 10 minutes if not set or invalid
	timeoutMinutes := cfg.Provider.Timeout
	if timeoutMinutes <= 0 {
		timeoutMinutes = 10
	}
	timeout := time.Duration(timeoutMinutes) * time.Minute
	err = runner.Run(prompt, "", timeout)
	cleanupErr := removeDirWithRetry(tmpDir, 5, time.Second)
	if cleanupErr != nil {
		log.Printf("push strategy: cleanup of %s failed: %v", tmpDir, cleanupErr)
	}
	if err != nil {
		log.Printf("push strategy: %s finished with error: %v", runner.Name(), err)
		return
	}
	log.Printf("push strategy: done: cloned to %s, ran %s, cleaned up", tmpDir, runner.Name())
}

// MergeRequestStrategy processes MR created events

type MergeRequestStrategy struct{}

func (MergeRequestStrategy) CanHandle(header string, body []byte) bool {
	// Quick header short-circuit
	if strings.EqualFold(strings.TrimSpace(header), "Merge Request Hook") {
		var evt GitLabMergeRequestEvent
		if err := json.Unmarshal(body, &evt); err != nil {
			return false
		}
		return strings.EqualFold(evt.ObjectKind, "merge_request")
	}
	// Fallback by payload
	var evt GitLabMergeRequestEvent
	if err := json.Unmarshal(body, &evt); err != nil {
		return false
	}
	return strings.EqualFold(evt.ObjectKind, "merge_request") || strings.EqualFold(evt.EventType, "merge_request")
}

func (MergeRequestStrategy) Process(body []byte, cfg Config, defaultGitToken string, runner Runner) {
	var evt GitLabMergeRequestEvent
	if err := json.Unmarshal(body, &evt); err != nil {
		log.Printf("mr strategy: failed to parse payload: %v", err)
		return
	}
	// Only trigger for new or re-opened MRs (compat with GitLab variants)
	action := strings.ToLower(strings.TrimSpace(evt.ObjectAttributes.Action))
	if action != "open" && action != "opened" && action != "reopen" && action != "reopened" {
		log.Printf("mr strategy: ignored: action=%q", evt.ObjectAttributes.Action)
		return
	}
	repoURL := strings.TrimSpace(evt.Project.GitHTTPURL)
	if repoURL == "" {
		log.Printf("mr strategy: invalid webhook: missing project.git_http_url")
		return
	}
	sourceBranch := strings.TrimSpace(evt.ObjectAttributes.SourceBranch)
	if sourceBranch == "" {
		log.Printf("mr strategy: missing source branch")
		return
	}
	ref := "refs/heads/" + sourceBranch
	token := findTokenForRepo(cfg, repoURL)
	if token == "" && strings.TrimSpace(defaultGitToken) != "" {
		token = strings.TrimSpace(defaultGitToken)
	}
	commitID := strings.TrimSpace(evt.ObjectAttributes.LastCommit.ID)
	if commitID == "" {
		// Use branch name timestamp as fallback (not for dir naming)
		commitID = fmt.Sprintf("mr-%d-%s", evt.ObjectAttributes.IID, sourceBranch)
	}
	// For MR, always use a stable directory name by MR IID
	tmpDir := filepath.FromSlash(fmt.Sprintf("tmp-repo-mr-%d", evt.ObjectAttributes.IID))
	if err := cloneRepoToDir(repoURL, ref, evt.Project.DefaultBranch, token, tmpDir); err != nil {
		log.Printf("mr strategy: clone to %s failed: %v", tmpDir, err)
		return
	}
	vars := map[string]string{
		"type":             "Merge Request",
		"mr_iid":           fmt.Sprintf("%d", evt.ObjectAttributes.IID),
		"mr_source_branch": sourceBranch,
		"mr_target_branch": strings.TrimSpace(evt.ObjectAttributes.TargetBranch),
	}
	prompt, err := preparePromptWithVars(vars)
	if err != nil {
		log.Printf("mr strategy: failed to prepare prompt: %v", err)
		_ = removeDirWithRetry(tmpDir, 5, time.Second)
		return
	}
	// Determine timeout
	timeoutMinutes := cfg.Provider.Timeout
	if timeoutMinutes <= 0 {
		timeoutMinutes = 10
	}
	timeout := time.Duration(timeoutMinutes) * time.Minute
	err = runner.Run(prompt, "", timeout)
	cleanupErr := removeDirWithRetry(tmpDir, 5, time.Second)
	if cleanupErr != nil {
		log.Printf("mr strategy: cleanup of %s failed: %v", tmpDir, cleanupErr)
	}
	if err != nil {
		log.Printf("mr strategy: %s finished with error: %v", runner.Name(), err)
		return
	}

	// After runner finishes, read outputs and post as MR note (extracted function)
	projPath := strings.TrimSpace(evt.Project.PathWithNamespace)
	if projPath == "" {
		log.Printf("mr strategy: empty project path_with_namespace in event")
		return
	}
	if strings.TrimSpace(token) == "" {
		log.Printf("mr strategy: no git token available to post MR note for %s", projPath)
		return
	}
	if err := readOutputAndPostComment("outputs", token, projPath, evt.ObjectAttributes.IID, repoURL, nil); err != nil {
		log.Printf("mr strategy: %v", err)
		return
	}
	log.Printf("mr strategy: posted review comment to MR !%d successfully", evt.ObjectAttributes.IID)
}

// NoteStrategy handles GitLab comment (note) events to trigger review when mentioned
// Only triggers when comment targets a Merge Request and contains @code-review-robot,
// and ignores comments authored by code-review-robot to avoid loops.
type NoteStrategy struct{}

func (NoteStrategy) CanHandle(header string, body []byte) bool {
	// Fast header check
	if strings.EqualFold(strings.TrimSpace(header), "Note Hook") {
		var e GitLabNoteEvent
		if err := json.Unmarshal(body, &e); err != nil {
			return false
		}
		return strings.EqualFold(strings.TrimSpace(e.ObjectKind), "note")
	}
	// Fallback by payload
	var e GitLabNoteEvent
	if err := json.Unmarshal(body, &e); err != nil {
		return false
	}
	return strings.EqualFold(strings.TrimSpace(e.ObjectKind), "note")
}

func (NoteStrategy) Process(body []byte, cfg Config, defaultGitToken string, runner Runner) {
	var evt GitLabNoteEvent
	if err := json.Unmarshal(body, &evt); err != nil {
		log.Printf("note strategy: failed to parse payload: %v", err)
		return
	}
	// Only when comment target is MergeRequest
	if !strings.EqualFold(strings.TrimSpace(evt.ObjectAttributes.NoteableType), "MergeRequest") {
		log.Printf("note strategy: ignored: noteable_type=%q", evt.ObjectAttributes.NoteableType)
		return
	}
	// Ensure contains the trigger mention
	note := strings.TrimSpace(evt.ObjectAttributes.Note)
	if note == "" || !strings.Contains(note, "@code-review-robot") {
		log.Printf("note strategy: ignored: comment without @code-review-robot")
		return
	}
	// Skip notes authored by the robot user
	if strings.EqualFold(strings.TrimSpace(evt.User.Username), "code-review-robot") {
		log.Printf("note strategy: ignored: author is code-review-robot")
		return
	}

	repoURL := strings.TrimSpace(evt.Project.GitHTTPURL)
	if repoURL == "" {
		log.Printf("note strategy: invalid webhook: missing project.git_http_url")
		return
	}
	sourceBranch := strings.TrimSpace(evt.MergeRequest.SourceBranch)
	if sourceBranch == "" {
		log.Printf("note strategy: missing source branch in merge_request")
		return
	}
	ref := "refs/heads/" + sourceBranch
	token := findTokenForRepo(cfg, repoURL)
	if token == "" && strings.TrimSpace(defaultGitToken) != "" {
		token = strings.TrimSpace(defaultGitToken)
	}
	// Stable tmp dir per MR IID
	tmpDir := filepath.FromSlash(fmt.Sprintf("tmp-repo-mr-%d", evt.MergeRequest.IID))
	if err := cloneRepoToDir(repoURL, ref, evt.Project.DefaultBranch, token, tmpDir); err != nil {
		log.Printf("note strategy: clone to %s failed: %v", tmpDir, err)
		return
	}
	vars := map[string]string{
		"type":             "Merge Request",
		"mr_iid":           fmt.Sprintf("%d", evt.MergeRequest.IID),
		"mr_source_branch": sourceBranch,
		"mr_target_branch": strings.TrimSpace(evt.MergeRequest.TargetBranch),
	}
	prompt, err := preparePromptWithVars(vars)
	if err != nil {
		log.Printf("note strategy: failed to prepare prompt: %v", err)
		_ = removeDirWithRetry(tmpDir, 5, time.Second)
		return
	}
	// Timeout
	timeoutMinutes := cfg.Provider.Timeout
	if timeoutMinutes <= 0 {
		timeoutMinutes = 10
	}
	timeout := time.Duration(timeoutMinutes) * time.Minute
	err = runner.Run(prompt, "", timeout)
	cleanupErr := removeDirWithRetry(tmpDir, 5, time.Second)
	if cleanupErr != nil {
		log.Printf("note strategy: cleanup of %s failed: %v", tmpDir, cleanupErr)
	}
	if err != nil {
		log.Printf("note strategy: %s finished with error: %v", runner.Name(), err)
		return
	}
	// Post output as MR note
	projPath := strings.TrimSpace(evt.Project.PathWithNamespace)
	if projPath == "" {
		log.Printf("note strategy: empty project path_with_namespace in event")
		return
	}
	if strings.TrimSpace(token) == "" {
		log.Printf("note strategy: no git token available to post MR note for %s", projPath)
		return
	}
	if err := readOutputAndPostComment("outputs", token, projPath, evt.MergeRequest.IID, repoURL, nil); err != nil {
		log.Printf("note strategy: %v", err)
		return
	}
	log.Printf("note strategy: posted review comment to MR !%d successfully (triggered by note)", evt.MergeRequest.IID)
}
