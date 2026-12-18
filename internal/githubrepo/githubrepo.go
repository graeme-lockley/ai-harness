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
func Parse(raw string) (Repo, error) {
	s := strings.TrimSpace(raw)
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, "github.com") ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return Repo{}, fmt.Errorf("%w: %q (want https://github.com/<owner>/<repo>)", ErrInvalidURL, raw)
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) != 2 {
		return Repo{}, fmt.Errorf("%w: %q (want https://github.com/<owner>/<repo>)", ErrInvalidURL, raw)
	}
	owner, repo := parts[0], strings.TrimSuffix(parts[1], ".git")
	if !segment.MatchString(owner) || !segment.MatchString(repo) || repo == "." || repo == ".." {
		return Repo{}, fmt.Errorf("%w: %q (want https://github.com/<owner>/<repo>)", ErrInvalidURL, raw)
	}
	return Repo{Owner: owner, Repo: repo}, nil
}
