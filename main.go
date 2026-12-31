// meal-planner: plans the household's week of meals around batch cooking.
//
// Settings (environment):
//
//	MEALS_DATABASE_URL      postgres://user:pass@host:5432/db?sslmode=disable  (required)
//	MEALS_MASTER_KEYS       "1:<base64 32 bytes>"; seals tokens and topics (`meal-planner new-master-key`)
//	MEALS_VIKUNJA_URL       Vikunja's base URL as this service reaches it      (required)
//	MEALS_VIKUNJA_LINK      Vikunja as your phone reaches it: what tapping a notification opens
//	MEALS_REQUESTS_PROJECT  the shared Vikunja project with requests           (default "Meal requests")
//	MEALS_MEALIE_URL        Mealie's base URL as this service reaches it       (for the plan and grocery list)
//	MEALS_GROCERIES_PROJECT the shared Vikunja project for groceries           (default "Groceries")
//	MEALS_PROMPT_AT         when to ask for requests                           (default "Thu 17:00")
//	MEALS_GROCERIES_AT      when to make the grocery list                      (default "Sat 01:00")
//	MEALS_GROCERIES_NOTICE_AT  when to say how that went                       (default "Sat 07:00")
//	MEALS_DRAFT_AT          when to draft next week's plan                     (default "Thu 23:00")
//	MEALS_DRAFT_NOTICE_AT   when to say how that went                          (default "Fri 07:00")
//	MEALS_MODELHUB_URL      model-hub's queue, for a model's help with the plan ("" = by the rules alone)
//	MEALS_MODEL             which of its models                                (default "gemma4:26b")
//	MEALS_CHANGE_MODEL      which one changes a week when asked; it must be able to call tools (default: MEALS_MODEL)
//	MEALS_COOK_MODEL        a small, fast one for questions while cooking, loaded when the page
//	                        is opened (default: MEALS_MODEL); compare them with cook-eval
//	MEALS_WEB_LINK          the planner's page as your phone reaches it, over HTTPS; its path, if any,
//	                        is where the page is served (https://host/meal-planner)
//	MEALS_MEALIE_LINK       Mealie as your browser reaches it, for links to recipes
//	MEALS_NTFY_URL          ntfy server                                        (default https://ntfy.sh)
//	MEALS_DEMO              "true": made-up data in an empty database, nothing sent anywhere (compose.demo.yaml)
//	MEALS_ADDR              the page, /api/today, /api/meals and /healthz      (default :8080)
//
// What the settings page starts from, until someone saves it:
//
//	MEALS_SERVINGS (3), MEALS_TARGETS ("fish>=2 dinners, red_meat<=1"), MEALS_PREFER, MEALS_AVOID,
//	MEALS_NOTE, MEALS_MAX_SUGGESTIONS (0), MEALS_FEEDS (RSS feeds, separated by spaces)
//
//	TZ                      the household's time zone                          (default: the system's)
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"meal-planner/internal/crypto"
	"meal-planner/internal/demo"
	"meal-planner/internal/grocery"
	"meal-planner/internal/kroger"
	"meal-planner/internal/mealie"
	"meal-planner/internal/modelhub"
	"meal-planner/internal/notify"
	"meal-planner/internal/plan"
	"meal-planner/internal/planner"
	"meal-planner/internal/schedule"
	"meal-planner/internal/store"
	"meal-planner/internal/vikunja"
	"meal-planner/internal/web"
)

var version = "dev" // set by the build

