package coderusage

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/quailyquaily/mistermorph/internal/llmstats"
)

func TestGrokActivityCountsPromptResults(t *testing.T) {
	ctx := llmstats.WithRunID(context.Background(), "same-parent-task")
	path := filepath.Join(t.TempDir(), "usage.db")
	recorder := NewRecorder(path, nil)
	t.Cleanup(func() { _ = recorder.sink.Close() })
	store, err := llmstats.OpenUsageStore(ctx, path, llmstats.UsageStoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })

	read := func() llmstats.GrokActivity {
		t.Helper()
		activity, err := store.ReadGrokActivity(ctx, Host(BackendGrok))
		if err != nil {
			t.Fatal(err)
		}
		return activity
	}
	models := []ModelUsage{{Model: "grok-a", InputTokens: 100, OutputTokens: 10}, {Model: "grok-b", InputTokens: 50, OutputTokens: 5}}
	recorder.RecordRun(ctx, Run{Backend: BackendCodex, Models: models})
	recorder.RecordRun(ctx, Run{Backend: BackendGrok, NotSignedIn: true})
	if activity := read(); activity != (llmstats.GrokActivity{}) {
		t.Fatalf("empty Grok history = %+v", activity)
	}

	total := int64(165)
	recorder.RecordRun(ctx, Run{Backend: BackendGrok, GrokResult: true, GrokTokens: &total, Models: models})
	if activity := read(); activity.RecordedRuns != 1 || activity.ReportedTokens == nil || *activity.ReportedTokens != total ||
		activity.LegacyUsage || activity.PartialTokens {
		t.Fatalf("multi-model prompt = %+v", activity)
	}
	recorder.RecordRun(ctx, Run{Backend: BackendGrok, GrokResult: true})
	if activity := read(); activity.RecordedRuns != 2 || activity.ReportedTokens == nil || *activity.ReportedTokens != total ||
		activity.LegacyUsage || !activity.PartialTokens {
		t.Fatalf("two prompts in one task = %+v", activity)
	}

	// The same model rows as older builds wrote, without a prompt result marker.
	recorder.RecordRun(ctx, Run{Backend: BackendGrok, Models: models})
	if activity := read(); activity.RecordedRuns != 2 || activity.ReportedTokens == nil || *activity.ReportedTokens != total ||
		!activity.LegacyUsage || !activity.PartialTokens {
		t.Fatalf("history with legacy rows = %+v", activity)
	}
	rows, err := store.Records(ctx, 20)
	if err != nil || len(rows) != 6 {
		t.Fatalf("normal usage rows = %+v, %v", rows, err)
	}
}
