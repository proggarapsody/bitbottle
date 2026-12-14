package acceptancecloud

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestQueuePoll(t *testing.T) {
	t.Run("waits until independently observed", func(t *testing.T) {
		calls := 0
		err := queuePoll(context.Background(), time.Microsecond, func() (bool, error) { calls++; return calls == 3, nil })
		if err != nil || calls != 3 {
			t.Fatalf("err=%v calls=%d", err, calls)
		}
	})
	t.Run("fails on provider error", func(t *testing.T) {
		want := errors.New("HTTP 403")
		err := queuePoll(context.Background(), time.Microsecond, func() (bool, error) { return false, want })
		if !errors.Is(err, want) {
			t.Fatal(err)
		}
	})
	t.Run("missing queue cannot pass", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := queuePoll(ctx, time.Hour, func() (bool, error) { return false, nil })
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	})
}

func TestQueueHoldOpenRejectsMergeAfterCancellation(t *testing.T) {
	calls := 0
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	err := queueHoldOpen(ctx, time.Microsecond, func() error {
		calls++
		if calls == 3 {
			return errors.New("PR must remain OPEN; got MERGED")
		}
		return nil
	})
	if err == nil || calls != 3 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}

func TestQueueAcceptanceInvalidConfigCreatesNoManifest(t *testing.T) {
	dir := t.TempDir()
	report, err := RunMergeQueue(context.Background(), Config{ReportDir: dir}, io.Discard)
	if err == nil || report.Status == "pass" {
		t.Fatalf("report=%+v err=%v", report, err)
	}
	if _, err = os.Stat(filepath.Join(dir, "manifest.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("invalid configuration created a manifest")
	}
	b, err := os.ReadFile(filepath.Join(dir, "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"skip_count": 0`) {
		t.Fatal("failure was recorded as skip")
	}
}

func TestQueueAcceptanceCleansOwnedRepoAfterSeedFailure(t *testing.T) {
	exists := false
	deleted := false
	uuid := "{fixture}"
	var marker string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer bootstrap" {
			t.Error("unexpected bootstrap credential")
		}
		switch {
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/pullrequests"):
			_, _ = io.WriteString(w, `{"values":[]}`)
		case r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/src"):
			w.WriteHeader(http.StatusForbidden)
		case r.Method == "POST":
			var body struct {
				Description string `json:"description"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			marker = body.Description
			exists = true
			_, _ = fmt.Fprintf(w, `{"uuid":%q}`, uuid)
		case r.Method == "DELETE":
			deleted = true
			exists = false
			w.WriteHeader(http.StatusNoContent)
		case r.Method == "GET":
			if !exists {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = fmt.Fprintf(w, `{"uuid":%q,"description":%q}`, uuid, marker)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{BootstrapToken: "bootstrap", ActorToken: "actor", Email: "fixture@example.com", Workspace: "bitbottle-qa-lab", Project: "BBQA", ReportDir: t.TempDir(), Binary: binary, BaseURL: server.URL}
	report, err := RunMergeQueue(context.Background(), cfg, io.Discard)
	if err == nil || !deleted || exists || report.Cleanup.Status != "pass" || report.Status == "pass" {
		t.Fatalf("err=%v deleted=%t exists=%t report=%+v", err, deleted, exists, report)
	}
	m, err := ReadManifest(report.Manifest)
	if err != nil {
		t.Fatal(err)
	}
	if m.Resource.UUID != uuid {
		t.Fatal("cleanup identity not persisted")
	}
}

func TestQueueAcceptanceRejectsUnexpectedMergeAndCleansUp(t *testing.T) {
	var marker, branch, slug string
	var exists, deleted bool
	var operatorStaged atomic.Bool
	const uuid = "{fixture}"
	const id = 42
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer bootstrap" {
			t.Error("unexpected bootstrap credential")
		}
		path := r.URL.Path
		if slug == "" {
			slug = path
		}
		switch {
		case r.Method == http.MethodGet && path == slug:
			if !exists {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = fmt.Fprintf(w, `{"uuid":%q,"description":%q}`, uuid, marker)
		case r.Method == http.MethodPost && path == slug:
			var body struct {
				Description string `json:"description"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			marker = body.Description
			branch = sourceBranch(strings.TrimPrefix(marker, "bitbottle-qa-run:"))
			exists = true
			_, _ = fmt.Fprintf(w, `{"uuid":%q}`, uuid)
		case r.Method == http.MethodPost && (path == slug+"/src" || path == slug+"/refs/branches"):
			w.WriteHeader(http.StatusCreated)
		case r.Method == http.MethodGet && path == slug+"/commit/main":
			_, _ = io.WriteString(w, `{"hash":"initial-main"}`)
		case r.Method == http.MethodPost && path == slug+"/pullrequests":
			_, _ = fmt.Fprintf(w, `{"id":%d}`, id)
		case r.Method == http.MethodGet && path == fmt.Sprintf("%s/pullrequests/%d", slug, id):
			state := "OPEN"
			if operatorStaged.Load() {
				state = "MERGED"
			}
			_, _ = fmt.Fprintf(w, `{"id":%d,"title":%q,"description":%q,"state":%q,"source":{"branch":{"name":%q}},"destination":{"branch":{"name":"main"}}}`, id, queuePRTitle, marker, state, branch)
		case r.Method == http.MethodGet && path == slug+"/pullrequests":
			_, _ = io.WriteString(w, `{"values":[]}`)
		case r.Method == http.MethodDelete && path == slug:
			deleted = true
			exists = false
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{BootstrapToken: "bootstrap", ActorToken: "actor", Email: "fixture@example.com", Workspace: "bitbottle-qa-lab", Project: "BBQA", ReportDir: t.TempDir(), Binary: binary, BaseURL: server.URL}
	progress := queueProgressWriter(func(p []byte) (int, error) {
		if !strings.Contains(string(p), "/pull-requests/42") {
			t.Fatalf("operator did not receive the exact fixture PR URL: %q", p)
		}
		operatorStaged.Store(true)
		return len(p), nil
	})
	report, err := RunMergeQueue(context.Background(), cfg, progress)
	if err == nil || !strings.Contains(err.Error(), "must remain OPEN") || !deleted || report.Cleanup.Status != "pass" || report.Status == "pass" {
		t.Fatalf("err=%v deleted=%t report=%+v", err, deleted, report)
	}
	m, err := ReadManifest(report.Manifest)
	if err != nil || len(m.Resource.PRIDs) != 1 || m.Resource.PRIDs[0] != id {
		t.Fatalf("manifest=%+v err=%v", m, err)
	}
}

type queueProgressWriter func([]byte) (int, error)

func (w queueProgressWriter) Write(p []byte) (int, error) { return w(p) }

func TestQueueCancellationRequiresExactCLIConfirmation(t *testing.T) {
	for _, tc := range []struct {
		name, stdout string
		wantSuccess  bool
	}{
		{name: "fixture confirmed", stdout: "Cancelled auto-merge for pull request #42", wantSuccess: true},
		{name: "no confirmation", stdout: "Pull request #42 is no longer queued"},
		{name: "another PR", stdout: "Cancelled auto-merge for pull request #7"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			binary := filepath.Join(t.TempDir(), "bitbottle")
			script := "#!/bin/sh\n[ \"$*\" = 'pr merge 42 --repo bitbottle-qa-lab/bbqa-queue-fixture --auto-off' ] || exit 1\n" +
				"printf '%s\\n' '" + tc.stdout + "'\n"
			if err := os.WriteFile(binary, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			fixture := queueFixture{id: 42}
			err := fixture.cancelCLI(context.Background(), Config{Binary: binary}, "bitbottle-qa-lab/bbqa-queue-fixture")
			if tc.wantSuccess && err != nil {
				t.Fatal(err)
			}
			if !tc.wantSuccess && (err == nil || !strings.Contains(err.Error(), "did not confirm cancellation")) {
				t.Fatalf("cancellation returned %v", err)
			}
		})
	}
}

func TestQueueFixtureRejectsEntryNearNaturalExpiry(t *testing.T) {
	const root = "/repositories/bitbottle-qa-lab/bbqa-queue-fixture"
	fixture := queueFixture{repoPath: root, id: 42, marker: "manifest marker", source: "acceptance/fixture", head: "initial-main"}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case root + "/pullrequests/42":
			_, _ = fmt.Fprintf(w, `{"id":42,"title":%q,"description":%q,"state":"OPEN","queued":true,"source":{"branch":{"name":%q}},"destination":{"branch":{"name":"main"}}}`, queuePRTitle, fixture.marker, fixture.source)
		case root + "/commit/main":
			_, _ = io.WriteString(w, `{"hash":"initial-main"}`)
		case root + "/merge-queues/queue-1/queue/42":
			_, _ = fmt.Fprintf(w, `{"queued_on":%q,"pullrequest":{"id":42}}`, time.Now().Add(-2*time.Minute).UTC().Format(time.RFC3339))
		default:
			t.Errorf("unexpected queue fixture read %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	api, err := newAPI(server.URL, "bootstrap")
	if err != nil {
		t.Fatal(err)
	}
	err = fixture.verify(context.Background(), api, "queue-1", true)
	if err == nil || !strings.Contains(err.Error(), "within the previous 45 seconds") {
		t.Fatalf("stale entry returned %v", err)
	}
}
