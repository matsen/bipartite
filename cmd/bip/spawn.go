package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/matsen/bipartite/internal/config"
	"github.com/matsen/bipartite/internal/flow"
	"github.com/matsen/bipartite/internal/flow/spawn"
	"github.com/matsen/bipartite/internal/gitx"
	"github.com/spf13/cobra"
)

var spawnCmd = &cobra.Command{
	Use:   "spawn [ref]",
	Short: "Spawn tmux window for GitHub issue or PR review",
	Long: `Spawn a tmux window for reviewing a GitHub issue or PR.

The ref can be:
  - org/repo#123 (issue or PR number)
  - https://github.com/org/repo/issues/123
  - https://github.com/org/repo/pull/123

Or use --prompt without a ref for adhoc sessions:
  - bip spawn --prompt "Explore the clamping question"

Requires:
  - Running inside tmux
  - Repository defined in sources.yml (unless using --prompt alone)
  - Local clone of the repository (unless using --prompt alone)`,
	Args: cobra.MaximumNArgs(1),
	Run:  runSpawn,
}

var spawnPrompt string
var spawnPromptFile string
var spawnDir string
var spawnName string
var spawnModel string
var spawnAgent string
var (
	spawnForce      bool
	spawnIgnoreHold bool
)

func init() {
	rootCmd.AddCommand(spawnCmd)
	spawnCmd.Flags().StringVar(&spawnPrompt, "prompt", "", "Custom prompt override")
	spawnCmd.Flags().StringVar(&spawnPromptFile, "prompt-file", "", "Read prompt from file (avoids shell expansion issues)")
	spawnCmd.Flags().StringVar(&spawnDir, "dir", "", "Working directory override (default: from sources.yml)")
	spawnCmd.Flags().StringVar(&spawnName, "name", "", "Tmux window name override (default: repo#N)")
	spawnCmd.Flags().StringVar(&spawnModel, "model", "", "Model to pass to the agent launcher (default: opus for claude, unspecified for agy)")
	spawnCmd.Flags().StringVar(&spawnAgent, "agent", "", "Agent runner for spawned session: claude, agy (default: claude)")
	spawnCmd.Flags().BoolVar(&spawnForce, "force", false, "Spawn even if a live tmux pane already occupies the target directory")
	spawnCmd.Flags().BoolVar(&spawnIgnoreHold, "ignore-hold", false, "Spawn even if a conductor holds the slot (<clone root>/.holds/<slot>)")
}

func resolvePrompt() string {
	if spawnPromptFile != "" {
		data, err := os.ReadFile(spawnPromptFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: Could not read prompt file: %v\n", err)
			os.Exit(1)
		}
		return string(data)
	}
	return spawnPrompt
}

// resolveAgent determines the agent runner to use for spawned sessions.
// Precedence: CLI flag > configVal > default ("claude").
// Allowed values are "claude" and "agy".
func resolveAgent(flagVal, configVal string) (string, error) {
	agent := flagVal
	if agent == "" {
		if configVal != "" {
			agent = configVal
		} else {
			agent = "claude"
		}
	}
	if err := spawn.ValidateAgent(agent); err != nil {
		return "", err
	}
	return agent, nil
}