const usage = `meal-planner <command>

  serve                  run the service
  migrate                update the database, then exit
  new-master-key         print a key for MEALS_MASTER_KEYS
  version

  vikunja-token          save the household's Vikunja API token (asked for, hidden)
  mealie-token           save the household's Mealie API token (asked for, hidden)
  model-hub-token        save the token for model-hub (asked for, hidden)
  kroger-key             save the client ID and secret of a Kroger developer app (asked for,
                         hidden), for aisles and prices at Smith's and Kroger's other stores
  shop [zip or number]   the stores near a zip code; with a store's number, use that one;
                         "off" stops looking things up
  google-key             save the client ID and secret of a Google OAuth client (asked for, hidden),
                         to put what to start ahead in a Google calendar
  requests               list the open requests
  plan [YYYY-MM-DD]      draft next week's plan now, or that of the week starting
                         on that Sunday; --no-model plans by the rules alone
  groceries [YYYY-MM-DD] make or update next week's grocery list now, or that of
                         the week starting on that Sunday; --dry-run only shows it, and
                         --copy-to "Project" writes it to an empty Vikunja project
                         to look at, apart from the household's list
  person-add <name>      someone who gets the notifications
  people                 who gets them
  ntfy-topic <name>      make a new private topic; shown once, to subscribe to
  ntfy-off <name>        stop a person's notifications
  ntfy-test <name>       send the request prompt to one person now
  password <name>        set a person's password for the page (asked for, hidden)
  ha-token [name]        make a read-only token for /api/today, /api/week, /api/meals and
                         /api/recipe; shown once
  cook-eval <model>...   ask models what people ask while cooking, and compare how often they are
                         right and how fast; --no-facts asks without the planner's own facts
  status                 what is set up, and when the next step is
`

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	cmd, args := "serve", []string{}
	if len(os.Args) > 1 {
		cmd, args = os.Args[1], os.Args[2:]
	}
	switch cmd {
	case "version":
		fmt.Println(version)
		return
	case "new-master-key":
		fmt.Println("1:" + crypto.NewKey())
		return
	case "help", "-h", "--help":
		fmt.Print(usage)
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, log, cmd, args); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, log *slog.Logger, cmd string, args []string) error {
	commands := map[string]func(context.Context, *planner.Planner, []string) error{
		"serve": serve, "vikunja-token": vikunjaToken, "mealie-token": mealieToken, "model-hub-token": modelHubToken,
		"kroger-key": krogerKey, "shop": shop, "google-key": googleKey,
		"plan": makePlan, "password": password, "ha-token": readerToken,
		"requests": requests, "groceries": groceries, "person-add": personAdd,
		"people": people, "ntfy-topic": ntfyTopic, "ntfy-off": ntfyOff, "ntfy-test": ntfyTest, "status": status, "cook-eval": cookEval,
	}
	f, ok := commands[cmd]
	if !ok && cmd != "migrate" {
		return fmt.Errorf("unknown command %q\n\n%s", cmd, usage)
	}
	dbURL := os.Getenv("MEALS_DATABASE_URL")
	if dbURL == "" {
		return errors.New("MEALS_DATABASE_URL is not set")
	}
	st, err := store.Open(ctx, dbURL)
	if err != nil {
		return err
	}
	defer st.Close()
	if cmd == "migrate" {
		return nil
	}
	masterKeys, vkURL, mealieURL := os.Getenv("MEALS_MASTER_KEYS"), os.Getenv("MEALS_VIKUNJA_URL"), os.Getenv("MEALS_MEALIE_URL")
	if demoMode() {
		if cmd != "serve" {
			return errors.New("MEALS_DEMO is only for serve")
		}
		// A key for this run only: it seals nothing but the demo's own tokens.
		masterKeys = "1:" + crypto.NewKey()
		if vkURL, err = demo.Start(ctx); err != nil {
			return err
		}
		mealieURL = vkURL
	}
	keys, err := crypto.Parse(masterKeys)
	if err != nil {
		return err
	}
	if !keys.Configured() {
		return crypto.ErrNoKey
	}
	if vkURL == "" {
		return errors.New("MEALS_VIKUNJA_URL is not set")
	}
	p := &planner.Planner{
		Store: st, Keys: keys, Vikunja: vikunja.New(vkURL), Ntfy: notify.New(env("MEALS_NTFY_URL", "https://ntfy.sh")), Log: log,
		RequestsProject:  env("MEALS_REQUESTS_PROJECT", "Meal requests"),
		GroceriesProject: env("MEALS_GROCERIES_PROJECT", "Groceries"),
		VikunjaLink:      os.Getenv("MEALS_VIKUNJA_LINK"),
	}
	if mealieURL != "" {
		p.Mealie = mealie.New(mealieURL)
	}
	p.HubURL, p.Model, p.WebLink = os.Getenv("MEALS_MODELHUB_URL"), env("MEALS_MODEL", "gemma4:26b"), os.Getenv("MEALS_WEB_LINK")
	p.ChangeModel, p.CookModel = os.Getenv("MEALS_CHANGE_MODEL"), os.Getenv("MEALS_COOK_MODEL")
	if p.Defaults, err = defaults(); err != nil {
		return err
	}
	for _, s := range []struct {
		slot     *schedule.Slot
		key, def string
	}{
		{&p.PromptAt, "MEALS_PROMPT_AT", "Thu 17:00"},
		{&p.DraftAt, "MEALS_DRAFT_AT", "Thu 23:00"},
		{&p.DraftNoticeAt, "MEALS_DRAFT_NOTICE_AT", "Fri 07:00"},
		{&p.GroceriesAt, "MEALS_GROCERIES_AT", "Sat 01:00"},
		{&p.GroceriesNoticeAt, "MEALS_GROCERIES_NOTICE_AT", "Sat 07:00"},
	} {
		if *s.slot, err = schedule.Parse(env(s.key, s.def)); err != nil {
			return fmt.Errorf("%s: %w", s.key, err)
		}
	}
	if demoMode() {
		p.HubURL, p.VikunjaLink, p.Defaults = "", "", demo.Settings()
		p.RequestsProject, p.GroceriesProject = "Meal requests", "Groceries"
		if err := demo.Seed(ctx, p, time.Now()); err != nil {
			return err
		}
		log.Warn("demo mode: made-up data, nothing is sent anywhere")
	}
	return f(ctx, p, args)
}

