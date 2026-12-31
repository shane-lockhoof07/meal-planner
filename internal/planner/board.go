package planner

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"slices"
	"strconv"
	"time"

	"meal-planner/internal/mealie"
	"meal-planner/internal/plan"
	"meal-planner/internal/schedule"
)

// The week for a dashboard, such as Home Assistant's: everything on the plan,
// with pictures, so that a screen in the kitchen needs nothing from Mealie.

// ErrDate: that isn't a day, or it's too far away.
var ErrDate = errors.New("date must be a day (YYYY-MM-DD) within a year from now")

type Board struct {
	Start  string      `json:"start"` // a Sunday
	ShopBy string      `json:"shop_by,omitempty"`
	Meals  []BoardMeal `json:"meals"`
}

// BoardMeal is one line of the plan. Paths are on this service's own address:
// those of pictures work without signing in, the others open the page.
type BoardMeal struct {
	Date     string         `json:"date"`
	Type     string         `json:"type"` // lunch, dinner, side...
	Name     string         `json:"name"`
	Text     string         `json:"text,omitempty"` // of a note
	RecipeID string         `json:"recipe_id,omitempty"`
	Minutes  int            `json:"minutes,omitempty"`
	Serves   string         `json:"serves,omitempty"`
	Picture  string         `json:"picture,omitempty"`
	Large    string         `json:"picture_large,omitempty"`
	Cook     string         `json:"cook,omitempty"`  // the page to cook it from
	Embed    string         `json:"embed,omitempty"` // the same to show inside a dashboard, without signing in
	Facts    map[string]int `json:"facts,omitempty"`
	New      bool           `json:"new,omitempty"`
	Why      string         `json:"why,omitempty"`
	Ahead    []BoardAhead   `json:"ahead,omitempty"`
	Swaps    []string       `json:"swaps,omitempty"`    // for this time only
	Warnings []string       `json:"warnings,omitempty"` // it has something that is kept out
	// Of leftovers: the dinner they come from.
	From *BoardFrom `json:"from,omitempty"`
	// Of a meal whose day has come: where to send what people thought of it.
	Rate     string         `json:"rate,omitempty"`
	Feedback *BoardFeedback `json:"feedback,omitempty"`
	Last     *BoardFeedback `json:"last_feedback,omitempty"` // on the same recipe, the time before
}

type BoardFrom struct {
	Date     string `json:"date"`
	Name     string `json:"name"`
	RecipeID string `json:"recipe_id"`
}

type BoardAhead struct {
	What string    `json:"what"`
	At   time.Time `json:"at"`
}

// BoardRecipe is a recipe to read on a dashboard, with the amounts of the meal
// it's planned for.
type BoardRecipe struct {
	ID       string         `json:"id"`
	Name     string         `json:"name"`
	About    string         `json:"about,omitempty"`
	Picture  string         `json:"picture,omitempty"`
	Large    string         `json:"picture_large,omitempty"`
	Minutes  int            `json:"minutes,omitempty"`
	PrepTime string         `json:"prep_time,omitempty"`
	CookTime string         `json:"cook_time,omitempty"`
	Serves   string         `json:"serves,omitempty"`
	Facts    map[string]int `json:"facts,omitempty"`
	Lines    []BoardText    `json:"ingredients"`
	Steps    []BoardText    `json:"steps"`
	Notes    []BoardText    `json:"notes,omitempty"`
	Swaps    []string       `json:"swaps,omitempty"`
	Warnings []string       `json:"warnings,omitempty"`
}

type BoardText struct {
	Title string `json:"title,omitempty"`
	Text  string `json:"text"`
}

// pictureUse is what a picture's proof is for; see PicturePath.
const pictureUse = "picture"

// PicturePath is where a recipe's picture is, for a page that can't sign in:
// it carries a proof that this service gave the address out.
func (p *Planner) PicturePath(r mealie.Recipe, large bool) string {
	if r.Image == "" {
		return ""
	}
	q := url.Values{"v": {string(r.Image)}, "k": {p.Keys.Sign(pictureUse, r.ID)}}
	if large {
		q.Set("large", "1")
	}
	return "/picture/" + url.PathEscape(r.ID) + "?" + q.Encode()
}

