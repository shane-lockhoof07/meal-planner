# CLAUDE.md

Plans a household's week of dinners around batch cooking: recipes from Mealie, requests and
the grocery list in Vikunja, notifications through ntfy, an optional model through model-hub.
One Go binary with a small web page. Runs on a Raspberry Pi; the repo is public. `README.md`
describes the behaviour the household relies on: read it before changing what the planner does.

## Layout

- `main.go`: commands, the scheduler, and every setting (listed at the top).
- `internal/plan/`: the rules (targets, freshness, what a recipe contains).
- `internal/planner/`: drafting the week, asking the model, suggestions, groceries, the view,
  cooking (`cook*.go`).
- `internal/grocery/`: adding up ingredients; `names.go` lists names for the same food.
- `internal/mealie/`, `internal/vikunja/`, `internal/notify/` (ntfy), `internal/modelhub/`,
  `internal/kroger/` (aisles and prices):
  clients for the outside services.
- `internal/store/`: Postgres, with `migrations/NNN_name.sql` applied at start.
- `internal/demo/`: demo mode (`MEALS_DEMO=true`): made-up recipes, and stand-ins for Mealie and
  Vikunja in memory. A new call to either needs adding there.
- `internal/web/`: the page (server-rendered templates in `templates.go`), sign-in, rate limits.
  Pages work without JavaScript, and only cooking has any (`static/cook.js`).
- `deploy/k8s/base`: Kubernetes manifests.

## Rules that are easy to break

- **What the household put in the plan or the list stays.** A new draft replaces only the
  planner's own untouched entries; the grocery update leaves alone anything added, edited,
  ticked or deleted by a person. Keep that true for every change that writes to Mealie or
  Vikunja.
- **The rules have the last word.** A model only chooses from a shortlist and its answer is
  checked; with no model, or a late one, the rules plan alone. A model writes two things people cook
  from: another version of a recipe (`planner/versions.go`), and a swap while cooking
  (`planner/cookask.go`), which counts for that one time. Both are checked, shown as an offer, and
  used only when somebody accepts them. What is kept becomes a recipe of its own: a model never
  changes the original. Only a person does, on the recipe's edit page (`planner/recipes.go`), with undo.
- **Privacy:** notifications carry only general words and counts, never dish names or
  requests, and those are not logged either. ntfy topics and tokens are stored encrypted.
- **Targets are a guide, not allergy or medical advice.** Don't word anything as if it were.
- **Foods that are kept out** (`plan/keepout.go`, groups in `plan/foods.go`) count wherever a food is
  chosen or suggested: use `Kept` for a recipe and `FoodRules` for a food, never a check of your own.
  Nothing may say that a recipe is safe for an allergy, and what couldn't be checked is said.
- **Outside services fail.** Every call has a timeout and a clear message; a failed call
  never leaves half a plan or half a list.
- **Migrations add, never rename or drop** what the running version uses.
- No new dependencies unless the task needs one; say why in the PR.

## Checks (the same as CI)

`go mod verify`, `go vet ./...`, `gofmt -l .` (must print nothing), `go test -p 1 -race ./...`.
The database tests need `TEST_DATABASE_URL` (a database whose name contains "test") and skip
without it, so a green run without one has not tested the store. Tests use fakes for Mealie,
Vikunja, ntfy, model-hub and Kroger: never call the real services from a test.

A PR that changes the page gets before/after screenshots of the demo in a comment
(`.github/screenshots/`); a new page needs adding to `pages.json` there.

## Style

- Comments say why, in plain sentences. Small, focused changes: don't reformat or rename code
  the task doesn't touch.
- Use made-up recipes and names in tests, never the household's.
- PR descriptions: what changed, why, how it was tested, and anything you guessed.