func runSpawn(cmd *cobra.Command, args []string) {
	// Resolve prompt from --prompt or --prompt-file
	spawnPrompt = resolvePrompt()

	agent, err := resolveAgent(spawnAgent, config.GetSpawnAgent())
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	// Handle adhoc mode (--prompt without ref) - doesn't need nexus directory
	if len(args) == 0 {
		if spawnPrompt == "" {
			fmt.Fprintf(os.Stderr, "Error: Either provide a GitHub reference, --prompt, or --prompt-file for adhoc sessions\n")
			os.Exit(1)
		}
		runAdhocSpawn(agent)
		return
	}

	// Get nexus path (required for issue/PR lookups)
	nexusPath := config.MustGetNexusPath()

	// Parse GitHub reference
	ref := flow.ParseGitHubRef(args[0])
	if ref == nil {
		fmt.Fprintf(os.Stderr, "Error: Invalid format. Expected org/repo#number or GitHub URL\n")
		os.Exit(1)
	}

	// Resolve working directory. Three paths:
	//   --dir override: skip the resolver entirely.
	//   default:        early-resolve to validate the repo is in sources.yml
	//                   and the canonical clone exists on disk, then (after
	//                   data fetch) re-resolve with a full context so
	//                   worktree mode can pick a per-issue directory.
	var repoPath string
	var canonicalClone string // primary clone; equals repoPath in clone mode.
	if spawnDir != "" {
		repoPath = mustValidateDir(spawnDir)
		canonicalClone = repoPath
		fmt.Fprintf(os.Stderr, "Using custom directory: %s\n", repoPath)
	} else {
		earlyResolve, err := flow.ResolveRepoPath(nexusPath, ref.Repo, flow.ResolveContext{})
		if err != nil {
			if errors.Is(err, flow.ErrRepoNotInSources) {
				fmt.Fprintf(os.Stderr, "Error: Repo %s not found in sources.yml\n", ref.Repo)
				fmt.Fprintf(os.Stderr, "Add it to sources.yml under 'code' or 'writing' category\n")
				os.Exit(1)
			}
			fmt.Fprintf(os.Stderr, "Error: resolving repo path: %v\n", err)
			os.Exit(1)
		}
		// earlyResolve.Path is always the canonical clone (worktree mode
		// with an empty context falls back to canonical).
		canonicalClone = earlyResolve.Path
		if _, err := os.Stat(canonicalClone); os.IsNotExist(err) {
			fmt.Fprintf(os.Stderr, "Error: Local clone not found at %s\n", canonicalClone)
			fmt.Fprintf(os.Stderr, "Clone it with: git clone git@github.com:%s.git %s\n", ref.Repo, canonicalClone)
			os.Exit(1)
		}
		// repoPath is filled in below once we know the issue/PR context.
	}

	// Detect item type if not known from URL
	itemType := ref.ItemType
	if itemType == "" {
		fmt.Fprintf(os.Stderr, "Detecting type for %s#%d...\n", ref.Repo, ref.Number)
		var err error
		itemType, err = flow.DetectItemType(ref.Repo, ref.Number)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: Could not find issue or PR #%d: %v\n", ref.Number, err)
			os.Exit(1)
		}
		fmt.Fprintf(os.Stderr, "  → %s\n", itemType)
	}

	// Fetch data
	var data *ItemData
	if itemType == "pr" {
		data, err = fetchPRData(ref.Repo, ref.Number)
	} else {
		data, err = fetchIssueData(ref.Repo, ref.Number)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	// Final path resolution: now we have a title (and so a slug) plus a
	// confirmed item type. The resolver picks the canonical clone in clone
	// mode (matching today's behavior) and worktree.root/issue-N in
	// worktree mode. We only do this when --dir was not used.
	if spawnDir == "" {
		rctx := flow.ResolveContext{Slug: flow.SlugifyTitle(data.Title)}
		if itemType == "pr" {
			rctx.PRNumber = ref.Number
		} else {
			rctx.IssueNumber = ref.Number
		}
		resolved, err := flow.ResolveRepoPath(nexusPath, ref.Repo, rctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: resolving repo path: %v\n", err)
			os.Exit(1)
		}
		if resolved.FellBack {
			fmt.Fprintf(os.Stderr, "Note: worktree mode is configured but this spawn has no issue/PR context; using canonical clone %s\n", resolved.Path)
		}
		if resolved.Mode == config.LayoutModeWorktree && resolved.IsNew {
			// IsNew is filesystem-based (the directory is absent). If git
			// still has it registered as a worktree — e.g. the directory was
			// deleted by hand instead of via `bip worktree remove` — then
			// `git worktree add` would fail with an arcane message. Detect
			// that and point the user at the fix.
			if registered, _ := gitx.WorktreeExists(canonicalClone, resolved.Path); registered {
				fmt.Fprintf(os.Stderr, "Error: %s is registered as a worktree but its directory is missing.\n", resolved.Path)
				fmt.Fprintf(os.Stderr, "Run `git -C %s worktree prune` (or `bip worktree remove %s`) and retry.\n", canonicalClone, resolved.Path)
				os.Exit(1)
			}
			fmt.Fprintf(os.Stderr, "Creating worktree at %s on branch %s\n", resolved.Path, resolved.Branch)
			if err := gitx.AddWorktree(canonicalClone, resolved.Path, resolved.Branch); err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				os.Exit(1)
			}
		}
		repoPath = resolved.Path
	}

	// Build window name
	var windowName string
	if spawnName != "" {
		windowName = spawnName
	} else {
		repoName := flow.ExtractRepoName(ref.Repo)
		windowName = fmt.Sprintf("%s#%d", repoName, ref.Number)
	}

	// Print spawning message first
	fmt.Printf("Spawning tmux window %s...\n", windowName)

	// Build prompt
	var prompt string
	if spawnPrompt != "" {
		prompt = buildCustomPrompt(ref.Repo, ref.Number, itemType, spawnPrompt)
	} else if itemType == "pr" {
		prompt = buildPRPrompt(ref.Repo, ref.Number, data)
	} else {
		prompt = buildIssuePrompt(ref.Repo, ref.Number, data)
	}

	// Add project context if available
	contextPath := flow.GetRepoContextPath(nexusPath, ref.Repo)
	if contextPath != "" {
		fmt.Printf("Context: %s\n", contextPath)
		if contextData, err := os.ReadFile(contextPath); err == nil {
			prompt = fmt.Sprintf("## Project Context\n\n%s\n\n---\n\n%s", string(contextData), prompt)
		}
	}

	// Create tmux window
	url := flow.GitHubURL(ref.Repo, ref.Number, itemType)
	spawnWindow(windowName, repoPath, prompt, url, spawnModel, agent)

	// Print URL as last line for easy clicking
	fmt.Println(url)
}