func demoMode() bool { return os.Getenv("MEALS_DEMO") == "true" }

// defaults are the settings until someone saves others on the page.
func defaults() (plan.Settings, error) {
	s := plan.Defaults()
	for _, x := range []struct {
		key string
		to  *int
	}{{"MEALS_SERVINGS", &s.Servings}, {"MEALS_MAX_SUGGESTIONS", &s.MaxSuggestions}} {
		if v := os.Getenv(x.key); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil {
				return s, fmt.Errorf("%s must be a whole number", x.key)
			}
			*x.to = n
		}
	}
	s.Targets, s.Prefer, s.Avoid, s.Note = os.Getenv("MEALS_TARGETS"), os.Getenv("MEALS_PREFER"), os.Getenv("MEALS_AVOID"), os.Getenv("MEALS_NOTE")
	s.Feeds = strings.Join(strings.Fields(os.Getenv("MEALS_FEEDS")), "\n")
	if err := s.Check(); err != nil {
		return s, fmt.Errorf("the MEALS_ settings: %w", err)
	}
	return s, nil
}

func serve(ctx context.Context, p *planner.Planner, _ []string) error {
	p.Log.Info("meal-planner", "version", version, "next_prompt", p.PromptAt.Next(time.Now()).Format(time.RFC3339))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		c, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := p.Store.Ping(c); err != nil {
			http.Error(w, "database unreachable", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintln(w, "ok")
	})
	site := web.New(p.Store, p, p.Log)
	site.Version, site.MealieLink, site.Base = version, os.Getenv("MEALS_MEALIE_LINK"), ctx
	if site.Demo = demoMode(); site.Demo {
		site.MealieLink = ""
	}
	site.Register(mux)
	// The page's path comes from MEALS_WEB_LINK, e.g. https://host/meal-planner.
	if u, err := url.Parse(p.WebLink); err == nil {
		site.Prefix = strings.TrimRight(u.Path, "/")
	}
	// Writes are slow on purpose: a grocery list is many small calls.
	srv := &http.Server{Addr: env("MEALS_ADDR", ":8080"), Handler: site.Strip(mux), ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 10 * time.Second, WriteTimeout: 3 * time.Minute, IdleTimeout: time.Minute}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	if !site.Demo { // the demo's weeks are planned already
		go p.Run(ctx, time.Minute)
		go p.RunPrep(ctx, time.Minute)
	}
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := srv.Shutdown(sctx)
	site.Wait()
	return err
}

