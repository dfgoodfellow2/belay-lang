package main

import (
	"strings"
	"testing"
)

// TestBlogPostsPinsTheLaunchRecord pins the blog emission: the launch post
// resolves through the shared pipeline, carries its absolute date, and the
// posts are sorted newest-first.
func TestBlogPostsPinsTheLaunchRecord(t *testing.T) {
	posts, err := blogPosts()
	if err != nil {
		t.Fatalf("blogPosts() error = %v, want nil", err)
	}
	if len(posts) == 0 {
		t.Fatal("blogPosts() returned no posts")
	}

	launch := -1
	for i, p := range posts {
		if p.Slug == "2026-12-20-launch" {
			launch = i
		}
		if p.Date == "" || p.Title == "" || p.Summary == "" {
			t.Errorf("post %q: incomplete metadata (date/title/summary)", p.Slug)
		}
		if !strings.HasSuffix(p.RawHref, ".md") {
			t.Errorf("post %q: raw href %q, want a .md stable URL", p.Slug, p.RawHref)
		}
		if !strings.Contains(string(p.Body), "<p>") {
			t.Errorf("post %q: body did not render through the markdown pipeline", p.Slug)
		}
	}

	if launch < 0 {
		t.Fatal("blogPosts() has no 2026-12-20-launch post")
	}
	launchPost := posts[launch]
	if launchPost.Date != "2026-12-20" {
		t.Errorf("launch post date = %q, want the absolute 2026-12-20", launchPost.Date)
	}
	if !strings.Contains(string(launchPost.Body), "2026-12-19") {
		t.Error("launch post body does not carry the flip date (2026-12-19)")
	}
	if !strings.Contains(string(launchPost.Body), "3 / 5") || !strings.Contains(string(launchPost.Body), "4 / 5") {
		t.Error("launch post body does not carry both onboarding ratings")
	}
	if !strings.Contains(string(launchPost.Body), ".redteam/AUDITS.md") {
		t.Error("launch post body does not link the audit ledger")
	}

	for i := 1; i < len(posts); i++ {
		if posts[i-1].Date < posts[i].Date {
			t.Errorf("blogPosts() not newest-first: %q (%s) after %q (%s)",
				posts[i].Slug, posts[i].Date, posts[i-1].Slug, posts[i-1].Date)
		}
	}
}

// TestBlogMetaCoversEveryPostFile is the drift check in the other direction:
// every embedded content/blog/*.md must have a blogMeta entry and vice versa.
func TestBlogMetaCoversEveryPostFile(t *testing.T) {
	posts, err := blogPosts()
	if err != nil {
		t.Fatalf("blogPosts() error = %v, want nil (a file without metadata is a build error)", err)
	}
	if len(posts) != len(blogMeta) {
		t.Errorf("blogPosts() rendered %d post(s), blogMeta has %d entr(ies)", len(posts), len(blogMeta))
	}
}