func runAdhocSpawn(agent string) {
	windowName := spawnName
	if windowName == "" {
		windowName = fmt.Sprintf("adhoc-%s", time.Now().Format("2006-01-02-150405"))
	}
	var workDir string
	if spawnDir != "" {
		workDir = mustValidateDir(spawnDir)
	} else {
		var err error
		workDir, err = os.Getwd()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: Could not get working directory: %v\n", err)
			os.Exit(1)
		}
	}
	fmt.Printf("Spawning tmux window %s...\n", windowName)
	spawnWindow(windowName, workDir, spawnPrompt, "", spawnModel, agent)
}

func mustValidateDir(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: Could not resolve directory path: %s\n", dir)
		os.Exit(1)
	}
	info, err := os.Stat(abs)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: Directory does not exist: %s\n", abs)
		os.Exit(1)
	}
	if !info.IsDir() {
		fmt.Fprintf(os.Stderr, "Error: Path is not a directory: %s\n", abs)
		os.Exit(1)
	}
	return abs
}

// spawnWindow validates tmux, checks for duplicates, and creates the window.
func spawnWindow(windowName, workDir, prompt, url, model, agent string) {
	if !spawn.IsInTmux() {
		fmt.Fprintf(os.Stderr, "Error: Must be running inside tmux\n")
		os.Exit(1)
	}

	if spawn.WindowExists(windowName) {
		fmt.Printf("Window %s already exists, skipping\n", windowName)
		return
	}

	if !spawnForce {
		occupied, err := spawn.OccupyingPane(workDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: checking for occupied directory: %v\n", err)
			os.Exit(1)
		}
		if occupied != "" {
			fmt.Fprintf(os.Stderr, "refusing: a tmux pane is already live in %s (use --force to override)\n", workDir)
			os.Exit(1)
		}
	}

	// Separate from --force: a hold guards a dependency the spawner may not
	// know about, so forcing past a live pane must not also clear it.
	if !spawnIgnoreHold {
		reason, err := spawn.HoldReason(workDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: checking for a slot hold: %v\n", err)
			os.Exit(1)
		}
		if reason != "" {
			fmt.Fprintf(os.Stderr, "refusing: %s is held: %s (use --ignore-hold to override)\n", workDir, reason)
			os.Exit(1)
		}
	}

	if err := spawn.CreateWindow(windowName, workDir, prompt, url, model, agent); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

// ItemData contains fetched issue/PR data.
type ItemData struct {
	Title     string
	Body      string
	State     string
	Author    string
	Labels    []string
	CreatedAt time.Time
	Comments  []CommentData
	// PR-specific
	Files     []FileData
	Reviews   []ReviewData
	Additions int
	Deletions int
	Commits   int
}

type CommentData struct {
	Author    string
	Body      string
	CreatedAt time.Time
}

type FileData struct {
	Path      string
	Additions int
	Deletions int
}

type ReviewData struct {
	Author string
	State  string
	Body   string
}

func fetchIssueData(repo string, number int) (*ItemData, error) {
	cmd := exec.Command("gh", "issue", "view", fmt.Sprintf("%d", number),
		"--repo", repo,
		"--json", "title,body,state,comments,labels,author,createdAt")

	output, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return nil, fmt.Errorf("fetching issue: %s", string(exitErr.Stderr))
		}
		return nil, err
	}

	var raw struct {
		Title     string                  `json:"title"`
		Body      string                  `json:"body"`
		State     string                  `json:"state"`
		Author    struct{ Login string }  `json:"author"`
		CreatedAt time.Time               `json:"createdAt"`
		Labels    []struct{ Name string } `json:"labels"`
		Comments  []struct {
			Author    struct{ Login string } `json:"author"`
			Body      string                 `json:"body"`
			CreatedAt time.Time              `json:"createdAt"`
		} `json:"comments"`
	}

	if err := json.Unmarshal(output, &raw); err != nil {
		return nil, fmt.Errorf("parsing issue: %w", err)
	}

	data := &ItemData{
		Title:     raw.Title,
		Body:      raw.Body,
		State:     raw.State,
		Author:    raw.Author.Login,
		CreatedAt: raw.CreatedAt,
	}

	for _, l := range raw.Labels {
		data.Labels = append(data.Labels, l.Name)
	}

	for _, c := range raw.Comments {
		data.Comments = append(data.Comments, CommentData{
			Author:    c.Author.Login,
			Body:      c.Body,
			CreatedAt: c.CreatedAt,
		})
	}

	return data, nil
}