func vikunjaToken(ctx context.Context, p *planner.Planner, _ []string) error {
	token, err := readHidden("Vikunja API token: ")
	if err != nil {
		return err
	}
	if token == "" {
		return errors.New("nothing entered")
	}
	ps, err := p.Vikunja.Projects(ctx, token)
	if err != nil {
		return err
	}
	sealed, err := p.Keys.Seal(planner.ConnectionContext("vikunja"), token)
	if err != nil {
		return err
	}
	if err := p.Store.SetConnection(ctx, "vikunja", sealed); err != nil {
		return err
	}
	fmt.Printf("Saved. It can see %d project(s).\n", len(ps))
	_, reqs, err := p.Requests(ctx)
	if err != nil {
		return fmt.Errorf("but the requests can't be read yet: %w", err)
	}
	fmt.Printf("%q has %d open request(s).\n", p.RequestsProject, len(reqs))
	return nil
}

func mealieToken(ctx context.Context, p *planner.Planner, _ []string) error {
	if p.Mealie == nil {
		return errors.New("MEALS_MEALIE_URL is not set")
	}
	token, err := readHidden("Mealie API token: ")
	if err != nil {
		return err
	}
	if token == "" {
		return errors.New("nothing entered")
	}
	today := time.Now().Format("2006-01-02")
	if _, err := p.Mealie.Plan(ctx, token, today, today); err != nil {
		return err
	}
	sealed, err := p.Keys.Seal(planner.ConnectionContext("mealie"), token)
	if err != nil {
		return err
	}
	if err := p.Store.SetConnection(ctx, "mealie", sealed); err != nil {
		return err
	}
	fmt.Println("Saved. The first plan:", p.DraftAt.Next(time.Now()).Format("Mon 2 Jan 15:04"), "and grocery list:", p.GroceriesAt.Next(time.Now()).Format("Mon 2 Jan 15:04"))
	return nil
}

func modelHubToken(ctx context.Context, p *planner.Planner, _ []string) error {
	if p.HubURL == "" {
		return errors.New("MEALS_MODELHUB_URL is not set")
	}
	token, err := readHidden("model-hub token: ")
	if err != nil {
		return err
	}
	if token == "" {
		return errors.New("nothing entered")
	}
	// Any call that needs the token will do.
	if err := modelhub.New(p.HubURL, token).Heartbeat(ctx, 0, nil); err != nil {
		return err
	}
	sealed, err := p.Keys.Seal(planner.ConnectionContext("model-hub"), token)
	if err != nil {
		return err
	}
	if err := p.Store.SetConnection(ctx, "model-hub", sealed); err != nil {
		return err
	}
	fmt.Printf("Saved. %s helps with the plan from now on.\n", p.Model)
	return nil
}

func krogerKey(ctx context.Context, p *planner.Planner, _ []string) error {
	key, err := readHidden("Kroger client ID, a space, then the client secret: ")
	if err != nil {
		return err
	}
	parts := strings.Fields(key)
	if len(parts) != 2 {
		return errors.New("enter both on one line, with a space between them")
	}
	if _, err := kroger.New(kroger.URL, parts[0], parts[1]).Stores(ctx, "45202"); err != nil {
		return err
	}
	sealed, err := p.Keys.Seal(planner.ConnectionContext("kroger"), parts[0]+"\n"+parts[1])
	if err != nil {
		return err
	}
	if err := p.Store.SetConnection(ctx, "kroger", sealed); err != nil {
		return err
	}
	fmt.Println("Saved. Next: meal-planner shop <your zip code>")
	return nil
}

