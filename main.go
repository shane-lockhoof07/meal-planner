// meal-planner: plans the household's week of meals around batch cooking.
//
// Settings (environment):
//
//	MEALS_DATABASE_URL      postgres://user:pass@host:5432/db?sslmode=disable  (required)
//	MEALS_MASTER_KEYS       "1:<base64 32 bytes>"; seals tokens and topics (`meal-planner new-master-key`)
//	MEALS_VIKUNJA_URL       Vikunja's base URL as this service reaches it      (required)
//	MEALS_VIKUNJA_LINK      Vikunja as your phone reaches it: what tapping a notification opens
//	MEALS_REQUESTS_PROJECT  the shared Vikunja project with requests           (default "Meal requests")
//	MEALS_PROMPT_AT         when to ask for requests                           (default "Thu 17:00")
//	MEALS_NTFY_URL          ntfy server                                        (default https://ntfy.sh)
//	MEALS_ADDR              health endpoint                                    (default :8080)
//	TZ                      the household's time zone                          (default: the system's)
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"meal-planner/internal/crypto"
	"meal-planner/internal/notify"
	"meal-planner/internal/planner"
	"meal-planner/internal/schedule"
	"meal-planner/internal/store"
	"meal-planner/internal/vikunja"
)

var version = "dev" // set by the build

const usage = `meal-planner <command>

  serve                  run the service
  migrate                update the database, then exit
  new-master-key         print a key for MEALS_MASTER_KEYS
  version

  vikunja-token          save the household's Vikunja API token (asked for, hidden)
  requests               list the open requests
  person-add <name>      someone who gets the notifications
  people                 who gets them
  ntfy-topic <name>      make a new private topic; shown once, to subscribe to
  ntfy-off <name>        stop a person's notifications
  ntfy-test <name>       send the request prompt to one person now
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
		"serve": serve, "vikunja-token": vikunjaToken, "requests": requests, "person-add": personAdd,
		"people": people, "ntfy-topic": ntfyTopic, "ntfy-off": ntfyOff, "ntfy-test": ntfyTest, "status": status,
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
	keys, err := crypto.Parse(os.Getenv("MEALS_MASTER_KEYS"))
	if err != nil {
		return err
	}
	if !keys.Configured() {
		return crypto.ErrNoKey
	}
	vkURL := os.Getenv("MEALS_VIKUNJA_URL")
	if vkURL == "" {
		return errors.New("MEALS_VIKUNJA_URL is not set")
	}
	at, err := schedule.Parse(env("MEALS_PROMPT_AT", "Thu 17:00"))
	if err != nil {
		return fmt.Errorf("MEALS_PROMPT_AT: %w", err)
	}
	return f(ctx, &planner.Planner{
		Store: st, Keys: keys, Vikunja: vikunja.New(vkURL), Ntfy: notify.New(env("MEALS_NTFY_URL", "https://ntfy.sh")), Log: log,
		PromptAt: at, RequestsProject: env("MEALS_REQUESTS_PROJECT", "Meal requests"), VikunjaLink: os.Getenv("MEALS_VIKUNJA_LINK"),
	}, args)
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
	srv := &http.Server{Addr: env("MEALS_ADDR", ":8080"), Handler: mux, ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: time.Minute}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	go p.Run(ctx, time.Minute)
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(sctx)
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

func status(ctx context.Context, p *planner.Planner, _ []string) error {
	next := p.PromptAt.Next(time.Now())
	fmt.Printf("version         %s\n", version)
	fmt.Printf("next prompt     %s, for the week of %s\n", next.Format("Mon 2 Jan 15:04 MST"), schedule.Week(next))
	if proj, reqs, err := p.Requests(ctx); err != nil {
		fmt.Printf("requests        %v\n", err)
	} else {
		fmt.Printf("requests        %d open in %q\n", len(reqs), proj.Title)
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