func fetchPRData(repo string, number int) (*ItemData, error) {
	cmd := exec.Command("gh", "pr", "view", fmt.Sprintf("%d", number),
		"--repo", repo,
		"--json", "title,body,state,comments,labels,author,createdAt,files,reviews,additions,deletions,commits")

	output, err := cmd.Output()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			return nil, fmt.Errorf("fetching PR: %s", string(exitErr.Stderr))
		}
		return nil, err
	}

	var raw struct {
		Title     string                  `json:"title"`
		Body      string                  `json:"body"`
		State     string                  `json:"state"`
		Author    struct{ Login string }  `json:"author"`
		CreatedAt time.Time               `json:"createdAt"`
		Labels    []struct{ Name string } `json:"labels"`
		Comments  []struct {
			Author    struct{ Login string } `json:"author"`
			Body      string                 `json:"body"`
			CreatedAt time.Time              `json:"createdAt"`
		} `json:"comments"`
		Files []struct {
			Path      string `json:"path"`
			Additions int    `json:"additions"`
			Deletions int    `json:"deletions"`
		} `json:"files"`
		Reviews []struct {
			Author struct{ Login string } `json:"author"`
			State  string                 `json:"state"`
			Body   string                 `json:"body"`
		} `json:"reviews"`
		Additions int        `json:"additions"`
		Deletions int        `json:"deletions"`
		Commits   []struct{} `json:"commits"`
	}

	if err := json.Unmarshal(output, &raw); err != nil {
		return nil, fmt.Errorf("parsing PR: %w", err)
	}

	data := &ItemData{
		Title:     raw.Title,
		Body:      raw.Body,
		State:     raw.State,
		Author:    raw.Author.Login,
		CreatedAt: raw.CreatedAt,
		Additions: raw.Additions,
		Deletions: raw.Deletions,
		Commits:   len(raw.Commits),
	}

	for _, l := range raw.Labels {
		data.Labels = append(data.Labels, l.Name)
	}

	for _, c := range raw.Comments {
		data.Comments = append(data.Comments, CommentData{
			Author:    c.Author.Login,
			Body:      c.Body,
			CreatedAt: c.CreatedAt,
		})
	}

	for _, f := range raw.Files {
		data.Files = append(data.Files, FileData{
			Path:      f.Path,
			Additions: f.Additions,
			Deletions: f.Deletions,
		})
	}

	for _, r := range raw.Reviews {
		data.Reviews = append(data.Reviews, ReviewData{
			Author: r.Author.Login,
			State:  r.State,
			Body:   r.Body,
		})
	}

	return data, nil
}

