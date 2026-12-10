package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// The Actions variables are read from the environment, so CI passes only the
// pull request.
type ciPublishScreenshotsCmd struct {
	Dir        string `arg:"" help:"Directory of the downloaded screenshots-<app> artifacts."`
	PR         int    `name:"pr" required:"" help:"Number of the pull request to comment on."`
	SHA        string `required:"" help:"Commit the run tested."`
	Repo       string `required:"" env:"GITHUB_REPOSITORY" help:"The owner/name repository the images are stored in."`
	Server     string `default:"https://github.com" env:"GITHUB_SERVER_URL" help:"GitHub's URL."`
	RunID      string `required:"" env:"GITHUB_RUN_ID" help:"ID of the workflow run."`
	RunNumber  string `required:"" env:"GITHUB_RUN_NUMBER" help:"Number of the workflow run."`
	RunAttempt string `default:"1" env:"GITHUB_RUN_ATTEMPT" help:"Attempt of the workflow run, shown in the comment from the second attempt on."`
}

var ownerName = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

func (c *ciPublishScreenshotsCmd) Run(ctx context.Context) error {
	if !ownerName.MatchString(c.Repo) {
		return fmt.Errorf("%q is not an owner/name repository", c.Repo)
	}
	if os.Getenv("GITHUB_TOKEN") == "" {
		return errors.New("GITHUB_TOKEN must be set to store the images and comment")
	}
	return c.publish(ctx, time.Now())
}

// publish stores the images under refs/screenshots/ and posts them as the
// pull request's screenshot comment, or updates that comment with this run.
func (c *ciPublishScreenshotsCmd) publish(ctx context.Context, now time.Time) error {
	// The download creates no directory when no sample-app produced screenshots
	if _, err := os.Stat(c.Dir); errors.Is(err, fs.ErrNotExist) {
		fmt.Println("No sample-app produced screenshots")
		return nil
	}
	groups, err := screenshotGroups(c.Dir)
	if err != nil {
		return err
	}
	if len(groups) == 0 {
		fmt.Println("No screenshots with names the comment can show")
		return nil
	}

	run := screenshotRun{
		number:  c.RunNumber,
		attempt: c.RunAttempt,
		sha:     c.SHA,
		url:     fmt.Sprintf("%s/%s/actions/runs/%s/attempts/%s", c.Server, c.Repo, c.RunID, c.RunAttempt),
		time:    now,
	}
	// Without the images the comment points to the run's artifacts instead
	if run.baseURL, err = c.storeImages(ctx, groups[0].images[0]); err != nil {
		fmt.Printf("The images could not be stored: %v\n", err)
	}

	id, earlier, err := c.findComment(ctx)
	if err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]string{"body": screenshotComment(groups, run, earlier)})
	if id != 0 {
		if _, err := githubRequest(ctx, http.MethodPatch, fmt.Sprintf("%s/repos/%s/issues/comments/%d", githubAPI, c.Repo, id), body); err != nil {
			return fmt.Errorf("updating the comment: %w", err)
		}
		fmt.Println("Updated the screenshot comment")
		return nil
	}
	if _, err := githubRequest(ctx, http.MethodPost, fmt.Sprintf("%s/repos/%s/issues/%d/comments", githubAPI, c.Repo, c.PR), body); err != nil {
		return fmt.Errorf("posting the comment: %w", err)
	}
	fmt.Println("Posted the screenshot comment")
	return nil
}

// storeImages commits the images in c.Dir to a ref of their own and returns
// the URL they are served under, once the image first loads from it.
func (c *ciPublishScreenshotsCmd) storeImages(ctx context.Context, first string) (string, error) {
	// The token goes in the environment, as anything in the arguments can end up in an error
	credentials := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + os.Getenv("GITHUB_TOKEN")))
	env := append(os.Environ(),
		"GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=http."+c.Server+"/.extraheader",
		"GIT_CONFIG_VALUE_0=AUTHORIZATION: basic "+credentials,
		"GIT_AUTHOR_NAME="+commentAuthor, "GIT_AUTHOR_EMAIL="+commentAuthorEmail,
		"GIT_COMMITTER_NAME="+commentAuthor, "GIT_COMMITTER_EMAIL="+commentAuthorEmail,
	)
	git := func(args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir, cmd.Env, cmd.Stderr = c.Dir, env, os.Stderr
		out, err := cmd.Output()
		if err != nil {
			return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
		}
		return strings.TrimSpace(string(out)), nil
	}
	ref := fmt.Sprintf("refs/screenshots/pr-%d/run-%s-%s", c.PR, c.RunNumber, c.RunAttempt)
	for _, args := range [][]string{
		{"init", "--quiet"},
		{"add", "--", "*.png"},
		{"commit", "--quiet", "--message", fmt.Sprintf("Dashboard screenshots for #%d", c.PR)},
		{"push", "--quiet", c.Server + "/" + c.Repo, "HEAD:" + ref},
	} {
		if _, err := git(args...); err != nil {
			return "", err
		}
	}
	sha, err := git("rev-parse", "HEAD")
	if err != nil {
		return "", err
	}

	baseURL := rawContentURL + "/" + c.Repo + "/" + sha
	// The links take a moment to work
	for attempt := 1; ; attempt++ {
		if _, err = request(ctx, http.MethodHead, baseURL+"/"+first, nil); err == nil {
			return baseURL, nil
		}
		if attempt == imageLinkAttempts {
			return "", fmt.Errorf("the images are not served yet: %w", err)
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(imageLinkInterval):
		}
	}
}

// findComment returns the id and body of the pull request's screenshot
// comment, or 0 if there is none yet.
func (c *ciPublishScreenshotsCmd) findComment(ctx context.Context) (int64, string, error) {
	var id int64
	var body string
	for page := 1; ; page++ {
		data, err := githubRequest(ctx, http.MethodGet, fmt.Sprintf("%s/repos/%s/issues/%d/comments?per_page=100&page=%d", githubAPI, c.Repo, c.PR, page), nil)
		if err != nil {
			return 0, "", fmt.Errorf("listing the comments: %w", err)
		}
		var comments []struct {
			ID   int64
			Body string
			User struct{ Login string }
		}
		if err := json.Unmarshal(data, &comments); err != nil {
			return 0, "", fmt.Errorf("listing the comments: %w", err)
		}
		// Other workflows comment as github-actions[bot] too, so the latest with the marker is taken
		for _, comment := range comments {
			if comment.User.Login == commentAuthor && strings.HasPrefix(comment.Body, commentMarker) {
				id, body = comment.ID, comment.Body
			}
		}
		if len(comments) < 100 {
			return id, body, nil
		}
	}
}

// githubRequest returns the body of a successful GitHub API response. It sends
// GITHUB_TOKEN when it is set.
func githubRequest(ctx context.Context, method, url string, body []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// Without a token, GitHub allows 60 requests an hour per IP address. So CI passes
	// GITHUB_TOKEN, which allows 1,000 an hour.
	if token := os.Getenv("GITHUB_TOKEN"); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return do(req)
}
