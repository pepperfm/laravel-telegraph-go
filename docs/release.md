# Release checklist

## Release candidate (v0.2.0)

The MVP contract matrix describes the supported API. Release readiness is
not publication. The actual release requires a verified commit and an
explicitly approved tag/push. No claims are made about the availability of
an unpublished version.

### Verification

1. Confirm the intended module path and pinned dependencies in go.mod,
   minimum Go 1.27.4, MIT LICENSE and upstream notices in third_party.
2. Check the MVP matrix and public examples, including error/cancellation
   semantics, webhook authentication, bounded inputs, persistence and
   native notifications. Review application-scope limitations.
3. Run make verify from a clean public-only source copy: formatting, build,
   vet, golangci-lint, unit tests, race, module consistency, govulncheck,
   mandatory isolated PostgreSQL tests and independent Laravel Go consumer.
4. Check installability using a temporary local Go module proxy containing
   the exact candidate's versioned zip, mod and info files. Import the real
   module path in a separate module with GOWORK=off and no replace. Keep
   dependency checksums pinned; exempt only the unpublished candidate from
   the public checksum database for this local test. Never disable checksum
   verification for the published release. A local replace alone is not
   installation evidence.
5. Scan source and outgoing commit history for private context, credentials,
   local-only paths and ignored files. Require a clean working tree and the
   verified candidate tree before tagging (otherwise rerun verification).

### Publish (only after approval)

From the repository root, confirm the intended remote, branch, clean tree,
and absence of an existing local or remote v0.2.0 tag.

```sh
git status --short --branch
git remote -v
git tag --list v0.2.0
git ls-remote --tags origin refs/tags/v0.2.0
make verify
git tag -a v0.2.0 -m 'v0.2.0'
git push origin master
git push origin refs/tags/v0.2.0
```

Use the v0.2.0 section of CHANGELOG.md as release notes. The GitHub Release
is optional; the Go module version is the Git tag.

After publication, in a fresh temporary consumer module without a local
replace, run (using normal public proxy/checksum settings):

```sh
go mod init example.com/telegraph-release-check
go get github.com/pepperfm/laravel-telegraph-go@v0.2.0
go list -m -json github.com/pepperfm/laravel-telegraph-go
go mod download -json github.com/pepperfm/laravel-telegraph-go@v0.2.0
```

Compile an import of the package, run go mod verify, and confirm the resolved
version and absence of replacement. Report any actual registry/availability
blocker rather than claiming success.
