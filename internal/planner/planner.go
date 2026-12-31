// Package planner runs the weekly steps: the prompt for requests, the plan
// and the grocery list.
package planner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"meal-planner/internal/crypto"
	"meal-planner/internal/mealie"
	"meal-planner/internal/modelhub"
	"meal-planner/internal/notify"
	"meal-planner/internal/plan"
	"meal-planner/internal/schedule"
	"meal-planner/internal/store"
	"meal-planner/internal/vikunja"
)

// promptWindow: asked at 17:00, the prompt may still go out until 22:00.
const promptWindow = 5 * time.Hour

type Planner struct {
	Store   *store.Store
	Keys    *crypto.Keyring
	Vikunja *vikunja.Client
	Mealie  *mealie.Client // nil: MEALS_MEALIE_URL isn't set
	Ntfy    *notify.Ntfy
	Log     *slog.Logger

	HubURL string // model-hub; "" = plan by the rules alone
	Model  string
	// ChangeModel changes a week when asked (change.go); "" = Model.
	ChangeModel string
	// CookModel answers while cooking: a small one that is loaded when somebody
	// opens the page (Warm). "" = Model.
	CookModel string
	KrogerURL string        // for tests; "" = Kroger's own
	GoogleURL string        // for tests; "" = Google's
	Defaults  plan.Settings // this install's, until someone saves others

	PromptAt, DraftAt, DraftNoticeAt, GroceriesAt, GroceriesNoticeAt schedule.Slot
	// Titles of the shared Vikunja projects.
	RequestsProject, GroceriesProject string
	VikunjaLink                       string // Vikunja as a phone reaches it; "" = notifications don't open anything

	WebLink string // this service's own page as a phone reaches it

	draftNext, groceriesNext, versionsNext, prepReadNext time.Time // after a failure: not again before this

	// Of TickPrep alone: what is coming up, when that was read, and what was said.
	prepTasks []PrepTask
	prepRead  time.Time
	prepSaid  map[string]bool

	calendarMu sync.Mutex // changing the calendar's sign-in
	cookMu     sync.Mutex // changing what is noted about a meal being cooked
	editMu     sync.Mutex // changing a recipe for good
	warmMu     sync.Mutex // guards warmed
	warmed     time.Time  // when model-hub was last told that somebody is cooking

	drafting           sync.Mutex // one draft at a time; it may wait hours for the model
	busy               sync.Mutex // one change to a plan or list at a time; a long list can take minutes
	writing, accepting sync.Mutex // versions of recipes: one run, and one answer, at a time
	fillMu             sync.Mutex // reading the recipes that aren't in cache
	cacheMu            sync.Mutex
	cache              map[string]cached
	rules              *plan.FoodRules // of rulesFor; see foodRules
	rulesFor           string
}

// TopicContext and ConnectionContext bind sealed values to their rows.
func TopicContext(personID int64) string      { return fmt.Sprintf("person:%d:ntfy_topic", personID) }
func ConnectionContext(service string) string { return "connection:" + service }