func shop(ctx context.Context, p *planner.Planner, args []string) error {
	if len(args) == 0 {
		x, err := p.Store.Shop(ctx)
		if errors.Is(err, store.ErrNotFound) {
			return errors.New("no shop yet: meal-planner shop <your zip code>")
		}
		if err == nil {
			fmt.Printf("%s  %s\n", x.LocationID, x.Name)
		}
		return err
	}
	if args[0] == "off" {
		return p.Store.ForgetShop(ctx)
	}
	api, err := p.Kroger(ctx)
	if err != nil {
		return err
	}
	if api == nil {
		return errors.New("no key yet: run `meal-planner kroger-key`")
	}
	if len(args[0]) == 5 {
		all, err := api.Stores(ctx, args[0])
		if err != nil {
			return err
		}
		for _, s := range all {
			fmt.Printf("%s  %-12s %s, %s\n", s.ID, s.Chain, s.Name, s.Address)
		}
		fmt.Println("\nPick one: meal-planner shop <its number>")
		return nil
	}
	s, err := api.Store(ctx, args[0])
	if err != nil {
		return err
	}
	if err := p.Store.SetShop(ctx, store.Shop{LocationID: s.ID, Name: s.Name}); err != nil {
		return err
	}
	fmt.Printf("Saved: %s, %s. See what it finds: meal-planner groceries --dry-run\n", s.Name, s.Address)
	return nil
}

func googleKey(ctx context.Context, p *planner.Planner, _ []string) error {
	key, err := readHidden("Google client ID, a space, then the client secret: ")
	if err != nil {
		return err
	}
	parts := strings.Fields(key)
	if len(parts) != 2 || !strings.HasSuffix(parts[0], ".apps.googleusercontent.com") {
		return errors.New("enter both on one line, with a space between them; the ID ends in .apps.googleusercontent.com")
	}
	if p.WebLink == "" {
		return errors.New("set MEALS_WEB_LINK first: Google sends the browser back there")
	}
	if err := p.SetGoogleApp(ctx, parts[0], parts[1]); err != nil {
		return err
	}
	fmt.Printf("Saved. Allow this redirect address in that Google client:\n  %s\nThen connect the calendar on the page, under Settings.\n", p.CalendarCallback())
	return nil
}

func makePlan(ctx context.Context, p *planner.Planner, args []string) error {
	week := schedule.Week(time.Now())
	for _, a := range args {
		if a == "--no-model" {
			p.HubURL = ""
			continue
		}
		if d, err := time.Parse("2006-01-02", a); err != nil || d.Weekday() != time.Sunday {
			return fmt.Errorf("%q is not a Sunday like %s", a, week)
		}
		week = a
	}
	if week <= time.Now().Format("2006-01-02") {
		return errors.New("that week has begun: change its meals on the page or in Mealie")
	}
	d, err := p.MakePlan(ctx, week, 5*time.Minute, true)
	if err != nil {
		return err
	}
	how := "by the rules alone"
	if d.ByModel {
		how = "with " + p.Model
	}
	fmt.Printf("Week of %s: %d meal(s) planned, %s. %s\n", week, d.Meals, how, d.Remark)
	v, err := p.View(ctx, week)
	if err != nil {
		return err
	}
	for _, day := range v.Days {
		lunch, dinner := "-", "-"
		if day.Lunch != nil {
			lunch = day.Lunch.Name
		}
		if day.Dinner != nil {
			dinner = day.Dinner.Name
		}
		fmt.Printf("  %-10s lunch: %-32s dinner: %s\n", day.Name, lunch, dinner)
	}
	for _, t := range v.Targets {
		mark := "ok "
		if !t.OK {
			mark = "NOT"
		}
		fmt.Printf("  %s %s (has %d)\n", mark, t.Label, t.Have)
	}
	return nil
}

func password(ctx context.Context, p *planner.Planner, args []string) error {
	x, err := person(ctx, p, args)
	if err != nil {
		return err
	}
	pw, err := readHidden(fmt.Sprintf("New password for %s (%d or more characters): ", x.Name, web.MinPasswordLen))
	if err != nil {
		return err
	}
	if term.IsTerminal(int(os.Stdin.Fd())) {
		again, err := readHidden("Again: ")
		if err != nil {
			return err
		}
		if again != pw {
			return errors.New("they aren't the same; nothing was changed")
		}
	}
	hash, err := web.HashPassword(ctx, pw)
	if err != nil {
		return err
	}
	if err := p.Store.SetPassword(ctx, x.ID, hash); err != nil {
		return err
	}
	fmt.Println("Saved. Earlier sign-ins have ended.")
	return nil
}

