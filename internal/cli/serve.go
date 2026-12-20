package cli

import (
	"context"
	"os"
	"os/signal"

	server "github.com/sjk0503/troy/internal/serve"
)

// ownerKeyVariable is where `troy serve` takes the owner key from, and nowhere else: a command
// line is visible to other processes.
const ownerKeyVariable = "TROY_OWNER_KEY"

var serveCommand = Command{
	Name: "serve", Synopsis: "[--listen <address>]",
	Summary: "Serve the database to AI clients over HTTP (remote mode), behind the owner key in $TROY_OWNER_KEY (at least 32 characters, never printed). --listen is the address, default :$PORT, else :8080. Stops on SIGTERM or Ctrl+C. See docs/REMOTE.md.",
	Options: []string{"listen"},
	Run: func(parsed Parsed, console *Console, context_ Context) (int, error) {
		if len(parsed.Positionals) > 0 {
			return 0, &UsageError{Message: "serve takes no arguments."}
		}
		listen := parsed.Options["listen"]
		if listen == "" {
			listen = defaultListenAddress(os.Getenv("PORT"))
		}
		database := absoluteDatabase(context_)
		instance, err := server.New(server.Config{
			Database: database, Key: os.Getenv(ownerKeyVariable), Listen: listen, Log: console.stderr,
			// The usage summary of the app's API: the server's own usage log.
			Stats: func(days int) (any, bool, error) { return statsValue(database, days) },
		})
		if err != nil {
			return 0, &Failure{Message: err.Error()}
		}
		ctx, stop := signal.NotifyContext(context.Background(), interruptSignals()...)
		defer stop()
		if err := instance.Run(ctx); err != nil {
			return 0, &Failure{Message: err.Error()}
		}
		return 0, nil
	},
}

// defaultListenAddress is :$PORT when the platform sets PORT, else :8080.
func defaultListenAddress(port string) string {
	if port != "" {
		return ":" + port
	}
	return ":8080"
}
