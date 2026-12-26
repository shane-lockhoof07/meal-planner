package planner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"testing"

	"meal-planner/internal/mealie"
	"meal-planner/internal/modelhub"
)

const (
	aWeek  = "2026-12-20" // a Sunday
	before = "2026-12-18"
)

func calls(text string, cs ...string) modelhub.Message {
	m := modelhub.Message{Content: text}
	for i := 0; i < len(cs); i += 2 {
		var c modelhub.ToolCall
		c.Function.Name, c.Function.Arguments = cs[i], json.RawMessage(cs[i+1])
		m.ToolCalls = append(m.ToolCalls, c)
	}
	return m
}

// planWeek puts recipes in a week by hand: "sun-dinner" is day 0.
func (h *home) planWeek(names ...string) {
	for i, n := range names {
		h.next++
		h.entries[h.next] = mealie.Entry{ID: h.next, Date: fmt.Sprintf("2026-12-%d", 20+i), Type: "dinner", RecipeID: n, RecipeScale: 1.5, GroupID: "g", UserID: "u"}
	}
}

// number finds a recipe's number in what a search returned.
func number(t *testing.T, found, name string) string {
	m := regexp.MustCompile(`(?m)^(\d+)\. ` + name).FindStringSubmatch(found)
	if m == nil {
		t.Fatalf("no %s in:\n%s", name, found)
	}
	return m[1]
}

func changing(t *testing.T) (*fixture, *home) {
	f, h := withHome(t)
	f.connect(t, "model-hub")
	f.p.Defaults.Targets = "fish>=2 dinners, red_meat<=1"
	h.planWeek("Roast chicken", "Salmon bowls", "Chickpea curry", "Cod tacos", "Lentil soup", "Burgers")
	return f, h
}