// PictureProof reports whether a proof is good for a recipe's picture.
func (p *Planner) PictureProof(id, proof string) bool { return p.Keys.Signed(pictureUse, id, proof) }

// embedUse is what the proof in an embedded page's address is for.
const embedUse = "cook"

// embedLasts: a dashboard asks for the week every few minutes, so this only
// has to outlast an evening.
const embedLasts = 36 * time.Hour

// EmbedPath is where a dashboard can show the page to cook a meal from. A page
// inside another site's has no sign-in, so the address carries a proof. It is
// good for that one meal, for a day and a half.
func (p *Planner) EmbedPath(date, meal string, now time.Time) string {
	until := strconv.FormatInt(now.Truncate(time.Hour).Add(embedLasts).Unix(), 10)
	return "/in/" + until + "/" + p.Keys.Sign(embedUse, date+"/"+meal+"/"+until) + "/cook/" + date + "/" + meal
}

// EmbedProof reports whether such an address is one of ours, and still good.
func (p *Planner) EmbedProof(date, meal, until, proof string, now time.Time) bool {
	t, err := strconv.ParseInt(until, 10, 64)
	return err == nil && now.Unix() < t && p.Keys.Signed(embedUse, date+"/"+meal+"/"+until, proof)
}

func perServing(n *mealie.Nutrition) map[string]int {
	if n == nil {
		return nil
	}
	out := map[string]int{}
	for k, v := range map[string]mealie.Loose{"calories": n.Calories, "protein": n.Protein, "carbs": n.Carbohydrates, "fat": n.Fat} {
		if q, err := strconv.ParseFloat(leadingNumber(string(v)), 64); err == nil {
			out[k] = int(math.Round(q))
		}
	}
	return out
}

// Board reads the week that a day is in.
func (p *Planner) Board(ctx context.Context, date string, now time.Time) (Board, error) {
	d, err := time.Parse(dateOnly, date)
	if err != nil || d.Sub(now).Abs() > 366*24*time.Hour {
		return Board{}, ErrDate
	}
	w, err := p.readWeek(ctx, schedule.ThisWeek(d))
	if err != nil {
		return Board{}, err
	}
	var ids []string
	for _, e := range w.all {
		ids = append(ids, e.RecipeID)
	}
	p.readFresh(ctx, w.household, ids)
	have, err := p.planned(ctx, w)
	if err != nil {
		return Board{}, err
	}
	b := Board{Start: w.start, Meals: []BoardMeal{}}
	tasks := w.tasks(have, time.Local)
	if t := shopBefore(tasks, w.start); t != nil {
		b.ShopBy = t.When()
	}
	swaps, err := p.weekSwaps(ctx, w)
	if err != nil {
		return b, err
	}
	dinners := map[string]mealie.Entry{}
	// The Saturday before too: its dinner can be Sunday's leftovers.
	for _, e := range slices.Concat(w.before, w.all) {
		if e.Type == "dinner" && e.RecipeID != "" {
			dinners[e.Date] = e
		}
	}
	slots := map[int64]int{}
	for i, e := range w.entries {
		slots[e.ID] = i
	}
	for _, e := range w.all {
		if e.Date < w.start || e.Date > w.date(6) || e.EndDate != "" {
			continue
		}
		m := BoardMeal{Date: e.Date, Type: e.Type, Name: firstNonEmpty(e.Title, "Note"), Text: plainLines(e.Text)}
		i, inSlot := slots[e.ID]
		if e.RecipeID == "" {
			day, _ := time.Parse(dateOnly, e.Date)
			if x, ok := dinners[day.AddDate(0, 0, -1).Format(dateOnly)]; ok && e.Type == "lunch" && e.Title == "Leftovers" {
				if r, err := p.freshRecipe(ctx, w.household, x.RecipeID); err == nil {
					m.From, m.Facts = &BoardFrom{x.Date, r.Name, r.ID}, perServing(r.Nutrition)
				}
			}
			b.Meals = append(b.Meals, m)
			continue
		}
		r, err := p.freshRecipe(ctx, w.household, e.RecipeID)
		if errors.Is(err, mealie.ErrNotFound) {
			continue
		}
		if err != nil {
			return b, err
		}
		m.Name, m.RecipeID, m.Minutes, m.Serves = r.Name, r.ID, plan.Describe(r).Minutes, servings(e.RecipeScale, r.Servings)
		m.Picture, m.Large, m.Facts = p.PicturePath(r, false), p.PicturePath(r, true), perServing(r.Nutrition)
		m.Warnings = p.kept(ctx, w.token, w.settings, r).Warnings()
		m.Swaps = swaps[e.Date+"/"+e.Type+"/"+r.ID]
		m.Feedback, m.Last = feedbackOn(w.said, e.Date, e.Type, r.ID)
		if e.Date <= now.Format(dateOnly) {
			s := plan.Slot{}
			if inSlot {
				s = plan.Slots[i]
			}
			m.Rate = p.FeedbackPath(MealSaid{e.Date, e.Type, r.ID, plan.Share(s, w.settings.Servings, r.Servings, e.RecipeScale)}, now)
		}
		if e.Type == "lunch" || e.Type == "dinner" {
			m.Cook = "/open/cook/" + e.Date + "/" + e.Type
			m.Embed = p.EmbedPath(e.Date, e.Type, now)
		}
		if inSlot {
			s := plan.Slots[i]
			if _, mine := w.mine(s.Key); mine {
				m.Why = w.made[s.Key].Why
			}
			if have[i] != nil {
				m.New = have[i].Suggested
			}
			for _, t := range tasks {
				if t.Meal == s.Name() {
					m.Ahead = append(m.Ahead, BoardAhead{t.What, t.Start})
				}
			}
		}
		b.Meals = append(b.Meals, m)
	}
	return b, nil
}

