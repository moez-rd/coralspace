package main

import (
	"fmt"
	"io"
	"os"
)

const usage = `usage: coralspace <command>

  serve [-config <file>]   run the control plane and the console
  launcher [-config <file>]
                           start and watch the containers of runs
  egress [-config <file>]  run the proxy by which query reaches storage outside
  health <url>             exit 0 if the URL answers 200; unix:<path> asks at a socket
  openapi <file>           write the OpenAPI document of the platform API
`

func main() {
	os.Exit(run(os.Args[1:], os.Stderr))
}

func run(args []string, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "serve":
		return serve(args[1:], stderr)
	case "launcher":
		return startLauncher(args[1:], stderr)
	case "egress":
		return startEgress(args[1:], stderr)
	case "health":
		return health(args[1:], stderr)
	case "openapi":
		return openapi(args[1:], stderr)
	default:
		_, _ = fmt.Fprintf(stderr, "coralspace: unknown command %q\n%s", args[0], usage)
		return 2
	}
}
