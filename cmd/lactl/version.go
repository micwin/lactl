package main

import "fmt"

// codex-ctl did not publish a semantic version. This is the first lactl version.
const version = "0.1.0"

func showVersion(args []string) error {
	if len(args) != 0 {
		return invalid("version does not accept arguments.")
	}
	fmt.Println("lactl", version)
	return nil
}
