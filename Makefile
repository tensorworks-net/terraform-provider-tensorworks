# Build and test the Tensorworks Terraform provider.
BINARY := terraform-provider-tensorworks

build:
	go build -o $(BINARY) .

test:
	go test ./...

# docs/ for the Terraform Registry, from the schemas and examples/provider
docs:
	go tool tfplugindocs generate --provider-name tensorworks

vet:
	go vet ./...
	test -z "$$(gofmt -l .)"

# A CLI config that makes `terraform` use this checkout's build, with no `terraform init`:
#   make dev-config, then export TF_CLI_CONFIG_FILE as it prints
dev-config: build
	printf 'provider_installation {\n  dev_overrides { "tensorworks-net/tensorworks" = "%s" }\n  direct {}\n}\n' "$(CURDIR)" > dev.tfrc
	@echo "export TF_CLI_CONFIG_FILE=$(CURDIR)/dev.tfrc"

.PHONY: build test vet docs dev-config
