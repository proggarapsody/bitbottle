package acceptancecloud

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const QueueScenarioID = "cloud-merge-queue-observe-cancel"

const queuePipeline = `image: alpine:3.21
pipelines:
  merge-queues:
    bbqa-queue:
      - step:
          name: Hold the cancellation fixture in the queue
          script:
            - sleep 180
            - exit 1
`

const (
	queuePRTitle       = "Observe and cancel the merge queue fixture"
	queueMaxFixtureAge = 45 * time.Second
)

// RunMergeQueue waits for an operator to add the run's disposable PR to its
// own queue, then verifies CLI queue visibility, cancellation, and cleanup.
func RunMergeQueue(ctx context.Context, cfg Config, progress io.Writer) (report Report, retErr error) {
	start := time.Now()
	report = Report{Version: 1, Backend: "cloud", Scenario: QueueScenarioID, ScenarioIDs: []string{QueueScenarioID}, RunCount: 1, Status: "infrastructure_failure", Checks: map[string]Check{}, IdentitySeparation: "unverified; bootstrap and actor credentials may belong to the same account", CommitSHA: firstNonEmpty(os.Getenv("BB_ACCEPTANCE_SHA"), currentSHA())}
	defer func() {
		report.Duration = time.Since(start).String()
		if retErr != nil {
			report.Error = sanitize(retErr.Error(), cfg.BootstrapToken, cfg.ActorToken)
		}
		countReport(&report)
		if e := writeReport(cfg.ReportDir, report); e != nil {
			retErr = errors.Join(retErr, e)
			if report.Status == "pass" {
				report.Status = "infrastructure_failure"
			}
			report.Error = sanitize(retErr.Error(), cfg.BootstrapToken, cfg.ActorToken)
			countReport(&report)
		}
		retErr = sanitizeError(retErr, cfg.BootstrapToken, cfg.ActorToken)
	}()
	if err := validate(cfg); err != nil {
		return report, err
	}
	api, err := newAPI(cfg.BaseURL, cfg.BootstrapToken)
	if err != nil {
		return report, err
	}
	runID, err := randomHex(8)
	if err != nil {
		return report, err
	}
	m := Manifest{Version: 1, RunID: runID, CreatedAt: clock(cfg).UTC(), Resource: Resource{Workspace: cfg.Workspace, Slug: "bbqa-queue-" + runID, Marker: "bitbottle-qa-run:" + runID}}
	if err = checkAbsent(ctx, api, cfg.Workspace, m.Resource.Slug); err != nil {
		return report, err
	}
	manifestPath := filepath.Join(cfg.ReportDir, "manifest.json")
	if err = m.Write(manifestPath); err != nil {
		return report, err
	}
	report.Manifest = manifestPath
	defer func() {
		cctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		e := cleanup(cctx, m, cfg.BootstrapToken, cfg.BaseURL)
		report.Cleanup = Check{Status: "pass"}
		if e != nil {
			report.Cleanup = Check{Status: "fail", Detail: sanitize(e.Error(), cfg.BootstrapToken, cfg.ActorToken)}
			report.Status = "cleanup_failure"
			retErr = errors.Join(retErr, e)
		}
	}()
	step := func(name string, fn func() error) error {
		st := time.Now()
		e := fn()
		ch := Check{Status: "pass", Duration: time.Since(st).String()}
		if e != nil {
			ch.Status = "fail"
			ch.Detail = sanitize(e.Error(), cfg.BootstrapToken, cfg.ActorToken)
		}
		report.Checks[name] = ch
		return e
	}

	root := repoPath(m.Resource.Workspace, m.Resource.Slug)
	if err = step("provision", func() error {
		var r repoData
		payload := map[string]any{"scm": "git", "is_private": true, "description": m.Resource.Marker, "project": map[string]string{"key": cfg.Project}}
		if _, e := api.json(ctx, http.MethodPost, root, payload, &r); e != nil {
			return e
		}
		if r.UUID == "" {
			return errors.New("created queue fixture repository has no UUID")
		}
		m.Resource.UUID = r.UUID
		if e := m.Write(manifestPath); e != nil {
			return e
		}
		if e := verifyQueueRepo(ctx, api, root, m.Resource); e != nil {
			return e
		}
		if e := api.upload(ctx, root+"/src", "main", "Queue cancellation pipeline", "bitbucket-pipelines.yml", queuePipeline); e != nil {
			return e
		}
		return seed(ctx, api, m.Resource)
	}); err != nil {
		return report, err
	}

	var fixture queueFixture
	if err = step("provision_pr", func() error {
		source := sourceBranch(m.RunID)
		payload := map[string]any{
			"title": queuePRTitle, "description": m.Resource.Marker,
			"source":      map[string]any{"branch": map[string]string{"name": source}},
			"destination": map[string]any{"branch": map[string]string{"name": "main"}},
		}
		var pr prData
		if _, e := api.json(ctx, http.MethodPost, root+"/pullrequests", payload, &pr); e != nil {
			return e
		}
		if pr.ID < 1 {
			return errors.New("created queue fixture PR has no ID")
		}
		m.Resource.PRIDs = []int{pr.ID}
		if e := m.Write(manifestPath); e != nil {
			return e
		}
		fixture = queueFixture{repoPath: root, id: pr.ID, marker: m.Resource.Marker, source: source}
		head, e := fixture.targetHead(ctx, api)
		if e != nil {
			return e
		}
		fixture.head = head
		return fixture.verify(ctx, api, "", false)
	}); err != nil {
		return report, err
	}

	repo := m.Resource.Workspace + "/" + m.Resource.Slug
	if progress != nil {
		_, _ = fmt.Fprintf(progress, "QUEUE_SETTINGS_URL=https://bitbucket.org/%s/admin/merge-queues/\nQUEUE_FIXTURE_PR_URL=https://bitbucket.org/%s/pull-requests/%d\nEnable Pipelines, create and activate bbqa-queue for main, then add only the fixture PR above to its merge queue.\n", repo, repo, fixture.id)
	}
	var queue string
	if err = step("operator_stage_queue_fixture", func() error {
		wait, cancel := context.WithTimeout(ctx, 15*time.Minute)
		defer cancel()
		return queuePoll(wait, 3*time.Second, func() (bool, error) {
			queued, e := fixture.prQueued(wait, api)
			if e != nil || !queued {
				return false, e
			}
			var list struct {
				Values []struct{ UUID, Name, State string } `json:"values"`
			}
			_, e = api.json(wait, http.MethodGet, root+"/merge-queues?target_branch=main", nil, &list)
			if e != nil {
				return false, e
			}
			for _, q := range list.Values {
				if q.Name == "bbqa-queue" && q.State == "ACTIVE" && q.UUID != "" {
					entry, e := fixture.queueEntry(wait, api, q.UUID)
					if e != nil {
						return false, e
					}
					if entry != nil {
						queue = q.UUID
						return true, nil
					}
				}
			}
			return false, nil
		})
	}); err != nil {
		return report, err
	}

	if err = step("cli_observe_queue", func() error {
		return fixture.verifyCLI(ctx, cfg, repo, true)
	}); err != nil {
		report.Status = "product_failure"
		return report, err
	}
	if err = step("cli_cancel_queue", func() error {
		if e := verifyQueueRepo(ctx, api, root, m.Resource); e != nil {
			return e
		}
		if e := fixture.verify(ctx, api, queue, true); e != nil {
			return e
		}
		cancelCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		return fixture.cancelCLI(cancelCtx, cfg, repo)
	}); err != nil {
		report.Status = "product_failure"
		return report, err
	}
	if err = step("verify_cancellation", func() error {
		wait, cancel := context.WithTimeout(ctx, 90*time.Second)
		defer cancel()
		if e := queueHoldOpen(wait, 5*time.Second, func() error { return fixture.verify(ctx, api, queue, false) }); e != nil {
			return e
		}
		return fixture.verifyCLI(ctx, cfg, repo, false)
	}); err != nil {
		report.Status = "product_failure"
		return report, err
	}

	report.Status = "pass"
	return report, nil
}

