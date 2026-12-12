package main

import (
	"fmt"
	"os"

	"github.com/eleven-am/nabu/internal/bootstrap"
)

func main() {
	if err := bootstrap.Main(); err != nil {
		fmt.Fprintln(os.Stderr, "nabu:", err)
		os.Exit(1)
	}
}
