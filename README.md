# meal-planner

Plans a household's week of dinners around batch cooking, with recipes from
[Mealie](https://mealie.io) and shared lists in [Vikunja](https://vikunja.io).

> **Status: early.** It asks for requests and makes the grocery list from a plan you make
> in Mealie. Making the plan itself comes next.

| When | What | |
|---|---|---|
| Thu 17:00 | a notification asks for requests; it opens the shared list | works |
| Thu night | next week (Sunday to Saturday) is drafted into Mealie | planned |
| Fri | you change the plan in Mealie | |
| Sat 01:00 | the groceries are put in Vikunja; a notification follows at 07:00 | works |

Requests are ordinary tasks in a Vikunja project called "Meal requests"
(`MEALS_REQUESTS_PROJECT`), shared with whoever eats.

## The grocery list

Every recipe in next week's Mealie plan counts, times the scale set on the plan entry.
For leftovers, use a note instead of the recipe, or it's bought twice.

- The same food is added up across recipes, with volumes and weights combined, and
  amounts are rounded up. Each item's description says which meals it's for.
- Cooked amounts ("3 cups cooked rice") become what you buy, for common foods.
- Items are in aisle order, by Mealie's food labels. Seasonings, oils, baking goods,
  small amounts of condiments and foods marked "on hand" in Mealie share one
  "Check at home" item.
- A line Mealie hasn't split into amount and food is copied as it is, at the end. Use
  "Parse" in Mealie's recipe editor to fix those.

`meal-planner groceries` does it now, for instance after changing the plan;
`--dry-run` only shows the list. It follows the plan, but leaves alone anything you
added, edited, ticked or deleted.

## Privacy

Notifications go through [ntfy](https://ntfy.sh), by default its public server. Each
person gets a long random topic, stored encrypted. Only general words and counts are
sent, never dish names or requests; those aren't logged either.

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
meal-planner mealie-token       # the same, for the grocery list
meal-planner person-add alex
meal-planner ntfy-topic alex    # subscribe to it in the ntfy app; shown once
meal-planner ntfy-test alex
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
