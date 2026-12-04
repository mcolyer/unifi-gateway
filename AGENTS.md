# Release notes

- Keep the full release history in `CHANGELOG.md`. For each GitHub release,
  use only the changelog section whose version exactly matches the tag.
- Pass that single section to `gh release create --notes-file`, including when
  publishing through GitHub Actions. End the excerpt before the next version
  heading and verify the rendered release body contains only the tagged version.