func buildIssuePrompt(repo string, number int, data *ItemData) string {
	body := data.Body
	if body == "" {
		body = "(No description)"
	}

	labelsStr := "(none)"
	if len(data.Labels) > 0 {
		labelsStr = strings.Join(data.Labels, ", ")
	}

	relativeCreated := flow.FormatRelativeTime(data.CreatedAt)
	commentsSection := formatComments(data.Comments)

	hasComments := len(data.Comments) > 0
	var taskSection string
	if hasComments {
		taskSection = `Your task:
1. Read the issue and all comments carefully
2. Prepare the user to respond to the latest comment
3. If anything is unclear, explore the codebase to understand it
4. Summarize the discussion and suggest a response

Do NOT make changes, close, or comment on the issue. Analysis only.`
	} else {
		taskSection = `Your task:
1. Read the issue carefully
2. Summarize what the issue is asking for
3. If anything is unclear from the issue itself, explore the codebase to understand it

Do NOT make changes, close, or comment on the issue. Analysis only.`
	}

	return fmt.Sprintf(`GitHub issue: %s
Repository: %s
URL: https://github.com/%s/issues/%d
State: %s
Author: %s
Labels: %s
Created: %s

## Issue Body
%s

%s

---

%s`, data.Title, repo, repo, number, data.State, data.Author, labelsStr, relativeCreated, body, commentsSection, taskSection)
}

