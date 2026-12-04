package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/taigrr/signalcli"
)

func TestHandleCustomValidation(t *testing.T) {
	tests := []struct {
		name, secret, provided, body string
		status                       int
	}{
		{"missing secret", "secret", "", `{"message":"hello"}`, http.StatusUnauthorized},
		{"wrong secret", "secret", "Secret", `{"message":"hello"}`, http.StatusUnauthorized},
		{"secret prefix", "secret", "secret-extra", `{"message":"hello"}`, http.StatusUnauthorized},
		{"authenticate before decoding", "secret", "wrong", `{`, http.StatusUnauthorized},
		{"malformed JSON", "secret", "secret", `{`, http.StatusBadRequest},
		{"empty body", "secret", "secret", ``, http.StatusBadRequest},
		{"missing message", "secret", "secret", `{"source":"build"}`, http.StatusBadRequest},
		{"empty message", "secret", "secret", `{"message":""}`, http.StatusBadRequest},
		{"null message", "secret", "secret", `{"message":null}`, http.StatusBadRequest},
		{"wrong message type", "secret", "secret", `{"message":42}`, http.StatusBadRequest},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			// A nil client makes accidental delivery on rejected input fail the test.
			notifier := &notifier{}
			request := httptest.NewRequest(http.MethodPost, "/ci", strings.NewReader(test.body))
			request.Header.Set("X-CI-Secret", test.provided)
			response := httptest.NewRecorder()
			notifier.handleCustom(test.secret, []string{"group"})(response, request)
			if response.Code != test.status {
				t.Fatalf("status = %d, want %d", response.Code, test.status)
			}
		})
	}
}

func TestHandleCustomDelivery(t *testing.T) {
	tests := []struct {
		name, secret, source, message string
		chunks                        []string
	}{
		{"authenticated with source", "secret", "build", "success", []string{"[build] success"}},
		{"no configured secret", "", "", "hello", []string{"hello"}},
		{"preserve whitespace", "secret", "", "  hello\n ", []string{"  hello\n "}},
		{"split prefixed Unicode", "secret", "ci", strings.Repeat("🙂", maxMessageLen), []string{"[ci] " + strings.Repeat("🙂", maxMessageLen-5), strings.Repeat("🙂", 5)}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var mutex sync.Mutex
			var calls []map[string]string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request struct {
					Method string            `json:"method"`
					Params map[string]string `json:"params"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Errorf("decode RPC: %v", err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if r.Method != http.MethodPost || r.URL.Path != "/api/v1/rpc" || request.Method != "send" {
					t.Errorf("unexpected RPC: %s %s method=%q", r.Method, r.URL.Path, request.Method)
				}
				mutex.Lock()
				calls = append(calls, request.Params)
				mutex.Unlock()
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"jsonrpc":"2.0","result":{"timestamp":1}}`))
			}))
			defer server.Close()
			notifier := &notifier{
				signal:    signalcli.NewClient(server.URL, "test-account"),
				recipient: "unrelated-recipient", groupID: "unrelated-group",
			}
			body, err := json.Marshal(customMessage{Source: test.source, Message: test.message})
			if err != nil {
				t.Fatal(err)
			}
			request := httptest.NewRequest(http.MethodPost, "/ci", strings.NewReader(string(body)))
			request.Header.Set("X-CI-Secret", test.secret)
			response := httptest.NewRecorder()
			groups := []string{"first-group", "second-group"}
			notifier.handleCustom(test.secret, groups)(response, request)
			if response.Code != http.StatusOK {
				t.Fatalf("status = %d", response.Code)
			}
			var want []map[string]string
			for _, group := range groups {
				for _, chunk := range test.chunks {
					want = append(want, map[string]string{"account": "test-account", "groupId": group, "message": chunk})
				}
			}
			mutex.Lock()
			defer mutex.Unlock()
			if !reflect.DeepEqual(calls, want) {
				t.Fatalf("RPC params = %#v, want %#v", calls, want)
			}
		})
	}
}
