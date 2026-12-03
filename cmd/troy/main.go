// Command troy is Troy: the MCP server (`troy mcp`) and the command line tool in one binary.
package main

import (
	"os"

	"github.com/sjk0503/troy/internal/cli"
)

func main() {
	arguments := os.Args[1:]
	// Opened from the Windows file explorer there is nobody to read a usage text: open the app.
	if len(arguments) == 0 && cli.StartedByDoubleClick() {
		arguments = []string{"ui", "--detach"}
	}
	os.Exit(cli.Run(arguments))
}