// weekSwaps are the changes that count for one time only, by meal.
func (p *Planner) weekSwaps(ctx context.Context, w *week) (map[string][]string, error) {
	all, err := p.Store.CookingBetween(ctx, w.start, w.date(6))
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, x := range all {
		var body cookBody
		if json.Unmarshal(x.Body, &body) != nil || body.Now == nil {
			continue
		}
		if r, err := p.freshRecipe(ctx, w.household, x.RecipeID); err != nil || recipePrint(r) != body.Recipe {
			continue // the recipe has changed since: the swap no longer counts
		}
		for _, s := range body.Now.Swaps {
			out[x.Date+"/"+x.Meal+"/"+x.RecipeID] = append(out[x.Date+"/"+x.Meal+"/"+x.RecipeID], s.Say())
		}
	}
	return out, nil
}

// BoardRecipe reads a recipe: as it's planned for lunch or dinner on a day,
// with that meal's amounts and swaps, or as it is.
func (p *Planner) BoardRecipe(ctx context.Context, id, date, meal string) (BoardRecipe, error) {
	var out BoardRecipe
	m := CookMeal{Meal: MealNow, Date: "1970-01-01", RecipeID: id} // of which nothing is kept
	if date != "" {
		x, err := p.PlannedMeal(ctx, date, meal)
		if err != nil && !errors.Is(err, ErrNoCooking) {
			return out, err
		}
		if err == nil && x.RecipeID == id {
			m = x
		}
	}
	v, err := p.Cook(ctx, m)
	if err != nil {
		return out, err
	}
	token, err := p.mealieToken(ctx)
	if err != nil {
		return out, err
	}
	r, err := p.Mealie.Recipe(ctx, token, v.RecipeID)
	if err != nil {
		return out, err
	}
	out = BoardRecipe{ID: r.ID, Name: r.Name, About: plain(r.Description), Picture: p.PicturePath(r, false), Large: p.PicturePath(r, true), Minutes: plan.Describe(r).Minutes,
		PrepTime: r.PrepTime, CookTime: r.PerformTime, Serves: v.Serves, Facts: perServing(r.Nutrition), Lines: []BoardText{}, Steps: []BoardText{}, Warnings: v.Warn}
	if v.Labels != "" {
		out.Warnings = append(slices.Clone(out.Warnings), v.Labels)
	}
	for _, l := range v.Lines {
		out.Lines = append(out.Lines, BoardText{l.Title, l.Text})
	}
	for _, s := range v.Steps {
		out.Steps = append(out.Steps, BoardText{s.Title, s.Text})
	}
	for _, n := range r.Notes {
		out.Notes = append(out.Notes, BoardText{plain(n.Title), plain(n.Text)})
	}
	for _, s := range v.Swaps {
		out.Swaps = append(out.Swaps, s.Say())
	}
	return out, nil
}
