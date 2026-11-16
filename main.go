package main

import (
	"catalogue/cli"
	"os"
)

func main() {
	os.Exit(cli.Run(os.Args[1:]))
}
