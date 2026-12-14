package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The fake GitHub holds pull request 5 of owner/repo, with the screenshot
// comment of an earlier run among others, and serves every stored image.
func TestPublishScreenshots(t *testing.T) {
	earlier := commentMarker + "\n### Dashboard screenshots\n\n<details open><summary>Run 8 · commit 1111111</summary>\nearlier\n</details>\n"
	var patched string
	github := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch request := r.Method + " " + r.URL.Path; {
		case strings.HasPrefix(request, "HEAD /raw/owner/repo/"):
		case request == "GET /repos/owner/repo/issues/5/comments":
			json.NewEncoder(w).Encode([]map[string]any{
				{"id": 1, "body": commentMarker + " quoted by a person", "user": map[string]string{"login": "someone"}},
				{"id": 2, "body": earlier, "user": map[string]string{"login": commentAuthor}},
				{"id": 3, "body": "another workflow's comment", "user": map[string]string{"login": commentAuthor}},
			})
		case request == "PATCH /repos/owner/repo/issues/comments/2":
			var body struct{ Body string }
			json.NewDecoder(r.Body).Decode(&body)
			patched = body.Body
		default:
			http.Error(w, "unexpected "+request, http.StatusNotFound)
		}
	}))
	defer github.Close()
	defer func(api, raw, url string) { githubAPI, rawContentURL, githubURL = api, raw, url }(githubAPI, rawContentURL, githubURL)
	githubAPI, rawContentURL = github.URL, github.URL+"/raw"
	t.Setenv("GITHUB_TOKEN", "test-token")

	// The images are pushed to a local repository in place of GitHub
	server := t.TempDir()
	githubURL = "file://" + server
	remote := filepath.Join(server, "owner", "repo")
	if out, err := exec.Command("git", "init", "--quiet", "--bare", remote).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	dir := t.TempDir()
	image := filepath.Join(dir, "mysql", "master", "mysql-mixin", "overview.png")
	if err := os.MkdirAll(filepath.Dir(image), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(image, []byte("\x89PNG"), 0o644); err != nil {
		t.Fatal(err)
	}

	c := ciPublishScreenshotsCmd{Dir: dir, PR: 5, SHA: "0123456789", Repo: "owner/repo", RunID: "42", RunNumber: "9", RunAttempt: "2"}
	if err := c.publish(context.Background(), time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}

	sha, err := exec.Command("git", "--git-dir", remote, "rev-parse", "refs/screenshots/pr-5/run-9-2").Output()
	if err != nil {
		t.Fatalf("the images were not pushed to refs/screenshots/pr-5/run-9-2: %v", err)
	}
	for _, want := range []string{
		"<details open><summary>Run 9 · attempt 2 · commit 0123456",
		"(file://" + server + "/owner/repo/actions/runs/42/attempts/2)",
		"(" + github.URL + "/raw/owner/repo/" + strings.TrimSpace(string(sha)) + "/mysql/master/mysql-mixin/overview.png)",
		"<details><summary>Run 8 · commit 1111111</summary>\nearlier",
	} {
		if !strings.Contains(patched, want) {
			t.Errorf("the updated comment has no %q:\n%s", want, patched)
		}
	}

	c.Dir = filepath.Join(dir, "missing")
	patched = ""
	if err := c.publish(context.Background(), time.Now()); err != nil || patched != "" {
		t.Errorf("with no screenshots, got error %v and comment %q", err, patched)
	}
}
