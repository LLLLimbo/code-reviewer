package main

import "strings"

// GitLabPushEvent contains only the fields we need from the webhook
type GitLabPushEvent struct {
	ObjectKind string `json:"object_kind"`
	EventName  string `json:"event_name"`
	Ref        string `json:"ref"`
	After      string `json:"after"`
	Project    struct {
		ID                int    `json:"id"`
		PathWithNamespace string `json:"path_with_namespace"`
		GitHTTPURL        string `json:"git_http_url"`
		DefaultBranch     string `json:"default_branch"`
	} `json:"project"`
	Commits []GitCommit `json:"commits"`
}

// GitCommit holds commit info we care about
type GitCommit struct {
	ID      string `json:"id"`
	Message string `json:"message"`
}

func isPushEvent(e GitLabPushEvent, header string) bool {
	if strings.EqualFold(e.ObjectKind, "push") || strings.EqualFold(e.EventName, "push") {
		return true
	}
	// Header in GitLab is usually "Push Hook" for project hooks
	if strings.EqualFold(strings.TrimSpace(header), "Push Hook") {
		return true
	}
	return false
}

func commitHasReviewer(commits []GitCommit) bool {
	for _, c := range commits {
		if strings.Contains(c.Message, "@reviewer") {
			return true
		}
	}
	return false
}

// GitLabMergeRequestEvent with required fields only
type GitLabMergeRequestEvent struct {
	ObjectKind string `json:"object_kind"`
	EventType  string `json:"event_type"`
	Project    struct {
		GitHTTPURL        string `json:"git_http_url"`
		DefaultBranch     string `json:"default_branch"`
		PathWithNamespace string `json:"path_with_namespace"`
	} `json:"project"`
	ObjectAttributes struct {
		Action       string `json:"action"`
		IID          int    `json:"iid"`
		SourceBranch string `json:"source_branch"`
		TargetBranch string `json:"target_branch"`
		LastCommit   struct {
			ID string `json:"id"`
		} `json:"last_commit"`
	} `json:"object_attributes"`
}

// GitLabNoteEvent for comment webhook (note)
type GitLabNoteEvent struct {
	ObjectKind string `json:"object_kind"`
	User       struct {
		Username string `json:"username"`
		Name     string `json:"name"`
	} `json:"user"`
	Project struct {
		GitHTTPURL        string `json:"git_http_url"`
		DefaultBranch     string `json:"default_branch"`
		PathWithNamespace string `json:"path_with_namespace"`
	} `json:"project"`
	ObjectAttributes struct {
		Note         string `json:"note"`
		NoteableType string `json:"noteable_type"`
	} `json:"object_attributes"`
	MergeRequest struct {
		IID          int    `json:"iid"`
		SourceBranch string `json:"source_branch"`
		TargetBranch string `json:"target_branch"`
	} `json:"merge_request"`
}
