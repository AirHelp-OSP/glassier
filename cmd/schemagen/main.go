//go:generate go run . -out ../../policies/policy.schema.json

package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"glassier/cmd/schemagen/schema"
	"glassier/internal/policy/v1alpha1"
)

func main() {
	out := flag.String("out", "", "output file path (default: stdout)")
	flag.Parse()

	s := schema.Generate(v1alpha1.PolicyConfig{})

	var w *os.File
	if *out != "" {
		f, err := os.Create(*out)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			os.Exit(1)
		}
		defer f.Close()
		w = f
	} else {
		w = os.Stdout
	}

	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(s); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}
