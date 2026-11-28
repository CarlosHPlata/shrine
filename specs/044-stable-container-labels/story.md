# Document the shrine.* container labels as stable

Issue: #75

## Story
As a platform operator running a log collector, I want the `shrine.team`, `shrine.resource` and `shrine.kind` container labels documented as stable, so that I can select and label collected logs by team and name.

## Acceptance criteria
- [ ] Given the docs site, when I open the reference section, then I find `shrine.team`, `shrine.resource` and `shrine.kind`, what each holds (team name; Application or Resource name; `Application` or `Resource`), and a statement that they won't be renamed or removed without a deprecation notice.
- [ ] Given a team that deploys one Application and one Resource, when I inspect their containers, then each carries the three labels with the values the docs describe.

## Plan
- Docs: add a short "Container labels" section to the existing reference page: one table with label, value and example, plus the stability promise.
- Point to that section from the Docker socket notes in the manifest schema, since that's where log-collector users arrive.
- Test: one integration test that deploys an Application and a Resource and checks the three labels on both containers, so renaming a label breaks the build.
- No change to runtime behavior.

## Out of scope
- Renaming `shrine.resource` (for example to `shrine.name`) or adding new labels.
- Labels on volumes and networks.
- A full collector config (Alloy, Promtail, Vector) or a logging guide.
- Letting users add their own container labels from the manifest.
