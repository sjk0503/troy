// Command troy is Troy: the MCP server (`troy mcp`) and the command line tool in one binary.
package main

import (
	"os"

	"github.com/sjk0503/troy/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:]))
}
