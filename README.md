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
  what to prefer and avoid, time on weeknights, shared staples. All are soft, except for
  foods you keep out (below). What a recipe
  contains is guessed from its ingredients' names, so treat the targets as a guide, **not as
  allergy or medical advice**.
- With a model ([model-hub](https://github.com/shane-lockhoof07/model-hub)), it reads the
  requests and picks from a shortlist. The rules check its answer and have the last word.
  If it isn't there by 05:00, the rules do it alone.
- What you put in the plan, or changed in it, stays. Only the planner's own untouched
  entries are replaced by a new draft.

**Foods to keep out.** The settings have three lists. Each takes foods and groups, such as
"milk", "gluten", "fish", "tree nut" or "pork":

- *Allergies*: never planned, suggested or swapped in, also when a food only often has it
  (chocolate and milk). Recipes that have it all the same carry a warning, and so does the grocery
  list. A recipe is left out as well when it uses another recipe that can't be read, or has no
  ingredients.
- *Don't use*: never planned, suggested or swapped in, without a word about allergies.
- *Prefer to avoid*: still allowed. Other meals, new recipes and swaps come first, and the page to
  cook from says what is easy to swap.

A group covers its foods and what is made with them: fish has cod and fish sauce, milk has butter
and cheddar, but not coconut milk. The settings show what each word is taken for; one that isn't a
group counts wherever it is in an ingredient's name. You can still plan any recipe yourself, and
what is planned already stays, with a warning. The groups are in [foods.go](internal/plan/foods.go).

All of this goes by the names of ingredients, so it can miss something. **It never says that a
recipe is safe for an allergy: read the labels.**

**What you thought of it.** A dashboard can ask how a meal was ([Home
Assistant](docs/home-assistant.md)), and the next draft goes by the last answer:

- *Not liked*: it isn't planned again, unless you ask for it or put it there yourself.
- *Liked*: preferred a little; it doesn't come back sooner.
- *Servings too small* or *too big*: about a quarter more or less than there was that time (at
  least a quarter of the recipe, and at most double or half of what the settings ask for). The
  groceries and the amounts you cook by follow.

The recipe in Mealie stays as it is, and so does a plan that has been made already.

**Starting ahead.** Beans that soak for a night or meat that marinates can't wait until you
start to cook. The planner reads that in a recipe's steps, first by their words and, with a
model, again in the night after a recipe is added or changed. It counts back from when you
eat (in the settings), through each wait and the cooking, to when to start; what would fall in the
night is moved to 20:00 the evening before. The week's page shows it, everybody gets a notification at that moment,
and it can go in a [Google calendar](docs/calendar.md). Swap the meal, and they go too. It can
miss something or get it wrong: a meal's page has a link to correct its recipe, which then
stays as you wrote it. A meal that would have to be started before you have been to the shop
(Saturday at noon, a setting) is avoided; if one has to be started later on Saturday, the
notification about the groceries says by when to shop.

**Changing a week by asking.** With a model, the week's page has a box for requests such as
"something quick on Tuesday, we're out of rice". The model searches your recipes and tries
changes; one that breaks a rule (the day's minutes, a repeat, something to avoid or keep out, a weekly
target the week now meets) is refused, and it looks for another. You see what it proposes
and accept it, turn it down or ask for something else: nothing changes in Mealie before you
accept. Meals that trade places keep the amounts and notes you set on them. To plan something against the
rules, change the meal yourself. `MEALS_CHANGE_MODEL` picks a different model for this; it
must be able to call tools. Update the groceries afterwards if they are listed already.

**New recipes.** Give it recipe sites' RSS feeds and a number a week, and it has Mealie
import the best-fitting new posts, tagged `suggested` and marked "New". Leave one in the
plan and it's kept; swap it out and it isn't planned again (unless you take the tag off in
Mealie).

**Other versions of a recipe.** With a model, two kinds are offered after the draft, on the
week's page and when you open a meal:

- *Simpler*: shares more ingredients with the rest of the week, and replaces or leaves out
  what is dear or used only once. The model first names what makes the dish taste like
  itself, and those ingredients have to stay.
- *Ready-made*, for dinners from Monday to Friday: starts from something bought ready, such
  as a jar of curry sauce or a kit, with a few fresh things to lift it.

A model writes these, and you cook from them, so read one before you use it. It's
checked by rules (nothing you avoid or keep out, the same main protein, steps and
ingredients that agree, not more to buy), but whether it tastes good is for you to say. The
page shows it next to the recipe. Only when you accept is it saved in Mealie, as a recipe of
its own, and put in the plan; your recipe is never changed. The two count as the same dish, so
they don't follow each other. Update the groceries afterwards if they are listed already. The
settings turn the weekly offers off.

## The page

The week with each meal's time and reason, swapping (ranked by what fits), cook-ahead
lists, targets, requests, a button to update the groceries, and the settings. Give each
person a password with `meal-planner password <name>`. Signing in needs HTTPS, for instance
Tailscale Serve; don't put it on the public internet.

For Home Assistant and the like, `GET /api/today` gives the week, tonight's dinner and the
number of open groceries, with a read-only token; `GET /api/week` and `GET /api/recipe/{id}` give
what a dashboard needs to show the week with its pictures: see [docs/home-assistant.md](docs/home-assistant.md).

## Cooking

"Cook" beside a meal, or in the menu for what is next today, opens it for a phone beside the
stove: the ingredients to tick off, then the steps under each other in large letters, with the amounts
that step uses for as many as you cook for, and a button for each time it mentions. The screen stays on while
it's open. Timers sound only while the page is open too, so leave it in front for those. Your place, ticks and timers are kept
on that phone.

**Asking.** With a model, the "Ask" bubble answers questions about the recipe and the step you're at, and
"Don't have it" beside an ingredient looks for something else. A swap comes with its amounts and
with the steps rewritten. It's checked (nothing you keep out, no step that still uses what is
gone), and it says when it brings in a common allergen, going by the names. Nothing changes until
you tap "Use it", and then for this time only: the recipe, the plan and the grocery list stay as
they are. You can undo it, or save it as your version: a recipe of its own in Mealie, which the
planner counts as the same dish. Swaps and questions are kept for 60 days. A model can be wrong:
go by your eyes, a thermometer and the label.

**A small model for it.** `MEALS_COOK_MODEL` names a faster model for these questions. It's loaded when
somebody opens the page, so the first answer doesn't wait for that, and stays while the page is in front
or a timer runs. Ten minutes after the last sign of life model-hub loads its usual model again. This needs a model-hub with
`/api/stand-in`; its other bulk work waits meanwhile. The planner helps it: safe temperatures, sums and ways to save a dish are looked up and given with the
question, and for common swaps the change is worked out for tonight's amounts beforehand: the model
only picks one, and the planner writes it into the ingredients and the steps. Which ingredients have an
allergen by their name is looked up too, also in recipes that the recipe uses. Asked about an allergy
("my son can't have dairy", "is there milk in this?"), it starts with that, whatever the model
says, and what somebody can't eat stays out of its swaps for the rest of the conversation. For a food
it doesn't know it says so; labels still decide. Whether a
model is good enough, you can measure: `meal-planner cook-eval qwen3.5:4b gemma4:26b` asks each the
same questions about made-up recipes and shows how many it got right, and how fast.

Other systems can link to `/open/cook/2026-12-27/dinner` (or `/open/cook` for the next meal):
that passes on to the page with your sign-in, which a direct link from another site can't.

## Recipes

Mealie reads recipes from the web and keeps them; you don't need its own page for the rest.
"Recipes" lists them with their pictures and searches names, ingredients and tags. From a
recipe you can cook it now for any number of people, or plan it for a meal of this week or the
next. Give the address of a web page to add a recipe.

"Edit the recipe" changes it for good, unlike a swap while cooking. You edit plain text:
a line for each ingredient and an empty line between steps. Lines you don't touch keep
everything Mealie knows about them; Mealie reads the amount and the food from the others, so look
those over. The last edit of a recipe can be undone, until it's changed again. Deleting a
recipe, its picture and its tags are still for Mealie.

For a food diary, `GET /api/meals?from=2026-12-20&to=2026-12-21` gives the lunches and dinners of up to
eight days with their recipes' servings and ingredient amounts. Leftovers point at the dinner they came
from. `GET /api/meals/recipes` lists every recipe's name, tags and servings, and `GET /api/meals/recipes/<id>`
gives one with its ingredient amounts, for food that wasn't planned. They take the same kind of token; make one of its own with `meal-planner ha-token <name>`.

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

**Aisles and prices** (optional, for Smith's and Kroger's other stores). With a key for
[Kroger's API](https://developer.kroger.com), each item shows its aisle at your store, the amount
and the product to take, in the order of a walk through the store. Prices aren't in the list: the
page gives an estimate for the whole of it, and `--dry-run` one for each item.
The product is chosen by its name: the cheapest way to buy the amount, among those that surely
are that food. Check that it's what you want. An item without a sure match gets no aisle or
price, and isn't in the total, which counts whole packs. Prices are looked up again after six days. When Kroger can't be asked, the list is
made without. Only the names of foods are sent.

The page's button or `meal-planner groceries` does it now, for instance after changing the plan;
`--dry-run` only shows the list, and `--copy-to "Project"` writes it to an empty Vikunja project to
look at. It follows the plan, but leaves alone anything you
added, edited, ticked or deleted.

## Privacy

Notifications go through [ntfy](https://ntfy.sh), by default its public server. Each
person gets a long random topic, stored encrypted. Only general words and counts are
sent, never dish names or requests; those aren't logged either.

Only with a Google calendar connected, what to start ahead is written there, with the names of the
dishes. The planner can only reach calendars its own Google app made.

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
meal-planner kroger-key         # only for aisles and prices, see below
meal-planner shop 45202         # the stores near a zip code; then: shop <its number>
meal-planner google-key         # only for a Google calendar, see docs/calendar.md
meal-planner plan               # optional: draft next week now
meal-planner status
```

The Vikunja token (Settings → API Tokens) needs, for projects: read all; for tasks: read
all, read one, create, update and delete. The Mealie token is made in your profile there.

For the Kroger key, make an account on <https://developer.kroger.com>, register an app with the
Products and Locations APIs (production), and enter its client ID and secret when asked.

All settings are listed at the top of [main.go](main.go).

## Develop

The database tests need a Postgres whose database name contains "test":

```sh
TEST_DATABASE_URL=postgres://ci:ci@localhost:5432/ci?sslmode=disable go test -p 1 ./...
```
