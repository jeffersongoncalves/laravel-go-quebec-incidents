// Package quebecincidents is Quebec Law 25 confidentiality incidents (ss. 3.5 to 3.8, Regulation
// respecting confidentiality incidents) for Laravel for Go: enter every incident in the register,
// assess the risk of serious injury, notify the Commission d'accès à l'information and the persons
// concerned (or give a public notice, or defer it during an investigation), list what is past your
// own notice target (quebec:incidents-overdue) and keep each entry for 5 years.
package quebecincidents

import (
	"context"
	"fmt"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/schema"
)

// Risk is whether the incident presents a risk of serious injury (s. 3.7): weigh the sensitivity
// of the information, the anticipated consequences of its use and the likelihood that it will be
// used for injurious purposes.
type Risk string

const (
	// NotSerious goes in the register and owes no notice.
	NotSerious Risk = "not_serious"
	// Serious: promptly notify the CAI and the persons concerned (s. 3.5).
	Serious Risk = "serious"
)

// Incident is a confidentiality incident: access, use or communication not authorized by law,
// loss, or any other breach of the protection of personal information (s. 3.6). Every incident
// goes in the register, whether it presents a risk of serious injury or not (s. 3.8).
type Incident struct {
	ID            int64
	Title         string
	Description   *string
	Circumstances *string
	OccurredAt    *time.Time
	// DiscoveredAt is when the enterprise became aware of the incident.
	DiscoveredAt    time.Time
	DataCategories  *db.JSON[[]string]
	AffectedPersons *int64
	// Risk is nil while under assessment.
	Risk         *Risk
	Sensitivity  *string
	Consequences *string
	Likelihood   *string
	Measures     *string
	// NoticeDueAt is your own notice target (the act says "promptly"); nil when disabled.
	NoticeDueAt              *time.Time
	CaiNotifiedAt            *time.Time
	CaiReference             *string
	PersonsNotifiedAt        *time.Time
	PersonsNoticeDelayReason *string
	PublicNoticeAt           *time.Time
	PublicNoticeReason       *string
	ClosedAt                 *time.Time
	// KeepUntil is KeepYears after DiscoveredAt (s. 11 of the regulation).
	KeepUntil time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}

func (Incident) TableName() string { return "quebec_incidents" }

func (i Incident) isSerious() bool { return i.Risk != nil && *i.Risk == Serious }

// OwesCaiNotice reports an open incident not assessed yet, or a risk of serious injury with the
// CAI not notified.
func (i Incident) OwesCaiNotice() bool {
	return i.ClosedAt == nil && i.CaiNotifiedAt == nil && (i.Risk == nil || i.isSerious())
}

// OwesPersonsNotice reports a risk of serious injury with the persons concerned neither notified,
// publicly told, nor deferred.
func (i Incident) OwesPersonsNotice() bool {
	return i.ClosedAt == nil && i.isSerious() && i.PersonsNotifiedAt == nil && i.PublicNoticeAt == nil &&
		i.PersonsNoticeDelayReason == nil
}

// IsOverdue reports an incident owing the CAI notice past your notice target.
func (i Incident) IsOverdue() bool {
	return i.OwesCaiNotice() && i.NoticeDueAt != nil && i.NoticeDueAt.Before(time.Now())
}

// Details are the optional details of a new incident (the register, s. 6 of the regulation).
type Details struct {
	Description     string
	Circumstances   string
	OccurredAt      *time.Time
	DataCategories  []string
	AffectedPersons *int64
	Measures        string
}

// Assessment are the factors of the risk assessment (s. 3.7); empty ones keep their value.
type Assessment struct {
	Sensitivity  string
	Consequences string
	Likelihood   string
}

// Config is from QUEBEC_INCIDENTS_*.
type Config struct {
	// NoticeTargetHours: QUEBEC_INCIDENTS_NOTICE_TARGET_HOURS, default 72; 0 disables it. The act
	// asks to notify "promptly" (s. 3.5) and sets no hours: this is your own target.
	NoticeTargetHours int
	// KeepYears: QUEBEC_INCIDENTS_KEEP_YEARS, default 5 (s. 11 of the regulation).
	KeepYears int
}

// DefaultConfig is a 72-hour target and 5 years of keeping.
func DefaultConfig() Config { return Config{NoticeTargetHours: 72, KeepYears: 5} }

// Package registers the quebec_incidents migration and quebec:incidents-overdue.
type Package struct {
	configure []func(cfg *Config)
	config    Config
}

