package imagegen

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

// withTestFalServer points falSubmitURL at an httptest.Server for the
// duration of the test and restores it afterward, mirroring the pattern
// already used for NVD in internal/fetch.
func withTestFalServer(t *testing.T, mux *http.ServeMux) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	original := falSubmitURL
	falSubmitURL = server.URL + "/submit"
	t.Cleanup(func() { falSubmitURL = original })
	return server
}

func TestGenerateSubmitPollDownloadHappyPath(t *testing.T) {
	var statusCalls atomic.Int32

	mux := http.NewServeMux()
	var server *httptest.Server
	mux.HandleFunc("/submit", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Key test-key" {
			t.Errorf("Authorization header = %q, want Key test-key", got)
		}
		w.Write([]byte(`{"status_url": "` + server.URL + `/status", "response_url": "` + server.URL + `/result"}`))
	})
	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		n := statusCalls.Add(1)
		if n < 2 {
			w.Write([]byte(`{"status": "IN_PROGRESS"}`))
			return
		}
		w.Write([]byte(`{"status": "COMPLETED"}`))
	})
	mux.HandleFunc("/result", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"images": [{"url": "` + server.URL + `/file.png"}]}`))
	})
	mux.HandleFunc("/file.png", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("fake-png-bytes"))
	})
	server = withTestFalServer(t, mux)

	pollInterval = 0 // test speed: no reason to wait a real second between polls
	client := &FalClient{apiKey: "test-key", http: server.Client()}

	data, err := client.Generate(context.Background(), "a prompt")
	if err != nil {
		t.Fatalf("Generate() error = %v", err)
	}
	if string(data) != "fake-png-bytes" {
		t.Errorf("data = %q, want fake-png-bytes", data)
	}
	if statusCalls.Load() < 2 {
		t.Errorf("expected the poll loop to call status at least twice, got %d", statusCalls.Load())
	}
}

func TestGenerateErrorsOnFalError(t *testing.T) {
	mux := http.NewServeMux()
	var server *httptest.Server
	mux.HandleFunc("/submit", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status_url": "` + server.URL + `/status", "response_url": "` + server.URL + `/result"}`))
	})
	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status": "ERROR"}`))
	})
	server = withTestFalServer(t, mux)

	client := &FalClient{apiKey: "test-key", http: server.Client()}
	_, err := client.Generate(context.Background(), "a prompt")
	if err == nil {
		t.Fatal("expected an error when fal reports status ERROR")
	}
}

func TestGenerateErrorsOnNonOKSubmit(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/submit", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error": "invalid key"}`))
	})
	server := withTestFalServer(t, mux)

	client := &FalClient{apiKey: "bad-key", http: server.Client()}
	_, err := client.Generate(context.Background(), "a prompt")
	if err == nil {
		t.Fatal("expected an error on a 401 submit response")
	}
}
