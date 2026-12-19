// SPDX-License-Identifier: Apache-2.0

package post

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
)

// StatusError is GitHub's own answer with an HTTP status that is not a success: what HTTP.Do read from the response,
// or what gh api printed as its "(HTTP nnn)" marker. Any other failure (a deadline, no network, gh not signed in) is a
// plain error, so a status is never read out of text that holds the request path.
type StatusError struct {
	Method, Path string
	Code         int
	Text         string // resp.Status, or gh's stderr
	msg          string // the whole message, as the way out words it; empty means "GitHub <method> <path>: <text>"
}

func (e *StatusError) Error() string {
	if e.msg != "" {
		return e.msg
	}
	return fmt.Sprintf("GitHub %s %s: %s", e.Method, e.Path, e.Text)
}

// ghStatus finds gh api's own status line in its stderr, "gh: Not Found (HTTP 404)", and returns the code, 0 when
// there is none. Only stderr is read, never the request path, and only a line gh itself starts with "gh: ".
var ghStatusLine = regexp.MustCompile(`(?m)^gh: .*\(HTTP ([1-5][0-9]{2})\)\s*$`)

func ghStatus(stderr string) int {
	m := ghStatusLine.FindAllStringSubmatch(stderr, -1)
	if len(m) == 0 {
		return 0
	}
	code, _ := strconv.Atoi(m[len(m)-1][1])
	return code
}

// NotFound reports whether a call failed because GitHub answered 404: a branch or a commit it does not hold. Only a
// StatusError says so; the text of an error is never read, since it holds the request path (a SHA, a repository name)
// and either can hold "404". A deadline, no network or a 5xx is not NotFound: GitHub was not consulted.
func NotFound(err error) bool {
	var se *StatusError
	return errors.As(err, &se) && se.Code == http.StatusNotFound
}
