package remotesuite

import (
	"fmt"
	"net/url"
	"strings"
)

func parseGitHubTree(raw string) (suiteSpec, bool, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return suiteSpec{}, false, fmt.Errorf("invalid suite link")
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if !strings.EqualFold(u.Hostname(), "github.com") || len(parts) < 4 || parts[2] != "tree" {
		return suiteSpec{}, false, nil
	}
	ref := parts[3]
	if ref == "" || strings.HasPrefix(ref, "-") || strings.ContainsAny(ref, "\r\n\t ") {
		return suiteSpec{}, true, fmt.Errorf("invalid suite revision")
	}
	u.Path = "/" + parts[0] + "/" + parts[1]
	repo, err := normalizeRepoURL(u.String())
	if err != nil {
		return suiteSpec{}, true, err
	}
	subdir, err := normalizeSubdir(strings.Join(parts[4:], "/"))
	if err != nil {
		return suiteSpec{}, true, err
	}
	return suiteSpec{RepoURL: repo, Ref: ref, Subdir: subdir}, true, nil
}