// New returns the package. configure runs after the env vars.
func New(configure ...func(cfg *Config)) *Package {
	p := &Package{configure: configure, config: DefaultConfig()}
	for _, c := range configure {
		c(&p.config)
	}
	return p
}

// Register reads QUEBEC_INCIDENTS_*, adds the migration, the command and the service.
func (p *Package) Register(app *laravel.Registrar) error {
	env := app.Env()
	cfg := DefaultConfig()
	cfg.NoticeTargetHours = env.Int("QUEBEC_INCIDENTS_NOTICE_TARGET_HOURS", cfg.NoticeTargetHours)
	cfg.KeepYears = env.Int("QUEBEC_INCIDENTS_KEEP_YEARS", cfg.KeepYears)
	for _, c := range p.configure {
		c(&cfg)
	}
	p.config = cfg
	app.Services(p)
	app.Migrations(Migrations...)
	app.Commands(OverdueCommand{})
	return nil
}

// From resolves the registered service.
func From(ctx context.Context) *Package { return laravel.ServicesOf[*Package](ctx) }

// Times are stored in UTC, so the queries compare like with like.
func at(ctx context.Context, t *time.Time) time.Time {
	if t == nil {
		return date.Now(ctx).UTC()
	}
	return t.UTC()
}

// Open enters an incident in the register (s. 3.8); discoveredAt nil = now. Take reasonable
// measures to reduce the risk of injury and prevent new incidents (s. 3.5).
func (p *Package) Open(ctx context.Context, title string, discoveredAt *time.Time, details Details) (Incident, error) {
	discovered := at(ctx, discoveredAt)
	i := Incident{Title: title, Description: opt(details.Description), Circumstances: opt(details.Circumstances),
		DiscoveredAt: discovered, AffectedPersons: details.AffectedPersons, Measures: opt(details.Measures),
		KeepUntil: discovered.AddDate(p.config.KeepYears, 0, 0)}
	if p.config.NoticeTargetHours > 0 {
		due := discovered.Add(time.Duration(p.config.NoticeTargetHours) * time.Hour)
		i.NoticeDueAt = &due
	}
	if details.OccurredAt != nil {
		occurred := details.OccurredAt.UTC()
		i.OccurredAt = &occurred
	}
	if details.DataCategories != nil {
		categories := db.NewJSON(details.DataCategories)
		i.DataCategories = &categories
	}
	err := model.Create(ctx, &i)
	return i, err
}

func keep(given string, current *string) *string {
	if given != "" {
		return &given
	}
	return current
}

// Assess records the risk of serious injury (s. 3.7). Consult the person in charge of the
// protection of personal information.
func (p *Package) Assess(ctx context.Context, i *Incident, risk Risk, a Assessment) error {
	return model.Update(ctx, i, db.Values{"risk": risk, "sensitivity": keep(a.Sensitivity, i.Sensitivity),
		"consequences": keep(a.Consequences, i.Consequences), "likelihood": keep(a.Likelihood, i.Likelihood)})
}

func requireSerious(i *Incident) error {
	if !i.isSerious() {
		return fmt.Errorf("quebecincidents: incident [%d] is not assessed as a risk of serious injury: no notice is owed", i.ID)
	}
	return nil
}

// NotifyCai records the notice to the Commission d'accès à l'information (s. 3.5; content: s. 3 of
// the regulation); at nil = now.
func (p *Package) NotifyCai(ctx context.Context, i *Incident, reference string, at_ *time.Time) error {
	if err := requireSerious(i); err != nil {
		return err
	}
	return model.Update(ctx, i, db.Values{"cai_notified_at": at(ctx, at_), "cai_reference": opt(reference)})
}

// NotifyPersons records that each person concerned was notified (s. 3.5; content: s. 4 of the
// regulation); at nil = now. It clears a deferral.
func (p *Package) NotifyPersons(ctx context.Context, i *Incident, at_ *time.Time) error {
	if err := requireSerious(i); err != nil {
		return err
	}
	return model.Update(ctx, i, db.Values{"persons_notified_at": at(ctx, at_), "persons_notice_delay_reason": nil})
}

// NotifyPublicly records a public notice instead of individual ones: notifying each person would
// cause excessive hardship, contact details are missing, or time is short (s. 5 of the
// regulation); at nil = now.
func (p *Package) NotifyPublicly(ctx context.Context, i *Incident, reason string, at_ *time.Time) error {
	if err := requireSerious(i); err != nil {
		return err
	}
	return model.Update(ctx, i, db.Values{"public_notice_at": at(ctx, at_), "public_notice_reason": reason})
}

