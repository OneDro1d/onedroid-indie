// SPDX-License-Identifier: Apache-2.0

package post

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// WithTimeout is api with each call bounded by d: gh is killed past it, a REST call is cut off. Another API (a test's
// fake, the egress log's wrapper) is returned as it is.
func WithTimeout(api API, d time.Duration) API {
	switch a := api.(type) {
	case GH:
		a.Timeout = d
		return a
	case HTTP:
		a.Client = &http.Client{Timeout: d}
		return a
	}
	return api
}

// NotFound reports whether a call failed because GitHub has no such thing (404): a branch or a commit it does not hold.
// Both ways out say so in their error: gh api prints "Not Found (HTTP 404)", HTTP.Do "404 Not Found".
func NotFound(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "404") || strings.Contains(err.Error(), "Not Found"))
}

// escapeRef escapes each part of a branch name for a path, keeping the slashes GitHub expects between them.
func escapeRef(ref string) string {
	parts := strings.Split(ref, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

// RemoteRef is the commit the branch is at on GitHub. A branch GitHub does not have is an error NotFound reports.
func RemoteRef(api API, repo, branch string) (string, error) {
	b, err := api.Do("GET", fmt.Sprintf("repos/%s/git/ref/heads/%s", repo, escapeRef(branch)), nil)
	if err != nil {
		return "", err
	}
	var r struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return "", err
	}
	if r.Object.SHA == "" {
		return "", fmt.Errorf("GitHub gave no commit for branch %s", branch)
	}
	return r.Object.SHA, nil
}

// Compare is how head stands to base on GitHub: "identical", "ahead" (head holds base and more), "behind" or
// "diverged". A commit GitHub does not have is an error NotFound reports.
func Compare(api API, repo, base, head string) (string, error) {
	b, err := api.Do("GET", fmt.Sprintf("repos/%s/compare/%s...%s", repo, url.PathEscape(base), url.PathEscape(head)), nil)
	if err != nil {
		return "", err
	}
	var r struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return "", err
	}
	return r.Status, nil
}
