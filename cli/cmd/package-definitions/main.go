package main

import (
	"encoding/json"
	"fmt"
	"os"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("usage: package-definitions SOURCE OUTPUT")
	}
	packed, err := packDefinitions(args[0], runtimeFiles)
	if err != nil {
		return err
	}
	body, err := json.Marshal(packed)
	if err != nil {
		return err
	}
	return os.WriteFile(args[1], body, 0o644)
}
