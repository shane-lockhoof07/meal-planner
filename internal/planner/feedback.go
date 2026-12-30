package planner

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"time"

	"meal-planner/internal/plan"
	"meal-planner/internal/store"
)

// What the household thought of a meal: liked or not, and whether the servings
// were the right size. The next draft goes by it (plan.Taste); a plan that is
// there already stays, and so does the recipe.

// ErrFeedback: that isn't something to say about a meal.
var ErrFeedback = errors.New("liked must be yes, no or empty, and size small, right, big or empty")

// BoardFeedback is what was said about a meal. Of an earlier meal it has the date.
type BoardFeedback struct {
	Date  string `json:"date,omitempty"`
	Liked string `json:"liked,omitempty"` // yes | no
	Size  string `json:"size,omitempty"`  // small | right | big
}

// feedbackUse is what the proof in such an address is for.
const feedbackUse = "feedback"

// MealSaid is the meal that feedback is about, with how much there was of it
// (plan.Share): the plan can have changed by the time somebody says so.
type MealSaid struct {
	Date, Meal, RecipeID string
	Made                 float64
}

func (m MealSaid) path() string {
	return m.Date + "/" + m.Meal + "/" + url.PathEscape(m.RecipeID) + "/" + strconv.FormatFloat(m.Made, 'f', 4, 64)
}

// FeedbackPath is where a dashboard sends what people thought of a meal. Like
// EmbedPath, the address is the permission: for that one meal, for as long.
func (p *Planner) FeedbackPath(m MealSaid, now time.Time) string {
	until := strconv.FormatInt(now.Truncate(time.Hour).Add(embedLasts).Unix(), 10)
	return "/in/" + until + "/" + p.Keys.Sign(feedbackUse, m.path()+"/"+until) + "/feedback/" + m.path()
}

// FeedbackProof reports whether such an address is one of ours, and still good.
func (p *Planner) FeedbackProof(m MealSaid, until, proof string, now time.Time) bool {
	t, err := strconv.ParseInt(until, 10, 64)
	return err == nil && now.Unix() < t && p.Keys.Signed(feedbackUse, m.path()+"/"+until, proof)
}

// SaveFeedback keeps the whole of what is thought of a meal, so sending it
// twice does no harm. Empty means not said.
func (p *Planner) SaveFeedback(ctx context.Context, m MealSaid, liked, size string) error {
	x := store.Feedback{Date: m.Date, Meal: m.Meal, RecipeID: m.RecipeID, Size: size, Made: m.Made}
	switch liked {
	case "":
	case "yes", "no":
		yes := liked == "yes"
		x.Liked = &yes
	default:
		return ErrFeedback
	}
	switch size {
	case "", "small", "right", "big":
	default:
		return ErrFeedback
	}
	return p.Store.SaveFeedback(ctx, x)
}

// feedbackOn finds what was said about a meal, and about the same recipe the
// last time before it. all is in order of date.
func feedbackOn(all []store.Feedback, date, meal, recipeID string) (now, last *BoardFeedback) {
	for _, x := range all {
		if x.RecipeID != recipeID {
			continue
		}
		b := &BoardFeedback{Size: x.Size}
		if x.Liked != nil {
			b.Liked = "no"
			if *x.Liked {
				b.Liked = "yes"
			}
		}
		switch {
		case x.Date == date && x.Meal == meal:
			now = b
		case x.Date < date:
			b.Date = x.Date
			last = b
		}
	}
	return now, last
}

// tastes sums up what was said, by recipe: the last word counts, for each of
// the two. all is in order of date.
func tastes(all []store.Feedback) map[string]plan.Taste {
	out := map[string]plan.Taste{}
	for _, x := range all {
		t := out[x.RecipeID]
		if x.Liked != nil {
			t.Liked, t.Disliked = *x.Liked, !*x.Liked
		}
		if x.Size != "" {
			t.Size, t.Made = x.Size, x.Made
		}
		out[x.RecipeID] = t
	}
	return out
}
