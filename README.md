# meal-planner

Plans a household's week of dinners around batch cooking, with recipes from
[Mealie](https://mealie.io) and shared lists in [Vikunja](https://vikunja.io).

| When | What |
|---|---|
| Thu 17:00 | a notification asks for requests; it opens the shared list |
| Thu 23:00 | next week (Sunday to Saturday) is drafted into Mealie; a notification follows Friday at 07:00 |
| Fri | you change what you like, on the planner's page or in Mealie |
| Sat 01:00 | the groceries are put in Vikunja; a notification follows at 07:00 |

Requests are ordinary tasks in a Vikunja project called "Meal requests"
(`MEALS_REQUESTS_PROJECT`), shared with whoever eats: "tacos on Friday", "out on Tuesday",
"use up the spinach". After the draft, each says what became of it; used ones are ticked.

## The plan

Nine meals a week are cooked. Dinners from Sunday to Thursday are made double, for lunch
the next day; Saturday and Sunday lunch are their own recipes. Staples are cooked on Sunday
(for Sunday to Tuesday) and Wednesday (to Friday), so nothing is eaten more than three days
after it was cooked.

At least two dinners of each batch (Sunday to Tuesday, Wednesday to Friday), and all three
where possible, share a staple to cook once: a protein or a carb, such as chicken, lentils,
rice or potatoes. Fish is cooked fresh and doesn't count, so fish dinners share a carb.
"Cook ahead" lists what to make in one go, and for which days. It's a strong wish, not a
promise: what you plan or ask for comes first, and it takes recipes that have a staple in common.

- Only main courses from your Mealie count; a category such as Dessert or Side Dish keeps a
  recipe out. Start with nine or so. Until there are enough, meals repeat at most once and
  the rest stay open.
- Meals that share ingredients are preferred, above all fresh ones, so the grocery list
  stays short. How much that matters is a setting; the page says how many different things
  the week takes. It never makes a meal come back more often.
- The rules choose: not eaten lately, weekly targets ("fish>=2 dinners, red_meat<=1"),
  what to prefer and avoid, time on weeknights, shared staples. All are soft. What a recipe
  contains is guessed from its ingredients' names, so treat the targets as a guide, **not as
  allergy or medical advice**.
- With a model ([model-hub](https://github.com/shane-lockhoof07/model-hub)), it reads the
  requests and picks from a shortlist. The rules check its answer and have the last word.
  If it isn't there by 05:00, the rules do it alone.
- What you put in the plan, or changed in it, stays. Only the planner's own untouched
  entries are replaced by a new draft.

**Changing a week by asking.** With a model, the week's page has a box for requests such as
"something quick on Tuesday, we're out of rice". The model searches your recipes and tries
changes; one that breaks a rule (the day's minutes, a repeat, something to avoid, a weekly
target the week now meets) is refused, and it looks for another. You see what it proposes
and accept it, turn it down or ask for something else: nothing changes in Mealie before you
accept. Meals that trade places keep the amounts and notes you set on them. To plan something against the
rules, change the meal yourself. `MEALS_CHANGE_MODEL` picks a different model for this; it
must be able to call tools. Update the groceries afterwards if they are listed already.

**New recipes.** Give it recipe sites' RSS feeds and a number a week, and it has Mealie
import the best-fitting new posts, tagged `suggested` and marked "New". Leave one in the
plan and it's kept; swap it out and it isn't planned again (unless you take the tag off in
Mealie). Nothing is made up by a model.

## The page

The week with each meal's time and reason, swapping (ranked by what fits), cook-ahead
lists, targets, requests, a button to update the groceries, and the settings. Give each
person a password with `meal-planner password <name>`. Signing in needs HTTPS, for instance
Tailscale Serve; don't put it on the public internet.

For Home Assistant and the like, `GET /api/today` gives the week, tonight's dinner and the
number of open groceries, with a read-only token: see [docs/home-assistant.md](docs/home-assistant.md).

## The grocery list

Every recipe in next week's Mealie plan counts, times the scale set on the plan entry.
For leftovers, use a note instead of the recipe, or it's bought twice.

- The same food is added up across recipes, with volumes and weights combined, and
  amounts are rounded up. Each item's description says which meals it's for.
- Different names for the same food count as one ("jalapeño", "jalapeño pepper"; "scallion",
  "green onion"), and so do kitchen work and details that don't change what you buy ("yellow
  onions, diced"; "canned black beans"). Canned and fresh tomatoes, dried and fresh herbs, or
  dried and canned beans stay apart. The description shows a recipe's own wording. The names it
  knows are in [names.go](internal/grocery/names.go) and [same.go](internal/grocery/same.go); for others, merge the two foods in Mealie.
- Cooked amounts ("3 cups cooked rice") become what you buy, for common foods.
- Salt and pepper are never on it, nor is anything else you name in the settings.
- Items are in aisle order, by Mealie's food labels. Seasonings, oils, baking goods,
  small amounts of condiments and foods marked "on hand" in Mealie share one
  "Check at home" item, with a box to tick for each. Ticks stay when the list is updated.
  For foods without a label it goes by the name, for common ones.
- Lemon and lime juice are bought as fruit.
- Ingredient lines Mealie only has as text are split into amount and food first, with
  Mealie's own parser; this changes the recipe in Mealie. It can misread some, so look
  them over there. A line it can't split is copied as it is, at the end.

The page's button or `meal-planner groceries` does it now, for instance after changing the plan;
`--dry-run` only shows the list. It follows the plan, but leaves alone anything you
added, edited, ticked or deleted.

## Privacy

Notifications go through [ntfy](https://ntfy.sh), by default its public server. Each
person gets a long random topic, stored encrypted. Only general words and counts are
sent, never dish names or requests; those aren't logged either.

## Try it

A demo with made-up recipes: no Mealie, no Vikunja, no model, nothing sent anywhere.

```sh
docker compose -f compose.demo.yaml up --build
```

Open <http://localhost:8080> and sign in as `demo` / `demo-password`. It is gone after
`docker compose -f compose.demo.yaml down`.

## Run it

```sh
cp .env.example .env            # fill it in; each setting says how
docker compose up -d --build
```

Or on Kubernetes (built for a single-node k3s): `deploy/k8s/base`, with the Secrets from
`deploy/k8s/secrets.example.yaml`.

**Set it up**, inside the container (`docker compose exec meal-planner /meal-planner …`):

```sh
meal-planner vikunja-token      # asked for, hidden; checked, then stored sealed
meal-planner mealie-token       # the same; turns on the plan and the grocery list
meal-planner person-add alex
meal-planner ntfy-topic alex    # subscribe to it in the ntfy app; shown once
meal-planner ntfy-test alex
meal-planner password alex      # for the page
meal-planner model-hub-token    # only with model-hub
meal-planner plan               # optional: draft next week now
meal-planner status
```

The Vikunja token (Settings → API Tokens) needs, for projects: read all; for tasks: read
all, read one, create, update and delete. The Mealie token is made in your profile there.

All settings are listed at the top of [main.go](main.go).

## Develop

The database tests need a Postgres whose database name contains "test":

```sh
TEST_DATABASE_URL=postgres://ci:ci@localhost:5432/ci?sslmode=disable go test -p 1 ./...
```
