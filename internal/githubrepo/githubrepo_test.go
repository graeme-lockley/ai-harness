package githubrepo

import (
	"errors"
	"strings"
	"testing"
)

func TestParse_Accepted(t *testing.T) {
	cases := map[string]string{
		"https://github.com/acme/tools":       "acme/tools",
		"https://github.com/acme/tools.git":   "acme/tools",
		"https://github.com/acme/tools/":      "acme/tools",
		" https://github.com/acme/tools.git ": "acme/tools",
		"https://GitHub.com/acme/tools":       "acme/tools",
		"https://github.com/a-b/c.d_e":        "a-b/c.d_e",
	}
	for in, want := range cases {
		r, err := Parse(in)
		if err != nil {
			t.Errorf("Parse(%q): %v", in, err)
			continue
		}
		if r.Name() != want {
			t.Errorf("Parse(%q).Name() = %q, want %q", in, r.Name(), want)
		}
		if r.URL() != "https://github.com/"+want {
			t.Errorf("Parse(%q).URL() = %q", in, r.URL())
		}
	}
}

func TestParse_Refused(t *testing.T) {
	for _, in := range []string{
		"",
		"git@github.com:acme/tools.git",
		"http://github.com/acme/tools",
		"https://gitlab.com/acme/tools",
		"https://github.com/acme",
		"https://github.com/acme/tools/tree/main",
		"https://user@github.com/acme/tools",
		"https://github.com/acme/tools?x=1",
		"https://github.com/acme/tools#readme",
		"https://github.com/ac me/tools",
		"https://github.com/acme/..",
		"/tmp/repo",
		"://bad",
	} {
		_, err := Parse(in)
		if !errors.Is(err, ErrInvalidURL) {
			t.Errorf("Parse(%q) err = %v, want ErrInvalidURL", in, err)
		}
	}
}

func TestParse_ErrorHidesCredentials(t *testing.T) {
	_, err := Parse("https://bob:s3cret@github.com/acme/tools")
	if err == nil || strings.Contains(err.Error(), "s3cret") || strings.Contains(err.Error(), "bob") {
		t.Fatalf("err = %v", err)
	}
}

func TestRedact(t *testing.T) {
	for in, want := range map[string]string{
		"https://bob:s3cret@github.com/acme/tools": "https://github.com/acme/tools",
		"https://tok@github.com/acme/tools":        "https://github.com/acme/tools",
		"https://github.com/acme/tools":            "https://github.com/acme/tools",
		"git@github.com:acme/tools.git":            "github.com:acme/tools.git",
		"://bad":                                   "://bad",
	} {
		if got := Redact(in); got != want {
			t.Errorf("Redact(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestOwnerReposAreDistinct(t *testing.T) {
	a, _ := Parse("https://github.com/acme/tools")
	b, _ := Parse("https://github.com/other/tools")
	if a.Name() == b.Name() {
		t.Fatal("acme/tools and other/tools must be different names")
	}
}

func TestRedactText(t *testing.T) {
	for in, want := range map[string]string{
		"git failed: https://x-token:ghp_abc@github.com/acme/a: offline": "git failed: https://github.com/acme/a: offline",
		"git failed: user@host:22":                                       "git failed: host:22",
		"git failed: acme/a: offline":                                    "git failed: acme/a: offline",
		"":                                                               "",
	} {
		if got := RedactText(in); got != want {
			t.Errorf("RedactText(%q) = %q, want %q", in, got, want)
		}
	}
}