func buildPRPrompt(repo string, number int, data *ItemData) string {
	body := data.Body
	if body == "" {
		body = "(No description)"
	}

	labelsStr := "(none)"
	if len(data.Labels) > 0 {
		labelsStr = strings.Join(data.Labels, ", ")
	}

	relativeCreated := flow.FormatRelativeTime(data.CreatedAt)
	commentsSection := formatComments(data.Comments)
	filesSection := formatFiles(data.Files)
	reviewsSection := formatReviews(data.Reviews)

	// Determine if user has engaged
	githubUser, _ := flow.GetGitHubUser()
	engaged := userHasEngaged(data, githubUser)

	var taskSection string
	if engaged {
		taskSection = `Your task:
1. Read the PR and all comments/reviews carefully
2. Start by summarizing the PR description — surface any results, benchmarks,
   or data the author included. Do not skip over this content.
3. Prepare the user to respond to the latest activity
4. If anything is unclear, explore the codebase to understand it
5. Summarize the discussion and suggest a response
6. Before presenting your final review, run /comment-check and paste your
   draft review into the subagent so it can fact-check your claims against
   the actual code. Fix any errors it finds before presenting to the user.

Do NOT approve, merge, comment, or make changes. Analysis only.`
	} else {
		taskSection = `Your task:
1. Check this repo's CLAUDE.md or AGENTS.md for PR review guidelines and follow them
2. Start by summarizing the PR description — surface any results, benchmarks,
   or data the author included. Do not skip over this content.
3. If no guidelines exist, review the PR for correctness, style, and potential issues
4. Summarize what the PR does and any concerns
5. Prepare a draft review
6. Before presenting your final review, run /comment-check and paste your
   draft review into the subagent so it can fact-check your claims against
   the actual code. Fix any errors it finds before presenting to the user.

Do NOT approve, merge, comment, or make changes. Analysis only.`
	}

	return fmt.Sprintf(`GitHub PR: %s
Repository: %s
URL: https://github.com/%s/pull/%d
State: %s
Author: %s
Labels: %s
Created: %s
Stats: +%d/-%d in %d commit(s)

## PR Description
%s

%s

%s

%s

---

%s`, data.Title, repo, repo, number, data.State, data.Author, labelsStr, relativeCreated,
		data.Additions, data.Deletions, data.Commits, body, filesSection, reviewsSection, commentsSection, taskSection)
}

func buildCustomPrompt(repo string, number int, itemType, customPrompt string) string {
	url := flow.GitHubURL(repo, number, itemType)
	itemLabel := "Issue"
	if itemType == "pr" {
		itemLabel = "PR"
	}
	return fmt.Sprintf(`GitHub %s: %s#%d
URL: %s

%s`, itemLabel, repo, number, url, customPrompt)
}

func formatComments(comments []CommentData) string {
	if len(comments) == 0 {
		return "(No comments)"
	}

	limit := 10
	display := comments
	header := fmt.Sprintf("(%d total)", len(comments))
	if len(comments) > limit {
		display = comments[len(comments)-limit:]
		header = fmt.Sprintf("(%d total, showing last %d)", len(comments), limit)
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("## Comments %s\n", header))
	for _, c := range display {
		author := c.Author
		if author == "" {
			author = "unknown"
		}
		relTime := flow.FormatRelativeTime(c.CreatedAt)
		sb.WriteString(fmt.Sprintf("\n@%s (%s):\n%s\n", author, relTime, c.Body))
	}

	return sb.String()
}

func formatFiles(files []FileData) string {
	if len(files) == 0 {
		return "(No files changed)"
	}

	limit := 20
	display := files
	header := fmt.Sprintf("(%d files)", len(files))
	if len(files) > limit {
		display = files[:limit]
		header = fmt.Sprintf("(%d total, showing first %d)", len(files), limit)
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("## Files Changed %s\n", header))
	for _, f := range display {
		sb.WriteString(fmt.Sprintf("  %s (+%d/-%d)\n", f.Path, f.Additions, f.Deletions))
	}

	return sb.String()
}

func formatReviews(reviews []ReviewData) string {
	if len(reviews) == 0 {
		return "(No reviews)"
	}

	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("## Reviews (%d total)\n", len(reviews)))
	for _, r := range reviews {
		author := r.Author
		if author == "" {
			author = "unknown"
		}
		sb.WriteString(fmt.Sprintf("\n@%s: %s\n", author, r.State))
		if r.Body != "" {
			body := r.Body
			if len(body) > 200 {
				body = body[:200] + "..."
			}
			sb.WriteString(fmt.Sprintf("  %s\n", body))
		}
	}

	return sb.String()
}

func userHasEngaged(data *ItemData, username string) bool {
	if username == "" {
		return false
	}

	for _, c := range data.Comments {
		if c.Author == username {
			return true
		}
	}

	for _, r := range data.Reviews {
		if r.Author == username {
			return true
		}
	}

	return false
}
