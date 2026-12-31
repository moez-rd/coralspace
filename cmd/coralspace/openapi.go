package main

import (
	"fmt"
	"io"
	"os"

	"github.com/moez-rd/coralspace/internal/api"
)

func openapi(args []string, stderr io.Writer) int {
	if len(args) != 1 {
		_, _ = fmt.Fprint(stderr, usage)
		return 2
	}
	document, err := api.OpenAPI()
	if err == nil {
		err = os.WriteFile(args[0], document, 0o644)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "coralspace openapi: %v\n", err)
		return 1
	}
	return 0
}
