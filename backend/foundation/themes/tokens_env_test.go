package themes

import "testing"

// Themes are installed by every user from a repository of their choice: their fetcher never
// carries the token of the apps' private repositories
func TestFetcherTokens(t *testing.T) {
	t.Setenv("GITHUB_TOKEN", "apps")
	t.Setenv("THEME_GITHUB_TOKEN", "")
	if f := NewFetcher(); f.Token != "" {
		t.Error("the themes' fetcher carries the apps' token")
	}
	t.Setenv("THEME_GITHUB_TOKEN", "themes")
	if f := NewFetcher(); f.Token != "themes" {
		t.Error("the themes' fetcher has no token of its own")
	}
	if f := NewAppFetcher(); f.Token != "apps" {
		t.Error("the apps' fetcher has no token")
	}
}
