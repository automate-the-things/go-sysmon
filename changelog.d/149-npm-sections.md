### Changed

- **svelte, daisyui and tailwindcss are listed as runtime dependencies** of the
  dashboard. Their code or CSS is in the bundle every binary embeds, so a list
  of the shipped npm packages now includes them. No version changes, and the
  committed bundle is the same (#149).
