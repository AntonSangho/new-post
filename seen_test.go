package main

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"go-newpost/config"
	"go-newpost/scraper"
)

type fakeNotifier struct {
	batches [][]scraper.Post
	failAt  int // n번째 전송에서 실패 (0이면 실패 없음)
	calls   int
}

func (f *fakeNotifier) SendNewPosts(posts []scraper.Post) error {
	f.calls++
	if f.calls == f.failAt {
		return errors.New("send failed")
	}
	f.batches = append(f.batches, posts)
	return nil
}

func (f *fakeNotifier) total() int {
	n := 0
	for _, b := range f.batches {
		n += len(b)
	}
	return n
}

// newTestMonitor는 *count건의 서울 LH 공고를 돌려주는 서버에 연결된 Monitor를 만든다.
func newTestMonitor(t *testing.T, count *int) *Monitor {
	t.Helper()
	today := time.Now().In(time.FixedZone("KST", 9*60*60)).Format("2006-01-02")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "<table><tbody>")
		for i := range *count {
			fmt.Fprintf(w, `<tr><td>1</td><td>행복주택</td><td>공고%d</td><td>서울특별시</td><td>%s</td><td>-</td><td>공고중</td><td></td></tr>`, i, today)
		}
		fmt.Fprint(w, "</tbody></table>")
	}))
	t.Cleanup(srv.Close)
	return &Monitor{
		config:   &config.Config{TargetURLs: []string{srv.URL + "/lh/list"}},
		seenPath: filepath.Join(t.TempDir(), "seen.json"),
	}
}

func run(t *testing.T, m *Monitor) *fakeNotifier {
	t.Helper()
	f := &fakeNotifier{}
	m.telegram = f
	if err := m.CheckForNewPosts(); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestCheckForNewPosts_OnlyNew(t *testing.T) {
	count := 2
	m := newTestMonitor(t, &count)

	if got := run(t, m).total(); got != 2 {
		t.Errorf("첫 실행 = %d건, want 2", got)
	}
	if got := run(t, m).calls; got != 0 {
		t.Errorf("새 공고가 없으면 보내지 않아야 함: %d회 전송", got)
	}
	count = 3
	f := run(t, m)
	if f.total() != 1 || f.batches[0][0].Title != "공고2" {
		t.Errorf("새 공고만 보내야 함: %+v", f.batches)
	}
}

func TestCheckForNewPosts_RetriesFailedBatch(t *testing.T) {
	count := 12
	m := newTestMonitor(t, &count)
	m.telegram = &fakeNotifier{failAt: 2}
	if err := m.CheckForNewPosts(); err == nil {
		t.Fatal("전송 실패는 에러여야 함")
	}
	if got := run(t, m).total(); got != 2 {
		t.Errorf("실패한 2건만 다시 보내야 함: %d건", got)
	}
}

func TestCheckForNewPosts_AllURLsFailed(t *testing.T) {
	count := 0
	m := newTestMonitor(t, &count)
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	m.config.TargetURLs = []string{srv.URL + "/lh/list"}
	if err := m.CheckForNewPosts(); err == nil {
		t.Error("모든 URL 실패는 에러여야 함")
	}
}

func TestPrune(t *testing.T) {
	seen := seenPosts{"old": "2026-11-01", "new": "2026-12-28"}
	seen.prune(time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC))
	if _, ok := seen["old"]; ok || len(seen) != 1 {
		t.Errorf("오래된 기록만 지워야 함: %v", seen)
	}
}
