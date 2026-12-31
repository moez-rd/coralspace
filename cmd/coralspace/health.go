package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Compose's health checks run this, since the image has no shell and no curl.
func health(args []string, stderr io.Writer) int {
	if len(args) != 1 {
		_, _ = fmt.Fprint(stderr, usage)
		return 2
	}
	if err := checkHealth(args[0]); err != nil {
		_, _ = fmt.Fprintf(stderr, "coralspace health: %v\n", err)
		return 1
	}
	return 0
}

func checkHealth(url string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	client := http.Client{
		// A redirect to a healthy page says nothing about the health of this URL.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s", url, res.Status)
	}
	return nil
}
