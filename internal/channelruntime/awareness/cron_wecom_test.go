package awareness

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/quailyquaily/mistermorph/internal/channelruntime/wecom"
	"github.com/quailyquaily/mistermorph/internal/configstore"
	cronstore "github.com/quailyquaily/mistermorph/internal/cron"
	"github.com/quailyquaily/mistermorph/internal/secref"
)

type testWeComStore struct{ secref.OSStore }

func (testWeComStore) Get(_ context.Context, _ string) ([]byte, error) {
	return []byte("https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=ft2-fixture"), nil
}

type testWeComTransport func(*http.Request) (*http.Response, error)

func (fn testWeComTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestCronLoopSendsOneWeComNoticePerSelectedCompletedRun(t *testing.T) {
	path := configstore.DBConfigPath(t.TempDir())
	ref := secref.OSSecretRef("wecom-fixture-reference")
	if err := configstore.WriteFile(path, []byte("secrets:\n  wecom_group_webhook: "+ref+"\n")); err != nil {
		t.Fatal(err)
	}
	sent := make(chan string, 10)
	channel := wecom.Channel{
		ConfigPath: path,
		Store:      testWeComStore{},
		Transport: testWeComTransport(func(r *http.Request) (*http.Response, error) {
			defer r.Body.Close()
			var message struct {
				Text struct{ Content string }
			}
			if err := json.NewDecoder(r.Body).Decode(&message); err != nil {
				t.Error(err)
			}
			sent <- message.Text.Content
			// WeCom's refusal must not alter the run status or make the job run again.
			return &http.Response{
				StatusCode: http.StatusOK, Header: http.Header{},
				Body: io.NopCloser(strings.NewReader(`{"errcode":93000,"errmsg":"test refusal"}`)),
			}, nil
		}),
	}
	jobs := []cronstore.Task{
		{ID: "factory-quiet", Title: "Factory no-change run", Content: "Find no work and exit successfully.", Cron: "0 12 * * *", TZ: "UTC", ChatID: "console:user", NotifyWeCom: true},
		{ID: "factory-failed", Title: "Factory failed run", Content: "Fail the job.", Cron: "0 12 * * *", TZ: "UTC", ChatID: "tg:42", NotifyWeCom: true},
		{ID: "factory-success", Title: "Factory success run", Content: "Complete the job.", Cron: "0 12 * * *", TZ: "UTC", NotifyWeCom: true},
		{ID: "unselected", Title: "Unselected job", Content: "Run without a WeCom notice.", Cron: "0 12 * * *", TZ: "UTC"},
	}
	l := startJobLoop(t, jobs, func(l *jobLoop) {
		l.wecom = channel
		l.fail["factory-failed"] = errors.New("internal failure details")
	})
	runs := l.waitSettled(len(jobs))
	for _, run := range runs {
		want := cronstore.RunStatusDone
		if run.JobID == "factory-failed" {
			want = cronstore.RunStatusFailed
		}
		if run.Status != want || run.Cause.Kind != cronstore.CauseSchedule {
			t.Fatalf("unexpected run: %+v", run)
		}
	}
	seen := map[string]bool{}
	for i := 0; i < 3; i++ {
		select {
		case message := <-sent:
			matched := false
			for _, run := range runs {
				if run.JobID == "unselected" || !strings.Contains(message, run.RunID) {
					continue
				}
				outcome := "completed"
				if run.Status == cronstore.RunStatusFailed {
					outcome = "failed"
				}
				if seen[run.RunID] || !strings.Contains(message, "Job "+outcome+"\n") || strings.Contains(message, "internal failure details") {
					t.Fatalf("unexpected or duplicate notice: %s", message)
				}
				seen[run.RunID] = true
				matched = true
			}
			if !matched {
				t.Fatalf("unexpected notice: %s", message)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("missing WeCom notice")
		}
	}
	if len(sent) != 0 {
		t.Fatal("extra WeCom notice")
	}
	saved, err := l.store.Tasks(t.Context())
	if err != nil || len(saved) != len(jobs) {
		t.Fatalf("read jobs: %v", err)
	}
	for i, job := range saved {
		if job.ChatID != jobs[i].ChatID || job.Cron != jobs[i].Cron || job.NotifyWeCom != jobs[i].NotifyWeCom {
			t.Fatalf("job destination or schedule changed during notification: %+v", job)
		}
	}
}
