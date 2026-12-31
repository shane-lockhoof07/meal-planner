# Home Assistant

Make a read-only token; it's shown once:

```sh
meal-planner ha-token
```

In `secrets.yaml`, with the word Bearer:

```yaml
meal_planner_auth: "Bearer <the token>"
```

In `configuration.yaml`, with the planner's address, then restart Home Assistant (a
new `rest:` section isn't picked up by a quick reload):

```yaml
rest:
  - resource: http://HOST:PORT/api/today
    scan_interval: 900
    timeout: 60
    headers:
      Authorization: !secret meal_planner_auth
    sensor:
      - name: Dinner Tonight
        unique_id: meal_planner_dinner
        icon: mdi:silverware-fork-knife
        value_template: "{{ value_json.dinner[:250] }}"
        json_attributes:
          - dinner_minutes
          - cook_ahead
          - prep
          - week
      - name: Lunch Today
        unique_id: meal_planner_lunch
        icon: mdi:food-takeout-box
        value_template: "{{ value_json.lunch[:250] }}"
      - name: Dinner Tomorrow
        unique_id: meal_planner_tomorrow
        icon: mdi:silverware-fork-knife
        value_template: "{{ value_json.tomorrow_dinner[:250] }}"
      - name: Groceries Open
        unique_id: meal_planner_groceries
        icon: mdi:cart
        state_class: measurement
        value_template: "{{ value_json.groceries_open }}"
    binary_sensor:
      - name: Next Week Planned
        unique_id: meal_planner_next_week
        icon: mdi:calendar-check
        value_template: "{{ value_json.next_week_planned }}"
```

A dashboard card (Add card, Manual):

```yaml
type: markdown
title: Meals
content: |
  **Tonight:** {{ states('sensor.dinner_tonight') }}
  {%- set m = state_attr('sensor.dinner_tonight', 'dinner_minutes') %}{% if m %} ({{ m }} min){% endif %}

  **Tomorrow:** {{ states('sensor.dinner_tomorrow') }}

  {% for s in state_attr('sensor.dinner_tonight', 'cook_ahead') or [] %}
  {%- if loop.first %}**Cook ahead today**
  {% endif %}
  - {{ s }}
  {%- endfor %}

  {% for s in state_attr('sensor.dinner_tonight', 'prep') or [] %}
  {%- if loop.first %}**Start ahead**
  {% endif %}
  - {{ as_timestamp(s.at) | timestamp_custom('%a %H:%M') }}: {{ s.what }}
  {%- endfor %}

  | | Lunch | Dinner |
  |---|---|---|
  {% for d in state_attr('sensor.dinner_tonight', 'week') or [] -%}
  | {{ d.day[:3] }} | {{ (d.lunch or {}).name | default('') }} | {{ (d.dinner or {}).name | default('') }} |
  {% endfor %}
  {{ states('sensor.groceries_open') }} groceries open
```

## The whole week, with pictures

A card with code of its own (such as a button-card template) can show the week the way the
planner has it, and open recipes. In `configuration.yaml`, with the same token:

```yaml
rest_command:
  meal_planner_week:
    url: "http://HOST:PORT/api/week?date={{ date | default('') | urlencode }}"
    timeout: 60
    headers:
      Authorization: !secret meal_planner_auth
  meal_planner_recipe:
    url: "http://HOST:PORT/api/recipe/{{ recipe | urlencode }}?date={{ date | default('') | urlencode }}&meal={{ meal | default('') | urlencode }}"
    timeout: 60
    headers:
      Authorization: !secret meal_planner_auth
```

If there is a `rest_command:` already, add the two to it: a second one replaces the first. Then
Developer tools, YAML, reload "RESTful commands". Both answer with JSON when they're called with
a response, `callWS({type: 'call_service', domain: 'rest_command', service: 'meal_planner_week',
service_data: {date: '2026-01-04'}, return_response: true})`: `response.content` has it.

- The week is the one, Sunday to Saturday, that `date` is in; without a date, this one. Each of
  `meals` has its `date`, `type` and `name`, and as far as they apply `recipe_id`, `minutes`,
  `serves`, `facts` (per serving), `ahead` (what to start before, and when), `swaps` (for this
  time only), `from` (the dinner that leftovers are of), `picture`, `picture_large` and `cook`.
- A recipe has its `ingredients`, `steps` and `notes`. With the `date` and `meal` (`lunch` or
  `dinner`) of a planned meal, the amounts and swaps are that meal's.
- `warnings`, on a meal and on a recipe, are sentences to show about foods that are on the lists of
  allergies and of what isn't used. Without them a recipe isn't safe for an allergy: they go by names.
- `picture` and `cook` are paths. Put `http://HOST:PORT` before a picture's: it carries a proof,
  so it shows without signing in. Put the address where you sign in before `cook`'s: it opens the
  meal step by step.
- `embed` is that page to show inside a dashboard, in an `<iframe allow="screen-wake-lock *; autoplay *">`.
  It needs no sign-in: the address is good for that one meal, for a day and a half. On a dashboard opened
  over `http`, put `http://HOST:PORT` before it; over `https` the browser only takes an `https` address. The page posts `meals:ready` to the
  window around it once it runs, and `meals:close` when somebody closes it. The browser keeps the
  screen on only when both the dashboard and the page are on `https`.
- `rate` is where to send what people thought of a meal; a meal has it from its day on. Put the address
  before it as with `embed`, and send a form by POST: `fetch(address, {method: 'POST', body: new
  URLSearchParams({liked: 'yes', size: 'right'})})`. `liked` is `yes`, `no` or empty, `size` (of the
  servings) `small`, `right`, `big` or empty. Each time replaces what was said about that meal. It comes
  back as the meal's `feedback`, and as `last_feedback`, with its `date`, when the recipe is planned again.
  The next plan goes by it: see "What you thought of it" in the README.

The token can only read, but the week has the `embed` and `rate` addresses: whoever has it can also do what
the page to cook from can (ask, swap for that time, and save a version as a new recipe), and give feedback. It travels in the clear over plain `http`, so use that on your own
network only. The grocery list itself can be shown with Vikunja's CalDAV and Home
Assistant's CalDAV integration.
