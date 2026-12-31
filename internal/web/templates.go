package web

import (
	"bytes"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"

	"meal-planner/internal/plan"
	"meal-planner/internal/planner"
)

type page struct {
	Title, Notice, Error, Username, CSRF, Person, Version string
	Refresh                                               int
	Prefix                                                string // for the one link that isn't an href or action

	Week, Prev, Next, Today, Slot string
	Future, Drafting, Demo        bool
	View                          *planner.WeekView
	Best, Rest                    []planner.Choice
	Settings                      *plan.Settings // nil = they can't be read
	Rev                           string
	Foods                         []foodMeans
	MealieLink                    string

	CanChange, Changing bool
	ChangeError         string
	Offer               *offer

	Writing      bool
	WritingEnded string
	Rewrite      *planner.VersionView
	Prep         *planner.PrepView
	PrepRows     []prepRow
	PrepOf       string // on a meal's page: its recipe
	PrepName     string
	Calendar     planner.CalendarView
	Cook         *cookPage

	Query  string
	Cards  []planner.RecipeCard
	Recipe *planner.RecipeView
	Text   *planner.RecipeText
}

func (h *Handler) page(s *session, title string) page {
	return page{Title: title, CSRF: s.CSRF, Person: s.Person.Name, Version: h.Version, MealieLink: strings.TrimRight(h.MealieLink, "/")}
}

var funcs = template.FuncMap{
	"day": func(d string) string {
		t, err := time.Parse(dateOnly, d)
		if err != nil {
			return d
		}
		return t.Format("Jan 2")
	},
	"recipe":   func(base, slug string) string { return base + "/g/home/r/" + url.PathEscape(slug) },
	"features": func() string { return strings.Join(plan.Features, ", ") },
	"levels":   func() []string { return []string{"Not at all", "A little", "Quite", "A lot"} },
	"listOf":   func(p page, l []planner.Choice) listView { return listView{p, l} },
	"slots": func(d planner.Day) []slotView {
		return []slotView{{"Lunch", d.Lunch}, {"Dinner", d.Dinner}}
	},
}

type slotView struct {
	Label string
	Meal  *planner.Meal
}

var pages = func() map[string]*template.Template {
	out := map[string]*template.Template{}
	for name, body := range map[string]string{"login": loginHTML, "week": weekHTML, "choices": choicesHTML, "settings": settingsHTML, "version": versionHTML, "prep": prepHTML, "cook": cookHTML,
		"recipes": recipesHTML, "recipe": recipeHTML, "edit": editHTML} {
		out[name] = template.Must(template.Must(template.New(name).Funcs(funcs).Parse(layoutHTML)).Parse(body))
	}
	return out
}()

