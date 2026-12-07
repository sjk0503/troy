// Command troy is Troy: the MCP server (`troy mcp`) and the command line tool in one binary.
package main

import (
	"os"

	"github.com/sjk0503/troy/internal/cli"
)

func main() {
	arguments := os.Args[1:]
	// Opened from the Windows file explorer there is nobody to read a usage text: open the app,
	// with its icon in the notification area (`troy app` lets go of the console window).
	if len(arguments) == 0 && cli.StartedByDoubleClick() {
		arguments = []string{"app"}
	}
	os.Exit(cli.Run(arguments))
}
