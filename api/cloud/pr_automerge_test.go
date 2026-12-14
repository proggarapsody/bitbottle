package cloud_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/proggarapsody/bitbottle/api/backend"
)

func TestCloudClient_AutoMergeWithoutQueueMakesOnlyReads(t *testing.T) {
	for _, operation := range []string{"enable", "disable"} {
		t.Run(operation, func(t *testing.T) {
			var requests []string
			client, _ := newCloudClient(t, func(w http.ResponseWriter, r *http.Request) {
				requests = append(requests, r.Method+" "+r.URL.Path)
				switch r.URL.Path {
				case "/repositories/workspace/repo/pullrequests/42":
					fmt.Fprint(w, `{"id":42,"state":"OPEN","destination":{"branch":{"name":"main"}}}`)
				case "/repositories/workspace/repo/merge-queues":
					assert.Equal(t, "main", r.URL.Query().Get("target_branch"))
					fmt.Fprint(w, `{"values":[]}`)
				default:
					t.Errorf("unexpected provider request: %s %s", r.Method, r.URL)
					w.WriteHeader(http.StatusInternalServerError)
				}
			})
			var err error
			if operation == "enable" {
				err = client.EnableAutoMerge("workspace", "repo", 42, "squash")
			} else {
				err = client.DisableAutoMerge("workspace", "repo", 42)
			}
			assert.Equal(t, []string{"GET /repositories/workspace/repo/pullrequests/42", "GET /repositories/workspace/repo/merge-queues"}, requests)
			require.ErrorIs(t, err, backend.ErrConflict)
			var de *backend.DomainError
			require.ErrorAs(t, err, &de)
			assert.Equal(t, backend.CodePRMergeQueueRequired, de.Code)
			assert.Equal(t, "42", de.ID)
			assert.Zero(t, de.HTTPStatus())
		})
	}
}