type queueFixture struct {
	repoPath             string
	id                   int
	marker, source, head string
}

func verifyQueueRepo(ctx context.Context, api *apiClient, root string, resource Resource) error {
	var repo repoData
	if _, err := api.json(ctx, http.MethodGet, root, nil, &repo); err != nil {
		return err
	}
	if resource.UUID == "" || repo.UUID != resource.UUID || repo.Description != resource.Marker {
		return errors.New("queue fixture repository ownership mismatch")
	}
	return nil
}

func (f queueFixture) targetHead(ctx context.Context, api *apiClient) (string, error) {
	var commit struct {
		Hash string `json:"hash"`
	}
	if _, err := api.json(ctx, http.MethodGet, f.repoPath+"/commit/main", nil, &commit); err != nil {
		return "", err
	}
	if commit.Hash == "" {
		return "", errors.New("queue fixture target commit hash is missing")
	}
	return commit.Hash, nil
}

func (f queueFixture) prQueued(ctx context.Context, api *apiClient) (bool, error) {
	var pr struct {
		prData
		Queued bool `json:"queued"`
	}
	if _, err := api.json(ctx, http.MethodGet, f.repoPath+"/pullrequests/"+strconv.Itoa(f.id), nil, &pr); err != nil {
		return false, err
	}
	if pr.ID != f.id || pr.Title != queuePRTitle || pr.Description != f.marker ||
		pr.Source.Branch.Name != f.source || pr.Destination.Branch.Name != "main" {
		return false, errors.New("queue fixture PR identity mismatch")
	}
	if pr.State != "OPEN" {
		return false, fmt.Errorf("queue fixture PR must remain OPEN, got %q", pr.State)
	}
	return pr.Queued, nil
}

