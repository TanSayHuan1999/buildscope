package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/TanSayHuan1999/buildscope/eval"
	"github.com/TanSayHuan1999/buildscope/internal/classify"
	"github.com/TanSayHuan1999/buildscope/internal/sampledata"
	"github.com/TanSayHuan1999/buildscope/internal/store"
)

func sampleServer(t *testing.T) *Server {
	t.Helper()
	st := store.NewMemoryStore()
	ctx := context.Background()
	cases, err := eval.LoadCorpus("../../eval/corpus")
	if err != nil {
		t.Fatalf("loading corpus: %v", err)
	}
	if err := sampledata.Seed(ctx, st, cases); err != nil {
		t.Fatalf("seeding sample data: %v", err)
	}
	if _, err := classify.Run(ctx, st); err != nil {
		t.Fatalf("classify: %v", err)
	}
	return &Server{Store: st}
}

func getHTML(t *testing.T, srv *Server, path string) (int, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func TestDashboardShowsSampleRepo(t *testing.T) {
	srv := sampleServer(t)
	code, body := getHTML(t, srv, "/")
	if code != 200 {
		t.Fatalf("dashboard = %d", code)
	}
	for _, want := range []string{"demo/webshop", "SAMPLE", "buildscope"} {
		if !strings.Contains(body, want) {
			t.Fatalf("dashboard missing %q", want)
		}
	}
}

func TestRepoAndRunPages(t *testing.T) {
	srv := sampleServer(t)
	code, body := getHTML(t, srv, "/repo/demo/webshop")
	if code != 200 {
		t.Fatalf("repo page = %d", code)
	}
	for _, want := range []string{"test_failure", "Flaky", "Recent runs"} {
		if !strings.Contains(body, want) {
			t.Fatalf("repo page missing %q", want)
		}
	}
	// Find a failed run and open its drill-down.
	repo, err := srv.Store.GetRepo(context.Background(), "demo", "webshop")
	if err != nil {
		t.Fatal(err)
	}
	runs, err := srv.Store.ListRuns(context.Background(), repo.ID, 30)
	if err != nil {
		t.Fatal(err)
	}
	var failed *store.Run
	for i := range runs {
		if runs[i].Conclusion == "failure" {
			failed = &runs[i]
			break
		}
	}
	if failed == nil {
		t.Fatal("no failed sample run")
	}
	code, body = getHTML(t, srv, "/run/"+strconv.FormatInt(failed.ID, 10))
	if code != 200 {
		t.Fatalf("run page = %d", code)
	}
	if !strings.Contains(body, "Verdict:") || !strings.Contains(body, "rule") {
		t.Fatalf("run page missing verdict block")
	}
}

func TestFlakyPage(t *testing.T) {
	srv := sampleServer(t)
	code, body := getHTML(t, srv, "/flaky")
	if code != 200 {
		t.Fatalf("flaky page = %d", code)
	}
	if !strings.Contains(body, "Flaky board") || !strings.Contains(body, "demo/webshop") {
		t.Fatalf("flaky page missing sample data")
	}
}

func TestUI404(t *testing.T) {
	srv := sampleServer(t)
	if code, _ := getHTML(t, srv, "/repo/demo/missing"); code != 404 {
		t.Fatalf("missing repo page = %d, want 404", code)
	}
	if code, _ := getHTML(t, srv, "/run/99999"); code != 404 {
		t.Fatalf("missing run page = %d, want 404", code)
	}
}
