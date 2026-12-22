// GO/internal/driveupload/upload_test.go
package driveupload

import (
	"context"
	"encoding/json"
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

func TestSanitize_ReplacesEmptyWithNA(t *testing.T) {
	if got := sanitize(""); got != "NA" {
		t.Errorf("sanitize(\"\") = %q, want \"NA\"", got)
	}
}

func TestSanitize_StripsForbiddenCharacters(t *testing.T) {
	got := sanitize(`a\b/c:d*e?f"g<h>i|j[k]l`)
	want := "abcdefghijkl"
	if got != want {
		t.Errorf("sanitize(...) = %q, want %q", got, want)
	}
}

func TestSanitize_AllForbiddenCharactersBecomesNA(t *testing.T) {
	if got := sanitize(`\/:*?"<>|[]`); got != "NA" {
		t.Errorf("sanitize(all-forbidden) = %q, want \"NA\"", got)
	}
}

func TestFormatDate_ParsesAllListedLayouts(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{"15/03/2026", "15-03-2026"},
		{"15-03-2026", "15-03-2026"},
		{"15/03/26", "15-03-2026"},
		{"15-03-26", "15-03-2026"},
		{"2026-03-15", "15-03-2026"},
		{"2026/03/15", "15-03-2026"},
		{"5/3/2026", "05-03-2026"},
	}
	for _, c := range cases {
		if got := formatDate(c.input); got != c.want {
			t.Errorf("formatDate(%q) = %q, want %q", c.input, got, c.want)
		}
	}
}

func TestFormatDate_UnrecognizedInputReturnsNA(t *testing.T) {
	cases := []string{"", "Không tìm thấy", "Không hợp lệ", "not a date", "32/13/2026"}
	for _, c := range cases {
		if got := formatDate(c); got != "NA" {
			t.Errorf("formatDate(%q) = %q, want \"NA\"", c, got)
		}
	}
}

func TestBuildFilename_MatchesPythonBracketConvention(t *testing.T) {
	got := BuildFilename(Metadata{
		Vendor:       "COOP",
		EntryDate:    "15/03/2026",
		CustomerCode: "MNCOOP001",
		CancelDate:   "",
		OutputName:   "103229379-00",
	})
	want := "[COOP][15-03-2026][MNCOOP001][NA][103229379-00]"
	if got != want {
		t.Errorf("BuildFilename(...) = %q, want %q", got, want)
	}
}

// withTestServer points scriptURL at server.URL for the duration of the
// test, restoring the real value afterward via t.Cleanup. Must not be
// used from a t.Parallel() test — scriptURL is shared package state.
func withTestServer(t *testing.T, server *httptest.Server) {
	t.Helper()
	original := scriptURL
	scriptURL = server.URL
	originalDelay := retryDelay
	retryDelay = func(int) time.Duration { return 10 * time.Millisecond }
	t.Cleanup(func() { scriptURL = original; retryDelay = originalDelay })
}

func writeTempFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("writeTempFile: %v", err)
	}
	return path
}

func TestUpload_ReturnsURLImmediatelyWithoutWaitingForNetwork(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release // block until the test explicitly lets the response go
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	withTestServer(t, server)

	path := writeTempFile(t, "order.pdf", "fake pdf content")

	done := make(chan struct{})
	go func() {
		_, err := Upload(&http.Client{Timeout: 5 * time.Second}, path, Metadata{Vendor: "COOP", OutputName: "PO1"}, nil)
		if err != nil {
			t.Errorf("Upload returned error: %v", err)
		}
		close(done)
	}()

	select {
	case <-done:
		// Upload returned before the server's handler was released — correct.
	case <-time.After(2 * time.Second):
		t.Fatal("Upload did not return promptly; appears to be waiting on the network response")
	}
	close(release)
}

func TestUpload_RetriesOnFailureThenCallsOnResult(t *testing.T) {
	var attempts int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&attempts, 1)
		if n < 3 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	withTestServer(t, server)

	path := writeTempFile(t, "order.pdf", "fake pdf content")

	resultCh := make(chan bool, 1)
	_, err := Upload(&http.Client{Timeout: 5 * time.Second}, path, Metadata{Vendor: "COOP", OutputName: "PO1"}, func(ok bool, err error) {
		resultCh <- ok
	})
	if err != nil {
		t.Fatalf("Upload returned error: %v", err)
	}

	select {
	case ok := <-resultCh:
		if !ok {
			t.Error("onResult called with ok=false, want true after eventual success")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("onResult was never called")
	}
	if got := atomic.LoadInt32(&attempts); got != 3 {
		t.Errorf("server received %d requests, want exactly 3", got)
	}
}

