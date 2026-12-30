package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/go-github/v92/github"
	"github.com/taigrr/signalcli"
)

// Exercise the handlers through the real Signal client, but never contact Signal.
func TestEventHandlerDelivery(t *testing.T) {
	cases := []struct {
		name, action string
		invoke       func(*notifier) error
	}{
		{"push", "", func(n *notifier) error { return n.onPush(context.Background(), "", "", &github.PushEvent{}) }},
		{"issues", "opened", func(n *notifier) error {
			return n.onIssue(context.Background(), "", "", &github.IssuesEvent{Action: new("opened")})
		}},
		{"issue_comment", "created", func(n *notifier) error {
			return n.onIssueComment(context.Background(), "", "", &github.IssueCommentEvent{Action: new("created")})
		}},
		{"pull_request", "opened", func(n *notifier) error {
			return n.onPR(context.Background(), "", "", &github.PullRequestEvent{Action: new("opened")})
		}},
		{"pull_request_review", "submitted", func(n *notifier) error {
			return n.onPRReview(context.Background(), "", "", &github.PullRequestReviewEvent{Action: new("submitted")})
		}},
		{"pull_request_review_comment", "created", func(n *notifier) error {
			return n.onPRReviewComment(context.Background(), "", "", &github.PullRequestReviewCommentEvent{Action: new("created")})
		}},
		{"release", "published", func(n *notifier) error {
			return n.onRelease(context.Background(), "", "", &github.ReleaseEvent{Action: new("published")})
		}},
		{"star", "created", func(n *notifier) error {
			return n.onStar(context.Background(), "", "", &github.StarEvent{Action: new("created")})
		}},
		{"fork", "", func(n *notifier) error { return n.onFork(context.Background(), "", "", &github.ForkEvent{}) }},
		{"workflow_run", "completed", func(n *notifier) error {
			return n.onWorkflowRun(context.Background(), "", "", &github.WorkflowRunEvent{Action: new("completed")})
		}},
		{"create", "", func(n *notifier) error { return n.onCreate(context.Background(), "", "", &github.CreateEvent{}) }},
		{"delete", "", func(n *notifier) error { return n.onDelete(context.Background(), "", "", &github.DeleteEvent{}) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			type deliveryMode struct {
				name      string
				rules     []string
				group     string
				wantCalls int
			}
			modes := []deliveryMode{
				{"unfiltered_direct", nil, "", 1},
				{"group_overrides_recipient", []string{tc.name}, "group-id", 1},
				{"disabled_event", []string{"unrelated"}, "", 0},
				{"wrong_action", []string{tc.name + ":not-the-action"}, "", 0},
			}
			if tc.action != "" {
				modes = append(modes, deliveryMode{"matching_action", []string{tc.name + ":" + tc.action}, "", 1})
			}
			for _, mode := range modes {
				t.Run(mode.name, func(t *testing.T) {
					// A buffered channel also detects unexpected duplicate sends without races.
					calls := make(chan map[string]string, 8)
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						var req struct {
							Method string            `json:"method"`
							ID     json.RawMessage   `json:"id"`
							Params map[string]string `json:"params"`
						}
						if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
							t.Errorf("decode RPC: %v", err)
							w.WriteHeader(http.StatusBadRequest)
							return
						}
						if r.Method != http.MethodPost || r.URL.Path != "/api/v1/rpc" || req.Method != "send" {
							t.Errorf("unexpected RPC: %s %s method=%q", r.Method, r.URL.Path, req.Method)
						}
						select {
						case calls <- req.Params:
						default:
							t.Error("too many sends")
						}
						_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{"timestamp": 1}})
					}))
					defer server.Close()
					n := &notifier{signal: signalcli.NewClient(server.URL, "account"), recipient: "recipient-id", groupID: mode.group, filter: ParseEventFilter(mode.rules)}
					if err := tc.invoke(n); err != nil {
						t.Fatalf("handler: %v", err)
					}
					if len(calls) != mode.wantCalls {
						t.Fatalf("sent %d messages, want %d", len(calls), mode.wantCalls)
					}
					if mode.wantCalls == 0 {
						return
					}
					params := <-calls
					if params["message"] == "" || params["account"] != "account" {
						t.Errorf("missing message/account: %v", params)
					}
					if mode.group != "" {
						if params["groupId"] != mode.group {
							t.Errorf("wrong group: %v", params)
						}
						if _, exists := params["recipient"]; exists {
							t.Errorf("group delivery leaked recipient: %v", params)
						}
					} else if params["recipient"] != "recipient-id" || params["groupId"] != "" {
						t.Errorf("wrong direct destination: %v", params)
					}
				})
			}
		})
	}
}

func TestWorkflowRunDoesNotSendBeforeCompletion(t *testing.T) {
	for _, action := range []string{"requested", "in_progress", ""} {
		t.Run(action, func(t *testing.T) {
			// A nil client deliberately fails if an unfinished workflow reaches Send.
			n := &notifier{}
			if err := n.onWorkflowRun(context.Background(), "", "", &github.WorkflowRunEvent{Action: new(action)}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