// Run checks every interval until ctx ends.
func (p *Planner) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if err := p.Tick(ctx, time.Now()); err != nil && ctx.Err() == nil {
			p.Log.Warn("weekly step", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Tick does whatever is due now. Anything that fails is tried again next time.
func (p *Planner) Tick(ctx context.Context, now time.Time) error {
	var asked error
	if at, due := p.PromptAt.Due(now, promptWindow); due {
		asked = p.prompt(ctx, schedule.Week(at))
	}
	return errors.Join(asked, p.draft(ctx, now), p.versions(ctx, now), p.draftNotice(ctx, now), p.groceries(ctx, now), p.groceriesNotice(ctx, now), p.readPrep(ctx, now))
}

func (p *Planner) prompt(ctx context.Context, week string) error {
	// Don't read the list every minute once everyone has been asked.
	waiting, err := p.Store.Waiting(ctx, "requests", week)
	if err != nil || len(waiting) == 0 {
		return err
	}
	msg, link := p.PromptMessage(ctx)
	return p.notifyAll(ctx, "requests", week, "Any meal requests for next week?", msg, link)
}

// notifyAll sends a notice to everyone who hasn't had it for this week.
func (p *Planner) notifyAll(ctx context.Context, kind, week, title, msg, link string) error {
	waiting, err := p.Store.Waiting(ctx, kind, week)
	if err != nil {
		return err
	}
	var errs []error
	for _, person := range waiting {
		if err := p.Send(ctx, person, title, msg, link); err != nil {
			errs = append(errs, fmt.Errorf("person %d: %w", person.ID, err))
			continue
		}
		// Recorded after sending: a crash in between sends it twice, which
		// is better than never.
		if err := p.Store.MarkSent(ctx, person.ID, kind, week); err != nil {
			errs = append(errs, err)
			continue
		}
		p.Log.Info("notified", "kind", kind, "person", person.ID, "week", week)
	}
	return errors.Join(errs...)
}

// PromptMessage is the prompt's text and link. Without Vikunja the question is
// still asked, only without the count.
func (p *Planner) PromptMessage(ctx context.Context) (msg, link string) {
	msg = "Add them to the list this evening."
	proj, reqs, err := p.Requests(ctx)
	if err != nil {
		p.Log.Warn("reading the requests list; asking without it", "err", err)
		return msg, p.VikunjaLink
	}
	if n := len(reqs); n > 0 {
		msg += fmt.Sprintf(" %d there so far.", n)
	}
	if p.VikunjaLink != "" {
		link = p.projectLink(proj.ID)
	}
	return msg, link
}

// Send notifies one person.
func (p *Planner) Send(ctx context.Context, person store.Person, title, msg, link string) error {
	if person.NtfySealed == "" {
		return errors.New("no ntfy topic")
	}
	topic, err := p.Keys.Open(TopicContext(person.ID), person.NtfySealed)
	if err != nil {
		return err
	}
	return p.Ntfy.Send(ctx, topic, title, msg, link)
}

func (p *Planner) projectLink(id int64) string {
	return fmt.Sprintf("%s/projects/%d", strings.TrimRight(p.VikunjaLink, "/"), id)
}

// token is the household's token for a service.
func (p *Planner) token(ctx context.Context, service string) (string, error) {
	sealed, err := p.Store.Connection(ctx, service)
	if errors.Is(err, store.ErrNotFound) {
		return "", fmt.Errorf("no %s token yet: run `meal-planner %s-token`", service, service)
	}
	if err != nil {
		return "", err
	}
	return p.Keys.Open(ConnectionContext(service), sealed)
}

// hub is model-hub, or nil when it isn't set up.
func (p *Planner) hub(ctx context.Context) (*modelhub.Client, error) {
	if p.HubURL == "" || p.Model == "" {
		return nil, nil
	}
	if on, err := p.connected(ctx, "model-hub"); err != nil || !on {
		return nil, err
	}
	token, err := p.token(ctx, "model-hub")
	if err != nil {
		return nil, err
	}
	return modelhub.New(p.HubURL, token), nil
}

// connected reports whether a service has been set up.
func (p *Planner) connected(ctx context.Context, service string) (bool, error) {
	_, err := p.Store.Connection(ctx, service)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// project finds a Vikunja project by title, and the token to use with it.
func (p *Planner) project(ctx context.Context, title string) (string, vikunja.Project, error) {
	token, err := p.token(ctx, "vikunja")
	if err != nil {
		return "", vikunja.Project{}, err
	}
	all, err := p.Vikunja.Projects(ctx, token)
	if err != nil {
		return "", vikunja.Project{}, err
	}
	proj, err := FindProject(all, title)
	return token, proj, err
}

// Requests reads the open tasks of the shared requests project.
func (p *Planner) Requests(ctx context.Context) (vikunja.Project, []vikunja.Task, error) {
	token, proj, err := p.project(ctx, p.RequestsProject)
	if err != nil {
		return proj, nil, err
	}
	tasks, err := p.Vikunja.OpenTasks(ctx, token, proj.ID)
	return proj, tasks, err
}

// FindProject picks a project by title, ignoring case. Two with the same
// title is an error: guessing could read or write the wrong list.
func FindProject(all []vikunja.Project, title string) (vikunja.Project, error) {
	var found []vikunja.Project
	for _, p := range all {
		if !p.IsArchived && strings.EqualFold(strings.TrimSpace(p.Title), title) {
			found = append(found, p)
		}
	}
	switch len(found) {
	case 1:
		return found[0], nil
	case 0:
		return vikunja.Project{}, fmt.Errorf("no Vikunja project called %q is visible to the token", title)
	}
	return vikunja.Project{}, fmt.Errorf("%d Vikunja projects are called %q", len(found), title)
}
