package main

import (
	"fmt"
	"os"

	"github.com/earlye/ssh-man/cli"
	"github.com/earlye/ssh-man/consts"
)

func main() {
	if consts.Version != "" {
		fmt.Fprintf(os.Stderr, "ssh-man %s\n", consts.Version)
	}
	os.Exit(cli.Execute())
}
