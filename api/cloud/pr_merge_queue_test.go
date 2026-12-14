package cloud_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/proggarapsody/bitbottle/api/backend"
	"github.com/proggarapsody/bitbottle/api/cloud"
)

func TestDisableAutoMerge_VerifiesRemovalFromDrainingQueueAndOpenPR(t *testing.T) {
	for _, tc := range []struct {
		name, finalState string
		wantError        bool
	}{{"cancelled", "OPEN", false}, {"merge won race", "MERGED", true}} {
		t.Run(tc.name, func(t *testing.T) {
			removed := false
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/repositories/ws/repo/pullrequests/42":
					state := "OPEN"
					if removed {
						state = tc.finalState
					}
					_, _ = fmt.Fprintf(w, `{"id":42,"state":%q,"queued":false,"destination":{"branch":{"name":"main"}}}`, state)
				case "/repositories/ws/repo/merge-queues":
					_, _ = w.Write([]byte(`{"values":[{"uuid":"q","state":"DRAINING"}]}`))
				case "/repositories/ws/repo/merge-queues/q/queue/42":
					if r.Method == http.MethodDelete {
						removed = true
						require.Empty(t, r.Header.Get("Content-Type"))
						w.WriteHeader(202)
						return
					}
					if removed {
						w.WriteHeader(404)
						return
					}
					_, _ = w.Write([]byte(`{"status":"QUEUED","pullrequest":{"id":42}}`))
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer srv.Close()
			err := cloud.NewClient(srv.Client(), srv.URL, "tok", "").DisableAutoMerge("ws", "repo", 42)
			if tc.wantError {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			require.True(t, removed)
		})
	}
}

func TestGetPR_MapsPublicQueuedField(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":42,"state":"OPEN","queued":true}`))
	}))
	defer srv.Close()
	pr, err := cloud.NewClient(srv.Client(), srv.URL, "tok", "").GetPR("ws", "repo", 42)
	require.NoError(t, err)
	require.NotNil(t, pr.AutoMerge)
	require.True(t, pr.AutoMerge.Enabled)
	require.Empty(t, pr.AutoMerge.Strategy)
}

func TestDisableAutoMerge_PreservesAuthenticationFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repositories/ws/repo/pullrequests/42":
			_, _ = w.Write([]byte(`{"id":42,"state":"OPEN","destination":{"branch":{"name":"main"}}}`))
		case "/repositories/ws/repo/merge-queues":
			_, _ = w.Write([]byte(`{"values":[{"uuid":"q","state":"INACTIVE"}]}`))
		default:
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"error":{"message":"token expired"}}`))
		}
	}))
	defer srv.Close()
	err := cloud.NewClient(srv.Client(), srv.URL, "tok", "").DisableAutoMerge("ws", "repo", 42)
	require.ErrorIs(t, err, backend.ErrAuth)
}

func TestDisableAutoMerge_RejectsMismatchedItemBeforeDeleting(t *testing.T) {
	for _, item := range []string{`{"pullrequest":{"id":99}}`, `{"merge_queue":{"uuid":"other"},"pullrequest":{"id":42}}`} {
		t.Run(item, func(t *testing.T) {
			client, _ := newCloudClient(t, func(w http.ResponseWriter, r *http.Request) {
				require.Equal(t, http.MethodGet, r.Method)
				switch r.URL.Path {
				case "/repositories/ws/repo/pullrequests/42":
					fmt.Fprint(w, `{"id":42,"state":"OPEN","queued":true,"destination":{"branch":{"name":"main"}}}`)
				case "/repositories/ws/repo/merge-queues":
					fmt.Fprint(w, `{"values":[{"uuid":"q"}]}`)
				case "/repositories/ws/repo/merge-queues/q/queue/42":
					fmt.Fprint(w, item)
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
				}
			})
			var de *backend.DomainError
			require.ErrorAs(t, client.DisableAutoMerge("ws", "repo", 42), &de)
			require.Equal(t, backend.CodePRMergeQueueUnconfirmed, de.Code)
		})
	}
}

func TestDisableAutoMerge_RejectsMismatchedPullRequestBeforeDeleting(t *testing.T) {
	client, _ := newCloudClient(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodGet, r.Method)
		require.Equal(t, "/repositories/ws/repo/pullrequests/42", r.URL.Path)
		fmt.Fprint(w, `{"id":99,"state":"OPEN","queued":true,"destination":{"branch":{"name":"main"}}}`)
	})
	var de *backend.DomainError
	require.ErrorAs(t, client.DisableAutoMerge("ws", "repo", 42), &de)
	require.Equal(t, backend.CodePRMergeQueueUnconfirmed, de.Code)
}

func TestDisableAutoMerge_DoesNotClaimCancellationWhenEntryDisappears(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		vanishesBeforeDelete bool
	}{
		{name: "already absent"},
		{name: "vanishes before DELETE", vanishesBeforeDelete: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var deletes int
			client, _ := newCloudClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/repositories/ws/repo/pullrequests/42":
					fmt.Fprintf(w, `{"id":42,"state":"OPEN","queued":%t,"destination":{"branch":{"name":"main"}}}`, tc.vanishesBeforeDelete && deletes == 0)
				case "/repositories/ws/repo/merge-queues":
					fmt.Fprint(w, `{"values":[{"uuid":"q"}]}`)
				case "/repositories/ws/repo/merge-queues/q/queue/42":
					if r.Method == http.MethodDelete {
						deletes++
						http.NotFound(w, r)
					} else if tc.vanishesBeforeDelete && deletes == 0 {
						fmt.Fprint(w, `{"pullrequest":{"id":42}}`)
					} else {
						http.NotFound(w, r)
					}
				default:
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
				}
			})
			var de *backend.DomainError
			require.ErrorAs(t, client.DisableAutoMerge("ws", "repo", 42), &de)
			require.Equal(t, backend.CodePRMergeQueueEntryMissing, de.Code)
			if tc.vanishesBeforeDelete {
				require.Equal(t, 1, deletes)
			} else {
				require.Zero(t, deletes)
			}
		})
	}
}
