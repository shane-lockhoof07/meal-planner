package planner

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"meal-planner/internal/mealie"
	"meal-planner/internal/plan"
	"meal-planner/internal/store"
)

const (
	onTrialMax  = 4 // don't pile up recipes nobody has tried yet
	importTries = 4 // per new recipe wanted
	trialTag    = "suggested"
)

var feedClient = &http.Client{Timeout: 20 * time.Second}

type post struct {
	Title   string `xml:"title"`
	Link    string `xml:"link"`
	Summary string `xml:"description"`
	score   int
}

// suggest imports a few new recipes from the household's recipe sites into
// Mealie, tagged "suggested". Nothing is invented: they are real recipes,
// fetched by Mealie's own importer.
func (p *Planner) suggest(ctx context.Context, week string) error {
	st, err := p.Settings(ctx)
	if err != nil || st.MaxSuggestions == 0 || len(st.FeedList()) == 0 {
		return err
	}
	seen := map[string]bool{}
	known, err := p.Store.Suggestions(ctx)
	if err != nil {
		return err
	}
	token, err := p.token(ctx, "mealie")
	if err != nil {
		return err
	}
	all, err := p.Mealie.Recipes(ctx, token)
	if err != nil {
		return err
	}
	exists := map[string]bool{}
	for _, r := range all {
		exists[r.ID] = true
	}
	onTrial := 0
	for _, k := range known {
		seen[k.URL] = true
		if k.State != "offered" {
			continue
		}
		if exists[k.RecipeID] {
			onTrial++
			continue
		}
		k.State = "rejected" // someone deleted it from Mealie
		if err := p.Store.SaveSuggestion(ctx, k); err != nil {
			return err
		}
	}
	want := min(st.MaxSuggestions, onTrialMax-onTrial)
	if want <= 0 {
		return nil
	}
	var posts []post
	rules := p.foodRules(st)
	for _, feed := range st.FeedList() {
		found, err := readFeed(ctx, feed)
		if err != nil {
			p.Log.Warn("reading a recipe feed", "feed", feed, "err", err)
			continue
		}
		for _, x := range found {
			if seen[x.Link] {
				continue
			}
			seen[x.Link] = true
			if !plan.LooksLikeMain(x.Title) {
				if err := p.Store.SaveSuggestion(ctx, store.Suggestion{URL: x.Link, Title: x.Title, State: "skipped"}); err != nil {
					return err
				}
				continue
			}
			k := rules.Look(x.Title, []plan.Line{{Food: x.Title}, {Food: plain(x.Summary)}}, nil)
			if k.Out() != "" {
				continue // not on record: the rules may change
			}
			x.score = fit(st, plan.DescribeText(x.Title, plain(x.Summary))) - 4*len(k.Rather())
			posts = append(posts, x)
		}
	}
	sort.SliceStable(posts, func(i, j int) bool { return posts[i].score > posts[j].score })
	for tries := 0; want > 0 && tries < len(posts) && tries < importTries*st.MaxSuggestions; tries++ {
		ok, err := p.try(ctx, token, st, posts[tries])
		if err != nil {
			return err
		}
		if ok {
			want--
		}
	}
	return nil
}

// fit says how well a recipe suits the household, by its features.
func fit(st plan.Settings, r plan.Recipe) int {
	n := 0
	for _, f := range strings.Split(strings.ToLower(st.Prefer), ",") {
		if r.Features[strings.TrimSpace(f)] {
			n += 2
		}
	}
	for _, f := range strings.Split(strings.ToLower(st.Avoid), ",") {
		if r.Features[strings.TrimSpace(f)] {
			n -= 4
		}
	}
	targets, _ := plan.ParseTargets(st.Targets)
	for _, t := range targets {
		if r.Features[t.Feature] {
			if t.Max >= 0 {
				n -= 3
			} else {
				n += 3
			}
		}
	}
	return n
}