func readerToken(ctx context.Context, p *planner.Planner, args []string) error {
	name := "home-assistant"
	if len(args) > 0 {
		name = args[0]
	}
	token := web.NewToken()
	if err := p.Store.SetReader(ctx, name, web.HashToken(token)); err != nil {
		return err
	}
	fmt.Printf("Token for %q, shown only now (an earlier one no longer works):\n\n  %s\n\n"+
		"It can only read the plan and its recipes: GET /api/today with the header  Authorization: Bearer <token>\n", name, token)
	return nil
}

func groceries(ctx context.Context, p *planner.Planner, args []string) error {
	week, dry, to := schedule.Week(time.Now()), false, ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--dry-run" {
			dry = true
			continue
		}
		if a == "--copy-to" {
			if i++; i == len(args) || strings.TrimSpace(args[i]) == "" || strings.HasPrefix(args[i], "--") {
				return errors.New("use: meal-planner groceries --copy-to \"Project\" [YYYY-MM-DD]")
			}
			to = strings.TrimSpace(args[i])
			continue
		}
		if d, err := time.Parse("2006-01-02", a); err != nil || d.Weekday() != time.Sunday {
			return fmt.Errorf("%q is not a Sunday like %s", a, week)
		}
		week = a
	}
	if dry {
		items, cents, priced, err := p.GroceryList(ctx, week)
		if err != nil {
			return err
		}
		fmt.Printf("Week of %s: %d item(s). Nothing was written.\n", week, len(items))
		for _, it := range items {
			fmt.Println("  " + it.Title)
			if it.Found != "" {
				fmt.Println("      " + it.Found)
			}
		}
		if priced > 0 {
			fmt.Printf("About %s for %d of them.\n", grocery.Dollars(cents), priced)
		}
		return nil
	}
	if to != "" {
		n, err := p.CopyGroceries(ctx, week, to)
		if err != nil {
			return err
		}
		fmt.Printf("Week of %s: %d item(s) copied to %q. The household's list is as it was.\n", week, n, to)
		return nil
	}
	r, err := p.UpdateGroceries(ctx, week)
	if err != nil {
		return err
	}
	fmt.Printf("Week of %s: %d item(s). Added %d, changed %d, removed %d, left %d alone (changed, ticked or deleted by someone).\n",
		week, r.Items, r.Created, r.Updated, r.Removed, r.LeftAlone)
	return nil
}

func requests(ctx context.Context, p *planner.Planner, _ []string) error {
	_, reqs, err := p.Requests(ctx)
	if err != nil {
		return err
	}
	if len(reqs) == 0 {
		fmt.Println("No open requests.")
	}
	for _, t := range reqs {
		fmt.Printf("#%d  %s\n", t.ID, t.Title)
	}
	return nil
}

func personAdd(ctx context.Context, p *planner.Planner, args []string) error {
	if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
		return errors.New("use: meal-planner person-add <name>")
	}
	if _, err := p.Store.AddPerson(ctx, args[0]); err != nil {
		return err
	}
	fmt.Printf("Added. Next: meal-planner ntfy-topic %s\n", args[0])
	return nil
}

func people(ctx context.Context, p *planner.Planner, _ []string) error {
	all, err := p.Store.People(ctx)
	if err != nil {
		return err
	}
	if len(all) == 0 {
		fmt.Println("Nobody yet: meal-planner person-add <name>")
	}
	for _, x := range all {
		state := "notifications on"
		if x.NtfySealed == "" {
			state = "no notifications"
		}
		fmt.Printf("%-20s %s\n", x.Name, state)
	}
	return nil
}

func person(ctx context.Context, p *planner.Planner, args []string) (store.Person, error) {
	if len(args) != 1 {
		return store.Person{}, errors.New("give one person's name")
	}
	x, err := p.Store.PersonByName(ctx, args[0])
	if errors.Is(err, store.ErrNotFound) {
		return x, fmt.Errorf("nobody called %q (see: meal-planner people)", args[0])
	}
	return x, err
}

