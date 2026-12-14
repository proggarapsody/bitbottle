package cloud

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/proggarapsody/bitbottle/api/backend"
	cloudgen "github.com/proggarapsody/bitbottle/api/cloud/gen"
	"github.com/proggarapsody/bitbottle/api/internal/paging"
)

func (c *Client) queueError(code backend.ErrorCode, id int, message string) error {
	return &backend.DomainError{Kind: backend.ErrConflict, Code: code, Host: hostFromURL(c.baseURL), Resource: "pull request", ID: strconv.Itoa(id), Message: message}
}

func queueRepoPath(ns, slug string) string {
	return fmt.Sprintf("/repositories/%s/%s", url.PathEscape(ns), url.PathEscape(slug))
}

func (c *Client) mergeQueues(ns, slug, branch string) ([]cloudgen.CloudMergeQueue, error) {
	path := queueRepoPath(ns, slug) + "/merge-queues?target_branch=" + url.QueryEscape(branch) + "&pagelen=100"
	return paging.Collect(c.http, path, func(body []byte) ([]cloudgen.CloudMergeQueue, error) {
		var page cloudPagedResponse[cloudgen.CloudMergeQueue]
		err := json.Unmarshal(body, &page)
		return page.Values, err
	}, 0)
}

func queueItemPath(ns, slug, uuid string, id int) string {
	return fmt.Sprintf("%s/merge-queues/%s/queue/%d", queueRepoPath(ns, slug), url.PathEscape(uuid), id)
}

func (c *Client) queueContains(path, uuid string, id int) (bool, error) {
	var item cloudgen.CloudQueuedPullRequest
	err := c.getJSON(path, &item)
	if errors.Is(err, backend.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if item.Pullrequest == nil || item.Pullrequest.ID != id ||
		(item.MergeQueue != nil && item.MergeQueue.UUID != nil && *item.MergeQueue.UUID != uuid) {
		return false, c.queueError(backend.CodePRMergeQueueUnconfirmed, id, "merge queue returned an unexpected pull request or queue identity")
	}
	return true, nil
}

// EnableAutoMerge reports that Cloud auto-merge submission is unavailable.
func (c *Client) EnableAutoMerge(ns, slug string, id int, strategy string) error {
	return &backend.DomainError{
		Kind:     backend.ErrUnsupportedOnHost,
		Code:     backend.CodePRAutoMergeUnavailable,
		Host:     hostFromURL(c.baseURL),
		Resource: "pull request",
		ID:       strconv.Itoa(id),
		Feature:  "auto-merge",
		Message:  "cloud auto-merge is unavailable in this release",
	}
}

// DisableAutoMerge searches every queue state because a draining or suspended
// queue can still hold an entry that must be cancelled.
func (c *Client) DisableAutoMerge(ns, slug string, id int) error {
	pr, err := c.GetPR(ns, slug, id)
	if err != nil {
		return err
	}
	if pr.ID != id || pr.ToBranch == "" {
		return c.queueError(backend.CodePRMergeQueueUnconfirmed, id, "could not verify the pull request and its destination branch")
	}
	if pr.State != "OPEN" {
		return c.queueError(backend.CodePRTerminalState, id, "cancellation requires an open pull request; a completed merge cannot be cancelled")
	}
	queues, err := c.mergeQueues(ns, slug, pr.ToBranch)
	if err != nil {
		return err
	}
	for _, queue := range queues {
		if queue.UUID == "" {
			return c.queueError(backend.CodePRMergeQueueUnconfirmed, id, "merge queue returned an empty identity")
		}
	}
	cancellationAccepted := false
	for _, queue := range queues {
		path := queueItemPath(ns, slug, queue.UUID, id)
		present, err := c.queueContains(path, queue.UUID, id)
		if err != nil {
			return err
		}
		if !present {
			continue
		}
		if err := c.delete(path); err == nil {
			cancellationAccepted = true
		} else if !errors.Is(err, backend.ErrNotFound) {
			return err
		}
		if err := c.waitForQueueRemoval(path, queue.UUID, id); err != nil {
			return err
		}
	}
	current, err := c.GetPR(ns, slug, id)
	if err != nil {
		return err
	}
	if current.ID != id || current.ToBranch != pr.ToBranch {
		return c.queueError(backend.CodePRMergeQueueUnconfirmed, id, "could not verify the same pull request and destination branch after cancellation")
	}
	if current.State != "OPEN" {
		return c.queueError(backend.CodePRTerminalState, id, "the pull request closed while cancellation was in progress; the merge may have completed")
	}
	if current.AutoMerge != nil && current.AutoMerge.Enabled {
		return c.queueError(backend.CodePRMergeQueueUnconfirmed, id, "the pull request still reports queued after cancellation")
	}
	if !cancellationAccepted {
		return c.queueError(backend.CodePRMergeQueueEntryMissing, id, "there is no merge queue entry to cancel")
	}
	return nil
}

func (c *Client) waitForQueueRemoval(path, uuid string, id int) error {
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(200 * time.Millisecond) {
		present, err := c.queueContains(path, uuid, id)
		if err != nil || !present {
			return err
		}
	}
	return c.queueError(backend.CodePRMergeQueueUnconfirmed, id, "the pull request remains in the merge queue after cancellation was requested")
}
