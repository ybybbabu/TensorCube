// Command cube is the single product binary. Subcommands select the
// process role; without one, an embedded terminal session starts with no
// server process required (state lands in the same SQLite the serve role
// uses, so terminal and UI sessions share history).
//
//	cube            interactive terminal session (embedded host)
//	cube serve      resident API + WS + ACP service (cmd/api)
//	cube acp        ACP stdio/HTTP gateway for third-party clients (agentd)
//	cube mcp        expose this agent as an MCP tool server
//	cube exec ARGS  one non-interactive prompt run
package main

import (
	"fmt"
	"os"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "cube:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return runInteractive(nil)
	}
	command, rest := args[0], args[1:]
	switch command {
	case "serve":
		return runServe(rest)
	case "acp":
		return runACP(rest)
	case "mcp":
		return runMCP(rest)
	case "exec":
		return runExec(rest)
	case "chat":
		// Legacy alias from the runtime binary.
		return runInteractive(rest)
	case "help", "-h", "--help":
		usage()
		return nil
	default:
		return fmt.Errorf("unknown subcommand %q (try cube help)", command)
	}
}

func usage() {
	fmt.Print(`cube - single-binary agent runtime

Usage: cube [COMMAND] [ARGS]

Commands:
  (default)   interactive terminal session (embedded host, no server needed)
  serve       resident API + WebSocket + ACP service
  acp         ACP stdio/HTTP gateway for third-party clients
  mcp         expose this agent as an MCP tool server over stdio
  exec        run one prompt non-interactively and print the answer
  help        show this help
`)
}
