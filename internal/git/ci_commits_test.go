package git

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func resetCommitCICache(t *testing.T) {
	t.Helper()
	commitCICache.Lock()
	commitCICache.m = map[string]commitCIEntry{}
	commitCICache.Unlock()
}

func TestCommitsCIAsksOnlyForWhatIsNotCached(t *testing.T) {
	resetCIRateLimit(t)
	resetCommitCICache(t)
	built := strings.Repeat("a", 40)
	running := strings.Repeat("b", 40)
	unpushed := strings.Repeat("c", 40)

	var asked [][]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		var oids []string
		resp := map[string]any{}
		for i := 0; ; i++ {
			v, ok := req.Variables["o"+strconv.Itoa(i)]
			if !ok {
				break
			}
			oid := v.(string)
			oids = append(oids, oid)
			if strings.Contains(req.Query, oid) {
				t.Errorf("hashes must be passed as variables")
			}
			switch oid {
			case built:
				resp["c"+strconv.Itoa(i)] = json.RawMessage(`{"oid":"` + built + `","statusCheckRollup":{"contexts":{"nodes":[{"__typename":"StatusContext","context":"ci/woodpecker/push/build","state":"SUCCESS","targetUrl":"u","createdAt":"2026-12-15T10:00:00Z"}]}}}`)
			case running:
				resp["c"+strconv.Itoa(i)] = json.RawMessage(`{"oid":"` + running + `","statusCheckRollup":{"contexts":{"nodes":[{"__typename":"StatusContext","context":"ci/woodpecker/push/build","state":"PENDING","description":"Pipeline is running","targetUrl":"u","createdAt":"2026-12-15T14:59:00Z"}]}}}`)
			default: // not on GitHub
				resp["c"+strconv.Itoa(i)] = nil
			}
		}
		asked = append(asked, oids)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"repository": resp}})
	}))
	defer srv.Close()

	hashes := []string{built, running, unpushed, built, "HEAD", "abc"}
	got, err := commitsCI(srv.URL, "o", "r", "tok", hashes, rollupNow)
	if err != nil {
		t.Fatal(err)
	}
	if got[built].Status != "success" || got[running].Status != "pending" {
		t.Errorf("got %+v", got)
	}
	if _, ok := got[unpushed]; ok {
		t.Errorf("a commit GitHub does not know must have no badge")
	}
	if len(asked) != 1 || len(asked[0]) != 3 {
		t.Fatalf("want one request for the 3 distinct full hashes, got %v", asked)
	}

	// Seconds later: everything is cached.
	if _, err := commitsCI(srv.URL, "o", "r", "tok", hashes, rollupNow.Add(5*time.Second)); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 {
		t.Fatalf("cached commits must not be asked again, requests: %v", asked)
	}

	// A minute later only the running build is asked again; the finished one and the unknown
	// one are still fresh.
	if _, err := commitsCI(srv.URL, "o", "r", "tok", hashes, rollupNow.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 2 || len(asked[1]) != 1 || asked[1][0] != running {
		t.Fatalf("only the running commit should be asked again, requests: %v", asked)
	}
}

func TestCommitsCISplitsLargeRequests(t *testing.T) {
	resetCIRateLimit(t)
	resetCommitCICache(t)
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = io.WriteString(w, `{"data":{"repository":{"c0":null}}}`)
	}))
	defer srv.Close()

	hashes := make([]string, 250)
	for i := range hashes {
		hashes[i] = fmt.Sprintf("%040d", i)
	}
	if _, err := commitsCI(srv.URL, "o", "r", "tok", hashes, rollupNow); err != nil {
		t.Fatal(err)
	}
	if n := requests.Load(); n != 3 {
		t.Errorf("250 commits need 3 requests of at most 100, made %d", n)
	}
}
