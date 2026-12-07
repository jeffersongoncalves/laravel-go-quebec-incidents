package quebecincidents_test

import (
	"context"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"

	"github.com/jeffersongoncalves/laravel-go-quebec-incidents"
)

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func at(value string) time.Time { return must(time.Parse(time.RFC3339, value)) }

func newApp(t *testing.T, target string) (*laraveltest.Client, context.Context, *quebecincidents.Package) {
	client := laraveltest.New(t, laravel.Options{
		Drivers:  []db.Driver{sqlite.Driver},
		Packages: []laravel.Package{quebecincidents.New()},
	}, laraveltest.Env(map[string]string{"DATABASE_URL": "sqlite::memory:", "QUEBEC_INCIDENTS_NOTICE_TARGET_HOURS": target}),
		laraveltest.RefreshDatabase)
	ctx := client.Context()
	return client, ctx, quebecincidents.From(ctx)
}

func TestSeriousIncidentLifecycle(t *testing.T) {
	client, ctx, incidents := newApp(t, "72")
	persons := int64(1200)
	discovered := at("2026-01-05T10:00:00Z")
	leak := must(incidents.Open(ctx, "Leaked backup", &discovered, quebecincidents.Details{
		DataCategories: []string{"email", "health"}, AffectedPersons: &persons}))
	if !leak.NoticeDueAt.Equal(at("2026-01-08T10:00:00Z")) || !leak.KeepUntil.Equal(at("2031-01-05T10:00:00Z")) {
		t.Errorf("due = %v, keep = %v", leak.NoticeDueAt, leak.KeepUntil)
	}
	if !leak.IsOverdue() || len(must(quebecincidents.Overdue(ctx))) != 1 {
		t.Fatal("not assessed past the target")
	}
	client.Command("quebec:incidents-overdue").AssertSuccessful().AssertOutputContains("1 incident(s) past your notice target")

	if incidents.Close(ctx, &leak, "") == nil {
		t.Error("assess first")
	}
	if incidents.NotifyCai(ctx, &leak, "", nil) == nil {
		t.Error("not assessed as serious")
	}
	ok(t, incidents.Assess(ctx, &leak, quebecincidents.Serious, quebecincidents.Assessment{Sensitivity: "Health information"}))
	if !leak.OwesCaiNotice() || !leak.OwesPersonsNotice() {
		t.Error("owes both notices")
	}
	ok(t, incidents.NotifyCai(ctx, &leak, "CAI-123", nil))
	if len(must(quebecincidents.Overdue(ctx))) != 0 {
		t.Error("CAI notified")
	}
	client.Command("quebec:incidents-overdue").AssertSuccessful().AssertOutputContains("No overdue incidents.")

	ok(t, incidents.DeferPersonsNotice(ctx, &leak, "Police investigation"))
	if leak.OwesPersonsNotice() || len(must(quebecincidents.Pending(ctx))) != 0 {
		t.Error("deferred")
	}
	ok(t, incidents.NotifyPersons(ctx, &leak, nil))
	if leak.PersonsNoticeDelayReason != nil {
		t.Error("deferral cleared")
	}
	ok(t, incidents.Close(ctx, &leak, "Rotated credentials"))
	if leak.Sensitivity == nil || *leak.Sensitivity != "Health information" {
		t.Errorf("sensitivity = %v", leak.Sensitivity)
	}
	if len(must(quebecincidents.Expired(ctx))) != 0 {
		t.Error("kept for 5 years")
	}
}

func TestNotSeriousOwesNoNoticeAndPublicNoticeCounts(t *testing.T) {
	_, ctx, incidents := newApp(t, "0")
	discovered := at("2020-01-05T10:00:00Z")
	minor := must(incidents.Open(ctx, "Misdirected email", &discovered, quebecincidents.Details{}))
	if minor.NoticeDueAt != nil || minor.IsOverdue() {
		t.Error("target disabled")
	}
	if len(must(quebecincidents.Pending(ctx))) != 1 {
		t.Error("not assessed yet")
	}
	ok(t, incidents.Assess(ctx, &minor, quebecincidents.NotSerious, quebecincidents.Assessment{}))
	if minor.OwesCaiNotice() {
		t.Error("no notice owed")
	}
	if incidents.NotifyPublicly(ctx, &minor, "Too many", nil) == nil {
		t.Error("no notice owed")
	}
	if len(must(quebecincidents.Pending(ctx))) != 0 {
		t.Error("nothing pending")
	}

	big := must(incidents.Open(ctx, "Exposed bucket", nil, quebecincidents.Details{}))
	ok(t, incidents.Assess(ctx, &big, quebecincidents.Serious, quebecincidents.Assessment{}))
	ok(t, incidents.NotifyCai(ctx, &big, "", nil))
	ok(t, incidents.NotifyPublicly(ctx, &big, "No contact details", nil))
	if big.OwesPersonsNotice() || len(must(quebecincidents.Pending(ctx))) != 0 {
		t.Error("public notice counts")
	}
	if len(must(quebecincidents.Expired(ctx))) != 1 {
		t.Error("2020 + 5 years ended in 2025")
	}
}
