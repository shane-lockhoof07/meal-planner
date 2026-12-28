# Google Calendar

What has to be started ahead of a meal can go in a Google calendar, as an event at the moment
to do it, with an alert. The planner makes a calendar for it, "Meal prep", in the account of
whoever connects it. It asks only for access to calendars its Google app made, so it can't see
your others.

**The Google app.** Best a project of its own, also if another service of yours signs in to Google
Calendar already: access is given, and withdrawn, for a whole project. Sharing one works
(then only steps 3 and 4 are left), but signing one service out at Google signs out both.

1. On <https://console.cloud.google.com>, make a project and turn on the Google Calendar API.
2. Set up the consent screen as External and publish it (left in "Testing", Google signs
   everyone out after seven days). Make an OAuth client of the type Web application.
3. In the client, add the redirect address: `MEALS_WEB_LINK` with `/calendar/callback` after it, such
   as `https://<host>/meal-planner/calendar/callback`. Google refuses IP addresses and names that
   aren't public domains. The browser has to reach the address; Google doesn't.
4. Save the client's ID and secret with `meal-planner google-key`, which shows that address too.

Then connect it on the planner's page, under Settings, and press "Try an alert".

The alert is for the person who connected it: Google keeps alerts per person. Share the calendar
with anyone else who cooks, and they can set their own for it. The planner's own notifications
come at the same moment, with or without a calendar.

The calendar follows the plan within ten minutes. An event you move, change or delete is yours
from then on, and is left alone. Disconnecting keeps the events, and leaves the access standing at
Google, because withdrawing it would sign out any other service that shares the project. Withdraw
it yourself on <https://myaccount.google.com/connections>.