// DeferPersonsNotice defers the persons' notice while it could hamper an investigation (s. 3.5,
// third paragraph).
func (p *Package) DeferPersonsNotice(ctx context.Context, i *Incident, reason string) error {
	return model.Update(ctx, i, db.Values{"persons_notice_delay_reason": reason})
}

// Close closes the incident; the risk must be assessed.
func (p *Package) Close(ctx context.Context, i *Incident, measures string) error {
	if i.Risk == nil {
		return fmt.Errorf("quebecincidents: assess the risk of incident [%d] before closing it", i.ID)
	}
	return model.Update(ctx, i, db.Values{"closed_at": at(ctx, nil), "measures": keep(measures, i.Measures)})
}

type builder = *model.Builder[Incident]

func owesCai(q builder) builder {
	return q.WhereNull("cai_notified_at").WhereGroup(func(q builder) builder {
		return q.WhereNull("risk").OrWhereEq("risk", Serious)
	})
}

// Pending returns the open incidents that still owe a notice to the CAI or to the persons
// concerned, oldest first.
func Pending(ctx context.Context) ([]Incident, error) {
	return model.Query[Incident]().WhereNull("closed_at").WhereGroup(func(q builder) builder {
		return q.WhereGroup(owesCai).OrWhereGroup(func(q builder) builder {
			return q.WhereEq("risk", Serious).WhereNull("persons_notified_at").WhereNull("public_notice_at").
				WhereNull("persons_notice_delay_reason")
		})
	}).OrderBy("discovered_at").Get(ctx)
}

// Overdue returns the incidents not assessed, or not notified to the CAI, by your notice target.
func Overdue(ctx context.Context) ([]Incident, error) {
	return model.Query[Incident]().WhereNull("closed_at").WhereGroup(owesCai).
		WhereNotNull("notice_due_at").Where("notice_due_at", "<", at(ctx, nil)).OrderBy("id").Get(ctx)
}

// Expired returns the register entries past their keeping period (s. 11 of the regulation): you
// may delete them.
func Expired(ctx context.Context) ([]Incident, error) {
	return model.Query[Incident]().Where("keep_until", "<", at(ctx, nil)).OrderBy("id").Get(ctx)
}

// OverdueCommand is quebec:incidents-overdue.
type OverdueCommand struct{}

func (OverdueCommand) Name() string { return "quebec:incidents-overdue" }
func (OverdueCommand) Description() string {
	return "List incidents not assessed, or not notified to the CAI, by your notice target"
}
func (OverdueCommand) Run(ctx context.Context, out *console.Console) error {
	incidents, err := Overdue(ctx)
	if err != nil {
		return err
	}
	if len(incidents) == 0 {
		out.Line("No overdue incidents.")
		return nil
	}
	for _, i := range incidents {
		out.Linef("#%d %s: target %s", i.ID, i.Title, i.NoticeDueAt.Format(time.RFC3339))
	}
	out.Linef("%d incident(s) past your notice target: the act asks to notify promptly (s. 3.5).", len(incidents))
	return nil
}

// Migrations creates quebec_incidents; Register adds it.
var Migrations = []db.Migration{{Name: "2026_12_07_999200_create_quebec_incidents_table", Run: func(ctx context.Context) error {
	return schema.Create(ctx, "quebec_incidents", func(t *schema.Blueprint) {
		t.ID()
		t.String("title")
		// The register (Regulation respecting confidentiality incidents, s. 6).
		t.Text("description").Nullable()
		t.Text("circumstances").Nullable()
		t.Timestamp("occurred_at").Nullable()
		t.Timestamp("discovered_at")
		t.JSON("data_categories").Nullable()
		t.BigInteger("affected_persons").Nullable()
		// Risk of serious injury (s. 3.7). Null while under assessment.
		t.String("risk").Length(12).Nullable()
		t.Text("sensitivity").Nullable()
		t.Text("consequences").Nullable()
		t.Text("likelihood").Nullable()
		t.Text("measures").Nullable()
		t.Timestamp("notice_due_at").Nullable().Index()
		t.Timestamp("cai_notified_at").Nullable()
		t.String("cai_reference").Nullable()
		t.Timestamp("persons_notified_at").Nullable()
		t.Text("persons_notice_delay_reason").Nullable()
		t.Timestamp("public_notice_at").Nullable()
		t.Text("public_notice_reason").Nullable()
		t.Timestamp("closed_at").Nullable()
		t.Timestamp("keep_until").Index()
		t.Timestamps()
	})
}}}

func opt(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