func (h *Handler) render(w http.ResponseWriter, status int, name string, p page) {
	p.Demo = h.Demo
	p.Prefix = h.Prefix
	var b bytes.Buffer
	if err := pages[name].Execute(&b, p); err != nil {
		h.Log.Error("rendering", "page", name, "err", err)
		http.Error(w, "That page couldn't be made.", http.StatusInternalServerError)
		return
	}
	out := b.Bytes()
	if h.Prefix != "" {
		// The templates write this page's own links as href="/...",
		// action="/..." and src="/..."; text from elsewhere is escaped, so its quotes
		// can't look like that.
		for _, a := range []string{`href="/`, `action="/`, `src="/`} {
			out = bytes.ReplaceAll(out, []byte(a), []byte(a[:len(a)-1]+h.Prefix+"/"))
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(out)
}

// The pages are plain HTML forms: no JavaScript, so the Content Security
// Policy can forbid scripts entirely. The one exception is cooking (cook.go),
// which keeps the screen on and has timers; it works without, too.

const layoutHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="referrer" content="same-origin">
{{if .Refresh}}<meta http-equiv="refresh" content="{{.Refresh}};url={{.Prefix}}/week/{{.Week}}{{if .Changing}}#change{{end}}">
{{end}}<title>{{.Title}} · meals</title>
<link rel="stylesheet" href="/app.css">
<link rel="icon" type="image/svg+xml" href="/favicon.svg">
<link rel="apple-touch-icon" sizes="180x180" href="/apple-touch-icon.png">
{{if .Cook}}{{if .Cook.Waiting}}<noscript><meta http-equiv="refresh" content="5"></noscript>
{{end}}<script src="/cook.js?v={{.Version}}" defer></script>
{{end}}</head>
<body{{if .Cook}} class="cooking"{{end}}>
{{if not (and .Cook .Cook.Embedded)}}<header>
  <a class="brand" href="/">meals</a>
  {{if .Person}}
  <nav>
    <a href="/">Plan</a>
    <a href="/cook">Cook</a>
    <a href="/recipes">Recipes</a>
    <a href="/settings">Settings</a>
    <form method="post" action="/logout" class="inline">
      <input type="hidden" name="csrf" value="{{.CSRF}}">
      <button class="link">Sign out</button>
    </form>
  </nav>
  {{end}}
</header>{{end}}
<main>
{{if .Notice}}<p class="notice" role="status">{{.Notice}}</p>{{end}}
{{if .Error}}<p class="error" role="alert">{{.Error}}</p>{{end}}
{{template "body" .}}
</main>
</body>
</html>`

const loginHTML = `{{define "body"}}
<section class="narrow">
<h1>Sign in</h1>
<form method="post" action="/login">
  <label>Name <input name="username" value="{{.Username}}" autocomplete="username" autocapitalize="none" required autofocus></label>
  <label>Password <input name="password" type="password" autocomplete="current-password" required></label>
  <button>Sign in</button>
</form>
{{if .Demo}}<p class="hint">This is a demo with made-up data. Sign in as <code>demo</code> / <code>demo-password</code>.</p>
{{else}}<p class="hint">No password yet? Where the planner runs: <code>meal-planner password &lt;name&gt;</code></p>{{end}}
</section>
{{end}}`

const weekHTML = `{{define "body"}}
{{$p := .}}
<div class="weeknav">
  <a href="/week/{{.Prev}}" aria-label="The week before">← {{day .Prev}}</a>
  <h1>{{.Title}}</h1>
  <a href="/week/{{.Next}}" aria-label="The week after">{{day .Next}} →</a>
</div>
{{if .Drafting}}<p class="notice" role="status">Making a plan. It can take a few minutes; this page reloads by itself.</p>{{end}}

{{with .View}}
{{if eq .Recipes 0}}
<section><h2>No recipes yet</h2><p><a href="/recipes">Add some main courses</a>; about nine fill a week without repeats.</p></section>
{{end}}
{{if and .ShopBy (lt $p.Today $p.Week)}}<p class="notice">Shop before {{.ShopBy}}: a meal has to be started then.</p>{{end}}
<div class="days">
{{range .Days}}
<section class="day{{if eq .Date $p.Today}} today{{end}}">
  <h2>{{.Name}} <span>{{day .Date}}</span></h2>
  {{if .CookAhead}}<details class="ahead" open><summary>Cook ahead</summary><ul>{{range .CookAhead}}<li>{{.}}</li>{{end}}</ul></details>{{end}}
  {{range slots .}}{{$label := .Label}}{{with .Meal}}
  <div class="meal {{.Kind}}">
    <div class="what"><span class="label">{{$label}}</span>
      {{if .RecipeID}}<a class="name" href="/recipe/{{.RecipeID}}">{{.Name}}</a>{{else}}<span class="name">{{.Name}}</span>{{end}}
      {{if .New}}<span class="tag">New</span>{{end}}
      {{if and .RecipeID .Slot}}<a class="change" href="/cook/{{.Date}}/{{.Meal}}">Cook</a>{{end}}
      {{if .Slot}}<a class="change" href="/week/{{$p.Week}}/{{.Slot}}">{{if eq .Kind "open"}}Choose{{else}}Change{{end}}</a>{{end}}
    </div>
    {{if .Versions}}<div class="about">{{range .Versions}}<a href="/version/{{.ID}}">Look at the {{.Kind}} version</a>{{end}}</div>{{end}}
    {{range .Warn}}<div class="about over"><b>{{.}}</b></div>{{end}}
    {{range .Ahead}}<div class="about"><span class="start"><b>{{.When}}</b>: {{.What}}</span></div>{{end}}
    {{if or .Minutes .Servings .Why .Rather}}<div class="about">
      {{if .Minutes}}<span{{if .OverLimit}} class="over" title="Longer than your limit for this day"{{end}}>{{.Minutes}} min{{if .OverLimit}}, longer than usual{{end}}</span>{{end}}
      {{if .Servings}}<span>{{.Servings}}</span>{{end}}
      {{range .Rather}}<span>has {{.}}</span>{{end}}
      {{if .Why}}<span class="why">{{.Why}}</span>{{end}}
    </div>{{end}}
  </div>
  {{end}}{{end}}
</section>
{{end}}
</div>

{{if .Targets}}
<section>
<h2>This week's targets</h2>
<ul class="targets">{{range .Targets}}<li class="{{if .OK}}ok{{else}}miss{{end}}"><span class="mark" aria-hidden="true">{{if .OK}}✓{{else}}!{{end}}</span> {{.Label}} <span class="hint">(has {{.Have}}{{if not .OK}}, not met{{end}})</span></li>{{end}}</ul>
</section>
{{end}}

{{if .Unparsed}}
<section>
<h2>Ingredients to split</h2>
<p>These have ingredients as plain text, which the grocery list can't add up: {{range $i, $n := .Unparsed}}{{if $i}}, {{end}}{{$n}}{{end}}.</p>
<form method="post" action="/week/{{$p.Week}}/ingredients"><input type="hidden" name="csrf" value="{{$p.CSRF}}"><button>Have Mealie split them</button></form>
</section>
{{end}}

<section>
<h2>Plan and groceries</h2>
{{with .Draft}}<p class="hint">Drafted {{.MadeAt.Local.Format "Mon Jan 2, 15:04"}}{{if .ByModel}} with the model's help{{else}} by the rules alone{{end}}.{{if .Remark}} {{.Remark}}{{end}}</p>{{end}}
<div class="row">
  {{if $p.Future}}<form method="post" action="/week/{{$p.Week}}/draft"><input type="hidden" name="csrf" value="{{$p.CSRF}}"><button{{if $p.Drafting}} disabled{{end}}>{{if .Draft}}Make a new draft{{else}}Make a plan{{end}}</button></form>{{end}}
  <form method="post" action="/week/{{$p.Week}}/groceries"><input type="hidden" name="csrf" value="{{$p.CSRF}}"><button class="second">Update the grocery list</button></form>
</div>
<p class="hint">{{if $p.Future}}A new draft keeps the meals you chose and what was asked for. {{end}}Updating the list leaves alone what you changed, ticked or deleted.</p>
{{if .ToBuy}}<p class="hint">These meals take about {{.ToBuy}} different things to buy, besides what to check at home.</p>{{end}}
</section>
{{end}}

{{if .CanChange}}
<section id="versions">
<h2>Simpler and premade versions</h2>
{{if .Writing}}<p class="notice" role="status">The model is writing them. It takes a minute or two for each recipe; this page reloads by itself.</p>
{{else}}
{{if .WritingEnded}}<p role="status">{{.WritingEnded}}</p>{{end}}
{{if .View}}{{if .View.Offered}}<p>{{.View.Offered}} to look at: follow the links beside the meals.</p>{{end}}{{end}}
<form method="post" action="/week/{{.Week}}/versions"><input type="hidden" name="csrf" value="{{.CSRF}}"><button class="second"{{if .Drafting}} disabled{{end}}>Look for versions</button></form>
{{end}}
<p class="hint">Simpler: fewer and cheaper things to buy, the same flavours. Premade: starts from a ready-made product, for weeknights. You compare each with the recipe first, and the recipe itself never changes.</p>
</section>
<section id="change">
<h2>Change this week</h2>
{{if .ChangeError}}<p class="error" role="alert">{{.ChangeError}}</p>{{end}}
{{if .Changing}}<p class="notice" role="status">Looking for something that fits. It can take a few minutes; this page reloads by itself.</p>
{{else}}
{{with .Offer}}
<div class="offer">
  <p class="hint">You asked: {{.Ask}}</p>
  {{if .Changes}}
  <ul>{{range .Changes}}<li><b>{{.Meal}}: {{.To}}</b>{{if .Minutes}} <span class="hint">{{.Minutes}} min</span>{{end}}<div class="about">instead of {{.From}}</div></li>{{end}}</ul>
  {{if .Say}}<p>{{.Say}}</p>{{end}}
  <form method="post" action="/week/{{$p.Week}}/change/answer" class="row">
    <input type="hidden" name="csrf" value="{{$p.CSRF}}"><input type="hidden" name="offer" value="{{.ID}}">
    <button name="answer" value="yes">Make this change</button>
    <button name="answer" value="no" class="second">No, leave it</button>
  </form>
  {{else}}<p><b>Nothing to change yet.</b> {{if .Say}}{{.Say}}{{else}}Try asking in other words.{{end}}</p>{{end}}
</div>
{{end}}
<form method="post" action="/week/{{.Week}}/change" class="ask">
  <input type="hidden" name="csrf" value="{{.CSRF}}">
  <label>{{if .Offer}}Something else, or an answer{{else}}Say what should be different{{end}} <input name="text" maxlength="200" required placeholder="Something quick on Tuesday, we're out of rice"></label>
  <button class="second"{{if .Drafting}} disabled{{end}}>Suggest a change</button>
</form>
<p class="hint">Nothing changes until you accept it.</p>
{{end}}
</section>
{{end}}
<section>
<h2>Ask for something</h2>
<form method="post" action="/requests" class="ask">
  <input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="week" value="{{.Week}}">
  <label>For the next plan <input name="text" maxlength="200" required placeholder="Tacos on Friday, use up the spinach, out on Tuesday"></label>
  <button class="second">Add request</button>
</form>
</section>
{{end}}`

const choicesHTML = `{{define "body"}}
{{$p := .}}
<p><a href="/week/{{.Week}}">← Back to the week</a></p>
<h1>{{.Title}}</h1>
<section>
<h2>Best fits</h2>
<p class="hint">Ranked by your targets, what else is planned that week, time, and what you ate lately.</p>
{{template "list" listOf $p .Best}}
</section>
{{if .Rest}}<section><details><summary>All other recipes ({{len .Rest}})</summary>{{template "list" listOf $p .Rest}}</details></section>{{end}}
{{with .PrepOf}}<section>
<h2>Start ahead</h2>
<p><a href="/prep/{{.}}?week={{$p.Week}}">What {{$p.PrepName}} needs before the cooking</a>: soaking, marinating and the like, with a reminder.</p>
</section>{{end}}
{{if .CanChange}}<section>
<h2>The same dish, made easier</h2>
<div class="row">
<form method="post" action="/week/{{.Week}}/versions"><input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="slot" value="{{.Slot}}"><button class="second" name="kind" value="simpler">Write a simpler version</button></form>
<form method="post" action="/week/{{.Week}}/versions"><input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="slot" value="{{.Slot}}"><button class="second" name="kind" value="premade">Write a premade version</button></form>
</div>
<p class="hint">The model writes it in a few minutes, for you to look over first.</p>
</section>{{end}}
<section>
<h2>No cooking</h2>
<form method="post" action="/week/{{.Week}}/{{.Slot}}" class="ask">
  <input type="hidden" name="csrf" value="{{.CSRF}}">
  <label>What happens instead <input name="title" maxlength="80" value="Eating out" required></label>
  <button class="second">Use this</button>
</form>
</section>
{{end}}
{{define "list"}}{{$p := .Page}}
<ul class="choices">
{{range .List}}
<li><form method="post" action="/week/{{$p.Week}}/{{$p.Slot}}">
  <input type="hidden" name="csrf" value="{{$p.CSRF}}"><input type="hidden" name="recipe" value="{{.ID}}">
  <div><b>{{.Name}}</b>{{if .New}} <span class="tag">New</span>{{end}}
    <div class="about">{{if .Minutes}}<span>{{.Minutes}} min</span>{{end}}{{if .About}}<span>{{.About}}</span>{{end}}{{if .Disliked}}<span class="over">you didn't like it</span>{{end}}{{if .KeptOut}}<span class="over"><b>{{.KeptOut}}</b></span>{{end}}{{range .Rather}}<span>has {{.}}</span>{{end}}{{if .InWeek}}<span class="over">already in this week</span>{{end}}{{if .DaysAgo}}<span>eaten {{.DaysAgo}} days before</span>{{end}}{{if .Ahead}}<span>start it {{.Ahead}}</span>{{end}}</div></div>
  <button class="small" aria-label="Use {{.Name}}">Use</button>
</form></li>
{{else}}<li class="hint">No main courses in Mealie yet.</li>
{{end}}
</ul>
{{end}}`

const versionHTML = `{{define "body"}}
{{$p := .}}
<p><a href="/week/{{.Week}}">← Back to the week</a></p>
{{with .Rewrite}}
<h1>{{.Name}}: {{.Kind}} version</h1>
<section>
<p>{{if .Meal}}For {{.Meal}}. {{end}}{{.Minutes}} min{{if .WasMin}} instead of {{.WasMin}}{{end}}{{if gt .Fewer 0}}, and {{.Fewer}} fewer thing{{if gt .Fewer 1}}s{{end}} to buy that week{{end}}.{{if .Cost}} About {{.Cost}} at your shop, instead of {{.CostWas}}.{{end}}</p>
{{range .Warn}}<p class="error kept">{{.}}</p>{{end}}{{if .Labels}}<p class="notice">{{.Labels}}</p>{{end}}
{{if .Brings}}<p class="over"><b>Not in the recipe, but in this version, going by the names: {{range $i, $b := .Brings}}{{if $i}}, {{end}}{{$b}}{{end}}.</b></p>{{end}}
{{if eq .Kind "premade"}}<p class="hint">What is in a ready-made product differs by brand: read its label, for the ingredients and for the salt.</p>{{end}}
<h2>What keeps the flavour</h2>
<ul>{{range .Flavours}}<li>{{.What}}: {{.From}}</li>{{end}}</ul>
{{if .Swaps}}<h2>What the model changed</h2>
<ul class="swaps">{{range .Swaps}}<li><b>{{.From}} → {{.To}}</b><div class="about">{{.Why}}</div></li>{{end}}</ul>{{end}}
</section>
<div class="sides">
<section><h2>The recipe</h2>
<ul>{{range .Before}}<li{{if .Changed}} class="gone"{{end}}>{{.Text}}{{if .Changed}} <span class="hint">(left out)</span>{{end}}</li>{{end}}</ul>
<ol>{{range .StepsBefore}}<li>{{.}}</li>{{end}}</ol>
</section>
<section><h2>This version</h2>
<ul>{{range .After}}<li{{if .Changed}} class="fresh"{{end}}>{{.Text}}{{if .Premade}} <span class="tag">Premade</span>{{else if .Changed}} <span class="hint">(changed)</span>{{end}}</li>{{end}}</ul>
<ol>{{range .Steps}}<li>{{.}}</li>{{end}}</ol>
</section>
</div>
<section>
{{if ne .State "offered"}}<p>You {{.State}} this one.</p>
{{else if .Stale}}<p>The recipe or the plan has changed since this was written, so it can't be used. Ask for a new one from the meal's page.</p>
{{else}}
<p>A model wrote this version and nobody has cooked it yet: read it through, above all the amounts and the cooking times.</p>
<form method="post" action="/version/{{.ID}}" class="row">
  <input type="hidden" name="csrf" value="{{$p.CSRF}}">
  <button name="answer" value="yes">Use this version</button>
  <button name="answer" value="no" class="second">No, keep the recipe</button>
</form>
<p class="hint">Using it saves it in Mealie as a recipe of its own, beside the original, and plans it for this meal.</p>
{{end}}
</section>
{{end}}
{{end}}`

const prepHTML = `{{define "body"}}
{{if .Week}}<p><a href="/week/{{.Week}}">← Back to the week</a></p>{{end}}
{{with .Prep}}
<h1>{{.Name}}: start ahead</h1>
<section>
<p>{{if eq .By "person"}}Somebody here wrote this down.{{else if eq .By "model"}}The model read this in the recipe.{{else}}This was found by the words of the recipe.{{end}} Correct it if it's wrong: it counts every time this is planned.</p>
<form method="post" action="/prep/{{.RecipeID}}">
  <input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="week" value="{{$.Week}}">
  {{range $.PrepRows}}<div class="row"><label class="wide">What to do <input name="what" maxlength="100" value="{{.What}}"></label>
  <label>Hours it waits <input name="hours" type="number" min="0" max="72" step="any" value="{{.Hours}}"></label></div>{{end}}
  <p class="hint">In the order you do them. Leave a line empty to remove it.</p>
  <button>Save</button>
</form>
{{if eq .By "person"}}<form method="post" action="/prep/{{.RecipeID}}"><input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="week" value="{{$.Week}}"><p><button class="second" name="reset" value="yes">Go by the recipe again</button></p></form>{{end}}
</section>
{{end}}
{{end}}`

const cookHTML = `{{define "body"}}
{{with .Cook}}
<div id="cook" data-key="{{.Date}}/{{.Meal}}/{{.RecipeID}}"{{if .Embedded}} data-embedded{{end}}>
<div class="cooktop">
<div class="cookhead">
  <a class="close" href="{{if .Embedded}}{{.Here}}{{else}}{{.Back}}{{end}}" aria-label="Close">✕</a>
  <div><h1>{{.Name}}</h1><p class="hint">{{.Serves}}{{if .Swaps}} · changed this time{{end}}</p></div>
</div>
<div id="timers" aria-live="polite"></div>
<p class="error" id="trouble" role="alert" hidden></p>
</div>
<p class="hint" id="dims" hidden>The screen can't be kept on here. Timers only sound while it is on.</p>

<section id="things">
<h2>Ingredients</h2>
{{if .Outdated}}<p class="notice">The recipe was changed since you swapped something, so this is the recipe again.</p>{{end}}
{{range .Warn}}<p class="error kept">{{.}}</p>{{end}}{{if .Labels}}<p class="notice">{{.Labels}}</p>{{end}}{{if .Rather}}<p class="hint">{{range .Rather}}{{.}} {{end}}</p>{{end}}
{{if .Swaps}}<div class="offer"><p><b>Changed for this time only</b></p>
<ul>{{range .Swaps}}<li>{{.Say}}</li>{{end}}</ul>
<div class="row"><form method="post" action="{{$.Cook.Here}}" data-live>{{template "cookform" $}}<button class="second small" name="do" value="undo">Undo the last change</button></form></div>
{{if .SavedID}}<p>Saved as {{if .Embedded}}{{.SavedName}}{{else}}<a href="/recipe/{{.SavedID}}">{{.SavedName}}</a>{{end}}.</p>
{{else}}<details><summary>Save as my version</summary><form method="post" action="{{$.Cook.Here}}" data-live class="ask">{{template "cookform" $}}
<label>Its name <input name="name" maxlength="120" value="{{.SaveAs}}" required></label><button class="small" name="do" value="save">Save</button></form>
<p class="hint">It becomes a recipe of its own beside this one, which stays as it is.</p></details>{{end}}
</div>{{end}}
<ul class="things">
{{range .Lines}}{{if .Title}}<li class="heading">{{.Title}}</li>{{end}}
<li><label class="check"><input type="checkbox" data-tick="{{.Text}}"> <span{{if .New}} class="fresh"{{end}}>{{.Text}}</span></label>
{{if and .Food $.CanChange}}<form method="post" action="{{$.Cook.Here}}" data-live data-ask>{{template "cookform" $}}<input type="hidden" name="text" value="I don't have {{.Food}}. What can I use instead?"><button class="link" name="do" value="ask" aria-label="I don't have {{.Food}}">Don't have it</button></form>{{end}}</li>
{{else}}<li>This recipe has no ingredients written down.</li>{{end}}
</ul>
</section>

<section id="steps">
<h2>Steps</h2>
{{if .Scaled}}<p class="hint">Amounts written in the steps are for the recipe as it is. Go by the ones under each step: they're for this meal.</p>{{end}}
{{$n := len .Steps}}
{{range .Steps}}<article class="step" data-step="{{.N}}">
<div class="stephead"><h3>{{.N}} <span class="hint">of {{$n}}</span>{{if .Title}} · {{.Title}}{{end}}</h3><label class="check" hidden><input type="checkbox" data-done="{{.N}}" aria-label="Step {{.N}} is done"> Done</label></div>
<p class="do">{{.Text}}</p>
{{if .Timers}}<p class="timers">{{range .Timers}}<button type="button" class="second" data-timer="{{.Seconds}}" data-label="{{.Label}}" hidden>⏱ {{.Label}}</button> {{end}}</p>{{end}}
{{if .Uses}}<ul class="uses">{{range .Uses}}<li>{{.}}</li>{{end}}</ul>{{end}}
</article>
{{else}}<p>This recipe has no steps written down.</p>{{end}}
</section>

<section id="ask"{{if .Waiting}} data-waiting{{end}}>
<div class="askhead"><h2>Ask while you cook</h2><button type="button" class="second small" id="shut" hidden>Close</button></div>
<div id="chat">
{{range $i, $t := .Chat}}<div class="turn{{if .You}} you{{else}} said{{end}}{{if .Failed}} failed{{end}}"><p>{{.Text}}</p>
{{with .Offer}}<div class="offer"><ul>{{range .Swaps}}<li><b>{{.Say}}</b>{{if .Why}}<div class="hint">{{.Why}}</div>{{end}}</li>{{end}}</ul>
{{if .Brings}}<p class="over"><b>Not in the recipe, but in this, going by the names: {{range $k, $b := .Brings}}{{if $k}}, {{end}}{{$b}}{{end}}.</b></p>{{end}}
{{if eq .State "offered"}}<form method="post" action="{{$.Cook.Here}}" data-live class="row">{{template "cookform" $}}<input type="hidden" name="turn" value="{{$i}}">
<button name="do" value="use">Use it</button><button class="second" name="do" value="decline">No</button></form>
{{else if eq .State "used"}}<p class="hint">Worked in, for this time. The steps are changed too.</p>
{{else if eq .State "stale"}}<p class="hint">Something else was changed since. Ask again if you want this.</p>
{{else}}<p class="hint">Not used.</p>{{end}}</div>{{end}}
</div>{{end}}
{{if .Waiting}}<div class="turn"><p class="thinking" role="status">Thinking…</p></div>
{{else if not .Chat}}<p class="hint">Something missing, or not sure it's done? Ask. A swap changes the ingredients and the steps for this time, once you say so.</p>{{end}}
</div>
{{if $.CanChange}}<form method="post" action="{{.Here}}" data-live class="ask" id="askform">{{template "cookform" $}}
<label>Your question <input name="text" maxlength="400" required autocomplete="off" enterkeyhint="send" placeholder="I forgot the lentils"></label>
<button name="do" value="ask"{{if .Waiting}} disabled{{end}}>Ask</button></form>
<p class="hint">A model answers, and it can be wrong: go by your own eyes and thermometer, and by the label for allergies.</p>
{{else}}<p class="hint">Asking needs a model, and none is set up here.</p>{{end}}
</section>

{{if .Warm}}<form method="post" action="{{if .Embedded}}{{.Here}}/here{{else}}/cook{{end}}" id="here" hidden><input type="hidden" name="csrf" value="{{$.CSRF}}"></form>{{end}}
<button type="button" id="bubble" aria-controls="ask" aria-expanded="false" hidden><span aria-hidden="true">💬</span> Ask</button>
</div>
{{end}}
{{end}}
{{define "cookform"}}<input type="hidden" name="csrf" value="{{.CSRF}}"><input type="hidden" name="recipe" value="{{.Cook.RecipeID}}"><input type="hidden" name="step" value="0">{{end}}`

const recipesHTML = `{{define "body"}}
<h1>Recipes</h1>
<form method="get" action="/recipes" class="ask" role="search">
  <label>Name, ingredient or tag <input type="search" name="q" value="{{.Query}}" maxlength="100" enterkeyhint="search"></label>
  <button>Search</button>
</form>
{{if .Query}}<p class="hint">{{len .Cards}} found. <a href="/recipes">Show all</a></p>{{end}}
<ul class="cards">
{{range .Cards}}<li><a href="/recipe/{{.ID}}">{{if .Image}}<img src="/picture/{{.ID}}?v={{.Image}}" alt="" loading="lazy" width="320" height="200">{{else}}<span class="noimg" aria-hidden="true">🍽</span>{{end}}
<b>{{.Name}}</b><span class="hint">{{if .Minutes}}{{.Minutes}} min{{end}}{{if .New}} <span class="tag">New</span>{{end}}{{if .KeptOut}} <span class="over">not planned: {{.KeptOut}}</span>{{end}}</span></a></li>
{{end}}</ul>
{{if and (not .Cards) (not .Error)}}<p>{{if .Query}}Nothing has all of those words.{{else}}There are no recipes yet.{{end}}</p>{{end}}
<section>
<h2>Add a recipe from the web</h2>
<form method="post" action="/recipes" class="ask"><input type="hidden" name="csrf" value="{{.CSRF}}">
  <label>The page's address <input type="url" name="url" maxlength="2000" required placeholder="https://"></label>
  <button class="second">Add it</button>
</form>
<p class="hint">It takes up to a minute. Mealie reads the page, and the planner can plan it from then on.</p>
</section>
{{end}}`

const recipeHTML = `{{define "body"}}
{{$p := .}}
<p><a href="/recipes">← All recipes</a></p>
{{with .Recipe}}
{{if .Image}}<img class="hero" src="/picture/{{.ID}}?v={{.Image}}&amp;large=1" alt="">{{end}}
<h1>{{.Name}}</h1>
<p class="about">{{if .Minutes}}<span>{{.Minutes}} min</span>{{end}}{{if .Servings}}<span>serves {{.Servings}}</span>{{end}}{{range .Facts}}<span>{{.}}</span>{{end}}{{if .Facts}}<span>per serving</span>{{end}}</p>
{{range .Warn}}<p class="error kept">{{.}}</p>{{end}}{{if .Labels}}<p class="notice">{{.Labels}}</p>{{end}}{{if .Rather}}<p class="hint">{{range .Rather}}{{.}} {{end}}</p>{{end}}
<section class="row">
<form method="post" action="/cook/recipe/{{.ID}}" class="row"><input type="hidden" name="csrf" value="{{$p.CSRF}}"><input type="hidden" name="do" value="serves">
<label>Cook it now, for <input type="number" name="serves" min="1" max="50" value="{{$p.Settings.Servings}}" required></label><button>Cook</button></form>
{{if .Main}}<form method="post" action="/recipe/{{.ID}}" class="row"><input type="hidden" name="csrf" value="{{$p.CSRF}}">
<label>Plan it for <select name="when" required><option value="">Choose a meal</option>{{range .Plan}}<option value="{{.Week}}/{{.Slot}}">{{.Label}}</option>{{end}}</select></label><button class="second">Plan it</button></form>{{end}}
</section>
<div class="sides">
<section><h2>Ingredients</h2><ul>{{range .Lines}}{{if .Title}}<li class="heading"><b>{{.Title}}</b></li>{{end}}<li>{{.Text}}</li>{{end}}</ul></section>
<section><h2>Steps</h2><ol>{{range .Steps}}<li>{{if .Title}}<b>{{.Title}}</b><br>{{end}}{{.Text}}</li>{{end}}</ol></section>
</div>
{{if .Notes}}<section><h2>Notes</h2>{{range .Notes}}<p>{{if .Title}}<b>{{.Title}}</b> {{end}}{{.Text}}</p>{{end}}</section>{{end}}
{{if .About}}<section><h2>About</h2><p>{{.About}}</p></section>{{end}}
<section>
<h2>Change it</h2>
<p><a href="/recipe/{{.ID}}/edit">Edit the recipe</a> · <a href="/prep/{{.ID}}">What to start ahead</a>{{if .Source}} · <a href="{{.Source}}" target="_blank" rel="noopener noreferrer">Where it's from</a>{{end}}{{if $p.MealieLink}} · <a href="{{recipe $p.MealieLink .Slug}}" target="_blank" rel="noopener noreferrer">Open in Mealie</a>{{end}}</p>
{{if .CanUndo}}<form method="post" action="/recipe/{{.ID}}/edit"><input type="hidden" name="csrf" value="{{$p.CSRF}}"><button class="second small" name="undo" value="yes">Undo the last edit</button></form>{{end}}
</section>
{{end}}
{{end}}`

const editHTML = `{{define "body"}}
{{with .Text}}
<p><a href="/recipe/{{.ID}}">← Back to the recipe</a></p>
<h1>Edit {{.Name}}</h1>
<p>This changes the recipe for good, for everyone. To change it for one evening only, ask while you cook.</p>
<form method="post" action="/recipe/{{.ID}}/edit">
<input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="rev" value="{{.Rev}}">
<section>
<label>Name <input name="name" maxlength="200" value="{{.Name}}" required></label>
<div class="row"><label>Serves <input name="servings" inputmode="decimal" value="{{.Servings}}"></label>
<label>Minutes in all <input name="minutes" type="number" min="1" max="5000" value="{{.Minutes}}"></label></div>
<label>Ingredients, one on each line <textarea name="ingredients" rows="14" required>{{.Ingredients}}</textarea></label>
<p class="hint">Write one as in a cookbook: "2 cups red lentils, rinsed". Mealie reads the amount and the food from the lines you change. A line that starts with # is a heading.</p>
<label>Steps, with an empty line between them <textarea name="steps" rows="18" required>{{.Steps}}</textarea></label>
</section>
<button>Save for good</button>
</form>
{{end}}
{{end}}`

const settingsHTML = `{{define "body"}}
<h1>Settings</h1>
{{with .Settings}}
<form method="post" action="/settings">
<input type="hidden" name="csrf" value="{{$.CSRF}}"><input type="hidden" name="rev" value="{{$.Rev}}">
<section>
<h2>Meals</h2>
<div class="row">
  <label>Servings per meal, for everyone <input type="number" name="servings" min="1" max="20" value="{{.Servings}}" required></label>
  <label>Minutes, Wednesday <input type="number" name="weeknight_min" min="0" max="600" value="{{.WeeknightMin}}" required></label>
  <label>Minutes, other weekdays <input type="number" name="reheat_min" min="0" max="600" value="{{.ReheatMin}}" required></label>
</div>
<p class="hint">Dinners from Sunday to Thursday are doubled, for lunch the next day. The time limits are soft; 0 is no limit.</p>
<div class="row">
  <label>Lunch is at <input type="time" name="lunch_at" value="{{.LunchAt}}" required></label>
  <label>Dinner is at <input type="time" name="dinner_at" value="{{.DinnerAt}}" required></label>
  <label>No need to shop before, on Saturday <input type="time" name="shop_by" value="{{.ShopBy}}" required></label>
</div>
<p class="hint">What has to soak or marinate is counted back from these, with a notification when it's time. Meals that would have to be started before the shopping are avoided.</p>
<label>Weekly targets <input name="targets" value="{{.Targets}}" placeholder="fish>=2 dinners, red_meat<=1"></label>
<label>Prefer <input name="prefer" value="{{.Prefer}}" placeholder="vegetables, whole_grain"></label>
<label>Avoid <input name="avoid" value="{{.Avoid}}" placeholder="processed_meat"></label>
<p class="hint">Words to use: {{features}}.</p>
<label>Anything else the model should know <textarea name="note" rows="3" maxlength="600">{{.Note}}</textarea></label>
</section>
<section>
<h2>Foods to keep out</h2>
<label>Allergies: never planned or suggested, with a warning to read labels <input name="allergies" value="{{.Allergies}}" maxlength="400" placeholder="peanut, shellfish"></label>
<label>Don't use: never planned or suggested <input name="keep_out" value="{{.KeepOut}}" maxlength="400" placeholder="tofu, mushroom"></label>
<label>Prefer to avoid: still allowed, but other meals and swaps come first <input name="prefer_not" value="{{.PreferNot}}" maxlength="400" placeholder="gluten"></label>
<p class="hint">Foods, or groups such as milk, gluten, egg, fish, shellfish, peanut, tree nut, soy, sesame, pork or meat, with a comma between them. You can still plan any recipe yourself.</p>
{{if $.Foods}}<details open><summary>What these words cover</summary><ul>{{range $.Foods}}<li><b>{{.Word}}</b> ({{.How}}): {{.Means}}.</li>{{end}}</ul></details>{{end}}
<p class="hint">The planner only goes by the names of ingredients, so it can miss something. It never makes a recipe safe for an allergy: read the labels.</p>
</section>
<section>
<h2>Groceries</h2>
<label>A short grocery list matters
  <select name="fewer_items">{{range $n, $l := levels}}<option value="{{$n}}"{{if eq $n $.Settings.FewerItems}} selected{{end}}>{{$l}}</option>{{end}}</select></label>
<p class="hint">The more it matters, the more the plan favours meals that share ingredients over a wider choice.</p>
<label>Never on the list <input name="never_buy" value="{{.NeverBuy}}" placeholder="salt, black pepper"></label>
<label class="check"><input type="checkbox" name="versions" value="yes"{{if .Versions}} checked{{end}}> After a draft, have the model write simpler and premade versions to look at</label>
</section>
<section>
<h2>New recipes</h2>
<label>At most this many a week (0 = none) <input type="number" name="max_suggestions" min="0" max="5" value="{{.MaxSuggestions}}" required></label>
<label>Recipe sites' RSS feeds, one per line <textarea name="feeds" rows="5" spellcheck="false">{{.Feeds}}</textarea></label>
<p class="hint">New ones are imported into Mealie and marked "New" in the plan. Leave one in and it stays; change it for another and it isn't planned again.</p>
</section>
<button>Save</button>
</form>
{{end}}
{{with .Calendar}}{{if .Offered}}<section>
<h2>Google Calendar</h2>
{{if .SignedOut}}<p class="error">Google has signed the planner out. Connect it again.</p>{{end}}
{{if and .Connected (not .SignedOut)}}<p>Connected by {{.By}}. What to start ahead goes in a calendar called "Meal prep", with an alert at that moment.</p>
<form method="post" action="/calendar"><input type="hidden" name="csrf" value="{{$.CSRF}}">
  <button class="second" name="do" value="test">Try an alert</button> <button class="second" name="do" value="disconnect">Disconnect</button></form>
<p class="hint">Share the calendar in Google with anyone else who cooks; they set their own alerts for it.</p>
{{else}}<p>Put what has to be started ahead in a calendar of its own, with an alert at that moment.</p>
<p><a href="/calendar/connect">Connect Google Calendar</a></p>
<p class="hint">The planner can only use calendars made by its own Google app. It can't see your other calendars.</p>{{end}}
</section>{{end}}{{end}}
<section>
<h2>Password</h2>
<form method="post" action="/settings/password" class="narrow">
  <input type="hidden" name="csrf" value="{{.CSRF}}">
  <input type="hidden" name="username" value="{{.Person}}" autocomplete="username">
  <label>Current password <input name="current" type="password" autocomplete="current-password" required></label>
  <label>New password (12 or more characters) <input name="new" type="password" autocomplete="new-password" minlength="12" required></label>
  <label>New password again <input name="again" type="password" autocomplete="new-password" minlength="12" required></label>
  <button class="second">Change password</button>
</form>
<p class="hint">Changing it signs you out everywhere else.</p>
</section>
<p class="hint">meal-planner {{.Version}}</p>
{{end}}`

const css = `:root { color-scheme: light dark; --fg: #1d211c; --bg: #f5f6f2; --card: #fff; --dim: #61685e;
  --line: #d9ddd3; --accent: #2f6f3e; --on: #fff; --warn: #9a5b00; --bad: #c2313a; }
@media (prefers-color-scheme: dark) { :root { --fg: #eaeee7; --bg: #121411; --card: #1b1e1a; --dim: #9fa79b;
  --line: #30352e; --accent: #7cc48c; --on: #10200f; --warn: #e6b04f; --bad: #ff7f86; } }
* { box-sizing: border-box; }
body { margin: 0; font: 16px/1.45 system-ui, -apple-system, "Segoe UI", sans-serif; color: var(--fg); background: var(--bg); overflow-wrap: anywhere; }
header { display: flex; align-items: center; justify-content: space-between; gap: 1rem; flex-wrap: wrap;
  padding: .75rem 1.25rem; border-bottom: 1px solid var(--line); background: var(--card); }
.brand { font-weight: 700; color: var(--fg); text-decoration: none; }
nav { display: flex; gap: 1rem; align-items: center; }
nav a { color: var(--fg); text-decoration: none; }
main { max-width: 64rem; margin: 0 auto; padding: 1rem 1rem 3rem; }
main a { color: var(--accent); }
a:focus-visible, button:focus-visible, input:focus-visible, textarea:focus-visible, select:focus-visible, summary:focus-visible { outline: 3px solid var(--accent); outline-offset: 2px; }
section { background: var(--card); border: 1px solid var(--line); border-radius: 12px; padding: .9rem 1.1rem; margin: 1rem 0; }
h1 { font-size: 1.35rem; margin: .4rem 0; } h2 { font-size: 1.05rem; margin: 0 0 .6rem; }
.weeknav { display: flex; align-items: center; justify-content: space-between; gap: .75rem; }
.weeknav h1 { text-align: center; } .weeknav a { white-space: nowrap; text-decoration: none; }
.days { display: grid; gap: .8rem; grid-template-columns: repeat(auto-fit, minmax(min(100%, 19rem), 1fr)); margin: 1rem 0; }
.day { margin: 0; } .day h2 span { color: var(--dim); font-weight: 400; }
.day.today { border-color: var(--accent); box-shadow: inset 0 3px 0 var(--accent); }
.meal { padding: .55rem 0; border-top: 1px solid var(--line); }
.what { display: flex; align-items: baseline; gap: .5rem; }
.label { color: var(--dim); font-size: .85rem; flex: 0 0 3.2rem; }
.name { flex: 1; font-weight: 600; } a.name { color: var(--fg); }
.meal.note .name, .meal.open .name { font-weight: 400; color: var(--dim); }
.change { font-size: .9rem; padding: .2rem 0 .2rem .4rem; }
.about { color: var(--dim); font-size: .85rem; display: flex; flex-wrap: wrap; gap: .1rem .8rem; }
.meal .about { margin-left: 3.7rem; } .why { flex-basis: 100%; }
.over { color: var(--warn); } .kept { margin: .5rem 0; }
.tag { font-size: .75rem; font-weight: 600; color: var(--on); background: var(--accent); border-radius: 6px; padding: .05rem .4rem; }
.ahead { font-size: .9rem; margin-bottom: .6rem; } .ahead summary { font-weight: 600; cursor: pointer; } .ahead ul { margin: .3rem 0; padding-left: 1.1rem; }
.targets { list-style: none; padding: 0; margin: 0; } .targets li { padding: .15rem 0; }
.mark { display: inline-block; width: 1.2rem; font-weight: 700; } .ok .mark { color: var(--accent); } .miss .mark { color: var(--warn); }
.start { color: var(--fg); } .choices button { flex: none; } .row label.wide { flex: 3 1 14rem; }
.choices { list-style: none; padding: 0; margin: 0; } .choices li { border-top: 1px solid var(--line); padding: .55rem 0; }
.choices form { display: flex; justify-content: space-between; align-items: center; gap: 1rem; }
details > summary { cursor: pointer; }
label { display: block; margin: .6rem 0; color: var(--dim); font-size: .9rem; }
input, textarea, select { font: inherit; color: var(--fg); background: var(--bg); border: 1px solid var(--line); border-radius: 8px; padding: .5rem .6rem; width: 100%; margin-top: .25rem; }
button { font: inherit; border: 1px solid var(--accent); border-radius: 8px; padding: .5rem .9rem; background: var(--accent); color: var(--on); cursor: pointer; }
button.second { background: transparent; color: var(--accent); } button.small { padding: .4rem .9rem; font-size: .9rem; }
button.link { background: none; border: 0; color: var(--dim); padding: 0; } button[disabled] { opacity: .5; cursor: default; }
form.inline { display: inline; }
.row { display: flex; gap: .75rem; align-items: end; flex-wrap: wrap; } .row label { flex: 1 1 10rem; margin: .3rem 0; }
.ask { display: flex; gap: .75rem; align-items: end; flex-wrap: wrap; } .ask label { flex: 1 1 16rem; margin: 0; }
.offer { border-left: 3px solid var(--accent); padding-left: .8rem; margin-bottom: .8rem; } .offer ul { list-style: none; padding: 0; margin: .4rem 0; } .offer li { padding: .25rem 0; }
.sides { display: grid; gap: 0 .8rem; grid-template-columns: repeat(auto-fit, minmax(min(100%, 20rem), 1fr)); }
.sides ul, .sides ol, .swaps { padding-left: 1.2rem; } .sides li { padding: .15rem 0; } .gone { color: var(--dim); } .fresh { font-weight: 600; }
label.check { display: flex; gap: .5rem; align-items: baseline; } label.check input { width: auto; margin: 0; }
.narrow { max-width: 26rem; }
.notice, .error { border-radius: 10px; padding: .6rem .9rem; border: 1px solid; }
.notice { border-color: var(--accent); } .error { border-color: var(--bad); color: var(--bad); }
.hint { color: var(--dim); font-size: .88rem; }
code { font-family: ui-monospace, Menlo, Consolas, monospace; font-size: .9em; }
.cards { list-style: none; padding: 0; margin: 1rem 0; display: grid; gap: .8rem; grid-template-columns: repeat(auto-fill, minmax(min(46%, 11rem), 1fr)); }
.cards a { display: block; height: 100%; background: var(--card); border: 1px solid var(--line); border-radius: 12px; overflow: hidden; color: var(--fg); text-decoration: none; }
.cards img, .cards .noimg { display: block; width: 100%; height: auto; aspect-ratio: 8/5; object-fit: cover; background: var(--line); } .cards .noimg { text-align: center; font-size: 2.5rem; padding-top: 12%; }
.cards b, .cards a > .hint { display: block; padding: .5rem .7rem 0; line-height: 1.25; } .cards a > .hint { padding: .1rem .7rem .6rem; }
.hero { display: block; width: 100%; max-height: 20rem; object-fit: cover; border-radius: 12px; } section.row { justify-content: space-between; } section.row form { flex: 1 1 18rem; }
.sides .heading { list-style: none; margin: .5rem 0 0 -1.2rem; } .sides ol li { padding: .35rem 0; }
[hidden] { display: none !important; }
.cooking > header { display: none; } .cooking main { max-width: 44rem; padding-bottom: 7rem; }
.cookhead { display: flex; gap: .8rem; align-items: center; } .cookhead h1, .cookhead p { margin: 0; }
.close { flex: none; width: 3rem; height: 3rem; line-height: 3rem; text-align: center; border-radius: 50%; background: var(--card); border: 1px solid var(--line); text-decoration: none; font-size: 1.2rem; }
.cooktop { position: sticky; top: 0; z-index: 2; background: var(--bg); padding: .5rem 0; margin-top: -.5rem; }
.things { list-style: none; padding: 0; margin: 0; font-size: 1.1rem; } .things li { display: flex; align-items: center; gap: .6rem; border-top: 1px solid var(--line); }
.things .heading { font-weight: 700; padding: .9rem 0 .4rem; border: 0; }
.things label { flex: 1; margin: 0; padding: .7rem 0; color: var(--fg); font-size: inherit; align-items: center; } .things input { width: 1.4rem !important; height: 1.4rem; flex: none; }
.things input:checked + span { color: var(--dim); text-decoration: line-through; } .things button.link { font-size: .85rem; padding: .8rem 0; white-space: nowrap; text-decoration: underline; }
.step { border-top: 1px solid var(--line); padding: .8rem 0; } .step h3 { margin: 0; font-size: 1.05rem; color: var(--accent); }
.do { font-size: 1.45rem; line-height: 1.45; margin: .5rem 0 1rem; } .timers button { min-height: 3rem; font-size: 1.1rem; margin: 0 .4rem .4rem 0; }
.uses { list-style: none; margin: 0; padding: .6rem .9rem; border-radius: 10px; background: var(--bg); font-size: 1.1rem; } .uses li { padding: .2rem 0; }
.step { scroll-margin-top: 6rem; } .stephead { display: flex; justify-content: space-between; align-items: center; gap: .8rem; } .stephead label { margin: 0; min-height: 3rem; padding: 0 .2rem; align-items: center; font-size: 1.05rem; } .stephead input { width: 1.5rem !important; height: 1.5rem; }
.step.over { opacity: .5; } .step.over .do { font-size: 1.1rem; }
#bubble { position: fixed; z-index: 3; right: max(1rem, calc(50vw - 21rem)); bottom: calc(1rem + env(safe-area-inset-bottom)); min-height: 3.5rem; padding: 0 1.3rem; border-radius: 1.75rem; font-size: 1.15rem; box-shadow: 0 4px 16px rgba(0, 0, 0, .35); }
#bubble.news::after { content: ""; position: absolute; top: .1rem; right: .1rem; width: 1rem; height: 1rem; border-radius: 50%; background: var(--warn); border: 2px solid var(--bg); }
.askhead { display: flex; justify-content: space-between; align-items: center; } .askhead h2 { margin: 0; }
.scripted #ask { position: fixed; z-index: 4; right: max(0px, calc(50vw - 22rem)); bottom: 0; width: min(100%, 27rem); max-height: 80vh; max-height: 80dvh; margin: 0; display: flex; flex-direction: column; border-radius: 18px 18px 0 0; box-shadow: 0 -6px 30px rgba(0, 0, 0, .35); padding-bottom: calc(.8rem + env(safe-area-inset-bottom)); }
.scripted #chat { overflow-y: auto; overscroll-behavior: contain; min-height: 3rem; } .scripted #ask > .hint { margin: .5rem 0 0; font-size: .8rem; }
.turn { margin: .6rem 0; max-width: 92%; } .turn > p { margin: 0; padding: .6rem .9rem; border-radius: 14px; background: var(--bg); font-size: 1.12rem; }
.turn.you { margin-left: auto; width: fit-content; } .turn.you > p { background: var(--accent); color: var(--on); } .turn.failed > p { color: var(--bad); }
.turn .offer { margin: .5rem 0 0; } .turn .offer button { min-height: 3rem; } .thinking { color: var(--dim); }
#askform label { flex: 1 1 10rem; } #askform input { min-height: 3rem; } #askform button { min-height: 3rem; }
#timers div { display: flex; align-items: center; gap: .8rem; border: 1px solid var(--accent); border-radius: 10px; padding: .4rem .5rem .4rem .9rem; margin: .5rem 0; background: var(--card); font-size: 1.15rem; }
#timers b { font-variant-numeric: tabular-nums; font-size: 1.4rem; } #timers span { flex: 1; } #timers .done { background: var(--warn); color: var(--bg); border-color: var(--warn); } #timers .done button { background: var(--bg); color: var(--fg); }`

type listView struct {
	Page page
	List []planner.Choice
}
