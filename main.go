package main

import (
	"context"
	"flag"
	"log"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/tensorworks-net/terraform-provider-tensorworks/internal/provider"
)

// set by the release build (goreleaser's ldflags)
var version = "dev"

func main() {
	var debug bool
	flag.BoolVar(&debug, "debug", false, "run with support for debuggers like delve")
	flag.Parse()
	err := providerserver.Serve(context.Background(), provider.New(version), providerserver.ServeOpts{
		Address: "registry.terraform.io/tensorworks-net/tensorworks",
		Debug:   debug,
	})
	if err != nil {
		log.Fatal(err.Error())
	}
}
