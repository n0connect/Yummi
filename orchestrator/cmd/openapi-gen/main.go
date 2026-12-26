package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/n0connect/yummi/orchestrator/internal/api"
)

func main() {
	outPath := flag.String("out", "", "optional output file path (defaults to stdout)")
	flag.Parse()

	data, err := api.OpenAPISpecJSON()
	if err != nil {
		fmt.Fprintf(os.Stderr, "generate openapi spec: %v\n", err)
		os.Exit(1)
	}
	data = append(data, '\n')
	if *outPath == "" {
		_, _ = os.Stdout.Write(data)
		return
	}
	if err := os.WriteFile(*outPath, data, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write %s: %v\n", *outPath, err)
		os.Exit(1)
	}
}
