import { defineConfig } from 'astro/config';

export default defineConfig({
  site: 'https://sameway.org',
  output: 'static',
  build: { format: 'directory', inlineStylesheets: 'always' },
  devToolbar: { enabled: false },
});
