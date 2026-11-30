package main

import (
	"eksic/cli"
	"os"
)

func main() {
	os.Exit(cli.Run(os.Args[1:]))
}
