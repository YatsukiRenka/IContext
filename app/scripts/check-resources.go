//go:build ignore

package main

import (
	"flag"
	"log"

	"icontext/internal/appinfo"
	"icontext/internal/winres"
)

func main() {
	description := flag.String("description", "", "expected FileDescription")
	flag.Parse()
	if *description == "" || flag.NArg() != 1 {
		log.Fatal("usage: check-resources -description <description> <executable>")
	}
	if err := winres.CheckExecutable(flag.Arg(0), *description, appinfo.Version); err != nil {
		log.Fatal(err)
	}
}
