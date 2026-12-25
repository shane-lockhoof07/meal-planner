package planner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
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
	if err := f.p.ApplyChange(ctx, aWeek, x); err != nil {
		t.Fatal(err)
	}
	if got := h.at("2026-12-22", "dinner"); got != "Bean chili" {
		t.Errorf("Tuesday has %q", got)
	}
	if err := f.p.ApplyChange(ctx, aWeek, x); !errors.Is(err, ErrStale) {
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
	if err := f.p.ApplyChange(ctx, aWeek, x); err == nil {
		t.Fatal("a failed write went unnoticed")
	}
	if mon, thu := h.at("2026-12-21", "dinner"), h.at("2026-12-24", "dinner"); mon != "Salmon bowls" || thu != "Lentil soup" {
		t.Fatalf("half a change was left: %s, %s", mon, thu)
	}
	if err := f.p.ApplyChange(ctx, aWeek, x); err != nil {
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
	if _, err := f.p.ProposeChange(context.Background(), aWeek, "Sunday", before, &Exchange{"Swap the chicken", "Which one?"}); err != nil {
		t.Fatal(err)
	}
}