func TestAChangeIsProposedAndMadeOnlyWhenAccepted(t *testing.T) {
	f, h := changing(t)
	ctx := context.Background()
	h.turns = func(msgs []modelhub.Message) modelhub.Message {
		last := msgs[len(msgs)-1]
		switch {
		case last.Role == "user":
			return calls("", "search_recipes", `{"meal":"tue-dinner","without":"rice, chicken","max_minutes":30}`)
		case last.ToolName == "search_recipes":
			if strings.Contains(last.Content, "Chicken") || strings.Contains(last.Content, "rice") {
				t.Errorf("what was ruled out is there:\n%s", last.Content)
			}
			return calls("Bean chili is quick and has no rice.", "change_meal", `{"meal":"tue-dinner","recipe":`+number(t, last.Content, "Bean chili")+`}`)
		}
		return calls("") // the answer came beside the call
	}
	x, err := f.p.ProposeChange(ctx, aWeek, "Something quick Tuesday, no rice", before, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(x.Changes) != 1 || x.Changes[0].To != "Bean chili" || x.Changes[0].From != "Chickpea curry" || !strings.Contains(x.Say, "no rice") {
		t.Fatalf("%+v", x)
	}
	if h.writes != 0 || h.at("2026-12-22", "dinner") != "Chickpea curry" {
		t.Fatal("it was changed before anybody accepted it")
	}
	if err := f.p.ApplyChange(ctx, aWeek, before, x); err != nil {
		t.Fatal(err)
	}
	if got := h.at("2026-12-22", "dinner"); got != "Bean chili" {
		t.Errorf("Tuesday has %q", got)
	}
	if err := f.p.ApplyChange(ctx, aWeek, before, x); !errors.Is(err, ErrStale) {
		t.Errorf("the same proposal again: %v", err)
	}
}

func TestAChangeThatBreaksARuleIsRefused(t *testing.T) {
	f, h := changing(t)
	heard := ""
	n := 0
	h.turns = func(msgs []modelhub.Message) modelhub.Message {
		last := msgs[len(msgs)-1]
		n++
		switch n {
		case 1:
			return calls("", "search_recipes", `{"meal":"mon-dinner"}`)
		case 2:
			// Monday's salmon is one of only two fish dinners.
			return calls("", "change_meal", `{"meal":"mon-dinner","recipe":`+number(t, last.Content, "Omelette")+`}`,
				"change_meal", `{"meal":"mon-dinner","recipe":999}`, "change_meal", `{"meal":"sun-dinner","recipe":1}`, "fly", `{}`)
		}
		for _, m := range msgs {
			if m.Role == "tool" {
				heard += m.Content + "\n"
			}
		}
		return calls("Monday's salmon has to stay.")
	}
	x, err := f.p.ProposeChange(context.Background(), aWeek, "Change Monday", "2026-12-21", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(x.Changes) != 0 || x.Say != "Monday's salmon has to stay." {
		t.Errorf("%+v", x)
	}
	for _, want := range []string{"BREAKS A RULE", "Refused, nothing changed: the weekly target fish dinners: at least 2", "no recipe with that number", "already past", "no such tool"} {
		if !strings.Contains(heard, want) {
			t.Errorf("the model never heard %q:\n%s", want, heard)
		}
	}
}

func TestMealsTradePlacesAndASkippedOneIsNamed(t *testing.T) {
	f, h := changing(t)
	ctx := context.Background()
	h.turns = func(msgs []modelhub.Message) modelhub.Message {
		if msgs[len(msgs)-1].Role == "tool" {
			return calls("A proposal.")
		}
		return calls("", "switch_meals", `{"meal":"mon-dinner","other":"thu-dinner"}`, "no_cooking", `{"meal":"fri-dinner","instead":"Out with friends"}`,
			"no_cooking", `{"meal":"wed-dinner","instead":"x"}`, "undo", `{"meal":"wed-dinner"}`)
	}
	x, err := f.p.ProposeChange(ctx, aWeek, "Swap Monday and Thursday, out on Friday", before, nil)
	if err != nil || len(x.Changes) != 3 {
		t.Fatalf("%+v %v", x, err)
	}
	// The second write fails: the first is put back.
	h.failAt = h.writes + 2
	if err := f.p.ApplyChange(ctx, aWeek, before, x); err == nil {
		t.Fatal("a failed write went unnoticed")
	}
	if mon, thu := h.at("2026-12-21", "dinner"), h.at("2026-12-24", "dinner"); mon != "Salmon bowls" || thu != "Lentil soup" {
		t.Fatalf("half a change was left: %s, %s", mon, thu)
	}
	if err := f.p.ApplyChange(ctx, aWeek, before, x); err != nil {
		t.Fatal(err)
	}
	if mon, thu, fri := h.at("2026-12-21", "dinner"), h.at("2026-12-24", "dinner"), h.at("2026-12-25", "dinner"); mon != "Lentil soup" || thu != "Salmon bowls" || fri != "Out with friends" {
		t.Errorf("%s, %s, %s", mon, thu, fri)
	}
}

func TestASilentModelIsNudgedOnceAndAnEndlessOneIsStopped(t *testing.T) {
	ctx := context.Background()
	none := func(string, json.RawMessage) string { return "ok" }
	asked := 0
	say, err := converse(ctx, nil, none, func(_ context.Context, msgs []modelhub.Message) (modelhub.Message, error) {
		asked++
		if asked == 2 && msgs[len(msgs)-1].Content != carryOn {
			t.Error("not told to carry on")
		}
		return modelhub.Message{}, nil
	})
	if say != "" || err != nil || asked != 2 {
		t.Errorf("%q %v after %d", say, err, asked)
	}
	asked = 0
	if _, err = converse(ctx, nil, none, func(context.Context, []modelhub.Message) (modelhub.Message, error) {
		asked++
		return calls("", "x", `{}`), nil
	}); err == nil || asked != changeTurns {
		t.Errorf("%v after %d", err, asked)
	}
}

func TestAnAnswerFollowsItsQuestion(t *testing.T) {
	f, h := changing(t)
	h.turns = func(msgs []modelhub.Message) modelhub.Message {
		if len(msgs) != 4 || msgs[1].Content != "Swap the chicken" || msgs[2].Content != "Which one?" || msgs[3].Content != "Sunday" {
			t.Errorf("%+v", msgs[1:])
		}
		return calls("Fine.")
	}
	if _, err := f.p.ProposeChange(context.Background(), aWeek, "Sunday", before, []Exchange{{"Swap the chicken", "Which one?"}}); err != nil {
		t.Fatal(err)
	}
}

// ask has the model make these tool calls at once, and then answer.
func ask(t *testing.T, f *fixture, h *home, cs ...string) (Proposal, string) {
	t.Helper()
	heard := ""
	h.turns = func(msgs []modelhub.Message) modelhub.Message {
		if msgs[len(msgs)-1].Role != "tool" {
			return calls("", cs...)
		}
		for _, m := range msgs {
			if m.Role == "tool" {
				heard += m.Content + "\n"
			}
		}
		return calls("A proposal.")
	}
	x, err := f.p.ProposeChange(context.Background(), aWeek, "Please", before, nil)
	if err != nil {
		t.Fatal(err)
	}
	return x, heard
}

// written is the week in Mealie, whatever numbers the entries have.
func (h *home) written() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for _, e := range h.entries {
		out = append(out, fmt.Sprintf("%s %s %s%s %g %s", e.Date, e.Type, e.RecipeID, e.Title, e.RecipeScale, e.Text))
	}
	sort.Strings(out)
	return strings.Join(out, "\n")
}

func TestAFailedChangeLeavesTheWeekAsItWas(t *testing.T) {
	for _, lost := range []bool{false, true} { // whether Mealie made the write
		t.Run(fmt.Sprintf("reply lost %v", lost), func(t *testing.T) {
			f, h := changing(t)
			ctx := context.Background()
			// The first change makes the notes, so the next one has some to
			// update and remove.
			x, _ := ask(t, f, h, "switch_meals", `{"meal":"mon-dinner","other":"thu-dinner"}`)
			if err := f.p.ApplyChange(ctx, aWeek, before, x); err != nil {
				t.Fatal(err)
			}
			x, _ = ask(t, f, h, "no_cooking", `{"meal":"mon-dinner"}`, "no_cooking", `{"meal":"fri-dinner"}`, "change_meal", `{"meal":"sat-dinner","recipe":1}`)
			if len(x.Changes) != 3 {
				t.Fatalf("%+v", x)
			}
			was := h.written()
			records, err := f.p.Store.PlanEntries(ctx, aWeek)
			if err != nil {
				t.Fatal(err)
			}
			for n := 1; ; n++ { // each write in turn goes wrong
				if h.failAt, h.loseAt = h.writes+n, 0; lost {
					h.failAt, h.loseAt = 0, h.failAt
				}
				err := f.p.ApplyChange(ctx, aWeek, before, x)
				h.failAt, h.loseAt = 0, 0
				if err == nil {
					if n < 5 {
						t.Errorf("only %d writes: the notes weren't among them", n-1)
					}
					return
				}
				if errors.Is(err, ErrUnsure) || n > 30 {
					t.Fatalf("write %d: %v", n, err)
				}
				if got := h.written(); got != was {
					t.Fatalf("write %d left:\n%s\nwant:\n%s", n, got, was)
				}
				now, err := f.p.Store.PlanEntries(ctx, aWeek)
				if err != nil || len(now) != len(records) {
					t.Fatalf("write %d: %d records, were %d (%v)", n, len(now), len(records), err)
				}
				for k, a := range records {
					b := now[k]
					if b.Written != a.Written {
						t.Fatalf("write %d: the record of %s is %+v, was %+v", n, k, b, a)
					}
					if _, ok := h.entries[b.EntryID]; !ok {
						t.Fatalf("write %d: the record of %s names an entry that's gone", n, k)
					}
				}
			}
		})
	}
}

func TestTakingBackHalfASwitchTakesBackAll(t *testing.T) {
	f, h := changing(t)
	x, heard := ask(t, f, h, "switch_meals", `{"meal":"mon-dinner","other":"thu-dinner"}`, "undo", `{"meal":"mon-dinner"}`)
	if len(x.Changes) != 0 || !strings.Contains(heard, "The proposal is empty now") {
		t.Errorf("%+v\n%s", x, heard)
	}
	// Monday's salmon went to Wednesday.
	x, _ = ask(t, f, h, "no_cooking", `{"meal":"mon-dinner"}`, "change_meal", `{"meal":"wed-dinner","recipe":10}`, "undo", `{"meal":"mon-dinner"}`)
	if len(x.Changes) != 0 {
		t.Errorf("%+v", x)
	}
}

func TestAProposalIsCheckedAgainstTheWeekAsItIsNow(t *testing.T) {
	f, h := changing(t)
	ctx := context.Background()
	x, _ := ask(t, f, h, "change_meal", `{"meal":"tue-dinner","recipe":1}`)
	if len(x.Changes) != 1 || x.Changes[0].To != "Bean chili" {
		t.Fatalf("%+v", x)
	}
	if err := f.p.ApplyChange(ctx, aWeek, "2026-12-23", x); !errors.Is(err, ErrPast) {
		t.Errorf("a meal that's past: %v", err)
	}
	if err := f.p.SetMeal(ctx, aWeek, "thu-dinner", "Bean chili", ""); err != nil {
		t.Fatal(err)
	}
	if err := f.p.ApplyChange(ctx, aWeek, before, x); !errors.Is(err, ErrStale) {
		t.Errorf("a repeat was made: %v", err)
	}
	if err := f.p.SetMeal(ctx, aWeek, "thu-dinner", "Omelette", ""); err != nil {
		t.Fatal(err)
	}
	if err := f.p.ApplyChange(ctx, aWeek, before, x); err != nil {
		t.Errorf("another meal changed, and it still fits: %v", err)
	}
}

func TestAMealThatMovesKeepsWhatWasSetOnIt(t *testing.T) {
	f, h := changing(t)
	ctx := context.Background()
	// Thursday: cake, which isn't a main course, three times, with a note.
	for id, e := range h.entries {
		if e.Date == "2026-12-24" {
			e.RecipeID, e.RecipeScale, e.Text = "Cake", 3, "Guests"
			h.entries[id] = e
		}
	}
	x, _ := ask(t, f, h, "switch_meals", `{"meal":"thu-dinner","other":"fri-dinner"}`)
	if len(x.Changes) != 2 {
		t.Fatalf("%+v", x)
	}
	if err := f.p.ApplyChange(ctx, aWeek, before, x); err != nil {
		t.Fatal(err)
	}
	if got := h.written(); !strings.Contains(got, "2026-12-25 dinner Cake 3 Guests") || !strings.Contains(got, "2026-12-24 dinner Burgers 1.5 ") {
		t.Error(got)
	}
}

func TestAnnouncingASearchIsNoAnswer(t *testing.T) {
	turns := []modelhub.Message{calls("Let me look.", "search_recipes", `{}`), calls("", "search_recipes", `{}`), calls(""), calls("Nothing fits.")}
	for _, from := range []int{0, 1} { // with and without the second search
		n, script := 0, append([]modelhub.Message{turns[0]}, turns[1+from:]...)
		say, err := converse(context.Background(), nil, func(string, json.RawMessage) string { return "ok" }, func(context.Context, []modelhub.Message) (modelhub.Message, error) {
			n++
			return script[n-1], nil
		})
		if say != "Nothing fits." || err != nil {
			t.Errorf("%q %v", say, err)
		}
	}
}