// try imports one post and keeps it if it turns out to be a decent main course.
func (p *Planner) try(ctx context.Context, token string, st plan.Settings, x post) (bool, error) {
	s := store.Suggestion{URL: x.Link, Title: x.Title, State: "skipped"}
	slug, err := p.Mealie.ImportURL(ctx, token, x.Link)
	if err != nil || slug == "" {
		p.Log.Info("a new recipe couldn't be imported; trying the next")
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, p.Store.SaveSuggestion(ctx, s)
	}
	// On record at once: after a crash it must not be imported again.
	s.Slug, s.State = slug, "offered"
	r, err := p.Mealie.Recipe(ctx, token, slug)
	if err != nil {
		return false, err
	}
	s.RecipeID = r.ID
	if err := p.Store.SaveSuggestion(ctx, s); err != nil {
		return false, err
	}
	if _, err := p.Mealie.ParseIngredients(ctx, token, slug); err != nil {
		p.Log.Warn("splitting a recipe's ingredients", "err", err)
	}
	if r, err = p.Mealie.Recipe(ctx, token, slug); err != nil {
		return false, err
	}
	d := plan.Describe(r)
	if len(r.Ingredients) < 4 || !d.IsMain() || fit(st, d) < 0 || p.kept(ctx, token, st, r).Out() != "" {
		if err := p.Mealie.DeleteRecipe(ctx, token, slug); err != nil && !errors.Is(err, mealie.ErrNotFound) {
			return false, err
		}
		s.State, s.RecipeID = "skipped", ""
		return false, p.Store.SaveSuggestion(ctx, s)
	}
	if err := p.setTrialTag(ctx, token, r, true); err != nil {
		p.Log.Warn("tagging a new recipe", "err", err)
	}
	return true, nil
}

func (p *Planner) setTrialTag(ctx context.Context, token string, r mealie.Recipe, on bool) error {
	keep := []mealie.Organizer{}
	for _, t := range r.Tags {
		if !strings.EqualFold(t.Name, trialTag) {
			keep = append(keep, t)
		}
	}
	if on {
		t, err := p.Mealie.Tag(ctx, token, trialTag)
		if err != nil {
			return err
		}
		keep = append(keep, t)
	} else if len(keep) == len(r.Tags) {
		return nil
	}
	return p.Mealie.PatchRecipe(ctx, token, r.Slug, map[string]any{"tags": keep})
}

// judge settles the new recipes once Friday is over: one that is still in the
// plan is kept, one that was swapped out isn't planned again.
func (p *Planner) judge(ctx context.Context, start string) error {
	all, err := p.Store.Suggestions(ctx)
	if err != nil {
		return err
	}
	made, err := p.Store.PlanEntries(ctx, start)
	if err != nil {
		return err
	}
	planned := map[string]bool{}
	for _, m := range made {
		planned[m.RecipeID] = true
	}
	var token string
	var still map[string]bool
	for _, s := range all {
		if s.State != "offered" || !planned[s.RecipeID] {
			continue
		}
		if still == nil {
			if token, err = p.token(ctx, "mealie"); err != nil {
				return err
			}
			day, err := time.Parse(dateOnly, start)
			if err != nil {
				return err
			}
			entries, err := p.Mealie.Plan(ctx, token, start, day.AddDate(0, 0, 6).Format(dateOnly))
			if err != nil {
				return err
			}
			copies, err := p.Store.RecipeCopies(ctx)
			if err != nil {
				return err
			}
			still = map[string]bool{}
			for _, e := range entries {
				still[e.RecipeID] = true
				still[copies[e.RecipeID]] = true // they liked it enough for a version of it
			}
		}
		s.State = "rejected"
		if still[s.RecipeID] {
			s.State = "kept"
			if r, err := p.Mealie.Recipe(ctx, token, s.RecipeID); err == nil {
				if err := p.setTrialTag(ctx, token, r, false); err != nil {
					p.Log.Warn("untagging a kept recipe", "err", err)
				}
			}
		}
		if err := p.Store.SaveSuggestion(ctx, s); err != nil {
			return err
		}
	}
	return nil
}

// readFeed reads an RSS feed. Only links to the feed's own site count.
func readFeed(ctx context.Context, feed string) ([]post, error) {
	home, err := url.Parse(feed)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feed, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "meal-planner/1.0 (recipe feed reader)")
	resp, err := feedClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var f struct {
		Items []post `xml:"channel>item"`
	}
	d := xml.NewDecoder(io.LimitReader(resp.Body, 8<<20))
	d.Strict = false
	d.Entity = xml.HTMLEntity
	if err := d.Decode(&f); err != nil {
		return nil, fmt.Errorf("not a readable RSS feed: %w", err)
	}
	site := func(h string) string { return strings.TrimPrefix(strings.ToLower(h), "www.") }
	var out []post
	for _, x := range f.Items {
		x.Title, x.Link = plain(x.Title), strings.TrimSpace(x.Link)
		u, err := url.Parse(x.Link)
		if err != nil || u.Scheme != home.Scheme || site(u.Host) != site(home.Host) || x.Title == "" {
			continue
		}
		u.RawQuery, u.Fragment = "", ""
		x.Link = u.String()
		out = append(out, x)
	}
	return out, nil
}
