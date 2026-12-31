# Contributing

The rules for working on Coralspace, for people and coding agents alike.

## Language: English only

Everything in this repository is written in English: code, identifiers, comments, docs, config files, log and CLI
messages, and commit messages.

## Names: the product's terms only

Names, code, comments, tests and docs use the product's terms, as the docs here use them, and plain technical words.
A reader has only this repository, so nothing may point at how the design came about:

- No words from planning: slice, map, ticket, spec as a planning document, prototype, wayfinder.
- No mention of design talks, decisions, research, earlier projects or files outside this repository: never
  `// as decided`, `// per the design`, `// see ticket 12`, `// the workaround we found`.
- No terms made up while designing that the product does not use, such as a name for a risk, a test round or a
  workaround.
- A comment states its reason itself, in plain words, or links the docs here.

## Code

- **Layout**: `cmd/` holds the two binaries; each reads configuration, builds the packages and wires them, and holds
  no rule. `internal/` has one package per part of the domain (`access`, `catalog`, `run`, …), never one per layer
  (`controller`, `usecase`, `repository`, `model`).
- **Packages**: each offers a small interface over much behaviour. `api` stays thin: it reads input, calls one
  package, writes output. A type lives in the package that owns it; there is no shared model package. The platform
  API's input and output types live in `api`, since its OpenAPI document is made from them.
- **Database**: `db` is the only package with SQL. No repository interfaces: tests run against a real PostgreSQL. A
  change that spans packages runs in one transaction, and the package that owns the rows takes that transaction's
  queries.
- **Interfaces** only where two implementations exist, such as the container runtime (Docker, and a fake in tests)
  or the clock. Elsewhere, call the code directly.
- **Readable**: names from the product's terms, never `Manager`, `Helper` or `Util`. One way to do one thing across
  the repository: errors, logging, transactions. No pass-through wrappers, no checks for cases that cannot happen, no
  dead code, no code for a need that does not exist yet. Errors carry the context an operator needs:
  `register storage "s3-prod": AssumeRole: access denied`.
- **Comments** only for what the code does not show: the reason for something that makes a reader ask why it is there.
  None that repeats a name, a signature or the lines below it, Go doc and package comments included.
- **Tests** go through a package's public interface and are named in the product's terms, so that their names read
  as the package's rules.
- **Format and lint**: `gofmt`, `go vet` and golangci-lint for Go, Biome for the console. CI runs them.

## Documentation: dense, short, clear

- Say each thing once, in the fewest words that keep it clear. Keep each fact in one place and link to it.
- Plain words and short sentences. Explain a term the first time it is used.
- Prefer a table, a list or a diagram to a paragraph when it reads faster.
- Describe what is decided. A proposal is marked as one.
- Leave out what the code, the config or `--help` already shows.

## Project status: early development

Coralspace has no users and no releases, so there is no data or installation to protect.

- **Breaking changes are normal.** Make each one whole: update or remove everything that depends on the old design,
  including code, tests, configuration, compose files and docs. Keep one design: no compatibility layers,
  deprecation paths or fallbacks.
- **No backward compatibility** is kept for the database schema, configuration, APIs, file layout or data.

These rules hold until the status is changed in this file.
