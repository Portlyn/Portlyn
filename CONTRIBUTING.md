# Contributing

Thank you for contributing to Portlyn.

## Before you start

- Open an issue for significant changes before starting implementation.
- Keep changes focused. Avoid mixing refactors, new features, and cleanup in one pull request.
- If the change affects behavior, include tests or explain why tests are not needed.
- If the change affects setup, configuration, or APIs, update the documentation in the same pull request.

## Development expectations

- Backend changes should pass:
  - `go test ./...`
  - `go build ./...`
- Configuration changes should be validated with:
  - `go run ./cmd/configcheck`
- Docker or deployment changes should keep `docker-compose.yml` and `.env.docker.example` aligned.

## Languages

Pages for visitors, emails to them and the error pages of the proxy are translated, the admin area is English only. All texts are in `frontend/locales`, one file per language.

- To add a text, put it into every file and use it with `t("key", { name })` in TypeScript (`useT()` in components) or `locale.Text(language, "key", "name", value)` in Go. Pages of the proxy use `say("key", "name", value)`.
- To add a language, copy `en.json` to a file named after its two-letter code, translate the values and add it to the two lists at the top of `frontend/lib/language.ts` and to `/me/language` in `openapi.yaml`.
- Add new pages for visitors to the list in `frontend/locales/locales.test.ts`. The tests find missing texts, other placeholders and texts that are not in the files.

## Pull requests

- Use a clear title and describe the user-visible impact.
- Include screenshots for UI changes when relevant.
- Call out breaking changes explicitly.
- Keep PRs reviewable. Smaller PRs merge faster and with less risk.

## Scope

We may decline contributions that:

- expand the product far beyond its current direction
- introduce large dependency or maintenance costs
- weaken security defaults
- conflict with the long term direction of the project