func ntfyTopic(ctx context.Context, p *planner.Planner, args []string) error {
	x, err := person(ctx, p, args)
	if err != nil {
		return err
	}
	topic := notify.NewTopic()
	sealed, err := p.Keys.Seal(planner.TopicContext(x.ID), topic)
	if err != nil {
		return err
	}
	if err := p.Store.SetNtfyTopic(ctx, x.ID, sealed); err != nil {
		return err
	}
	fmt.Printf("Subscribe to this topic in the ntfy app on %s's phone (server %s):\n\n  %s\n\n"+
		"It is shown only now. Whoever knows it can read the notifications.\n"+
		"Then: meal-planner ntfy-test %s\n", x.Name, p.Ntfy.URL, topic, x.Name)
	return nil
}

func ntfyOff(ctx context.Context, p *planner.Planner, args []string) error {
	x, err := person(ctx, p, args)
	if err != nil {
		return err
	}
	return p.Store.SetNtfyTopic(ctx, x.ID, "")
}

func ntfyTest(ctx context.Context, p *planner.Planner, args []string) error {
	x, err := person(ctx, p, args)
	if err != nil {
		return err
	}
	msg, link := p.PromptMessage(ctx)
	if err := p.Send(ctx, x, "Any meal requests for next week?", msg, link); err != nil {
		return err
	}
	fmt.Println("Sent. It doesn't count as this week's prompt.")
	return nil
}

func cookEval(ctx context.Context, p *planner.Planner, args []string) error {
	var models []string
	plain := false
	for _, a := range args {
		switch {
		case a == "--no-facts":
			plain = true
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("unknown option %s", a)
		default:
			models = append(models, a)
		}
	}
	if len(models) == 0 {
		return errors.New("name the models, e.g. cook-eval qwen3.5:4b gemma4:e4b " + p.Model)
	}
	return p.EvalModels(ctx, os.Stdout, models, plain)
}

func status(ctx context.Context, p *planner.Planner, _ []string) error {
	next := p.PromptAt.Next(time.Now())
	fmt.Printf("version         %s\n", version)
	fmt.Printf("next prompt     %s, for the week of %s\n", next.Format("Mon 2 Jan 15:04 MST"), schedule.Week(next))
	if proj, reqs, err := p.Requests(ctx); err != nil {
		fmt.Printf("requests        %v\n", err)
	} else {
		fmt.Printf("requests        %d open in %q\n", len(reqs), proj.Title)
	}
	if _, err := p.Store.Connection(ctx, "mealie"); err != nil {
		fmt.Println("plan, groceries off: run `meal-planner mealie-token`")
	} else {
		fmt.Printf("next draft      %s\n", p.DraftAt.Next(time.Now()).Format("Mon 2 Jan 15:04 MST"))
		fmt.Printf("grocery list    %s\n", p.GroceriesAt.Next(time.Now()).Format("Mon 2 Jan 15:04 MST"))
	}
	if p.HubURL == "" {
		fmt.Println("model           off: plans are made by the rules alone")
	} else if _, err := p.Store.Connection(ctx, "model-hub"); err != nil {
		fmt.Println("model           off: run `meal-planner model-hub-token`")
	} else {
		fmt.Printf("model           %s\n", p.Model)
		if p.Warms() {
			fmt.Printf("while cooking   %s\n", p.CookModel)
		}
	}
	if x, err := p.Store.Shop(ctx); err == nil {
		fmt.Printf("aisles, prices  %s\n", x.Name)
	} else {
		fmt.Println("aisles, prices  off: run `meal-planner kroger-key`, then `meal-planner shop <zip code>`")
	}
	switch c, err := p.CalendarStatus(ctx); {
	case err != nil:
		fmt.Printf("calendar        %v\n", err)
	case !c.Offered:
		fmt.Println("calendar        off: run `meal-planner google-key`")
	case !c.Connected || c.SignedOut:
		fmt.Println("calendar        not connected: do it on the page, under Settings")
	default:
		fmt.Println("calendar        connected by " + c.By)
	}
	fmt.Println()
	return people(ctx, p, nil)
}

func readHidden(prompt string) (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) { // piped in
		s, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && s == "" {
			return "", errors.New("no input: run this in a terminal (-it), or pipe the token in")
		}
		return strings.TrimSpace(s), nil
	}
	fmt.Fprint(os.Stderr, prompt)
	b, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	return strings.TrimSpace(string(b)), err
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