type queueFixtureEntry struct {
	QueuedOn    time.Time `json:"queued_on"`
	PullRequest struct {
		ID int `json:"id"`
	} `json:"pullrequest"`
	MergeQueue struct {
		UUID string `json:"uuid"`
	} `json:"merge_queue"`
}

func (f queueFixture) queueEntry(ctx context.Context, api *apiClient, queue string) (*queueFixtureEntry, error) {
	var item queueFixtureEntry
	status, err := api.json(ctx, http.MethodGet, f.repoPath+"/merge-queues/"+esc(queue)+"/queue/"+strconv.Itoa(f.id), nil, &item)
	if status == http.StatusNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if item.PullRequest.ID != f.id || (item.MergeQueue.UUID != "" && item.MergeQueue.UUID != queue) {
		return nil, errors.New("queue fixture entry identity mismatch")
	}
	return &item, nil
}

func (f queueFixture) verify(ctx context.Context, api *apiClient, queue string, wantQueued bool) error {
	queued, err := f.prQueued(ctx, api)
	if err != nil {
		return err
	}
	if queued != wantQueued {
		return fmt.Errorf("queue fixture PR reports queued=%t, expected %t", queued, wantQueued)
	}
	head, err := f.targetHead(ctx, api)
	if err != nil {
		return err
	}
	if head != f.head {
		return errors.New("queue fixture destination branch changed")
	}
	if queue != "" {
		entry, e := f.queueEntry(ctx, api, queue)
		if e != nil {
			return e
		}
		if (entry != nil) != wantQueued {
			return fmt.Errorf("queue fixture entry presence is %t, expected %t", entry != nil, wantQueued)
		}
		// Cancel early enough to distinguish an explicit removal from the
		// fixture pipeline's natural failure after three minutes.
		if entry != nil && (entry.QueuedOn.IsZero() || time.Since(entry.QueuedOn) > queueMaxFixtureAge) {
			return errors.New("queue fixture must have been queued within the previous 45 seconds")
		}
	}
	return nil
}

func (f queueFixture) cliOutput(ctx context.Context, cfg Config, repo, command string, flags ...string) ([]byte, error) {
	env, closeHome, err := actorEnv(cfg)
	if err != nil {
		return nil, err
	}
	defer closeHome()
	args := append([]string{"pr", command, strconv.Itoa(f.id), "--repo", repo}, flags...)
	cmd := exec.CommandContext(ctx, cfg.Binary, args...)
	cmd.Env = env
	output, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return nil, fmt.Errorf("pr %s failed: %s", command, sanitize(strings.TrimSpace(string(exit.Stderr)), cfg.BootstrapToken, cfg.ActorToken))
		}
		return nil, err
	}
	return output, nil
}

func (f queueFixture) cancelCLI(ctx context.Context, cfg Config, repo string) error {
	output, err := f.cliOutput(ctx, cfg, repo, "merge", "--auto-off")
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(output)) != fmt.Sprintf("Cancelled auto-merge for pull request #%d", f.id) {
		return errors.New("pr merge --auto-off did not confirm cancellation of the fixture PR")
	}
	return nil
}

func (f queueFixture) verifyCLI(ctx context.Context, cfg Config, repo string, wantQueued bool) error {
	output, err := f.cliOutput(ctx, cfg, repo, "view", "--json", "id,state,fromBranch,toBranch,autoMerge")
	if err != nil {
		return err
	}
	var pr struct {
		ID         int    `json:"id"`
		State      string `json:"state"`
		FromBranch string `json:"fromBranch"`
		ToBranch   string `json:"toBranch"`
		AutoMerge  *struct {
			Enabled bool `json:"Enabled"`
		} `json:"autoMerge"`
	}
	if err = json.Unmarshal(output, &pr); err != nil {
		return errors.New("pr view returned invalid JSON")
	}
	if pr.ID != f.id || pr.State != "OPEN" || pr.FromBranch != f.source || pr.ToBranch != "main" {
		return errors.New("pr view returned an unexpected queue fixture PR")
	}
	queued := pr.AutoMerge != nil && pr.AutoMerge.Enabled
	if queued != wantQueued {
		return fmt.Errorf("pr view reports queue membership as %t, expected %t", queued, wantQueued)
	}
	return nil
}

func queuePoll(ctx context.Context, interval time.Duration, condition func() (bool, error)) error {
	for ctx.Err() == nil {
		ok, err := condition()
		if err != nil || ok {
			return err
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
		case <-timer.C:
		}
	}
	return ctx.Err()
}

func queueHoldOpen(ctx context.Context, interval time.Duration, check func() error) error {
	for {
		if e := check(); e != nil {
			return e
		}
		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return check()
			}
			return ctx.Err()
		case <-timer.C:
		}
	}
}
