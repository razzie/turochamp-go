package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/razzie/turochamp-go/internal/protocol"
)

func main() {
	console := flag.Bool("console", false, "play interactively using SAN or coordinate moves")
	flag.Parse()
	var err error
	if *console {
		err = protocol.Console(os.Stdin, os.Stdout)
	} else {
		err = protocol.Run(os.Stdin, os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
