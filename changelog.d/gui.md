### Changed

- **Dashboard dependencies updated.** @playwright/test 1.66.1, svelte 5.63.0,
  svelte-check 4.8.2, @sveltejs/vite-plugin-svelte 7.4.0, vite 8.4.5, daisyui
  5.8.3 and @types/node 26.6.12. The postcss override moves from 8.5.33 to
  8.5.35, which vite 8.4.5 requires. The committed bundle in
  `cmd/sysmon/frontend/dist` is rebuilt with them (#124).