func TestUpload_AllRetriesFailedCallsOnResultFalse(t *testing.T) {
	var attempts int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attempts, 1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	withTestServer(t, server)

	path := writeTempFile(t, "order.pdf", "fake pdf content")

	resultCh := make(chan bool, 1)
	_, err := Upload(&http.Client{Timeout: 5 * time.Second}, path, Metadata{Vendor: "COOP", OutputName: "PO1"}, func(ok bool, err error) {
		if err == nil {
			t.Error("onResult called with a nil error on final failure, want a non-nil error")
		}
		resultCh <- ok
	})
	if err != nil {
		t.Fatalf("Upload returned error: %v", err)
	}

	select {
	case ok := <-resultCh:
		if ok {
			t.Error("onResult called with ok=true, want false after all retries fail")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("onResult was never called")
	}
	if got := atomic.LoadInt32(&attempts); got != 3 {
		t.Errorf("server received %d requests, want exactly 3 (maxRetries)", got)
	}
}

func TestUpload_FileNotFoundReturnsErrorSynchronously(t *testing.T) {
	var serverHit int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&serverHit, 1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	withTestServer(t, server)

	nonexistent := filepath.Join(t.TempDir(), "does-not-exist.pdf")
	url, err := Upload(&http.Client{}, nonexistent, Metadata{Vendor: "COOP", OutputName: "PO1"}, nil)
	if err == nil {
		t.Fatal("expected an error for a missing file, got nil")
	}
	if url != "" {
		t.Errorf("expected an empty URL on error, got %q", url)
	}

	// Give any (incorrectly) spawned goroutine a moment to fire, then
	// confirm the server was never actually hit.
	time.Sleep(100 * time.Millisecond)
	if got := atomic.LoadInt32(&serverHit); got != 0 {
		t.Errorf("server was hit %d times after a synchronous read failure, want 0 (no goroutine should have been spawned)", got)
	}
}

func TestUpload_NilClientReturnsErrorSynchronously(t *testing.T) {
	var serverHit int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&serverHit, 1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	withTestServer(t, server)

	path := writeTempFile(t, "order.pdf", "fake pdf content")

	url, err := Upload(nil, path, Metadata{Vendor: "COOP", OutputName: "PO1"}, nil)
	if err == nil {
		t.Fatal("expected an error for a nil client, got nil")
	}
	if url != "" {
		t.Errorf("expected an empty URL on error, got %q", url)
	}

	// Give any (incorrectly) spawned goroutine a moment to fire, then
	// confirm the server was never actually hit.
	time.Sleep(100 * time.Millisecond)
	if got := atomic.LoadInt32(&serverHit); got != 0 {
		t.Errorf("server was hit %d times after a nil-client call, want 0 (no goroutine should have been spawned)", got)
	}
}

func TestUpload_SendsCorrectPayloadFields(t *testing.T) {
	type received struct {
		Filename string `json:"filename"`
		Ext      string `json:"ext"`
		Mime     string `json:"mime"`
		FileB64  string `json:"file_b64"`
	}
	resultCh := make(chan received, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var got received
		json.Unmarshal(body, &got)
		resultCh <- got
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	withTestServer(t, server)

	path := writeTempFile(t, "order.pdf", "fake pdf content")
	_, err := Upload(&http.Client{Timeout: 5 * time.Second}, path, Metadata{
		Vendor: "COOP", EntryDate: "15/03/2026", CustomerCode: "MNCOOP001", OutputName: "PO1",
	}, nil)
	if err != nil {
		t.Fatalf("Upload returned error: %v", err)
	}

	select {
	case got := <-resultCh:
		if got.Filename != "[COOP][15-03-2026][MNCOOP001][NA][PO1]" {
			t.Errorf("payload filename = %q, want the bracketed convention", got.Filename)
		}
		if got.Ext != "pdf" {
			t.Errorf("payload ext = %q, want \"pdf\" (no leading dot)", got.Ext)
		}
		if got.FileB64 == "" {
			t.Error("payload file_b64 is empty, want the base64-encoded file content")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server never received a request")
	}
}

// Apps Script trả HTTP 200 kể cả khi doPost lỗi; lỗi nằm trong JSON. Đây là
// đúng dạng endpoint thật trả về khi gửi thiếu file_b64 (đã gọi thử).
func TestUpload_ScriptErrorInside200IsAFailureAndIsRetried(t *testing.T) {
	var attempts int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&attempts, 1)
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"error","message":"Error: Thiếu file_b64"}`))
	}))
	defer server.Close()
	withTestServer(t, server)

	type res struct {
		ok  bool
		err error
	}
	ch := make(chan res, 1)
	path := writeTempFile(t, "order.pdf", "x")
	if _, err := Upload(&http.Client{Timeout: 5 * time.Second}, path, Metadata{OutputName: "PO-ERR200"}, func(ok bool, err error) { ch <- res{ok, err} }); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-ch:
		if r.ok || r.err == nil || !strings.Contains(r.err.Error(), "Thiếu file_b64") {
			t.Errorf("onResult = (%v, %v), want failure carrying the script's message", r.ok, r.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("onResult was never called")
	}
	if got := atomic.LoadInt32(&attempts); got != 3 {
		t.Errorf("server received %d requests, want 3 (script errors must be retried)", got)
	}
}

func TestUpload_GoogleHTMLErrorPageIsAFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<!DOCTYPE html><html><head><style>x{}</style></head><body><p>Service invoked too many times for one day</p></body></html>`))
	}))
	defer server.Close()
	withTestServer(t, server)

	ch := make(chan error, 1)
	path := writeTempFile(t, "order.pdf", "x")
	Upload(&http.Client{Timeout: 5 * time.Second}, path, Metadata{OutputName: "PO-HTML"}, func(ok bool, err error) { ch <- err })
	select {
	case err := <-ch:
		if err == nil || !strings.Contains(err.Error(), "Service invoked too many times") {
			t.Errorf("err = %v, want failure quoting the page text", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("onResult was never called")
	}
}

func TestUpload_SuccessJSONIsOK(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"status":"success","id":"abc"}`))
	}))
	defer server.Close()
	withTestServer(t, server)

	ch := make(chan bool, 1)
	path := writeTempFile(t, "order.pdf", "x")
	Upload(&http.Client{Timeout: 5 * time.Second}, path, Metadata{OutputName: "PO-OK"}, func(ok bool, err error) { ch <- ok })
	select {
	case ok := <-ch:
		if !ok {
			t.Error("success JSON reported as failure")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("onResult was never called")
	}
}

func TestAwait_UnknownPOHasNothingToWaitFor(t *testing.T) {
	if st, err := Await(context.Background(), "PO-NEVER-UPLOADED"); st != StateUnknown || err != nil {
		t.Errorf("Await = (%v, %v), want (StateUnknown, nil)", st, err)
	}
}

func TestAwait_WaitsForPendingUploadThenReportsOK(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
		w.Write([]byte(`{"status":"success"}`))
	}))
	defer server.Close()
	withTestServer(t, server)

	path := writeTempFile(t, "order.pdf", "x")
	Upload(&http.Client{Timeout: 5 * time.Second}, path, Metadata{OutputName: " PO-WAIT "}, nil)

	short, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if st, _ := Await(short, "PO-WAIT"); st != StatePending {
		t.Errorf("Await while upload is blocked = %v, want StatePending", st)
	}
	close(release)
	if st, err := Await(context.Background(), "PO-WAIT"); st != StateOK || err != nil {
		t.Errorf("Await after release = (%v, %v), want (StateOK, nil)", st, err)
	}
}

func TestRetryNow_ResendsSameBodyAfterFailure(t *testing.T) {
	var attempts int32
	var lastBody atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		lastBody.Store(string(b))
		if atomic.AddInt32(&attempts, 1) <= 3 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Write([]byte(`{"status":"success"}`))
	}))
	defer server.Close()
	withTestServer(t, server)

	path := writeTempFile(t, "order.pdf", "noi dung file")
	Upload(&http.Client{Timeout: 5 * time.Second}, path, Metadata{OutputName: "PO-RETRY"}, nil)
	os.Remove(path) // file nguồn bị xoá sau xử lý — thử lại vẫn phải được

	if st, err := Await(context.Background(), "PO-RETRY"); st != StateFailed || err == nil {
		t.Fatalf("Await = (%v, %v), want StateFailed with error", st, err)
	}
	if err := RetryNow("PO-RETRY"); err != nil {
		t.Fatalf("RetryNow = %v, want nil", err)
	}
	if st, _ := Await(context.Background(), "PO-RETRY"); st != StateOK {
		t.Errorf("Await after successful retry = %v, want StateOK", st)
	}
	if b, _ := lastBody.Load().(string); !strings.Contains(b, "bm9pIGR1bmcgZmlsZQ==") {
		t.Errorf("retry body does not carry the original file content: %.80s", b)
	}
}

func TestUpload_LimitsConcurrentPosts(t *testing.T) {
	var cur, peak int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&cur, 1)
		for {
			p := atomic.LoadInt32(&peak)
			if n <= p || atomic.CompareAndSwapInt32(&peak, p, n) {
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
		atomic.AddInt32(&cur, -1)
		w.Write([]byte(`{"status":"success"}`))
	}))
	defer server.Close()
	withTestServer(t, server)

	path := writeTempFile(t, "order.pdf", "x")
	done := make(chan bool, 8)
	for i := 0; i < 8; i++ {
		Upload(&http.Client{Timeout: 5 * time.Second}, path, Metadata{OutputName: "PO-CONC"}, func(ok bool, err error) { done <- ok })
	}
	for i := 0; i < 8; i++ {
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("uploads did not finish")
		}
	}
	if p := atomic.LoadInt32(&peak); p > maxConcurrent {
		t.Errorf("peak concurrent POSTs = %d, want <= %d", p, maxConcurrent)
	}
}
