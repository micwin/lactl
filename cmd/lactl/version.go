package main

import "fmt"

// Version of the lactl CLI.
const version = "0.6.0"

func showVersion(args []string) error {
	if len(args) != 0 {
		return invalid("version does not accept arguments.")
	}
	fmt.Println("lactl", version)
	return nil
}
