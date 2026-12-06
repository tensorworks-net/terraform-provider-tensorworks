# Contributing

Thanks for helping. Bug reports, fixes and new resources are all welcome.

## Before you start

Open an issue for anything larger than a small fix, so we can agree on the approach first. The provider only uses the [General API](https://tensorworks.net/docs/api/general), so a resource can only manage what the API's tools offer. If something you need is missing from the API, say so in the issue.

The provider never does anything that is charged, such as registering a domain or inviting a person (seats are billed). Changes that add charged calls won't be accepted. The client refuses them before sending (`charges` in `internal/client/client.go`).

## Building and testing

You need Go (the version in `go.mod`) and Terraform 1.x.

```sh
make test         # unit tests: schemas, and the client against a fake API
make vet          # go vet and gofmt
make docs         # regenerate docs/ from the schemas, templates/ and examples/
make dev-config   # build, and write dev.tfrc; export TF_CLI_CONFIG_FILE as it prints
```

With `TF_CLI_CONFIG_FILE` set, `terraform plan` and `apply` in any directory use your build, with no `terraform init`. Try changes against an organization you can throw away, with a full-access agent token in `TENSORWORKS_AGENT_TOKEN`.

## Pull requests

- Run `make vet test docs` and commit the regenerated `docs/`. The Test workflow fails when `docs/` is out of date.
- A new resource needs an example in `examples/resources/<name>/resource.tf`, and an `import.sh` if it can be imported. Name its block `example`, and refer to other resources as `<type>.example`.
- Add a line to the top section of `CHANGELOG.md`.

By contributing, you agree that your contribution is licensed under the [Mozilla Public License 2.0](LICENSE).
