// Package planner runs the weekly steps. So far: the prompt for requests.
package planner

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"meal-planner/internal/crypto"
	"meal-planner/internal/notify"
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
	Ntfy    *notify.Ntfy
	Log     *slog.Logger

	PromptAt        schedule.Slot
	RequestsProject string // title of the shared Vikunja project
	VikunjaLink     string // Vikunja as a phone reaches it; "" = notifications don't open anything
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
	if at, due := p.PromptAt.Due(now, promptWindow); due {
		return p.prompt(ctx, schedule.Week(at))
	}
	return nil
}

func (p *Planner) prompt(ctx context.Context, week string) error {
	waiting, err := p.Store.Waiting(ctx, "requests", week)
	if err != nil || len(waiting) == 0 {
		return err
	}
	msg, link := p.PromptMessage(ctx)
	var errs []error
	for _, person := range waiting {
		if err := p.Send(ctx, person, "Any meal requests for next week?", msg, link); err != nil {
			errs = append(errs, fmt.Errorf("person %d: %w", person.ID, err))
			continue
		}
		// Sent is recorded after sending: a crash in between asks twice, which
		// is better than never.
		if err := p.Store.MarkSent(ctx, person.ID, "requests", week); err != nil {
			errs = append(errs, err)
			continue
		}
		p.Log.Info("asked for requests", "person", person.ID, "week", week)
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
		link = fmt.Sprintf("%s/projects/%d", strings.TrimRight(p.VikunjaLink, "/"), proj.ID)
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

// VikunjaToken is the household's token.
func (p *Planner) VikunjaToken(ctx context.Context) (string, error) {
	sealed, err := p.Store.Connection(ctx, "vikunja")
	if errors.Is(err, store.ErrNotFound) {
		return "", errors.New("no Vikunja token yet: run `meal-planner vikunja-token`")
	}
	if err != nil {
		return "", err
	}
	return p.Keys.Open(ConnectionContext("vikunja"), sealed)
}

// Requests reads the open tasks of the shared requests project.
func (p *Planner) Requests(ctx context.Context) (vikunja.Project, []vikunja.Task, error) {
	token, err := p.VikunjaToken(ctx)
	if err != nil {
		return vikunja.Project{}, nil, err
	}
	projects, err := p.Vikunja.Projects(ctx, token)
	if err != nil {
		return vikunja.Project{}, nil, err
	}
	proj, err := FindProject(projects, p.RequestsProject)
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
