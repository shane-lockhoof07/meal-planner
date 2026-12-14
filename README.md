# meal-planner

Plans a household's week of dinners around batch cooking, with recipes from
[Mealie](https://mealie.io) and shared lists in [Vikunja](https://vikunja.io).

> **Status: early.** So far it asks for requests. Planning and groceries come next.

| When | What | |
|---|---|---|
| Thu 17:00 | a notification asks for requests; it opens the shared list | works |
| Thu night | next week (Sunday to Saturday) is drafted into Mealie | planned |
| Fri | you change the plan in Mealie | |
| Fri night | the groceries are put in Vikunja | planned |

Requests are ordinary tasks in a Vikunja project called "Meal requests"
(`MEALS_REQUESTS_PROJECT`), shared with whoever eats.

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
meal-planner person-add alex
meal-planner ntfy-topic alex    # subscribe to it in the ntfy app; shown once
meal-planner ntfy-test alex
meal-planner status
```

The Vikunja token (Settings → API Tokens) needs only "read all" on projects and on tasks for now.

All settings are listed at the top of [main.go](main.go).

## Develop

The database tests need a Postgres whose database name contains "test":

```sh
TEST_DATABASE_URL=postgres://ci:ci@localhost:5432/ci?sslmode=disable go test -p 1 ./...
```
