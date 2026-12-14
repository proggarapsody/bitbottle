package pr_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/proggarapsody/bitbottle/api/backend"
	"github.com/proggarapsody/bitbottle/internal/format"
	"github.com/proggarapsody/bitbottle/internal/run"
	"github.com/proggarapsody/bitbottle/pkg/cmd/factory/factorytest"
	"github.com/proggarapsody/bitbottle/pkg/cmd/pr"
	"github.com/proggarapsody/bitbottle/test/qamatrix"
	"github.com/proggarapsody/bitbottle/test/testhelpers"
)

const cloudQueuePR = `{"id":42,"state":"OPEN","queued":true,"destination":{"branch":{"name":"main"}},"source":{"branch":{"name":"feature/x"},"commit":{"hash":"abc"}},"links":{"html":{"href":"https://bitbucket.org/myworkspace/myrepo/pull-requests/42"}}}`

func newCloudMergeQueueCommand(t *testing.T, srv *httptest.Server) (*cobra.Command, *bytes.Buffer) {
	t.Helper()
	runner := testhelpers.NewFakeRunner(testhelpers.RunResponse{Stdout: "git@bitbucket.org:myworkspace/myrepo.git\n"})
	f, out, _ := factorytest.New(t, factorytest.Opts{InitialConfig: "bitbucket.org:\n  oauth_token: tok\n  git_protocol: ssh\n"})
	f.HTTPClient = factorytest.StubHTTPClient(srv.Client())
	f.BaseURL = func(string) string { return srv.URL }
	f.GitRunner = func() run.Runner { return runner }
	return pr.NewCmdPR(f), out
}

func TestPRMerge_CloudAutoOff_CancelsFromDrainingQueueAndConfirmsOpenPR(t *testing.T) {
	removed := false
	var requests []string
	const prPath = "/repositories/MYWORKSPACE/myrepo/pullrequests/42"
	const queuePath = "/repositories/MYWORKSPACE/myrepo/merge-queues"
	const entryPath = queuePath + "/queue-draining/queue/42"
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.RequestURI())
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == prPath:
			prJSON := cloudQueuePR
			if removed {
				prJSON = `{"id":42,"state":"OPEN","queued":false,"destination":{"branch":{"name":"main"}},"source":{"branch":{"name":"feature/x"},"commit":{"hash":"abc"}},"links":{"html":{"href":"https://bitbucket.org/myworkspace/myrepo/pull-requests/42"}}}`
			}
			_, _ = io.WriteString(w, prJSON)
		case r.Method == http.MethodGet && r.URL.Path == queuePath:
			_, _ = io.WriteString(w, `{"values":[{"uuid":"queue-draining","state":"DRAINING"}]}`)
		case r.Method == http.MethodGet && r.URL.Path == entryPath:
			if removed {
				http.NotFound(w, r)
				return
			}
			_, _ = io.WriteString(w, `{"status":"QUEUED","pullrequest":{"id":42},"merge_queue":{"uuid":"queue-draining"}}`)
		case r.Method == http.MethodDelete && r.URL.Path == entryPath:
			removed = true
			w.WriteHeader(http.StatusAccepted)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	cmd, out := newCloudMergeQueueCommand(t, srv)
	cmd.SetArgs([]string{"merge", "42", "--auto-off"})
	require.NoError(t, cmd.Execute())
	assert.Equal(t, "Cancelled auto-merge for pull request #42\n", out.String())
	assert.Equal(t, []string{
		"GET " + prPath,
		"GET " + queuePath + "?target_branch=main&pagelen=100",
		"GET " + entryPath,
		"DELETE " + entryPath,
		"GET " + entryPath,
		"GET " + prPath,
	}, requests)
	qamatrix.Record(t, qamatrix.Scenario{Operation: "cli:bitbottle pr merge", Backend: "cloud", Outcome: "success", Assertions: []string{"output", "input", "effect"}, Flags: []string{"--auto-off"}})
}

func TestPRView_CloudReportsQueueMembershipWithoutUnknownStrategy(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/repositories/MYWORKSPACE/myrepo/pullrequests/42" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":42,"title":"Queued PR","state":"OPEN","queued":true,"destination":{"branch":{"name":"main"}},"source":{"branch":{"name":"feature/x"},"commit":{"hash":"abc"}},"links":{"html":{"href":"https://bitbucket.org/myworkspace/myrepo/pull-requests/42"}}}`)
	}))
	t.Cleanup(srv.Close)

	cmd, out := newCloudMergeQueueCommand(t, srv)
	cmd.SetArgs([]string{"view", "42"})
	require.NoError(t, cmd.Execute())
	assert.Contains(t, out.String(), "Auto-merge: enabled")
	assert.NotContains(t, out.String(), "enabled ()")
	jsonCmd, jsonOut := newCloudMergeQueueCommand(t, srv)
	viewCmd, _, err := jsonCmd.Find([]string{"view"})
	require.NoError(t, err)
	format.RegisterOutputFlags(viewCmd)
	jsonCmd.SetArgs([]string{"view", "42", "--json"})
	require.NoError(t, jsonCmd.Execute())
	var view struct {
		ID        int
		AutoMerge *backend.AutoMergeState
	}
	require.NoError(t, json.Unmarshal(jsonOut.Bytes(), &view))
	assert.Equal(t, 42, view.ID)
	assert.Equal(t, &backend.AutoMergeState{Enabled: true}, view.AutoMerge)
	qamatrix.Record(t, qamatrix.Scenario{Operation: "cli:bitbottle pr view", Backend: "cloud", Outcome: "success", Assertions: []string{"output", "input", "effect"}, Flags: []string{"--json"}})
}

func TestPRMerge_CloudAlreadyQueuedReportsPendingWithoutCancelling(t *testing.T) {
	var requests []string
	const path = "/repositories/MYWORKSPACE/myrepo/pullrequests/42"
	const queued = `{"id":42,"state":"OPEN","queued":true,"destination":{"branch":{"name":"main"}}}`
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == path:
			_, _ = io.WriteString(w, queued)
		case r.Method == http.MethodPost && r.URL.Path == path+"/merge":
			body, err := io.ReadAll(r.Body)
			if assert.NoError(t, err) {
				assert.JSONEq(t, `{"merge_strategy":"squash"}`, string(body))
			}
			w.Header().Set("Location", path+"/merge/task-status/queue-task")
			w.WriteHeader(http.StatusAccepted)
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	cmd, out := newCloudMergeQueueCommand(t, srv)
	cmd.SetArgs([]string{"merge", "42", "--squash", "--delete-branch"})
	var de *backend.DomainError
	require.ErrorAs(t, cmd.Execute(), &de)
	assert.Equal(t, backend.CodePRMergePending, de.Code)
	assert.Empty(t, out.String())
	assert.Equal(t, []string{"GET " + path, "POST " + path + "/merge", "GET " + path}, requests)
}
