// Package githubrepo parses and normalises the GitHub repository URLs projects are registered from.
package githubrepo

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// ErrInvalidURL is wrapped by every Parse failure.
var ErrInvalidURL = errors.New("invalid GitHub repository URL")

var segment = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// Repo identifies a GitHub repository.
type Repo struct {
	Owner string
	Repo  string
}

// Name is the project name: owner/repo.
func (r Repo) Name() string { return r.Owner + "/" + r.Repo }

// URL is the canonical https form.
func (r Repo) URL() string { return "https://github.com/" + r.Name() }

// Parse accepts https://github.com/<owner>/<repo>, with or without .git or a trailing slash.
// Errors quote the URL with any credentials removed.
func Parse(raw string) (Repo, error) {
	s := strings.TrimSpace(raw)
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, "github.com") ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return Repo{}, invalid(raw)
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) != 2 {
		return Repo{}, invalid(raw)
	}
	owner, repo := parts[0], strings.TrimSuffix(parts[1], ".git")
	if !segment.MatchString(owner) || !segment.MatchString(repo) || repo == "." || repo == ".." {
		return Repo{}, invalid(raw)
	}
	return Repo{Owner: owner, Repo: repo}, nil
}

func invalid(raw string) error {
	return fmt.Errorf("%w: %q (want https://github.com/<owner>/<repo>)", ErrInvalidURL, Redact(raw))
}

// Redact removes user info (usernames, passwords, tokens) from a URL so it can be logged
// or echoed. Strings that do not parse as URLs lose everything up to the last '@'.
func Redact(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		u.User = nil
		return u.String()
	}
	if i := strings.LastIndex(raw, "@"); i >= 0 {
		return raw[i+1:]
	}
	return raw
}
