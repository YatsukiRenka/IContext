//go:build ignore

package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"

	"icontext/internal/winres"
)

func main() {
	root := flag.String("root", ".", "repository root")
	flag.Parse()
	artifacts, err := winres.Artifacts()
	if err != nil {
		log.Fatal(err)
	}
	for _, artifact := range artifacts {
		path := filepath.Join(*root, filepath.FromSlash(artifact.Path))
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(path, artifact.Data, 0644); err != nil {
			log.Fatal(err)
		}
	}
	if err := winres.WritePreviews(filepath.Join(*root, "docs", "progress", "U9-icons")); err != nil {
		log.Fatal(err)
	}
}
