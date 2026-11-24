package main

import (
	"fmt"
	"os"
)

func cli(args []string) int {
	switch args[0] {
	case "--version", "-V", "version":
		fmt.Println("herdr-tuios", version)
		return 0
	}
	fmt.Fprintln(os.Stderr, "unknown command:", args[0])
	return 2
}
